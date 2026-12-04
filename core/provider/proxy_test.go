package provider

// The proxy routing tests.
//
// These exist because of a requirement that is easy to state and easy to get wrong: on
// Android Vane is excluded from its own TUN device, so its own sockets leave the phone
// directly. A subscription host the phone cannot reach must therefore be fetched through
// the engine's mixed port - and a first subscription, added before any node works, must
// still succeed directly. Both halves are tested, because a fallback that never falls back
// and a proxy path that never proxies both look like success from the outside.

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// validClash is a body Inspect and mihomo both accept.
const validClash = "proxies:\n  - name: A\n    type: ss\nproxy-groups:\n  - name: P\n    type: select\nrules:\n  - MATCH,P\n"

// fakeProxy is an HTTP proxy that records the absolute URL it was asked to fetch.
//
// It answers 200 with a Clash config, so a caller that goes through it succeeds - which is
// what makes "did it use the proxy?" observable: the direct server is never reached.
type fakeProxy struct {
	server *httptest.Server
	hits   atomic.Int32
	last   atomic.Value
	status int
}

func newFakeProxy(t *testing.T, status int) *fakeProxy {
	t.Helper()
	proxy := &fakeProxy{status: status}
	proxy.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.hits.Add(1)
		proxy.last.Store(r.URL.String())

		// A proxy receives the absolute target in r.URL, not a path relative to itself.
		// An empty Host here would mean the request was sent as a plain origin request,
		// which is a direct connection wearing a proxy's address.
		if r.URL.Host == "" {
			http.Error(w, "not an absolute-form request", http.StatusBadRequest)
			return
		}
		if proxy.status != http.StatusOK {
			http.Error(w, "proxy says no", proxy.status)
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=100")
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte(validClash))
	}))
	t.Cleanup(proxy.server.Close)
	return proxy
}

// addr is the proxy's host:port, the shape Vane passes around.
func (p *fakeProxy) addr() string {
	return strings.TrimPrefix(p.server.URL, "http://")
}

func TestFetchWithProxyRoutesThroughTheProxy(t *testing.T) {
	proxy := newFakeProxy(t, http.StatusOK)

	// The target does not resolve: a direct fetch fails, so a success proves the request
	// went through the proxy rather than around it.
	body, usage, err := FetchWithProxy("http://sub.example.invalid/feed.yaml", proxy.addr())
	if err != nil {
		t.Fatalf("FetchWithProxy: %v", err)
	}
	if string(body) != validClash {
		t.Errorf("body = %q", string(body))
	}
	if usage.Total != 100 {
		t.Errorf("usage.Total = %d, want 100", usage.Total)
	}
	if got := proxy.hits.Load(); got != 1 {
		t.Errorf("the proxy was hit %d times, want 1", got)
	}
	if target, _ := proxy.last.Load().(string); !strings.Contains(target, "sub.example.invalid") {
		t.Errorf("the proxy was asked for %q, which is not the subscription", target)
	}
}

// TestFetchWithoutProxyIgnoresTheEnvironment is the other half of the contract: an empty
// proxy address means a direct connection, even when the process has HTTP_PROXY set. Vane
// decides its own route; inheriting a developer's shell environment would make the same
// build behave differently on two machines.
func TestFetchWithoutProxyIgnoresTheEnvironment(t *testing.T) {
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(validClash))
	}))
	defer direct.Close()

	// A proxy that fails the test if it is ever reached.
	leak := newFakeProxy(t, http.StatusOK)
	t.Setenv("HTTP_PROXY", leak.server.URL)
	t.Setenv("http_proxy", leak.server.URL)

	if _, _, err := FetchWithProxy(direct.URL+"/feed.yaml", ""); err != nil {
		t.Fatalf("FetchWithProxy direct: %v", err)
	}
	if got := leak.hits.Load(); got != 0 {
		t.Errorf("the environment's proxy was used %d time(s); an empty proxy address must mean direct", got)
	}
}

func TestFetchWithFallbackUsesTheProxyFirst(t *testing.T) {
	proxy := newFakeProxy(t, http.StatusOK)

	// A direct server that answers with something else, so using it would be visible.
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxies: []\nproxy-groups: []\nrules: []\n"))
	}))
	defer direct.Close()

	body, _, err := FetchWithFallback(direct.URL+"/feed.yaml", proxy.addr())
	if err != nil {
		t.Fatalf("FetchWithFallback: %v", err)
	}
	if string(body) != validClash {
		t.Errorf("the direct server's body was used, so the proxy was skipped")
	}
	if got := proxy.hits.Load(); got != 1 {
		t.Errorf("the proxy was hit %d times, want 1", got)
	}
}

