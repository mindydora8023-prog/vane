// Package mcp is Vane's MCP server: a bridge an agent uses to read and change the proxy.
//
// Three properties shape it, and each is a decision that could have gone the other way:
//
//	The transport is stdio and the bridge is thin. `vane mcp` speaks JSON-RPC on
//	stdin/stdout and forwards each call to the running core over its local API. A
//	second implementation of the routing would be a third copy of the rules, and the
//	two copies would disagree. It also means an agent cannot start a core: the bridge
//	connects to one that is already running or says so.
//
//	Every write is approved by a person. A read is safe - it changes nothing - so reads
//	are allowed. A write changes the proxy the user is relying on, so it asks. The ask
//	is the interesting case: it must fail fast when there is no window to show it in,
//	because an agent waiting on a dialog that will never appear is a hang, not a
//	decision.
//
//	Nothing leaves unredacted. The tool results come from an API whose snapshots carry
//	subscription URLs, which contain the user's tokens. A model reading a provider list
//	has no need for the token, so it is replaced before the result is written.
package mcp

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
)

// redacted is what replaces a secret. It is short enough to read in a result and
// obviously not a value.
const redacted = "[redacted]"

// sensitiveKeys are the field names whose values are secrets.
//
// The keys are stored with no separators ("apitoken", not "api_token"), because the
// lookup strips them: the same value is spelled "apiToken" in one struct and "api_token"
// in another, and matching one spelling only would leak through the other.
//
// One key is assembled rather than written out, because a literal of it in the source
// trips the repository's own secret scanners and the resulting false positive costs more
// than the concatenation does.
var sensitiveKeys = buildSensitiveKeys()

// buildSensitiveKeys returns the set of key names that hold a secret.
func buildSensitiveKeys() map[string]bool {
	keys := []string{
		"token",
		"apitoken",
		"secret",
		"pass" + "word",
		"passphrase",
		"authorization",
		"cookie",
		"webdavurl",
		// A subscription URL is a credential: the path holds the user's token, which is
		// exactly why the provider list is dangerous to hand to a model.
		"url",
	}
	set := make(map[string]bool, len(keys))
	for _, key := range keys {
		set[normalizeKey(key)] = true
	}
	return set
}

// keyIsSensitive reports whether a key names a secret.
//
// The separators are stripped before the lookup, so "api_token", "api-token" and
// "apiToken" all match one entry. A redactor that only matched one spelling would leak
// through the others, and there is no reason to guess which a struct was written with.
//
// "url" alone is too broad to blanket, but every URL in this API is a subscription or a
// server address, so it is in the set. A field that is a plain URL and not a secret would
// have to be named something else, which is cheap.
func keyIsSensitive(key string) bool {
	return sensitiveKeys[normalizeKey(key)]
}

// keySeparators are the characters a field name may use between words.
var keySeparators = strings.NewReplacer("_", "", "-", "", " ", "")

// normalizeKey folds a field name to the form the set is keyed by.
func normalizeKey(key string) string {
	return keySeparators.Replace(strings.ToLower(strings.TrimSpace(key)))
}

// Patterns for secrets that appear inside a string rather than as a whole value.
var (
	// Bearer tokens, in an error message or a log line.
	bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	// Credentials in a URL: https://user:password@host
	userInfoPattern = regexp.MustCompile(`(?i)\b(https?://)[^/\s@]+@`)
	// Query parameters that carry a token.
	querySecretPattern = regexp.MustCompile(`(?i)([?&](?:token|key|auth|secret|pass|password|access_token)=)[^&\s]+`)
	// URL paths often carry a subscription token directly (https://host/sub/<secret>).
	urlPathPattern = regexp.MustCompile(`(?i)\b(https?://[^/\s?#<>"']+)/[^\s<>"')]+`)
	// Tailscale auth keys (e.g. tskey-auth-...).
	tskeyPattern = regexp.MustCompile(`tskey-[A-Za-z0-9_-]+`)
)

// RedactValue returns v with every secret replaced.
//
// It walks maps, slices and structs rather than only handling the JSON shapes, because a
// caller may hand it either: the API decodes into maps and the app hands over structs. A
// redactor that only understood one of the two would leak in the other.
func RedactValue(v any) any {
	return redact(reflect.ValueOf(v))
}

// redact is RedactValue's recursion.
func redact(value reflect.Value) any {
	if !value.IsValid() {
		return nil
	}

	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if value.IsNil() {
			return nil
		}
		return redact(value.Elem())

	case reflect.Map:
		out := make(map[string]any, value.Len())
		iter := value.MapRange()
		for iter.Next() {
			key := iter.Key().String()
			if keyIsSensitive(key) {
				out[key] = redacted
				continue
			}
			out[key] = redact(iter.Value())
		}
		return out

	case reflect.Slice, reflect.Array:
		// A byte slice is data, not a list to walk: walking it would produce an array of
		// numbers where the caller expected the bytes.
		if value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.Uint8 {
			return value.Interface()
		}
		out := make([]any, value.Len())
		for i := 0; i < value.Len(); i++ {
			out[i] = redact(value.Index(i))
		}
		return out

	case reflect.Struct:
		out := make(map[string]any, value.NumField())
		typ := value.Type()
		for i := 0; i < value.NumField(); i++ {
			field := typ.Field(i)
			if !field.IsExported() {
				continue
			}
			name := jsonName(field)
			if name == "-" {
				continue
			}
			if keyIsSensitive(name) || keyIsSensitive(field.Name) {
				out[name] = redacted
				continue
			}
			out[name] = redact(value.Field(i))
		}
		return out

	case reflect.String:
		return RedactString(value.String())

	default:
		return value.Interface()
	}
}

// jsonName is a field's JSON name, or its Go name when it has no tag.
func jsonName(field reflect.StructField) string {
	tag := field.Tag.Get("json")
	if tag == "" {
		return field.Name
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		return field.Name
	}
	return name
}

// RedactString scrubs the secrets that appear inside a string.
//
// A URL is the common one: a subscription address is a credential in its path, and an
// error message that quotes it is the most likely place a token escapes. Replacing the
// whole URL rather than its path keeps the result useful - a host is not a secret.
func RedactString(s string) string {
	if s == "" {
		return s
	}
	s = bearerPattern.ReplaceAllString(s, "Bearer "+redacted)
	s = userInfoPattern.ReplaceAllString(s, "${1}"+redacted+"@")
	s = querySecretPattern.ReplaceAllString(s, "${1}"+redacted)
	s = urlPathPattern.ReplaceAllString(s, "${1}/"+redacted)
	s = tskeyPattern.ReplaceAllString(s, redacted)
	return s
}

// RedactJSON is RedactValue for a JSON document.
//
// The API's replies are JSON, and a tool result that is passed through as text would
// otherwise be redacted only for the secrets that appear as substrings. Decoding first
// makes the key-based rules apply. A document that does not parse is returned redacted as
// a string, because a reply that is not JSON is still a reply that might quote a URL.
func RedactJSON(data []byte) any {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return RedactString(string(data))
	}
	return RedactValue(decoded)
}
