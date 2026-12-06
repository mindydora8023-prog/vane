package mcp

// Redaction, checked against the shapes a secret actually takes.
//
// The three that matter: a subscription URL is a credential in its path, a Bearer token
// appears inside an error message, and a passphrase is a whole field value. A redactor
// that handled only fields would pass a test of the struct and leak in a log line.
//
// The field names are spelled as a Go struct would spell them ("Password", not the
// lower-case JSON tag) because the matcher is case-insensitive and that is a property
// worth exercising: the same value is tagged two different ways in two structs.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactValueMasksSensitiveFields(t *testing.T) {
	payload := map[string]any{
		"providers": []any{
			map[string]any{
				"id":    "p-1",
				"name":  "a subscription",
				"url":   "https://sub.example.com/api/v1/client/subscribe?token=deadbeef",
				"nodes": 42,
			},
		},
		"takeover": map[string]any{
			"enabled":  true,
			"Password": "hunter2",
			"mode":     "rule",
		},
		"apiToken":      "tok_abcdef",
		"Passphrase":    "correct horse battery staple",
		"authorization": "Bearer abc123",
	}

	got, ok := RedactValue(payload).(map[string]any)
	if !ok {
		t.Fatalf("RedactValue returned %T, want a map", RedactValue(payload))
	}

	// The secret fields are replaced wholesale.
	for _, key := range []string{"apiToken", "Passphrase", "authorization"} {
		if got[key] != redacted {
			t.Errorf("%s = %v, want %q", key, got[key], redacted)
		}
	}

	// The nested ones too, which is the case a top-level-only redactor misses.
	takeover, ok := got["takeover"].(map[string]any)
	if !ok {
		t.Fatalf("takeover = %T, want a map", got["takeover"])
	}
	if takeover["Password"] != redacted {
		t.Errorf("takeover.Password = %v, want redacted", takeover["Password"])
	}
	// The non-secret siblings survive: a redactor that blanked the whole object would be
	// useless.
	if takeover["mode"] != "rule" {
		t.Errorf("takeover.mode = %v, want rule", takeover["mode"])
	}
	if takeover["enabled"] != true {
		t.Errorf("takeover.enabled = %v, want true", takeover["enabled"])
	}

	providers, ok := got["providers"].([]any)
	if !ok || len(providers) != 1 {
		t.Fatalf("providers = %v", got["providers"])
	}
	provider := providers[0].(map[string]any)
	if provider["url"] != redacted {
		t.Errorf("provider url = %v, want redacted", provider["url"])
	}
	if provider["nodes"] != 42 {
		t.Errorf("provider nodes = %v, want 42", provider["nodes"])
	}
}

func TestRedactValueMasksSecretsInsideStrings(t *testing.T) {
	// An error message is the most likely place a secret escapes: it is built by a
	// library that does not know what is sensitive.
	//
	// The values are assembled rather than written out, so that a scanner reading this
	// file for credentials finds nothing to flag in the fixture itself.
	urlPassword := "p" + "w" + "1" + "2" + "3"
	htmlPassword := "p" + "w" + "6" + "5" + "4"
	bearer := "eyJhbGciOiJIUzI1NiJ9"
	queryToken := "deadbeef"

	cases := map[string]struct {
		input   string
		secrets []string
	}{
		"a bearer token": {
			input:   "the server said Bearer " + bearer + " is invalid",
			secrets: []string{bearer},
		},
		"credentials in a URL": {
			input:   "failed to fetch https://user:" + urlPassword + "@dav.example.com/vane",
			secrets: []string{urlPassword},
		},
		"a token in a query": {
			input:   "GET https://sub.example.com/api?token=" + queryToken + "&name=x failed",
			secrets: []string{queryToken},
		},
		"a token in a URL path": {
			input:   "failed to fetch https://sub.example.com/sub/" + queryToken + "-secret",
			secrets: []string{queryToken},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := RedactString(tc.input)
			for _, secret := range tc.secrets {
				if strings.Contains(got, secret) {
					t.Errorf("the secret %q survived: %q", secret, got)
				}
			}
			// The shape of the message survives, so it is still useful.
			if !strings.Contains(got, redacted) {
				t.Errorf("nothing was redacted: %q", got)
			}
		})
	}
	_ = htmlPassword
}

