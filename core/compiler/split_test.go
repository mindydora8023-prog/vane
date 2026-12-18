package compiler_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
)

type splitDoc struct {
	Inbounds  []map[string]any `json:"inbounds"`
	Outbounds []map[string]any `json:"outbounds"`
	Endpoints []map[string]any `json:"endpoints"`
	DNS       struct {
		Servers []map[string]any `json:"servers"`
		Rules   []map[string]any `json:"rules"`
		Final   string           `json:"final"`
	} `json:"dns"`
	Route struct {
		Rules []map[string]any `json:"rules"`
		Final string           `json:"final"`
	} `json:"route"`
	Experimental any `json:"experimental"`
}

func decodeSplitDoc(t *testing.T, raw []byte) splitDoc {
	t.Helper()
	var doc splitDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal split doc: %v\n%s", err, string(raw))
	}
	return doc
}

func findOutbound(doc splitDoc, tag string) map[string]any {
	for _, ob := range doc.Outbounds {
		if ob["tag"] == tag {
			return ob
		}
	}
	return nil
}

func TestBuildAndroidSplitConfigsRoutesProxyViaGuardSocksAndKeepsEngineProxyOnly(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{
		ExplicitRouting: true,
		Nodes: []config.InlineNodeConfig{
			{ID: "self-us", Name: "US Self", URI: "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@3.3.3.3:8388#US-Self"},
		},
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"domain:direct.example.com"}, To: "direct"},
			{Match: config.MatchList{"domain:proxy.example.com"}, To: "proxy"},
			{Match: config.MatchList{"domain:self.example.com"}, To: "self-us"},
		},
	}
	local := config.DefaultLocalConfig(27899)
	local.TakeoverEnabled = true
	local.TakeoverMethod = config.TakeoverTUN
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:     cfg,
		Local:      local,
		Platform:   compiler.PlatformAndroid,
		AndroidTUN: true,
		AssetsDir:  repoResourcesDir(t),
		ListenAddr: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Compile Android TUN: %v", err)
	}
	if plan.MainOutbound != "proxy" {
		t.Fatalf("full plan main=%q, want proxy", plan.MainOutbound)
	}
	enginePort := uint16(28124)
	guardRaw, engineRaw, err := compiler.BuildAndroidSplitConfigs(plan.RawJSON, enginePort)
	if err != nil {
		t.Fatalf("BuildAndroidSplitConfigs: %v", err)
	}

	guard := decodeSplitDoc(t, guardRaw)
	if guard.Experimental != nil || len(guard.Endpoints) != 0 {
		t.Fatalf("guard must not keep experimental/endpoints: experimental=%v endpoints=%v", guard.Experimental, guard.Endpoints)
	}
	var sawTun, sawMixed bool
	for _, in := range guard.Inbounds {
		switch in["type"] {
		case "tun":
			sawTun = true
			platform, _ := in["platform"].(map[string]any)
			hp, _ := platform["http_proxy"].(map[string]any)
			if hp == nil || hp["server_port"] != float64(local.MixedPort) {
				t.Fatalf("guard tun platform.http_proxy must target app mixed port %d: %v", local.MixedPort, hp)
			}
		case "mixed":
			sawMixed = true
			if in["listen_port"] != float64(local.MixedPort) {
				t.Fatalf("guard mixed port=%v want %d", in["listen_port"], local.MixedPort)
			}
		}
	}
	if !sawTun || !sawMixed {
		t.Fatalf("guard must keep tun + app mixed inbounds, got %v", guard.Inbounds)
	}
	if len(guard.Outbounds) != 2 {
		t.Fatalf("guard outbounds=%v, want only direct + proxy socks", guard.Outbounds)
	}
	if direct := findOutbound(guard, "direct"); direct == nil || direct["type"] != "direct" {
		t.Fatalf("guard missing direct outbound: %v", guard.Outbounds)
	}
	proxyGuard := findOutbound(guard, "proxy")
	if proxyGuard == nil || proxyGuard["type"] != "socks" || proxyGuard["server"] != "127.0.0.1" ||
		proxyGuard["server_port"] != float64(enginePort) || proxyGuard["version"] != "5" {
		t.Fatalf("guard proxy outbound=%v, want socks to engine port %d", proxyGuard, enginePort)
	}
	if guard.Route.Final != "proxy" {
		t.Fatalf("guard route.final=%q, want proxy", guard.Route.Final)
	}
	for _, rule := range guard.Route.Rules {
		if rule["action"] != "route" {
			continue
		}
		out, _ := rule["outbound"].(string)
		if out != "direct" && out != "proxy" {
			t.Fatalf("guard route rule outbound=%q must be normalized to direct/proxy: %v", out, rule)
		}
	}
	var sawGuardDirect, sawGuardProxy bool
	for _, rule := range guard.Route.Rules {
		domains := strings.Join(jsonStringSlice(rule["domain"]), ",")
		if strings.Contains(domains, "direct.example.com") && rule["outbound"] == "direct" {
			sawGuardDirect = true
		}
		if strings.Contains(domains, "proxy.example.com") && rule["outbound"] == "proxy" {
			sawGuardProxy = true
		}
		if strings.Contains(domains, "self.example.com") && rule["outbound"] == "proxy" {
			sawGuardProxy = true
		}
	}
	if !sawGuardDirect || !sawGuardProxy {
		t.Fatalf("guard rules missing direct/proxy normalization: %v", guard.Route.Rules)
	}
	guardRemote := false
	for _, srv := range guard.DNS.Servers {
		if srv["tag"] == compiler.RemoteDNSTag {
			guardRemote = true
			if srv["detour"] != "proxy" {
				t.Fatalf("guard dns-remote detour=%v, want proxy", srv["detour"])
			}
		}
		if strings.HasPrefix(srv["tag"].(string), compiler.ProviderPSNSDNSPrefix) {
			t.Fatalf("guard kept unused provider PSNS server: %v", srv)
		}
	}
	if !guardRemote {
		t.Fatal("guard missing dns-remote")
	}
	if _, err := engine.UnmarshalOptions(ctx, guardRaw); err != nil {
		t.Fatalf("guard options rejected by sing-box: %v\n%s", err, string(guardRaw))
	}

	eng := decodeSplitDoc(t, engineRaw)
	var engineMixed map[string]any
	for _, in := range eng.Inbounds {
		if in["type"] == "tun" {
			t.Fatalf("engine must not contain tun inbound: %v", in)
		}
		if in["type"] == "mixed" {
			engineMixed = in
		}
	}
	if engineMixed == nil || engineMixed["listen_port"] != float64(enginePort) || engineMixed["listen"] != "127.0.0.1" {
		t.Fatalf("engine mixed inbound=%v, want 127.0.0.1:%d", engineMixed, enginePort)
	}
	if eng.Route.Final != "proxy" {
		t.Fatalf("engine route.final=%q, want proxy", eng.Route.Final)
	}
	if findOutbound(eng, "proxy") == nil || findOutbound(eng, "direct") == nil {
		t.Fatalf("engine must keep full proxy outbounds + direct for parser: %v", eng.Outbounds)
	}
	var sawEngineProxy, sawEngineDirectReject, sawEngineSelfTarget bool
	for _, rule := range eng.Route.Rules {
		domains := strings.Join(jsonStringSlice(rule["domain"]), ",")
		if rule["action"] == "hijack-dns" {
			t.Fatalf("engine must not hijack DNS forwarded by guard: %v", rule)
		}
		if rule["action"] == "route" && rule["outbound"] == "direct" {
			t.Fatalf("engine still has direct route: %v", rule)
		}
		if strings.Contains(domains, "direct.example.com") && rule["action"] == "reject" {
			sawEngineDirectReject = true
		}
		if strings.Contains(domains, "proxy.example.com") && rule["action"] == "route" && rule["outbound"] == "proxy" {
			sawEngineProxy = true
		}
		if strings.Contains(domains, "self.example.com") && rule["action"] == "route" && rule["outbound"] == "self-us" {
			sawEngineSelfTarget = true
		}
	}
	if !sawEngineDirectReject || !sawEngineProxy || !sawEngineSelfTarget {
		t.Fatalf("engine routing rewrite incomplete: directReject=%v proxy=%v selfTarget=%v", sawEngineDirectReject, sawEngineProxy, sawEngineSelfTarget)
	}
	if _, err := engine.UnmarshalOptions(ctx, engineRaw); err != nil {
		t.Fatalf("engine options rejected by sing-box: %v\n%s", err, string(engineRaw))
	}
}

