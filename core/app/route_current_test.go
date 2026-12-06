package app

import (
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/routes"
)

func proxyWithDelay(name, typ string, delay int) engine.Proxy {
	p := engine.Proxy{Name: name, Type: typ}
	p.History = []struct {
		Time  time.Time `json:"time"`
		Delay int       `json:"delay"`
	}{{Delay: delay}}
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

	node, delay, failed := resolveCurrentNode(proxies, routes.OutboundSelector(config.GroupAI))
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
	view := a.routeView(aiSpec, proxies, map[string]string{}, nil, map[string][]string{})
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
	node, delay, failed = resolveCurrentNode(proxies, routes.OutboundSelector(config.GroupAI))
	if node != "US-01" || delay != 0 || !failed {
		t.Fatalf("direct failed resolve = (%q, %d, %v), want (US-01, 0, true)", node, delay, failed)
	}
}

func TestResolveCurrentNodeCycleGuard(t *testing.T) {
	proxies := engine.Proxies{
		"A": {Name: "A", Now: "B"},
		"B": {Name: "B", Now: "A"},
	}
	node, delay, failed := resolveCurrentNode(proxies, "A")
	if node != "A" || delay != 0 || failed {
		t.Fatalf("cycle resolve = (%q, %d, %v), want (A, 0, false)", node, delay, failed)
	}
}
