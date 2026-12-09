package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/routes"
)

func proxyWithDelay(name, typ string, delay int) engine.Proxy {
	p := engine.Proxy{Name: name, Type: typ}
	p.History = []engine.ProxyDelayHistory{{Delay: delay}}
	return p
}

func TestResolveCurrentNodeNestedAutoAndDirect(t *testing.T) {
	proxies := engine.Proxies{
		routes.OutboundSelector(config.GroupAI): {
			Name: routes.OutboundSelector(config.GroupAI),
			Type: "Selector",
			Now:  routes.OutboundAuto(config.GroupAI),
			All:  []string{routes.OutboundAuto(config.GroupAI), routes.OutboundFallback(config.GroupAI)},
		},
		routes.OutboundAuto(config.GroupAI): {
			Name: routes.OutboundAuto(config.GroupAI),
			Type: "URLTest",
			Now:  "JP-01",
			All:  []string{"JP-01", "US-01"},
		},
		routes.OutboundFallback(config.GroupAI): {
			Name: routes.OutboundFallback(config.GroupAI),
			Type: "Fallback",
			Now:  "US-01",
			All:  []string{"JP-01", "US-01"},
		},
		"JP-01": proxyWithDelay("JP-01", "Shadowsocks", 68),
		"US-01": proxyWithDelay("US-01", "Shadowsocks", 0),
	}

	node, delay, failed := resolveCurrentNode(proxies, routes.OutboundSelector(config.GroupAI), "")
	if node != "JP-01" || delay != 68 || failed {
		t.Fatalf("nested resolve = (%q, %d, %v), want (JP-01, 68, false)", node, delay, failed)
	}

	a, _, _, _ := testApp(t)
	stats := a.routeStats(proxies)
	aiStat, ok := stats[config.GroupAI]
	if !ok {
		t.Fatalf("missing ai stat in routeStats")
	}
	if aiStat.node != "JP-01" || aiStat.delay != 68 || aiStat.failed != 0 {
		t.Fatalf("routeStats[ai] = %+v, want {JP-01 68 0}", aiStat)
	}

	var aiSpec config.RouteGroupSpec
	for _, g := range a.store.Shared().RouteGroups {
		if g.ID == config.GroupAI {
			aiSpec = g
			break
		}
	}
	view := a.routeView(aiSpec, proxies, map[string]string{}, nil, map[string][]string{}, nil)
	if view.CurrentNode != "JP-01" || view.CurrentDelay != 68 {
		t.Fatalf("routeView = (%q, %d), want (JP-01, 68)", view.CurrentNode, view.CurrentDelay)
	}
	var jpSelected bool
	for _, n := range view.Nodes {
		if n.Name == "JP-01" {
			jpSelected = n.Selected
		}
	}
	if !jpSelected {
		t.Fatalf("expected JP-01 NodeView.Selected to be true in auto mode")
	}

	// Fixed/direct mode: selector points directly at leaf.
	proxies[routes.OutboundSelector(config.GroupAI)] = engine.Proxy{
		Name: routes.OutboundSelector(config.GroupAI),
		Type: "Selector",
		Now:  "US-01",
	}
	node, delay, failed = resolveCurrentNode(proxies, routes.OutboundSelector(config.GroupAI), "")
	if node != "US-01" || delay != 0 || !failed {
		t.Fatalf("direct failed resolve = (%q, %d, %v), want (US-01, 0, true)", node, delay, failed)
	}
}

func TestResolveCurrentNodePrefersPerURLExtraDelay(t *testing.T) {
	p := proxyWithDelay("US-01", "Shadowsocks", 99)
	p.Extra = map[string]engine.ProxyExtra{
		"https://api.openai.com/v1/models": {
			Alive:   true,
			History: []engine.ProxyDelayHistory{{Delay: 312}},
		},
		"https://www.youtube.com/generate_204": {
			Alive:   false,
			History: []engine.ProxyDelayHistory{{Delay: 0}},
		},
	}
	proxies := engine.Proxies{
		routes.OutboundSelector(config.GroupAI): {
			Name: routes.OutboundSelector(config.GroupAI),
			Now:  routes.OutboundAuto(config.GroupAI),
			All:  []string{routes.OutboundAuto(config.GroupAI)},
		},
		routes.OutboundAuto(config.GroupAI): {
			Name: routes.OutboundAuto(config.GroupAI),
			Now:  "US-01",
			All:  []string{"US-01"},
		},
		"US-01": p,
	}

	node, delay, failed := resolveCurrentNode(proxies, routes.OutboundSelector(config.GroupAI), "https://api.openai.com/v1/models")
	if node != "US-01" || delay != 312 || failed {
		t.Fatalf("openai extra = (%q, %d, %v), want (US-01, 312, false)", node, delay, failed)
	}
	node, delay, failed = resolveCurrentNode(proxies, routes.OutboundSelector(config.GroupAI), "https://www.youtube.com/generate_204")
	if node != "US-01" || delay != 0 || !failed {
		t.Fatalf("youtube extra = (%q, %d, %v), want (US-01, 0, true)", node, delay, failed)
	}
}