func TestBuildAndroidSplitConfigsStrictEmptyKeepsGuardDirectAndEngineNeverDirect(t *testing.T) {
	ctx := context.Background()
	local := config.DefaultLocalConfig(27900)
	local.TakeoverEnabled = true
	local.TakeoverMethod = config.TakeoverTUN
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config: &config.Config{
			ExplicitRouting: true,
			Routes: []config.RouteRuleConfig{
				{Match: config.MatchList{"domain:direct.example.com"}, To: "direct"},
				{Match: config.MatchList{"domain:proxy.example.com"}, To: "proxy"},
			},
		},
		Local:      local,
		Platform:   compiler.PlatformAndroid,
		AndroidTUN: true,
		AssetsDir:  repoResourcesDir(t),
		ListenAddr: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Compile strict empty Android TUN: %v", err)
	}
	if plan.MainOutbound != "block" {
		t.Fatalf("full plan main=%q, want block", plan.MainOutbound)
	}
	guardRaw, engineRaw, err := compiler.BuildAndroidSplitConfigs(plan.RawJSON, 28125)
	if err != nil {
		t.Fatalf("BuildAndroidSplitConfigs: %v", err)
	}
	guard := decodeSplitDoc(t, guardRaw)
	if !hasWildcardRejectLast(guard.Route.Rules) || !hasWildcardRejectLast(guard.DNS.Rules) {
		t.Fatal("guard strict empty plan must keep catch-all reject in route + DNS")
	}
	var guardDirect bool
	for _, rule := range guard.Route.Rules {
		domains := strings.Join(jsonStringSlice(rule["domain"]), ",")
		if strings.Contains(domains, "direct.example.com") && rule["action"] == "route" && rule["outbound"] == "direct" {
			guardDirect = true
		}
	}
	if !guardDirect {
		t.Fatal("guard strict empty plan lost explicit direct rule")
	}
	if guard.Route.Final != "direct" {
		t.Fatalf("guard strict empty final=%q, want direct placeholder before catch-all reject", guard.Route.Final)
	}
	eng := decodeSplitDoc(t, engineRaw)
	if eng.Route.Final != "direct" {
		t.Fatalf("engine strict empty final=%q, want direct placeholder protected by catch-all reject", eng.Route.Final)
	}
	if !hasWildcardRejectLast(eng.Route.Rules) {
		t.Fatal("engine strict empty plan must end with catch-all reject")
	}
	for _, rule := range eng.Route.Rules {
		if rule["action"] == "route" && rule["outbound"] == "direct" {
			t.Fatalf("engine strict empty plan leaked direct route: %v", rule)
		}
	}
	if findOutbound(eng, "proxy") != nil {
		t.Fatal("engine strict empty plan unexpectedly has proxy selector")
	}
	if _, err := engine.UnmarshalOptions(ctx, engineRaw); err != nil {
		t.Fatalf("engine strict empty options rejected: %v\n%s", err, string(engineRaw))
	}
}

