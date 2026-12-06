package engine

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPickFreeLoopbackAddr(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		addr, err := PickFreeLoopbackAddr()
		if err != nil {
			t.Fatalf("PickFreeLoopbackAddr: %v", err)
		}
		if !isLoopback(addr) {
			t.Fatalf("not a loopback address: %q", addr)
		}
		if seen[addr] {
			// The OS may legitimately reuse a port after the listener closed, but
			// 20 draws colliding at the same moment would mean the address is
			// fixed rather than chosen.
			t.Logf("port reused: %s", addr)
		}
		seen[addr] = true
	}
}

func TestControllerVersionAndAuth(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/version" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"meta":true,"version":"v1.19.33"}`)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "secret-token")
	v, err := c.Version(t.Context())
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if v.Version != "v1.19.33" || !v.Meta {
		t.Fatalf("version: %+v", v)
	}
	if gotAuth != "Bearer secret-token" {
		t.Fatalf("authorization header: %q", gotAuth)
	}
}

func TestControllerNoSecretSendsNoHeader(t *testing.T) {
	var hadAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hadAuth = r.Header.Get("Authorization") != ""
		io.WriteString(w, `{"meta":true,"version":"x"}`)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	if _, err := c.Version(t.Context()); err != nil {
		t.Fatalf("Version: %v", err)
	}
	if hadAuth {
		t.Fatal("an empty secret must not send an authorization header")
	}
}

func TestControllerSelectProxyAndMode(t *testing.T) {
	var lastPath, lastMethod string
	var lastBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastMethod = r.URL.Path, r.Method
		lastBody = nil
		if r.Body != nil {
			var m map[string]string
			if err := decodeBody(r, &m); err == nil {
				lastBody = m
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")

	if err := c.SelectProxy(t.Context(), "vane-ai", "HK-01 · a1b2"); err != nil {
		t.Fatalf("SelectProxy: %v", err)
	}
	// The group name is escaped into the path, so a name with a space or a dot
	// still addresses the right entry.
	if lastMethod != http.MethodPut || !strings.Contains(lastPath, "/proxies/vane-ai") {
		t.Fatalf("select request: %s %s", lastMethod, lastPath)
	}
	if lastBody["name"] != "HK-01 · a1b2" {
		t.Fatalf("select body: %+v", lastBody)
	}

	if err := c.SetMode(t.Context(), ProxyModeGlobal); err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if lastMethod != http.MethodPatch || lastPath != "/configs" || lastBody["mode"] != "global" {
		t.Fatalf("mode request: %s %s %+v", lastMethod, lastPath, lastBody)
	}
}

func TestControllerTestDelayCarriesExpectedStatus(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		io.WriteString(w, `{"delay":168}`)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	res, err := c.TestDelay(t.Context(), "n1", "https://api.openai.com", 5*time.Second, "401")
	if err != nil {
		t.Fatalf("TestDelay: %v", err)
	}
	if res.Delay != 168 {
		t.Fatalf("delay: %d", res.Delay)
	}
	// expected= is what keeps a site that answers 401 to a working node from
	// reading as a failure.
	for _, want := range []string{"timeout=5000", "expected=401", "url=https%3A%2F%2Fapi.openai.com"} {
		if !strings.Contains(query, want) {
			t.Fatalf("query %q missing %q", query, want)
		}
	}
}

func TestControllerIsGatewayTimeout(t *testing.T) {
	err504 := &errStatus{Code: http.StatusGatewayTimeout, Body: "Timeout"}
	if !IsGatewayTimeout(err504) {
		t.Fatal("IsGatewayTimeout(504) = false, want true")
	}
	err503 := &errStatus{Code: http.StatusServiceUnavailable, Body: "Status mismatch"}
	if IsGatewayTimeout(err503) {
		t.Fatal("IsGatewayTimeout(503) = true, want false")
	}
}

func TestControllerTestGroupDelay(t *testing.T) {
	var mode string
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		switch mode {
		case "ok":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"HK-01":74,"JP-01":120}`)
		case "504":
			w.WriteHeader(http.StatusGatewayTimeout)
			io.WriteString(w, `{"message":"Timeout"}`)
		case "503":
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"message":"An error occurred in the delay test"}`)
		case "404":
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")

	mode = "ok"
	delays, err := c.TestGroupDelay(t.Context(), "vane-default-auto", "https://www.gstatic.com/generate_204", 5*time.Second, "204")
	if err != nil {
		t.Fatalf("TestGroupDelay ok: %v", err)
	}
	if gotPath != "/group/vane-default-auto/delay" {
		t.Fatalf("path = %q, want /group/vane-default-auto/delay", gotPath)
	}
	for _, want := range []string{"timeout=5000", "expected=204", "url=https%3A%2F%2Fwww.gstatic.com%2Fgenerate_204"} {
		if !strings.Contains(gotQuery, want) {
			t.Fatalf("query %q missing %q", gotQuery, want)
		}
	}
	if delays["HK-01"] != 74 || delays["JP-01"] != 120 {
		t.Fatalf("delays = %v, want HK-01:74 JP-01:120", delays)
	}

	for _, statusMode := range []string{"504", "503"} {
		mode = statusMode
		delays, err = c.TestGroupDelay(t.Context(), "vane-default-auto", "https://www.gstatic.com/generate_204", 5*time.Second, "204")
		if err != nil {
			t.Fatalf("TestGroupDelay %s: %v", statusMode, err)
		}
		if len(delays) != 0 {
			t.Fatalf("TestGroupDelay %s = %v, want empty map", statusMode, delays)
		}
	}

	mode = "404"
	_, err = c.TestGroupDelay(t.Context(), "vane-default-auto", "https://www.gstatic.com/generate_204", 5*time.Second, "204")
	if !IsNotFound(err) {
		t.Fatalf("TestGroupDelay 404 = %v, want IsNotFound", err)
	}
}

func TestControllerFlushCaches(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/cache/dns/flush" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	if err := c.FlushFakeIP(t.Context()); err != nil {
		t.Fatalf("FlushFakeIP: %v", err)
	}
	if err := c.FlushDNS(t.Context()); !IsNotFound(err) {
		t.Fatalf("FlushDNS 404 should be IsNotFound, got %v", err)
	}
	if len(got) != 2 || got[0] != "POST /cache/fakeip/flush" || got[1] != "POST /cache/dns/flush" {
		t.Fatalf("requests: %v", got)
	}
}

