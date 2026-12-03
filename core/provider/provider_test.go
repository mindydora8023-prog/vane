package provider

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseUserinfo(t *testing.T) {
	cases := []struct {
		name   string
		header string
		want   Usage
	}{
		{
			name:   "full",
			header: "upload=1024; download=2048; total=1048576; expire=1767225600",
			want: Usage{
				Upload: 1024, Download: 2048, Total: 1048576,
				Expire: time.Unix(1767225600, 0),
			},
		},
		{
			name:   "no total",
			header: "upload=10; download=20",
			want:   Usage{Upload: 10, Download: 20},
		},
		{
			name:   "junk fields are skipped",
			header: "upload=10; nonsense; download=abc; total=100",
			want:   Usage{Upload: 10, Total: 100},
		},
		{name: "empty", header: "", want: Usage{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ParseUserinfo(c.header)
			if got.Upload != c.want.Upload || got.Download != c.want.Download || got.Total != c.want.Total {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			if !c.want.Expire.IsZero() && !got.Expire.Equal(c.want.Expire) {
				t.Fatalf("expire: got %v, want %v", got.Expire, c.want.Expire)
			}
			if c.want.Expire.IsZero() && !got.Expire.IsZero() {
				t.Fatalf("expire: want zero, got %v", got.Expire)
			}
		})
	}
}

func TestUsageRemaining(t *testing.T) {
	if got := (Usage{Upload: 100, Download: 100, Total: 500}).Remaining(); got != 300 {
		t.Fatalf("remaining: want 300, got %d", got)
	}
	if got := (Usage{Upload: 600, Total: 500}).Remaining(); got != 0 {
		t.Fatalf("over-quota remaining: want 0, got %d", got)
	}
	if got := (Usage{}).Remaining(); got != -1 {
		t.Fatalf("unknown total: want -1, got %d", got)
	}
}

func TestIsLinkList(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"single link", "vmess://eyJhZGQiOiIxLjIuMy40In0=\n", true},
		{"several links", "trojan://x@a:443#n1\nss://y@b:80#n2\n", true},
		{"comment then link", "# my nodes\nhy2://x@c:443\n", true},
		{"base64 wrapped", base64.StdEncoding.EncodeToString([]byte("vmess://abc\nss://def\n")), true},
		{"clash yaml", "mixed-port: 7890\nproxies: []\n", false},
		{"clash yaml with proxies", "proxies:\n  - name: a\n    type: ss\n", false},
		{"empty", "", false},
		{"prose", "hello there\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsLinkList([]byte(c.body)); got != c.want {
				t.Fatalf("IsLinkList(%q) = %v, want %v", truncate(c.body, 30), got, c.want)
			}
		})
	}
}

func TestInspectClashConfig(t *testing.T) {
	body := []byte(`
proxies:
  - name: HK-01
    type: ss
    server: a.example.com
    port: 443
  - name: JP-01
    type: trojan
proxy-groups:
  - name: Proxy
    type: select
  - name: Auto
    type: url-test
rules:
  - MATCH,Proxy
`)
	res, err := Inspect(body)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if res.NodeCount != 2 {
		t.Fatalf("node count: want 2, got %d", res.NodeCount)
	}
	if !res.HasImportedRouting {
		t.Fatal("a config with groups and rules should offer its own routing")
	}
	if len(res.ImportedGroupNames) != 2 || res.ImportedGroupNames[0] != "Proxy" {
		t.Fatalf("group names: %+v", res.ImportedGroupNames)
	}
}

func TestInspectClashConfigWithoutRules(t *testing.T) {
	body := []byte(`
proxies:
  - name: HK-01
    type: ss
proxy-groups:
  - name: Proxy
    type: select
`)
	res, err := Inspect(body)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	// Groups without rules cannot route anything on their own, so there is no
	// "use its routing" to offer.
	if res.HasImportedRouting {
		t.Fatal("groups without rules must not offer imported routing")
	}
}

func TestInspectLinkList(t *testing.T) {
	raw := "vmess://eyJhZGQiOiIxLjIuMy40In0=\nvless://uuid@a.example.com:443?type=tcp#n2\n"
	res, err := Inspect([]byte(raw))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if res.NodeCount != 2 {
		t.Fatalf("node count: want 2, got %d", res.NodeCount)
	}
	if res.HasImportedRouting {
		t.Fatal("a link list cannot bring routing")
	}
}

func TestInspectRejectsGarbage(t *testing.T) {
	if _, err := Inspect([]byte("this is neither a config nor a link list")); err == nil {
		t.Fatal("garbage was accepted")
	}
}