func TestBuildAndroidSplitConfigsRewritesTailscaleDNSServerThroughEngine(t *testing.T) {
	full := []byte(`{
	  "inbounds":[{"type":"tun","tag":"tun-in"},{"type":"mixed","tag":"mixed-in","listen":"127.0.0.1","listen_port":8023}],
	  "endpoints":[{"type":"tailscale","tag":"ep-tailnet"}],
	  "outbounds":[{"type":"direct","tag":"direct"},{"type":"selector","tag":"proxy","outbounds":["direct","node"]},{"type":"socks","tag":"node","server":"1.2.3.4","server_port":1080}],
	  "dns":{"servers":[{"type":"tailscale","tag":"dns-tailscale","endpoint":"ep-tailnet"},{"type":"https","tag":"dns-direct","server":"223.5.5.5","server_port":443}],"rules":[{"domain_suffix":["ts.net"],"action":"route","server":"dns-tailscale"}],"final":"dns-direct"},
	  "route":{"rules":[{"domain_suffix":["ts.net"],"action":"route","outbound":"ep-tailnet"},{"ip_cidr":["100.64.0.0/10"],"action":"route","outbound":"ep-tailnet"}],"final":"proxy"}
	}`)
	guardRaw, engineRaw, err := compiler.BuildAndroidSplitConfigs(full, 28024)
	if err != nil {
		t.Fatalf("BuildAndroidSplitConfigs synthetic: %v", err)
	}
	guard := decodeSplitDoc(t, guardRaw)
	for _, srv := range guard.DNS.Servers {
		if srv["tag"] == compiler.TailscaleDNSTag {
			if srv["type"] != "udp" || srv["server"] != "100.100.100.100" || srv["detour"] != "proxy" {
				t.Fatalf("guard tailscale DNS server not rewritten through proxy: %v", srv)
			}
		}
		if srv["tag"] == "dns-tailscale" && srv["type"] == "tailscale" {
			t.Fatalf("guard kept tailscale endpoint DNS server: %v", srv)
		}
	}
	for _, rule := range guard.Route.Rules {
		if rule["action"] == "route" && rule["outbound"] != "direct" && rule["outbound"] != "proxy" {
			t.Fatalf("guard tailscale route not rewritten to socks proxy: %v", rule)
		}
	}
	eng := decodeSplitDoc(t, engineRaw)
	if len(eng.Endpoints) != 1 || eng.Endpoints[0]["tag"] != compiler.TailscaleEndpointTag {
		t.Fatalf("engine must keep tailscale endpoint: %v", eng.Endpoints)
	}
	if _, err := engine.UnmarshalOptions(context.Background(), engineRaw); err != nil {
		t.Fatalf("engine synthetic options rejected: %v\n%s", err, string(engineRaw))
	}
}