func TestControllerNotFoundIsDistinguishable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Resource not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	_, err := c.GetProxy(t.Context(), "nope")
	if err == nil {
		t.Fatal("want an error")
	}
	if !IsNotFound(err) {
		t.Fatalf("want IsNotFound, got %v", err)
	}
	if !strings.Contains(err.Error(), "Resource not found") {
		// mihomo's own reason is what explains a refusal, so it must survive.
		t.Fatalf("the controller's message was dropped: %v", err)
	}
}

func TestControllerConnectionsEmptyIsNotNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"downloadTotal":0,"uploadTotal":0,"connections":null}`)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	conns, err := c.GetConnections(t.Context())
	if err != nil {
		t.Fatalf("GetConnections: %v", err)
	}
	if conns.Connections == nil {
		// A nil slice marshals to null, which the UI would have to special-case.
		t.Fatal("connections must be an empty slice, not nil")
	}
}

func TestWaitForControllerGivesUp(t *testing.T) {
	// A port nothing listens on: the wait must end with an error rather than
	// hang, because a start that never becomes ready is a failed start.
	c := NewController("127.0.0.1:1", "")
	_, err := c.WaitForController(t.Context(), 400*time.Millisecond)
	if err == nil {
		t.Fatal("want a timeout error")
	}
}

func TestWaitForControllerSucceedsAfterRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Fail twice, then answer: this is what a slow engine start looks like.
		if calls.Add(1) < 3 {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, `{"meta":true,"version":"v1.19.33"}`)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	v, err := c.WaitForController(t.Context(), 5*time.Second)
	if err != nil {
		t.Fatalf("WaitForController: %v", err)
	}
	if v.Version != "v1.19.33" {
		t.Fatalf("version: %q", v.Version)
	}
	if calls.Load() < 3 {
		t.Fatalf("expected retries, got %d calls", calls.Load())
	}
}

func TestDoRefusesRedirect(t *testing.T) {
	// A loopback controller never redirects. Following one would be a way to be
	// talked into talking to something else, so the client refuses.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	if _, err := c.Version(t.Context()); err == nil {
		t.Fatal("a redirect was followed")
	}
}

func decodeBody(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func TestIsLoopback(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8080": true,
		"[::1]:8080":     true,
		"192.168.1.1:80": false,
		"8.8.8.8:53":     false,
		"nonsense":       false,
	}
	for addr, want := range cases {
		if got := isLoopback(addr); got != want {
			t.Fatalf("isLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestControllerGetAllProxiesMergesProvidersAndExtraDelay(t *testing.T) {
	var serveProviders atomic.Bool
	serveProviders.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/proxies":
			io.WriteString(w, `{"proxies":{"vane-ai":{"name":"vane-ai","type":"Selector","now":"vane-ai-auto","all":["vane-ai-auto"]},"vane-ai-auto":{"name":"vane-ai-auto","type":"URLTest","now":"US-01","all":["US-01"]}}}`)
		case "/providers/proxies":
			if !serveProviders.Load() {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, `{"providers":{"p-1":{"proxies":[{"name":"US-01","type":"Shadowsocks","alive":true,"history":[{"time":"2026-12-06T11:30:00Z","delay":220}],"extra":{"https://api.openai.com/v1/models":{"alive":true,"history":[{"time":"2026-12-06T11:35:00Z","delay":310}]}}}]}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	all, err := c.GetAllProxies(t.Context())
	if err != nil {
		t.Fatalf("GetAllProxies: %v", err)
	}
	us, ok := all["US-01"]
	if !ok {
		t.Fatal("expected US-01 merged from /providers/proxies")
	}
	if d, tested := us.LatestDelay("https://api.openai.com/v1/models"); !tested || d != 310 {
		t.Fatalf("LatestDelay(openai) = (%d, %v), want (310, true)", d, tested)
	}
	if d, tested := us.LatestDelay("https://other.example"); !tested || d != 220 {
		t.Fatalf("LatestDelay(fallback history) = (%d, %v), want (220, true)", d, tested)
	}

	// Missing /providers/proxies degrades gracefully to /proxies.
	serveProviders.Store(false)
	fallback, err := c.GetAllProxies(t.Context())
	if err != nil {
		t.Fatalf("GetAllProxies fallback: %v", err)
	}
	if _, ok := fallback["vane-ai"]; !ok {
		t.Fatal("expected top-level selector preserved on /providers/proxies 404")
	}
}