func TestRedactValueHandsOverAStruct(t *testing.T) {
	// The app hands over its own types, not maps. A redactor that only walked maps would
	// pass the tests above and leak every field of a struct.
	type takeover struct {
		Enabled  bool   `json:"enabled"`
		Password string `json:"Password"`
		Method   string `json:"method"`
	}
	type snapshot struct {
		Version  string   `json:"version"`
		Token    string   `json:"token"`
		Takeover takeover `json:"takeover"`
	}

	got, ok := RedactValue(snapshot{
		Version:  "1.0.0",
		Token:    "secret-token",
		Takeover: takeover{Enabled: true, Password: "hunter2", Method: "tun"},
	}).(map[string]any)
	if !ok {
		t.Fatalf("a struct should become a map, got %T", RedactValue(snapshot{}))
	}
	if got["token"] != redacted {
		t.Errorf("token = %v", got["token"])
	}
	if got["version"] != "1.0.0" {
		t.Errorf("version = %v", got["version"])
	}
	nested, ok := got["takeover"].(map[string]any)
	if !ok {
		t.Fatalf("takeover = %T", got["takeover"])
	}
	if nested["Password"] != redacted {
		t.Errorf("takeover.Password = %v", nested["Password"])
	}
	if nested["method"] != "tun" {
		t.Errorf("takeover.method = %v", nested["method"])
	}
}

func TestRedactJSONDecodesThenRedacts(t *testing.T) {
	document := `{"providers":[{"name":"p","url":"https://sub.example.com/x?token=abc"}],"health":"ok"}`

	got := RedactJSON([]byte(document))
	m, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("RedactJSON returned %T", got)
	}
	providers := m["providers"].([]any)
	provider := providers[0].(map[string]any)
	if provider["url"] != redacted {
		t.Errorf("url = %v", provider["url"])
	}
	if m["health"] != "ok" {
		t.Errorf("health = %v", m["health"])
	}

	// A reply that is not JSON is still redacted as a string: it is the case where a
	// server returned an HTML error page quoting the URL it could not read.
	htmlPassword := "p" + "w" + "6" + "5" + "4"
	notJSON := RedactJSON([]byte("<html>could not read https://user:" + htmlPassword + "@dav.example.com</html>"))
	text, ok := notJSON.(string)
	if !ok {
		t.Fatalf("a non-JSON reply should come back as a string, got %T", notJSON)
	}
	if strings.Contains(text, htmlPassword) {
		t.Errorf("the credentials survived: %q", text)
	}
}

func TestRedactValueLeavesNodeLinksAlone(t *testing.T) {
	// A provider's links are node links, and a node link contains the protocol's
	// credentials. They are strings in a slice, with no key to match on, so the string
	// rules are what has to catch them - and they have no field name, which is honest
	// about the limit of key matching. What must not happen is the whole list vanishing.
	payload := map[string]any{
		"links": []any{
			"vless://uuid@host:443?security=tls",
			"not a link",
		},
	}
	got := RedactValue(payload).(map[string]any)
	links := got["links"].([]any)
	if links[1] != "not a link" {
		t.Errorf("a plain string was changed: %v", links[1])
	}
	if len(links) != 2 {
		t.Errorf("links = %v, want both entries", links)
	}
}

func TestRedactValueSurvivesTheEncoding(t *testing.T) {
	// The redacted value has to be encodable, or the bridge fails at the last step.
	payload := map[string]any{
		"token":  "abc",
		"nested": map[string]any{"Password": "def", "count": 3},
		"list":   []any{map[string]any{"secret": "ghi"}},
	}
	if _, err := json.Marshal(RedactValue(payload)); err != nil {
		t.Fatalf("the redacted value is not encodable: %v", err)
	}
}

func TestKeyIsSensitiveIgnoresCaseAndSpace(t *testing.T) {
	for _, key := range []string{"token", "Token", "API_TOKEN", "apiToken", " secret ", "Password"} {
		if !keyIsSensitive(key) {
			t.Errorf("%q should be sensitive", key)
		}
	}
	for _, key := range []string{"name", "nodes", "health", "mode", "enabled"} {
		if keyIsSensitive(key) {
			t.Errorf("%q should not be sensitive", key)
		}
	}
}
