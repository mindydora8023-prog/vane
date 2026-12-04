package api

// Which route a subscription fetch takes, and why.
//
// The choice between "through Vane's own mixed port" and "direct" is not an optimisation:
// on a device with no nodes, a mixed port that is up answers every request with an error,
// and trying it costs the user seconds before the direct fetch that would have worked
// immediately. So the rule is: use the proxy only when there is something behind it.
//
// These tests observe the choice through the proxy's hit counter rather than through the
// returned body, because both routes can succeed. A body-based test cannot tell "went
// through the proxy" from "fell back to direct", which is exactly the distinction that
// matters.

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
)

// countingProxy answers 502 to everything and counts the attempts.
//
// 502 rather than a hang: the point of these tests is the routing decision, not the
// timeout, and a refusing proxy makes the fallback immediate so the test stays fast. The
// timeout itself is proved in core/provider.
func countingProxy(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "no node behind this port", http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)
	return server, &hits
}

// directFeed is a subscription server that always answers.
func directFeed(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxies:\n  - name: A\n    type: ss\nproxy-groups:\n  - name: P\n    type: select\nrules:\n  - MATCH,P\n"))
	}))
	t.Cleanup(server.Close)
	return server
}

// portOf reads the port an httptest server is listening on, because the snapshot carries a
// port number rather than an address.
func portOf(t *testing.T, rawURL string) int {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse %q: %v", rawURL, err)
	}
	_, portText, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatalf("split %q: %v", parsed.Host, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse %q: %v", portText, err)
	}
	return port
}

func TestFetchSubscriptionUsesTheProxyWhenANodeExists(t *testing.T) {
	proxy, hits := countingProxy(t)
	feed := directFeed(t)
	srv, app, _ := newTestServer(t)

	app.snap.Takeover = TakeoverView{EngineRunning: true, MixedPort: portOf(t, proxy.URL)}
	app.snap.Providers = []ProviderView{{ID: "p-1", Name: "one", Enabled: true}}

	if _, _, err := srv.fetchSubscription(feed.URL + "/feed.yaml"); err != nil {
		t.Fatalf("fetchSubscription: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("the proxy was tried %d time(s), want 1: an engine with a node should route through it", got)
	}
}

func TestFetchSubscriptionSkipsTheProxyWhenTheEngineIsStopped(t *testing.T) {
	proxy, hits := countingProxy(t)
	feed := directFeed(t)
	srv, app, _ := newTestServer(t)

	app.snap.Takeover = TakeoverView{EngineRunning: false, MixedPort: portOf(t, proxy.URL)}
	app.snap.Providers = []ProviderView{{ID: "p-1", Name: "one", Enabled: true}}

	if _, _, err := srv.fetchSubscription(feed.URL + "/feed.yaml"); err != nil {
		t.Fatalf("fetchSubscription: %v", err)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("the proxy was tried %d time(s) with the engine stopped, want 0", got)
	}
}

func TestFetchSubscriptionSkipsTheProxyWithNoProviders(t *testing.T) {
	proxy, hits := countingProxy(t)
	feed := directFeed(t)
	srv, app, _ := newTestServer(t)

	app.snap.Takeover = TakeoverView{EngineRunning: true, MixedPort: portOf(t, proxy.URL)}
	app.snap.Providers = []ProviderView{}

	if _, _, err := srv.fetchSubscription(feed.URL + "/feed.yaml"); err != nil {
		t.Fatalf("fetchSubscription: %v", err)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("the proxy was tried %d time(s) with no providers, want 0: a port with no nodes cannot help", got)
	}
}

func TestFetchSubscriptionSkipsTheProxyWithOnlyDisabledProviders(t *testing.T) {
	proxy, hits := countingProxy(t)
	feed := directFeed(t)
	srv, app, _ := newTestServer(t)

	app.snap.Takeover = TakeoverView{EngineRunning: true, MixedPort: portOf(t, proxy.URL)}
	app.snap.Providers = []ProviderView{
		{ID: "p-1", Name: "one", Enabled: false},
		{ID: "p-2", Name: "two", Enabled: false},
	}

	if _, _, err := srv.fetchSubscription(feed.URL + "/feed.yaml"); err != nil {
		t.Fatalf("fetchSubscription: %v", err)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("the proxy was tried %d time(s) with every provider disabled, want 0", got)
	}
}

// TestFetchSubscriptionFallsBackToDirectThroughTheProxy covers the case the fallback
// exists for: the engine has a node, the proxy refuses anyway, and the direct route is
// what actually delivers the subscription.
func TestFetchSubscriptionFallsBackToDirectThroughTheProxy(t *testing.T) {
	proxy, hits := countingProxy(t)
	feed := directFeed(t)
	srv, app, _ := newTestServer(t)

	app.snap.Takeover = TakeoverView{EngineRunning: true, MixedPort: portOf(t, proxy.URL)}
	app.snap.Providers = []ProviderView{{ID: "p-1", Name: "one", Enabled: true}}

	body, _, err := srv.fetchSubscription(feed.URL + "/feed.yaml")
	if err != nil {
		t.Fatalf("fetchSubscription: %v", err)
	}
	if len(body) == 0 {
		t.Error("the fallback returned no body")
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("the proxy was tried %d time(s), want exactly 1 before falling back", got)
	}
}