func TestFetchWithFallbackFallsBackToDirect(t *testing.T) {
	// A proxy that refuses everything, standing in for an engine with no working node -
	// which is exactly the state a user is in when adding their first subscription.
	proxy := newFakeProxy(t, http.StatusBadGateway)

	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=100")
		_, _ = w.Write([]byte(validClash))
	}))
	defer direct.Close()

	// The target is the direct server, reached by its own address, so the direct fetch can
	// succeed after the proxy refuses.
	body, usage, err := FetchWithFallback("http://"+strings.TrimPrefix(direct.URL, "http://")+"/feed.yaml", proxy.addr())
	if err != nil {
		t.Fatalf("FetchWithFallback: %v", err)
	}
	if string(body) != validClash {
		t.Errorf("body = %q", string(body))
	}
	if usage.Total != 100 {
		t.Errorf("usage.Total = %d, want 100", usage.Total)
	}
	if got := proxy.hits.Load(); got != 1 {
		t.Errorf("the proxy was tried %d times, want 1", got)
	}
}

func TestFetchWithFallbackReportsBothFailures(t *testing.T) {
	proxy := newFakeProxy(t, http.StatusBadGateway)

	// A port nothing listens on: both routes fail, and the message has to say so rather
	// than reporting only the last attempt.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	dead := listener.Addr().String()
	_ = listener.Close()

	_, _, err = FetchWithFallback("http://"+dead+"/feed.yaml", proxy.addr())
	if err == nil {
		t.Fatal("both routes failed and FetchWithFallback returned no error")
	}
	if !strings.Contains(err.Error(), "direct fallback") {
		t.Errorf("the error does not mention the fallback: %v", err)
	}
}

func TestFetchWithProxyRejectsABadProxyScheme(t *testing.T) {
	// A file:// "proxy" is not a proxy. Refusing it here is what keeps the address from
	// being handed to net/http as something it would try to dial.
	if _, _, err := FetchWithProxy("http://example.com/feed.yaml", "file:///etc/passwd"); err == nil {
		t.Fatal("a file:// proxy was accepted")
	}
}

// TestFetchWithFallbackCapsTheProxyStage proves the timeout that keeps a stalled proxy
// from costing the user the full download budget.
//
// The proxy here accepts the connection and then never answers, which is what a mixed port
// whose nodes are all dead looks like from the outside. With the short budget the proxy
// stage gives up in milliseconds and the direct server - which is the route that actually
// works - is reached. Without the cap this test would take the full 30-second client
// timeout, and so would the user.
func TestFetchWithFallbackCapsTheProxyStage(t *testing.T) {
	original := fallbackProxyTimeout
	fallbackProxyTimeout = 150 * time.Millisecond
	t.Cleanup(func() { fallbackProxyTimeout = original })

	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hold the request until the client gives up. Waiting on the request context is
		// what keeps the handler from outliving the test.
		<-r.Context().Done()
	}))
	defer stalled.Close()

	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(validClash))
	}))
	defer direct.Close()

	start := time.Now()
	body, _, err := FetchWithFallback(direct.URL+"/feed.yaml", strings.TrimPrefix(stalled.URL, "http://"))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("FetchWithFallback: %v", err)
	}
	if string(body) != validClash {
		t.Errorf("the direct server's body was not used")
	}
	// A generous ceiling: the point is that the proxy stage did not run to its own
	// 30-second deadline, not that the machine is fast.
	if elapsed > 5*time.Second {
		t.Errorf("the proxy stage took %s; the fallback budget is %s", elapsed, fallbackProxyTimeout)
	}
}

// TestDirectFetchUsesTheFullBudget is the other side of the same coin: a direct fetch is
// the route that has to answer, so its deadline is the normal one. This test only asserts
// that the cap is not applied globally - a direct fetch against a stalled server must not
// give up after 150 ms.
func TestDirectFetchUsesTheFullBudget(t *testing.T) {
	original := fallbackProxyTimeout
	fallbackProxyTimeout = 1 * time.Millisecond
	t.Cleanup(func() { fallbackProxyTimeout = original })

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answer after a delay that the 1 ms proxy budget would never allow, but that the
		// 30-second direct budget has room for.
		select {
		case <-time.After(100 * time.Millisecond):
			_, _ = w.Write([]byte(validClash))
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()

	if _, _, err := Fetch(slow.URL + "/feed.yaml"); err != nil {
		t.Fatalf("Fetch used the proxy budget: %v", err)
	}
}
