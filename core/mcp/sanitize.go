package mcp

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/vane-proxy/vane/core/redact"
)

var reBareUUID = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)

// SanitizeText scrubs embedded subscription/WebDAV URLs, share URIs, Tailscale
// auth keys, key=value tokens, JSON secret fields, and bare UUIDs via core/redact.
func SanitizeText(s string) string {
	if s == "" {
		return ""
	}
	out := redact.RedactText(s)
	out = reBareUUID.ReplaceAllString(out, redact.RedactedPlaceholder)
	return out
}

// SanitizePayload deep-cleans an arbitrary value before serialization so every
// URL field, secret key, and nested string leaf is scrubbed via core/redact.
func SanitizePayload(v any) any {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return SanitizeText("<unserializable>")
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return SanitizeText(string(raw))
	}
	return scrubValueRecursive(generic)
}

// FormatToolJSON serializes v to indented JSON and runs a final redact.RedactText
// + UUID sweep over the resulting plain JSON text before returning.
func FormatToolJSON(v any) (string, error) {
	clean := SanitizePayload(v)
	encoded, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return "", err
	}
	return SanitizeText(string(encoded)), nil
}

func scrubValueRecursive(v any) any {
	switch val := v.(type) {
	case string:
		return SanitizeText(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = scrubValueRecursive(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "url" || lk == "baseurl" {
				if str, ok := item.(string); ok {
					out[k] = redact.RedactURL(str)
					continue
				}
			}
			if isSecretFieldKey(lk) {
				if str, ok := item.(string); ok {
					out[k] = redact.MaskSecret(str)
				} else if item != nil {
					out[k] = redact.RedactedPlaceholder
				} else {
					out[k] = nil
				}
				continue
			}
			out[k] = scrubValueRecursive(item)
		}
		return out
	default:
		return val
	}
}

func isSecretFieldKey(lowerKey string) bool {
	switch lowerKey {
	case "password", "passwd", "uuid", "private_key", "private-key",
		"pre_shared_key", "pre-shared-key", "preshared_key",
		"auth_key", "authkey", "secret", "token", "passphrase",
		"pbk", "public_key", "public-key", "short_id", "short-id",
		"authorization", "proxy-authorization", "proxy_authorization":
		return true
	default:
		return false
	}
}
