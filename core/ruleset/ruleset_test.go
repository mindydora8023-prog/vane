package ruleset

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePayloadDocument(t *testing.T) {
	body := []byte(`
payload:
  - DOMAIN-SUFFIX,openai.com
  - DOMAIN,api.anthropic.com
  - IP-CIDR,10.0.0.0/8
`)
	lines, skipped, err := Parse(body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %v", len(lines), lines)
	}
	if skipped != 0 {
		t.Fatalf("want 0 skipped, got %d", skipped)
	}
	if lines[0] != "DOMAIN-SUFFIX,openai.com" {
		t.Fatalf("unexpected first line: %q", lines[0])
	}
}

func TestParsePlainText(t *testing.T) {
	body := []byte(`# my list
DOMAIN-SUFFIX,openai.com

// another comment
DOMAIN-KEYWORD,anthropic
`)
	lines, _, err := Parse(body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %d: %v", len(lines), lines)
	}
}

func TestParseDropsDangerousAndUnknownLines(t *testing.T) {
	body := []byte(`
DOMAIN-SUFFIX,ok.com
MATCH,somewhere
RULE-SET,other
SUB-RULE,(NETWORK,tcp),x
NOT-A-TYPE,value
DOMAIN-SUFFIX,with,target,extra
`)
	lines, skipped, err := Parse(body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	// MATCH, RULE-SET, SUB-RULE, the unknown type and the four-field line are all
	// dropped: a remote list must not decide routing order or point at another
	// list.
	if len(lines) != 1 {
		t.Fatalf("want 1 kept line, got %d: %v", len(lines), lines)
	}
	if skipped != 5 {
		t.Fatalf("want 5 skipped, got %d", skipped)
	}
	if lines[0] != "DOMAIN-SUFFIX,ok.com" {
		t.Fatalf("unexpected line: %q", lines[0])
	}
}

func TestParseDropsTarget(t *testing.T) {
	// A line with a target keeps its match and loses the target: where traffic
	// goes is the group the set belongs to, not what the remote file says.
	lines, _, err := Parse([]byte("DOMAIN-SUFFIX,openai.com,Proxy\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(lines) != 1 || lines[0] != "DOMAIN-SUFFIX,openai.com" {
		t.Fatalf("target was not dropped: %v", lines)
	}
}

func TestParseRejectsEmpty(t *testing.T) {
	if _, _, err := Parse([]byte("\n# only comments\n")); err == nil {
		t.Fatal("an empty list was accepted")
	}
}

func TestEncodeIsWhatMihomoReads(t *testing.T) {
	lines := []string{"DOMAIN-SUFFIX,openai.com", "IP-CIDR,10.0.0.0/8"}
	body, err := Encode(lines)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(body), "payload:") {
		t.Fatalf("encoded payload has no payload key: %s", body)
	}
	// And it must parse back into the same lines.
	back, _, err := Parse(body)
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	if len(back) != 2 || back[0] != lines[0] || back[1] != lines[1] {
		t.Fatalf("round trip changed the lines: %v", back)
	}
}

func TestFetchAndSaveRoundTrip(t *testing.T) {
	body := "payload:\n  - DOMAIN-SUFFIX,openai.com\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != userAgent {
			t.Errorf("user agent: %q", r.Header.Get("User-Agent"))
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()

	got, err := Fetch(srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	lines, _, err := Parse(got)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	dir := t.TempDir()
	if err := Save(dir, "rs-1.yaml", lines); err != nil {
		t.Fatalf("Save: %v", err)
	}
	back, err := Load(dir, "rs-1.yaml")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(back) != 1 || back[0] != "DOMAIN-SUFFIX,openai.com" {
		t.Fatalf("saved list changed: %v", back)
	}

	// Nothing but the saved file may be left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != "rs-1.yaml" {
			t.Fatalf("stray file: %s", e.Name())
		}
	}
}

func TestFetchRejectsBadInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusNotFound)
	}))
	defer srv.Close()
	if _, err := Fetch(srv.URL); err == nil {
		t.Fatal("a 404 was accepted")
	}
	if _, err := Fetch("ftp://example.com/list.txt"); err == nil {
		t.Fatal("a non-http scheme was accepted")
	}
}

func TestMatches(t *testing.T) {
	lines := []string{
		"DOMAIN,exact.example.com",
		"DOMAIN-SUFFIX,openai.com",
		"DOMAIN-KEYWORD,anthropic",
		"IP-CIDR,10.0.0.0/8",
	}
	cases := []struct {
		host string
		want bool
	}{
		{"exact.example.com", true},
		{"sub.exact.example.com", false},
		{"api.openai.com", true},
		{"openai.com", true},
		{"notopenai.com", false},
		{"api.anthropic.com", true},
		{"example.org", false},
	}
	for _, c := range cases {
		got, _ := Matches(lines, c.host)
		if got != c.want {
			t.Fatalf("Matches(%q) = %v, want %v", c.host, got, c.want)
		}
	}
}

func TestLoadMissingFileIsAnError(t *testing.T) {
	if _, err := Load(t.TempDir(), "nope.yaml"); err == nil {
		t.Fatal("a missing rule set was not an error")
	}
	_ = filepath.Join
}