func TestResolveCurrentNodeCycleGuard(t *testing.T) {
	proxies := engine.Proxies{
		"A": {Name: "A", Now: "B"},
		"B": {Name: "B", Now: "A"},
	}
	node, delay, failed := resolveCurrentNode(proxies, "A", "")
	if node != "A" || delay != 0 || failed {
		t.Fatalf("cycle resolve = (%q, %d, %v), want (A, 0, false)", node, delay, failed)
	}
}

func TestSelectNodeSetPolicyAndReconcileSelectors(t *testing.T) {
	var mu sync.Mutex
	selected := map[string]string{
		routes.OutboundSelector(config.GroupAI):        "US-02",
		routes.OutboundSelector(config.GroupStreaming): "US-02",
		routes.OutboundSelector(config.GroupDev):       routes.OutboundAuto(config.GroupDev),
		routes.OutboundSelector(config.GroupDefault):   routes.OutboundAuto(config.GroupDefault),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			mu.Lock()
			aiNow := selected[routes.OutboundSelector(config.GroupAI)]
			stNow := selected[routes.OutboundSelector(config.GroupStreaming)]
			devNow := selected[routes.OutboundSelector(config.GroupDev)]
			defNow := selected[routes.OutboundSelector(config.GroupDefault)]
			mu.Unlock()
			payload := map[string]any{
				"proxies": map[string]any{
					routes.OutboundSelector(config.GroupAI):        map[string]any{"name": routes.OutboundSelector(config.GroupAI), "type": "Selector", "now": aiNow, "all": []string{routes.OutboundAuto(config.GroupAI), routes.OutboundFallback(config.GroupAI)}},
					routes.OutboundAuto(config.GroupAI):            map[string]any{"name": routes.OutboundAuto(config.GroupAI), "type": "URLTest", "now": "US-01", "all": []string{"US-01", "US-02"}},
					routes.OutboundSelector(config.GroupStreaming): map[string]any{"name": routes.OutboundSelector(config.GroupStreaming), "type": "Selector", "now": stNow},
					routes.OutboundSelector(config.GroupDev):       map[string]any{"name": routes.OutboundSelector(config.GroupDev), "type": "Selector", "now": devNow},
					routes.OutboundSelector(config.GroupDefault):   map[string]any{"name": routes.OutboundSelector(config.GroupDefault), "type": "Selector", "now": defNow},
				},
			}
			_ = json.NewEncoder(w).Encode(payload)
		case r.Method == http.MethodGet && r.URL.Path == "/providers/proxies":
			io.WriteString(w, `{"providers":{"p-1":{"proxies":[{"name":"US-01","type":"Shadowsocks","alive":true},{"name":"US-02","type":"Shadowsocks","alive":true}]}}}`)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			selected[group] = body.Name
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a, _, _, _ := testApp(t)
	a.mu.Lock()
	a.controller = engine.NewController(strings.TrimPrefix(srv.URL, "http://"), "")
	a.mu.Unlock()

	// 1. Reconcile overrides stale cache.db selections back to PolicyAuto.
	a.reconcileRouteSelectors(t.Context())
	mu.Lock()
	gotAI := selected[routes.OutboundSelector(config.GroupAI)]
	gotSt := selected[routes.OutboundSelector(config.GroupStreaming)]
	mu.Unlock()
	if gotAI != routes.OutboundAuto(config.GroupAI) || gotSt != routes.OutboundAuto(config.GroupStreaming) {
		t.Fatalf("after reconcile = (%q, %q), want auto groups", gotAI, gotSt)
	}

	// 2. Manual node selection switches Policy -> fixed and stores FixedNodes.
	if err := a.SelectNode(config.GroupAI, "US-02"); err != nil {
		t.Fatalf("SelectNode(US-02): %v", err)
	}
	g, _ := a.store.Shared().GroupByID(config.GroupAI)
	if g.Policy != config.PolicyFixed {
		t.Fatalf("policy after SelectNode(US-02) = %q, want fixed", g.Policy)
	}
	if a.store.Local().FixedNodes[config.GroupAI] != "US-02" {
		t.Fatalf("FixedNodes[ai] = %q, want US-02", a.store.Local().FixedNodes[config.GroupAI])
	}

	// 3. Selecting "auto" restores PolicyAuto and clears FixedNodes.
	if err := a.SelectNode(config.GroupAI, api.TargetAuto); err != nil {
		t.Fatalf("SelectNode(auto): %v", err)
	}
	g, _ = a.store.Shared().GroupByID(config.GroupAI)
	if g.Policy != config.PolicyAuto {
		t.Fatalf("policy after SelectNode(auto) = %q, want auto", g.Policy)
	}
	if _, exists := a.store.Local().FixedNodes[config.GroupAI]; exists {
		t.Fatalf("expected FixedNodes[ai] cleared when returning to auto")
	}

	// 4. SetPolicy(fixed) freezes the currently active leaf node (US-01) immediately.
	if err := a.SetPolicy(config.GroupAI, config.PolicyFixed); err != nil {
		t.Fatalf("SetPolicy(fixed): %v", err)
	}
	mu.Lock()
	pinnedNow := selected[routes.OutboundSelector(config.GroupAI)]
	mu.Unlock()
	if pinnedNow != "US-01" || a.store.Local().FixedNodes[config.GroupAI] != "US-01" {
		t.Fatalf("SetPolicy(fixed) pinned = (%q, %q), want US-01", pinnedNow, a.store.Local().FixedNodes[config.GroupAI])
	}
}