func TestWrapLinksEncodesForMihomo(t *testing.T) {
	links := []string{"vmess://abc", "  trojan://def  ", "", "# comment", "ss://ghi"}
	wrapped, count, err := WrapLinks(links)
	if err != nil {
		t.Fatalf("WrapLinks: %v", err)
	}
	if count != 3 {
		t.Fatalf("count: want 3, got %d", count)
	}

	// What mihomo sees must be base64 that decodes to the links, one per line.
	decoded, err := base64.StdEncoding.DecodeString(string(wrapped))
	if err != nil {
		t.Fatalf("output is not base64: %v", err)
	}
	lines := strings.Split(string(decoded), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %q", len(lines), string(decoded))
	}
	if lines[1] != "trojan://def" {
		t.Fatalf("link was not trimmed: %q", lines[1])
	}

	// And the result must still read as a link list.
	if !IsLinkList(wrapped) {
		t.Fatal("mihomo-bound bytes do not read as a link list")
	}
}

func TestWrapLinksRejectsNonLinks(t *testing.T) {
	if _, _, err := WrapLinks([]string{"https://example.com/not-a-node"}); err == nil {
		// http(s) is a legal scheme for a node link (an HTTP proxy), so this is
		// only about a line with no scheme at all.
		if _, _, err2 := WrapLinks([]string{"just some words"}); err2 == nil {
			t.Fatal("non-link text was accepted")
		}
	}
}

func TestFetchUsesHeaderAndCapsSize(t *testing.T) {
	body := "proxies:\n  - name: A\n    type: ss\nproxy-groups:\n  - name: P\n    type: select\nrules:\n  - MATCH,P\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != userAgent {
			t.Errorf("user agent: want %q, got %q", userAgent, got)
		}
		w.Header().Set("Subscription-Userinfo", "upload=5; download=6; total=100; expire=1767225600")
		w.Write([]byte(body))
	}))
	defer srv.Close()

	got, usage, err := Fetch(srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(got) != body {
		t.Fatal("body did not round trip")
	}
	if usage.Upload != 5 || usage.Total != 100 {
		t.Fatalf("usage: %+v", usage)
	}
	if usage.Expire.IsZero() {
		t.Fatal("expire was not parsed")
	}
}

func TestFetchRejectsBadStatusAndScheme(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()

	if _, _, err := Fetch(srv.URL); err == nil {
		t.Fatal("a 403 was accepted")
	}
	if _, _, err := Fetch("file:///etc/passwd"); err == nil {
		t.Fatal("a non-http scheme was accepted")
	}
}

func TestFetchRefusesOversizedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := make([]byte, 1<<20)
		for i := range chunk {
			chunk[i] = 'a'
		}
		for i := 0; i <= MaxDownloadBytes>>20; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	if _, _, err := Fetch(srv.URL); err == nil {
		t.Fatal("an oversized download was accepted")
	}
}

func TestSaveAndMetaRoundTrip(t *testing.T) {
	dir := t.TempDir()

	if err := Save(dir, "p-1.yaml", []byte("proxies: []\n")); err != nil {
		t.Fatalf("Save: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "p-1.yaml"))
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if string(body) != "proxies: []\n" {
		t.Fatalf("content changed: %q", string(body))
	}

	metas := map[string]Meta{
		"p-1": {
			ID: "p-1", Usage: Usage{Total: 100}, Fetched: time.Now().Truncate(time.Second),
			NodeCount: 3, HasImportedRouting: true,
		},
	}
	if err := SaveMeta(dir, metas); err != nil {
		t.Fatalf("SaveMeta: %v", err)
	}
	loaded, err := LoadMeta(dir)
	if err != nil {
		t.Fatalf("LoadMeta: %v", err)
	}
	if loaded["p-1"].NodeCount != 3 || !loaded["p-1"].HasImportedRouting {
		t.Fatalf("meta round trip: %+v", loaded["p-1"])
	}

	// Missing metadata is empty, not an error.
	empty, err := LoadMeta(t.TempDir())
	if err != nil {
		t.Fatalf("LoadMeta on empty dir: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("want empty metadata, got %+v", empty)
	}
}

func TestCorruptMetaDoesNotBlockStart(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "provider-meta.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	metas, err := LoadMeta(dir)
	if err != nil {
		t.Fatalf("corrupt metadata must not be an error: %v", err)
	}
	if len(metas) != 0 {
		t.Fatalf("want empty, got %+v", metas)
	}
}
