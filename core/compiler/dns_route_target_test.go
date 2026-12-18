package compiler_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sub"
)

func TestRouteTargetGetsMatchingDNSDetourAndRules(t *testing.T) {
	routes := []config.RouteRuleConfig{
		{Match: config.MatchList{"domain:ads.example.com"}, To: "block"},
		{Match: config.MatchList{"suffix:res.example.com"}, To: "main:Node-A"},
		{Match: config.MatchList{"suffix:direct.example.com"}, To: "direct"},
		{Match: config.MatchList{"suffix:proxy.example.com"}, To: "proxy"},
		{Match: config.MatchList{"suffix:res2.example.com"}, To: "main:Node-A"},
	}
	plan := compileExplicitTestPlan(t, routes)
	var doc struct {
		DNS struct {
			Servers []map[string]any `json:"servers"`
			Rules   []map[string]any `json:"rules"`
		} `json:"dns"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal compiled plan: %v", err)
	}

	customTag := ""
	remoteFound := false
	for _, srv := range doc.DNS.Servers {
		tag, _ := srv["tag"].(string)
		switch tag {
		case "dns-remote":
			remoteFound = true
			if detour, _ := srv["detour"].(string); detour != "proxy" {
				t.Fatalf("dns-remote detour=%q want proxy", detour)
			}
		case "dns-route-main-Node-A":
			customTag = tag
			if detour, _ := srv["detour"].(string); detour != "main:Node-A" {
				t.Fatalf("custom DNS server detour=%q want main:Node-A", detour)
			}
			if srv["type"] != "https" || srv["server"] != "1.1.1.1" {
				t.Fatalf("unexpected custom DNS server: %+v", srv)
			}
		}
	}
	if !remoteFound || customTag == "" {
		t.Fatalf("missing DNS servers: remote=%v custom=%q servers=%+v", remoteFound, customTag, doc.DNS.Servers)
	}
	customServers := 0
	for _, srv := range doc.DNS.Servers {
		if strings.HasPrefix(srv["tag"].(string), "dns-route-") {
			customServers++
		}
	}
	if customServers != 1 {
		t.Fatalf("expected one deduplicated custom DNS server, got %d", customServers)
	}

	ruleJSON := func(rule map[string]any) string {
		b, _ := json.Marshal(rule)
		return string(b)
	}
	wantRules := []struct {
		server string
		domain string
	}{
		{customTag, "res.example.com"},
		{customTag, "res2.example.com"},
		{"dns-direct", "direct.example.com"},
		{"dns-remote", "proxy.example.com"},
	}
	for _, want := range wantRules {
		found := false
		for _, rule := range doc.DNS.Rules {
			text := ruleJSON(rule)
			if strings.Contains(text, `"server":"`+want.server+`"`) && strings.Contains(text, want.domain) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing DNS rule server=%s domain=%s in %+v", want.server, want.domain, doc.DNS.Rules)
		}
	}
	// A rejected traffic rule may emit a DNS reject rule but must never create a
	// route-target DNS server or route its domain to any DoH server.
	for _, rule := range doc.DNS.Rules {
		text := ruleJSON(rule)
		if strings.Contains(text, "ads.example.com") {
			if strings.Contains(text, `"server"`) {
				t.Errorf("rejected domain DNS rule must not carry a server: %s", text)
			}
		}
	}
}

func TestSyncedMainOutboundOverridesDeviceLocalSelection(t *testing.T) {
	cache := mustParseNodes(t, "main", "test", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#Node-A")
	compile := func(syncedMain, localMain, localSelected string) *compiler.CompilePlan {
		cfg := &config.Config{
			ExplicitRouting: true,
			MainOutbound:    syncedMain,
			Providers:       []config.ProviderConfig{{ID: "main", URL: "https://example.invalid/sub"}},
		}
		local := config.DefaultLocalConfig(0)
		local.MixedPort = 27891
		local.MainOutbound = localMain
		local.Selected = map[string]string{"proxy": localSelected}
		plan, err := compiler.Compile(context.Background(), compiler.CompileInput{
			Config: cfg, Local: local, Providers: map[string]*sub.ProviderCache{"main": cache},
			Platform: compiler.PlatformWindows, AssetsDir: repoResourcesDir(t), DisableMixedInbound: true,
		})
		if err != nil {
			t.Fatalf("Compile: %v", err)
		}
		return plan
	}

	plan := compile("main:Node-A", "auto", "auto")
	if got := plan.Selections["proxy"]; got != "main:Node-A" {
		t.Fatalf("synced main selection=%q want main:Node-A", got)
	}

	// An unknown synced id must not strand the engine: fall back to the
	// device-local valid selection and surface a compile warning.
	fallback := compile("missing:node", "main:Node-A", "main:Node-A")
	if got := fallback.Selections["proxy"]; got != "main:Node-A" {
		t.Fatalf("fallback main selection=%q want main:Node-A", got)
	}
	foundWarning := false
	for _, w := range fallback.Warnings {
		if strings.Contains(w, "main_outbound") && strings.Contains(w, "missing:node") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("expected main_outbound warning, got %v", fallback.Warnings)
	}
}
