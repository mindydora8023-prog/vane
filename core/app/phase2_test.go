package app

// The controller prober's refusal logic, against a stand-in for mihomo's delay endpoint.
//
// The endpoint is the real one - /proxies/{name}/delay?expected=... - because the whole
// question is which `expected` codes the prober asks for. A fake that answered whatever it
// was asked would prove nothing.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/routes"
)

// delayServer answers mihomo's delay endpoint for one node whose answer is fixed, and
// records every `expected` code it was asked about.
type delayServer struct {
	// answer is the status the site returns through this node.
	answer int
	// requested collects the expected codes in order.
	mu        sync.Mutex
	requested []string
}

func (d *delayServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := r.URL.Query().Get("expected")
		d.mu.Lock()
		d.requested = append(d.requested, expected)
		d.mu.Unlock()

		// mihomo answers a delay only when the site's status matches `expected`, and
		// an error body otherwise. That is the behaviour the prober reasons about.
		if !codeMatches(expected, d.answer) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"message":"Timeout"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"delay":42}`))
	})
}

func (d *delayServer) asked() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.requested...)
}

// codeMatches is the server's own reading of `expected`: a single code, a comma list, a
// slash list or a range, and an empty value meaning 2xx.
func codeMatches(expected string, code int) bool {
	if expected == "" {
		return code >= 200 && code < 300
	}
	for _, part := range strings.FieldsFunc(expected, func(r rune) bool { return r == ',' || r == '/' }) {
		if lo, hi, ok := strings.Cut(part, "-"); ok {
			a, errA := strconv.Atoi(lo)
			b, errB := strconv.Atoi(hi)
			if errA == nil && errB == nil && code >= a && code <= b {
				return true
			}
			continue
		}
		if n, err := strconv.Atoi(part); err == nil && n == code {
			return true
		}
	}
	return false
}

// proberFor wires a controllerProber to a delayServer.
func proberFor(t *testing.T, d *delayServer) *controllerProber {
	t.Helper()
	server := httptest.NewServer(d.handler())
	t.Cleanup(server.Close)

	return &controllerProber{
		controller: engine.NewController(server.Listener.Addr().String(), "test-secret"),
		timeout:    2 * time.Second,
	}
}

// TestControllerProberExpectationWins is the regression the fix is about.
//
// api.openai.com answers 401 to any request without a key. A node that gets one is
// healthy, and the prober must report it as such rather than re-probing 401 as a refusal
// and reporting a working node as blocked.
func TestControllerProberExpectationWins(t *testing.T) {
	d := &delayServer{answer: http.StatusUnauthorized}
	prober := proberFor(t, d)

	result := prober.probe(context.Background(), probe.Target{
		Node:     "ai-01",
		URL:      "https://api.openai.com",
		Expected: "401",
	})

	if result.Status != probe.StatusOK {
		t.Fatalf("status = %q, want ok (%+v)", result.Status, result)
	}
	if result.DelayMs != 42 {
		t.Errorf("delay = %d, want 42", result.DelayMs)
	}
	// Only the route's own expectation was asked about. A second request for 401 would
	// have been the bug: re-probing a code the route already expects.
	if asked := d.asked(); len(asked) != 1 || asked[0] != "401" {
		t.Errorf("asked about %v, want exactly [401]", asked)
	}
}

// TestControllerProberSlashedExpectation accepts the slash form mihomo writes.
func TestControllerProberSlashedExpectation(t *testing.T) {
	d := &delayServer{answer: http.StatusMethodNotAllowed}
	prober := proberFor(t, d)

	result := prober.probe(context.Background(), probe.Target{
		Node:     "ai-01",
		URL:      "https://api.anthropic.com",
		Expected: "401/405",
	})
	if result.Status != probe.StatusOK {
		t.Fatalf("status = %q, want ok (%+v)", result.Status, result)
	}
}

// TestControllerProber403IsARefusal: a region block is its own outcome, not a failure.
func TestControllerProber403IsARefusal(t *testing.T) {
	d := &delayServer{answer: http.StatusForbidden}
	prober := proberFor(t, d)

	result := prober.probe(context.Background(), probe.Target{
		Node: "hk-01",
		URL:  "https://www.youtube.com/generate_204",
	})
	if result.Status != probe.StatusRefused {
		t.Fatalf("status = %q, want refused (%+v)", result.Status, result)
	}
	if result.HTTPStatus != http.StatusForbidden {
		t.Errorf("HTTPStatus = %d, want 403", result.HTTPStatus)
	}
}

// TestControllerProber401IsNotARefusalByDefault: 401 is what an API answers to a request
// with no key. Unless the route names it, a node that gets one is not region-blocked.
func TestControllerProber401IsNotARefusalByDefault(t *testing.T) {
	d := &delayServer{answer: http.StatusUnauthorized}
	prober := proberFor(t, d)

	result := prober.probe(context.Background(), probe.Target{
		Node: "hk-01",
		URL:  "https://www.gstatic.com/generate_204",
	})
	// mihomo reports a non-matching status as "Timeout", so the outcome is a failure.
	// The assertion that matters is the negative one: 401 is not a refusal by default,
	// because an API answers 401 to a request with no key and the node is healthy.
	if result.Status == probe.StatusRefused {
		t.Fatalf("401 was reported as a refusal: %+v", result)
	}
	if result.Status != probe.StatusTimeout && result.Status != probe.StatusError {
		t.Fatalf("status = %q, want a failure (%+v)", result.Status, result)
	}
	// Only 403 was re-probed: 401 is not in the default refusal set.
	if asked := d.asked(); len(asked) != 2 || asked[0] != "" || asked[1] != "403" {
		t.Errorf("asked about %v, want [\"\" 403]", asked)
	}
}

// TestControllerProberHonoursAnExplicitRefusalCode: a route that says 401 is a refusal
// gets one, because a site may use it that way and the route is the authority.
func TestControllerProberHonoursAnExplicitRefusalCode(t *testing.T) {
	d := &delayServer{answer: http.StatusUnauthorized}
	prober := proberFor(t, d)

	result := prober.probe(context.Background(), probe.Target{
		Node:    "hk-01",
		URL:     "https://www.gstatic.com/generate_204",
		Refused: "401",
	})
	if result.Status != probe.StatusRefused {
		t.Fatalf("status = %q, want refused (%+v)", result.Status, result)
	}
	if result.HTTPStatus != http.StatusUnauthorized {
		t.Errorf("HTTPStatus = %d, want 401", result.HTTPStatus)
	}
}

// TestRefusalCodesDefaultsTo403Only pins the default.
func TestRefusalCodesDefaultsTo403Only(t *testing.T) {
	got := refusalCodes("")
	if len(got) != 1 || got[0] != http.StatusForbidden {
		t.Fatalf("refusalCodes(\"\") = %v, want [403]", got)
	}
}

func TestProbeSpeedUsesIsolatedProbePortsAndGroupFilter(t *testing.T) {
	var mu sync.Mutex
	currentSlotNode := ""

	// Fake HTTP proxy listener on probe port 0.
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		node := currentSlotNode
		mu.Unlock()
		switch node {
		case "US-OK":
			w.WriteHeader(http.StatusUnauthorized)
		case "US-Refused":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer proxySrv.Close()
	_, portStr, _ := net.SplitHostPort(proxySrv.Listener.Addr().String())
	proxyPort, _ := strconv.Atoi(portStr)

	ctrlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/proxies/"+routes.ProbeSelectorName(0):
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			currentSlotNode = body.Name
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"proxies":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/providers/proxies":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"providers":{}}`))
		default:
			t.Fatalf("unexpected controller request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer ctrlSrv.Close()

	a, _, _, _ := testApp(t)
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = []config.ProviderSpec{{ID: "p1", Name: "P1", Kind: config.ProviderSubscription, Enabled: true}}
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID == config.GroupAI {
				c.RouteGroups[i].SelectionMode = config.SelectionInclude
				c.RouteGroups[i].SelectedNodes = []string{"US-OK", "US-Refused"}
				c.RouteGroups[i].TargetURL = "http://openai.invalid/v1/models"
				c.RouteGroups[i].ExpectedStatus = "401"
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	slots := make(chan int, 1)
	slots <- 0
	a.mu.Lock()
	a.controller = engine.NewController(strings.TrimPrefix(ctrlSrv.URL, "http://"), "")
	a.probePorts = []int{proxyPort}
	a.probeSlots = slots
	a.providerNodes = map[string][]string{"p1": {"US-OK", "US-Refused", "HK-Excluded"}}
	a.mu.Unlock()

	if err := a.ProbeSpeed(context.Background(), config.GroupAI); err != nil {
		t.Fatalf("ProbeSpeed: %v", err)
	}

	a.mu.RLock()
	okRes, hasOK := a.speedResults[config.GroupAI+"\x00US-OK"]
	refRes, hasRef := a.speedResults[config.GroupAI+"\x00US-Refused"]
	_, hasExcluded := a.speedResults[config.GroupAI+"\x00HK-Excluded"]
	a.mu.RUnlock()

	if !hasOK || okRes.Status != probe.StatusOK || okRes.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("US-OK = (%v, %+v), want StatusOK/401", hasOK, okRes)
	}
	if !hasRef || refRes.Status != probe.StatusRefused || refRes.HTTPStatus != http.StatusForbidden {
		t.Fatalf("US-Refused = (%v, %+v), want StatusRefused/403", hasRef, refRes)
	}
	if hasExcluded {
		t.Fatalf("HK-Excluded should have been filtered out of AI ProbeSpeed")
	}
}
