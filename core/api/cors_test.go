package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestIsAllowedOrigin(t *testing.T) {
	allowed := []string{
		"http://localhost",
		"http://localhost:1420",
		"http://127.0.0.1",
		"http://127.0.0.1:5173",
		"http://tauri.localhost",
		"https://tauri.localhost",
		"http://TAURI.LOCALHOST",
	}
	for _, origin := range allowed {
		if !IsAllowedOrigin(origin) {
			t.Errorf("%q should be allowed", origin)
		}
	}

	refused := []string{
		"",
		"null",
		"https://evil.example.com",
		"http://localhost.evil.com",
		"http://localhost:abc",
		"http://notlocalhost",
		"http://127.0.0.1.evil.com",
		"https://localhost",
		"file://",
	}
	for _, origin := range refused {
		if IsAllowedOrigin(origin) {
			t.Errorf("%q should be refused", origin)
		}
	}
}

func TestPreflightFromLocalOrigin(t *testing.T) {
	// A preflight carries no token: the browser asks permission before it sends
	// the real request. Refusing it with 401 would surface as a CORS error that
	// says nothing about the actual cause.
	_, _, url := newTestServer(t)

	req, err := http.NewRequest("OPTIONS", url+"/v1/snapshot", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Origin", "http://tauri.localhost")
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Headers", "authorization")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("want 204, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://tauri.localhost" {
		t.Fatalf("allow-origin: %q", got)
	}
	// The preflight only succeeds if the browser sees Authorization allowed.
	if got := resp.Header.Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") {
		t.Fatalf("allow-headers does not include Authorization: %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "PATCH") {
		t.Fatalf("allow-methods: %q", got)
	}
	if !strings.Contains(resp.Header.Get("Vary"), "Origin") {
		t.Fatalf("no Vary: Origin, so a cache could mix origins: %q", resp.Header.Get("Vary"))
	}
}

func TestPreflightFromViteDevServer(t *testing.T) {
	_, _, url := newTestServer(t)
	req, _ := http.NewRequest("OPTIONS", url+"/v1/mode", nil)
	req.Header.Set("Origin", "http://localhost:1420")
	req.Header.Set("Access-Control-Request-Method", "POST")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:1420" {
		t.Fatalf("allow-origin: %q", got)
	}
}

func TestAllowedOriginOnARealResponse(t *testing.T) {
	_, _, url := newTestServer(t)
	req, _ := http.NewRequest("GET", url+"/v1/snapshot", nil)
	req.Header.Set("Origin", "http://tauri.localhost")
	req.Header.Set("Authorization", "Bearer test-token")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://tauri.localhost" {
		t.Fatalf("a real response must carry allow-origin, got %q", got)
	}
}

func TestForeignOriginGetsNoAccessHeader(t *testing.T) {
	_, _, url := newTestServer(t)
	req, _ := http.NewRequest("GET", url+"/v1/snapshot", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	req.Header.Set("Authorization", "Bearer test-token")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	// The request still succeeds: the token is the boundary, and a server-side
	// caller with the token should work. What must not happen is the browser being
	// told it may read the answer.
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("a foreign origin was granted access: %q", got)
	}
}

func TestForeignOriginPreflightGetsNoGrant(t *testing.T) {
	_, _, url := newTestServer(t)
	req, _ := http.NewRequest("OPTIONS", url+"/v1/snapshot", nil)
	req.Header.Set("Origin", "https://evil.example.com")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("a foreign preflight was granted: %q", got)
	}
}

func TestEventsWebSocketOriginPolicy(t *testing.T) {
	_, _, baseURL := newTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/v1/events?token=test-token"

	// 1. Native clients send no Origin header and must succeed.
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("native WS dial without Origin failed: %v", err)
	}
	conn.Close()
	if resp != nil {
		resp.Body.Close()
	}

	// 2. Local webview origins must succeed.
	for _, origin := range []string{"http://tauri.localhost", "http://localhost:1420"} {
		hdr := http.Header{"Origin": []string{origin}}
		c, r, err := websocket.DefaultDialer.Dial(wsURL, hdr)
		if err != nil {
			t.Fatalf("allowed origin %q WS dial failed: %v", origin, err)
		}
		c.Close()
		if r != nil {
			r.Body.Close()
		}
	}

	// 3. Foreign browser origins must be rejected at upgrade even with a token.
	for _, origin := range []string{"https://evil.example.com", "null", "http://localhost.evil.com"} {
		hdr := http.Header{"Origin": []string{origin}}
		c, r, err := websocket.DefaultDialer.Dial(wsURL, hdr)
		if err == nil {
			c.Close()
			t.Fatalf("foreign origin %q should have been rejected", origin)
		}
		if r == nil || r.StatusCode != http.StatusForbidden {
			code := 0
			if r != nil {
				code = r.StatusCode
				r.Body.Close()
			}
			t.Fatalf("foreign origin %q: want 403 Forbidden, got %d (%v)", origin, code, err)
		}
		r.Body.Close()
	}
}
