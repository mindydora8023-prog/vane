package assets

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"context"
)

func newServer(t *testing.T, handler http.HandlerFunc) (*Updater, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u := NewUpdater(t.TempDir())
	u.BaseURL = srv.URL
	return u, srv
}

func TestFilesURLs(t *testing.T) {
	u := NewUpdater(t.TempDir())
	byName := map[string]File{}
	for _, f := range u.Files() {
		byName[f.Name] = f
	}
	if got := byName["geoip.metadb"].URL; got != DefaultBaseURL+"/release/geoip.metadb" {
		t.Fatalf("metadb url = %s", got)
	}
	if got := byName["geosite-category-ai-!cn.mrs"].URL; !strings.HasSuffix(got, "/meta/geo/geosite/category-ai-%21cn.mrs") {
		t.Fatalf("! not escaped: %s", got)
	}
	if got := byName["geoip-cn.mrs"].URL; !strings.HasSuffix(got, "/meta/geo/geoip/cn.mrs") {
		t.Fatalf("geoip url = %s", got)
	}
	if got := byName["geoip-telegram.mrs"].URL; !strings.HasSuffix(got, "/meta/geo/geoip/telegram.mrs") {
		t.Fatalf("telegram geoip url = %s", got)
	}
	if len(byName) != 21 {
		t.Fatalf("want 21 files, got %d", len(byName))
	}
}

func TestUpdateWritesThenETagSkips(t *testing.T) {
	var hits, notModified atomic.Int32
	u, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte("rule-data-" + r.URL.Path))
	})

	total := len(u.Files())
	res := u.Update(context.Background(), "")
	if res.Updated != total || res.Failed != 0 {
		t.Fatalf("first run: %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(u.Dir(), "geo", "geoip.metadb"))
	if err != nil || !strings.HasPrefix(string(got), "rule-data-") {
		t.Fatalf("metadb not written: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(u.Dir(), "rules", "geosite-category-ai-!cn.mrs")); err != nil {
		t.Fatalf("! file missing: %v", err)
	}

	res = u.Update(context.Background(), "")
	if res.Unchanged != total || res.Updated != 0 || notModified.Load() != int32(total) {
		t.Fatalf("second run: %+v, 304s=%d", res, notModified.Load())
	}
	st := u.State()
	if st.Override != total || st.LastCheckedAt == 0 || st.LastUpdatedAt == 0 || st.LastError != "" {
		t.Fatalf("state: %+v", st)
	}

	// State survives a reopen.
	if NewUpdater(u.Dir()).State().Override != total {
		t.Fatal("meta not persisted")
	}
}

func TestUpdateRejectsHTMLAndKeepsOldFile(t *testing.T) {
	u, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<!DOCTYPE html><html>blocked</html>"))
	})
	path := filepath.Join(u.Dir(), "rules", "geosite-openai.mrs")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	total := len(u.Files())
	res := u.Update(context.Background(), "")
	if res.Failed != total || res.Updated != 0 || res.Error == "" {
		t.Fatalf("result: %+v", res)
	}
	if b, _ := os.ReadFile(path); string(b) != "old" {
		t.Fatalf("old file replaced: %q", b)
	}
	if st := u.State(); st.LastCheckedAt != 0 || st.LastError == "" {
		t.Fatalf("a run that reached nothing must not count as a check: %+v", st)
	}
}

func TestUpdatePartialFailure(t *testing.T) {
	u, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "netflix") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	total := len(u.Files())
	res := u.Update(context.Background(), "")
	if res.Updated != total-1 || res.Failed != 1 || !strings.Contains(res.Error, "geosite-netflix.mrs") {
		t.Fatalf("result: %+v", res)
	}
	if u.State().LastCheckedAt == 0 {
		t.Fatal("a mostly-successful run is a check")
	}
}

func TestProxyFailureFallsBackToDirect(t *testing.T) {
	u, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	// Port 1 refuses connections, so the proxied attempt fails and the direct one runs.
	total := len(u.Files())
	res := u.Update(context.Background(), "127.0.0.1:1")
	if res.Updated != total || res.Failed != 0 {
		t.Fatalf("result: %+v", res)
	}
}

func TestUpdateFastFailsOnUnreachableHost(t *testing.T) {
	u := NewUpdater(t.TempDir())
	u.BaseURL = "http://127.0.0.1:1"
	start := time.Now()
	res := u.Update(context.Background(), "")
	if res.Checked != 2 || res.Failed != 2 || res.Updated != 0 {
		t.Fatalf("expected fast fail after 2 checks, got %+v", res)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("expected fast fail <2s, took %s", time.Since(start))
	}
	if u.State().LastCheckedAt != 0 {
		t.Fatalf("unreachable run must not advance LastCheckedAt: %+v", u.State())
	}
}

func TestSanitizeErrorRedactsIPv6AndStack(t *testing.T) {
	raw := `geoip.metadb: Get "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/release/geoip.metadb": read tcp [2409:8a0c:e43:3540:e4ec:6874:2a2a:c3b4]:61103->[2606:50c0:8003::154]:443: wsarecv: An existing connection was forcibly closed by the remote host.`
	got := sanitizeErrorString(raw)
	if strings.Contains(got, "2409:") || strings.Contains(got, "wsarecv") {
		t.Fatalf("sanitized error leaked IP or raw transport detail: %q", got)
	}
	if !strings.HasPrefix(got, "geoip.metadb：") {
		t.Fatalf("expected asset prefix preserved, got %q", got)
	}
}
