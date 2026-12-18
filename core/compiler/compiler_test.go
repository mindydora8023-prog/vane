package compiler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/sub"
	"github.com/vane-proxy/vane/core/sysproxy"
)

func repoResourcesDir(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "resources"))
	if err != nil {
		t.Fatalf("resolve resources dir: %v", err)
	}
	return abs
}

func mustParseNodes(t *testing.T, sourceID, badge, uriList string) *sub.ProviderCache {
	t.Helper()
	res, err := sub.ParseSubscription(context.Background(), []byte(uriList), sourceID, badge)
	if err != nil {
		t.Fatalf("ParseSubscription(%s): %v", sourceID, err)
	}
	return &sub.ProviderCache{
		ProviderID: sourceID,
		Nodes:      res.Nodes,
	}
}

func TestCompileMultiSourcePoolDetourAndPlatformAppFilter(t *testing.T) {
	ctx := context.Background()
	assetsDir := repoResourcesDir(t)

	mainCache := mustParseNodes(t, "main", "主力", strings.Join([]string{
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-IEPL-01",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.2:8388#US-Direct-01",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.3:8388#US-倍率x5",
	}, "\n"))
	backupCache := mustParseNodes(t, "backup", "备用", strings.Join([]string{
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@2.2.2.1:8388#JP-Tokyo-01",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@2.2.2.2:8388#US-Backup-01",
	}, "\n"))

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "main", Name: "主力专线", Badge: "主力", URL: "https://sub1.example.com/s"},
			{ID: "backup", Name: "备用机场", Badge: "备用", URL: "https://sub2.example.com/s"},
		},
		Nodes: []config.InlineNodeConfig{
			{
				ID:   "self-us-vps",
				Name: "美西自建落地",
				URI:  "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@3.3.3.3:8388#US-Self",
			},
			{
				ID:   "broken-inline",
				Name: "损坏节点",
				URI:  "vless://not-a-valid-node-without-port",
			},
		},
		Outbounds: []config.OutboundGroupConfig{
			{
				ID:        "main-us",
				Name:      "主力美区优选",
				Type:      config.OutboundTypeAuto,
				Providers: []string{"main"},
				Regions:   []string{"US"},
				Exclude:   "倍率|x5",
			},
			{
				ID:   "clean-us",
				Name: "美区链式纯净落地",
				Type: config.OutboundTypeDetour,
				Node: "self-us-vps",
				Via:  "auto",
			},
			{
				ID:      "empty-kr",
				Name:    "空韩区组",
				Type:    config.OutboundTypeSelect,
				Regions: []string{"KR"},
			},
			{
				ID:   "cycle-a",
				Type: config.OutboundTypeDetour,
				Node: "self-us-vps",
				Via:  "cycle-b",
			},
			{
				ID:   "cycle-b",
				Type: config.OutboundTypeDetour,
				Node: "self-us-vps",
				Via:  "cycle-a",
			},
		},
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"ruleset:ads"}, To: "block"},
			{Match: config.MatchList{"domain:claude.ai", "suffix:anthropic.com"}, To: "clean-us"},
			{Match: config.MatchList{"ruleset:ai"}, To: "main-us"},
			{Match: config.MatchList{"app:Weixin.exe", "app:com.tencent.mm"}, To: "direct"},
			// Pure Android app rule on Windows MUST be completely skipped (never wildcard!).
			{Match: config.MatchList{"app:com.spotify.music"}, To: "block"},
			// Dangling route pointing to omitted empty group or removed legacy regional group must degrade to "proxy".
			{Match: config.MatchList{"domain:dangling.example.com"}, To: "us-auto"},
		},
	}

	local := config.DefaultLocalConfig(0) // port 0 normalized to ProdMixedPort unless DisableMixedInbound
	local.MixedPort = 27891

	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Providers:           map[string]*sub.ProviderCache{"main": mainCache, "backup": backupCache},
		Platform:            compiler.PlatformWindows,
		AssetsDir:           assetsDir,
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	// Verify 6 valid nodes (3 main + 2 backup + 1 valid inline; broken-inline skipped with warning).
	if len(plan.Nodes) != 6 {
		t.Fatalf("expected 6 active nodes, got %d: %+v", len(plan.Nodes), plan.Nodes)
	}

	// Verify only built-in "proxy" and "auto" plus valid custom groups exist; NO automatic regional groups (hk-auto/jp-auto/us-auto/...) are ever generated.
	groupIDs := make([]string, 0, len(plan.Groups))
	groupByID := make(map[string]compiler.GroupView)
	for _, g := range plan.Groups {
		groupIDs = append(groupIDs, g.ID)
		groupByID[g.ID] = g
	}
	for _, want := range []string{"proxy", "auto", "main-us", "clean-us"} {
		if !slices.Contains(groupIDs, want) {
			t.Errorf("expected group %q in compiled groups %v", want, groupIDs)
		}
	}
	for _, unwanted := range []string{"hk-auto", "jp-auto", "us-auto", "kr-auto", "de-auto", "gb-auto", "sg-auto", "tw-auto", "empty-kr", "cycle-a", "cycle-b"} {
		if slices.Contains(groupIDs, unwanted) {
			t.Errorf("removed regional, 0-node, or cyclic group %q must NOT be generated, got %v", unwanted, groupIDs)
		}
	}

	// Verify main-us filtered strictly to main's US node excluding 倍率x5.
	mainUS := groupByID["main-us"]
	if len(mainUS.Members) != 1 || !strings.Contains(mainUS.Members[0], "US-Direct-01") {
		t.Fatalf("unexpected main-us members: %v", mainUS.Members)
	}

	// Verify clean-us detour outbound has tag="clean-us" and detour="auto" in raw JSON,
	// DirectDNSTag ("dns-direct") uses encrypted DoH https://223.5.5.5:443,
	// and NO deprecated special outbounds ("type":"block" or "type":"dns") exist anywhere.
	rawStr := string(plan.RawJSON)
	if strings.Contains(rawStr, `"type": "block"`) || strings.Contains(rawStr, `"type": "dns"`) {
		t.Fatalf("compiled JSON must never contain deprecated block/dns outbounds:\n%s", rawStr)
	}
	var doc struct {
		DNS struct {
			Servers []map[string]any `json:"servers"`
		} `json:"dns"`
		Outbounds []map[string]any `json:"outbounds"`
		Route     struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal raw JSON: %v", err)
	}
	foundDetour := false
	for _, ob := range doc.Outbounds {
		if ob["tag"] == "clean-us" {
			foundDetour = true
			if ob["detour"] != "auto" {
				t.Fatalf("expected clean-us detour=auto, got %v", ob["detour"])
			}
		}
	}
	if !foundDetour {
		t.Fatal("clean-us detour outbound missing from sing-box outbounds")
	}
	foundDoHDirect := false
	for _, srv := range doc.DNS.Servers {
		if srv["tag"] == compiler.DirectDNSTag {
			foundDoHDirect = true
			if srv["type"] != "https" || srv["server"] != "223.5.5.5" || srv["server_port"] != float64(443) {
				t.Fatalf("expected dns-direct to be DoH https://223.5.5.5:443, got %+v", srv)
			}
		}
	}
	if !foundDoHDirect {
		t.Fatal("dns-direct server missing from sing-box dns.servers")
	}

	// Verify pure-Android app rule (routes[4] -> block) was skipped on Windows and did NOT emit an empty reject rule!
	if !plan.Routes[4].Skipped {
		t.Fatalf("expected pure-Android app route[4] to be skipped on Windows: %+v", plan.Routes[4])
	}
	for i, rr := range doc.Route.Rules {
		if rr["action"] == "reject" {
			// Every reject rule MUST have at least one match condition key besides "action".
			if len(rr) <= 1 {
				t.Fatalf("route.rules[%d] is a catastrophic wildcard reject rule: %+v", i, rr)
			}
		}
	}

	// Verify dangling route[5] is rejected under fail-closed instead of
	// silently falling back to another outbound.
	if !plan.Routes[5].Degraded || plan.Routes[5].Action != "reject" || plan.Routes[5].EffectiveTarget != "block" {
		t.Fatalf("expected dangling route[5] to reject under proxy_fail_closed, got %+v", plan.Routes[5])
	}

	// Verify engine.NewBox succeeds cleanly on the compiled Options!
	instance, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed on compiled plan: %v", err)
	}
	_ = instance.Close()

	// Verify Explain simulator against real .srs files and platform app rules.
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "claude.ai"}); got.Source != "route#2" || got.EffectiveTarget != "clean-us" {
		t.Errorf("Explain(claude.ai) = %+v, want route#2 -> clean-us", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "api.openai.com"}); got.Source != "route#3" || got.EffectiveTarget != "main-us" {
		t.Errorf("Explain(api.openai.com) = %+v, want route#3 -> main-us", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "example.com", App: "Weixin.exe"}); got.Source != "route#4" || got.EffectiveTarget != "direct" {
		t.Errorf("Explain(Weixin.exe on Windows) = %+v, want route#4 -> direct", got)
	}
	// com.spotify.music on Windows must NOT hit skipped route#5 (index 4 -> block), must fall through to final proxy!
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "open.spotify.com", App: "com.spotify.music"}); got.Action == "reject" {
		t.Errorf("Explain(com.spotify.music on Windows) unexpectedly hit skipped Android block rule: %+v", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "dangling.example.com"}); !got.Degraded || got.Action != "reject" || got.EffectiveTarget != "block" {
		t.Errorf("Explain(dangling.example.com) = %+v, want degraded reject", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "www.baidu.com"}); got.Source != "cn-default" || got.EffectiveTarget != "direct" {
		t.Errorf("Explain(www.baidu.com) = %+v, want cn-default -> direct", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{IP: "192.168.1.1"}); got.Source != "private" || got.EffectiveTarget != "direct" {
		t.Errorf("Explain(192.168.1.1) = %+v, want private -> direct", got)
	}

	// Now compile the exact same config for Android and verify app:com.tencent.mm & app:com.spotify.music activate while Weixin.exe is filtered out!
	androidPlan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Providers:           map[string]*sub.ProviderCache{"main": mainCache, "backup": backupCache},
		Platform:            compiler.PlatformAndroid,
		AssetsDir:           assetsDir,
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Android Compile failed: %v", err)
	}
	if androidPlan.Routes[4].Skipped {
		t.Fatalf("expected Android app:com.spotify.music route[4] to be active on Android")
	}
	if got := compiler.Explain(androidPlan, compiler.ExplainQuery{Domain: "example.com", App: "com.spotify.music"}); got.Action != "reject" || got.Source != "route#5" {
		t.Errorf("Explain(com.spotify.music on Android) = %+v, want route#5 -> reject", got)
	}
}

func TestCompileZeroNodePoolAndMissingSRSNeverCrashNewBox(t *testing.T) {
	ctx := context.Background()

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "offline", Name: "故障源", URL: "https://down.example.com/sub"},
		},
		Outbounds: []config.OutboundGroupConfig{
			{ID: "us-only", Type: config.OutboundTypeAuto, Regions: []string{"US"}},
		},
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"ruleset:ads"}, To: "block"},
			{Match: config.MatchList{"ruleset:ai"}, To: "us-only"},
			{Match: config.MatchList{"domain:direct.example.com"}, To: "direct"},
			{Match: config.MatchList{"domain:github.com"}, To: "proxy"},
		},
	}

	local := config.DefaultLocalConfig(27892)

	// Pass an empty AssetsDir so all .srs files are missing AND 0 cached nodes exist!
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Providers:           nil,
		Platform:            compiler.PlatformWindows,
		AssetsDir:           t.TempDir(), // empty dir: 0 .srs files!
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile with 0 nodes and missing .srs failed: %v", err)
	}
	if !plan.ProxyFailClosed {
		t.Fatal("expected proxy_fail_closed default true")
	}
	if plan.MainOutbound != "block" {
		t.Fatalf("expected MainOutbound=block for strict 0-node pool, got %q", plan.MainOutbound)
	}
	if len(plan.Groups) != 0 {
		t.Fatalf("expected 0 selector/urltest groups when pool is empty, got %+v", plan.Groups)
	}
	if len(plan.Warnings) == 0 {
		t.Fatal("expected degradation warnings for empty pool and missing .srs files")
	}

	// Critical iron rule: engine.NewBox MUST succeed on a 0-node fail-closed plan!
	boxInst, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed on 0-node degraded plan: %v\nJSON:\n%s", err, string(plan.RawJSON))
	}
	if err := boxInst.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "github.com"}); !got.Degraded || got.Action != "reject" || got.EffectiveTarget != "block" {
		t.Fatalf("Explain(github.com on strict 0-node pool) = %+v, want degraded reject", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "direct.example.com"}); got.Action != "route" || got.EffectiveTarget != "direct" {
		t.Fatalf("Explain(direct.example.com on strict 0-node pool) = %+v, want explicit direct unaffected", got)
	}
}

func TestCompileZeroNodePoolLegacyOptOutDegradesToDirect(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{
		ProxyFailClosed: config.BoolPtr(false),
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"domain:github.com"}, To: "proxy"},
		},
	}
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               config.DefaultLocalConfig(27893),
		Platform:            compiler.PlatformWindows,
		AssetsDir:           t.TempDir(),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile legacy opt-out failed: %v", err)
	}
	if plan.ProxyFailClosed || plan.MainOutbound != "direct" {
		t.Fatalf("legacy opt-out = failClosed:%v main:%q, want false/direct", plan.ProxyFailClosed, plan.MainOutbound)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "github.com"}); !got.Degraded || got.EffectiveTarget != "direct" {
		t.Fatalf("Explain(github.com legacy) = %+v, want degraded -> direct", got)
	}
}

func TestCompileGroupsInterruptStaleConnectionsOnSwitch(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{
		Nodes: []config.InlineNodeConfig{
			{ID: "node-a", Name: "Node A", URI: "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#Node-A"},
		},
		Outbounds: []config.OutboundGroupConfig{
			{ID: "residential-auto", Name: "Auto Exit", Type: config.OutboundTypeAuto, Nodes: []string{"node-a"}},
			{ID: "manual-exit", Name: "Manual Exit", Type: config.OutboundTypeSelect, Nodes: []string{"node-a"}},
		},
	}
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               config.DefaultLocalConfig(27894),
		Platform:            compiler.PlatformWindows,
		AssetsDir:           t.TempDir(),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	boxInst, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("sing-box rejected compiled failover options: %v\nJSON:\n%s", err, string(plan.RawJSON))
	}
	if err := boxInst.Close(); err != nil {
		t.Fatalf("close parsed sing-box box: %v", err)
	}

	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal raw JSON: %v", err)
	}
	want := map[string]bool{"auto": false, "residential-auto": false, "manual-exit": false, "proxy": false}
	for _, ob := range doc.Outbounds {
		tag, _ := ob["tag"].(string)
		if _, tracked := want[tag]; !tracked {
			continue
		}
		if ob["type"] != "urltest" && ob["type"] != "selector" {
			t.Fatalf("outbound %q has unexpected type %v", tag, ob["type"])
		}
		interrupt, _ := ob["interrupt_exist_connections"].(bool)
		if !interrupt {
			t.Errorf("%s group %q must interrupt existing connections when its selection changes: %v", ob["type"], tag, ob)
		}
		if ob["type"] == "urltest" {
			if ob["interval"] != compiler.DefaultURLTestInterval {
				t.Errorf("urltest group %q interval = %v, want %s", tag, ob["interval"], compiler.DefaultURLTestInterval)
			}
			if ob["idle_timeout"] != compiler.DefaultURLTestIdleTimeout {
				t.Errorf("urltest group %q idle_timeout = %v, want %s", tag, ob["idle_timeout"], compiler.DefaultURLTestIdleTimeout)
			}
		}
		want[tag] = true
	}
	for tag, seen := range want {
		if !seen {
			t.Errorf("expected compiled outbound group %q was not found", tag)
		}
	}
}

func TestCompileWindowsAndAndroidTailscaleSynergy(t *testing.T) {
	ctx := context.Background()
	cache := mustParseNodes(t, "main", "主力", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01")
	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "main", URL: "https://sub.example.com/s"},
		},
	}

	// 1. Windows TUN + Host Tailscale Active ( verify JSON & UnmarshalOptions ONLY — never start Windows TUN!).
	winLocal := config.DefaultLocalConfig(27893)
	winLocal.TakeoverEnabled = true
	winLocal.TakeoverMethod = config.TakeoverTUN

	winPlan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:    cfg,
		Local:     winLocal,
		Providers: map[string]*sub.ProviderCache{"main": cache},
		Platform:  compiler.PlatformWindows,
		HostNet: sysproxy.HostNetwork{
			TailscaleActive:    true,
			TailscaleInterface: "Tailscale",
			TailscaleIPv4:      "100.101.102.103",
			MagicDNSSuffix:     "tail1234.ts.net",
			TUNExcludePrefixes: []string{"192.168.0.0/16", "100.64.0.0/10", "fd7a:115c:a1e0::/48"},
		},
	})
	if err != nil {
		t.Fatalf("Windows TUN + Tailscale Compile failed: %v", err)
	}

	var winDoc struct {
		Inbounds []struct {
			Type                string   `json:"type"`
			Tag                 string   `json:"tag"`
			RouteExcludeAddress []string `json:"route_exclude_address"`
		} `json:"inbounds"`
		DNS struct {
			Servers []map[string]any `json:"servers"`
			Rules   []map[string]any `json:"rules"`
		} `json:"dns"`
	}
	if err := json.Unmarshal(winPlan.RawJSON, &winDoc); err != nil {
		t.Fatalf("unmarshal winPlan JSON: %v", err)
	}

	var tunExcludes []string
	for _, ib := range winDoc.Inbounds {
		if ib.Type == "tun" {
			tunExcludes = ib.RouteExcludeAddress
		}
	}
	if !slices.Contains(tunExcludes, "100.64.0.0/10") || !slices.Contains(tunExcludes, "fd7a:115c:a1e0::/48") {
		t.Fatalf("Windows TUN route_exclude_address missing Tailscale prefixes: %v", tunExcludes)
	}

	foundTSDNS := false
	for _, srv := range winDoc.DNS.Servers {
		if srv["tag"] == compiler.TailscaleDNSTag {
			foundTSDNS = true
			if srv["bind_interface"] != "Tailscale" || srv["server"] != "100.100.100.100" {
				t.Fatalf("unexpected Windows dns-tailscale server: %+v", srv)
			}
		}
	}
	if !foundTSDNS {
		t.Fatal("missing dns-tailscale server on Windows with active Tailscale")
	}
	// First DNS rule MUST route .ts.net to dns-tailscale (before any fakeip rule),
	// AND single-label hostnames (^[^.]+$, e.g. bare "node-a") MUST route to dns-tailscale
	// BEFORE Fake-IP in both Rule and Global modes on Windows desktop!
	if len(winDoc.DNS.Rules) == 0 || winDoc.DNS.Rules[0]["server"] != compiler.TailscaleDNSTag {
		t.Fatalf("topmost DNS rule must target dns-tailscale, got: %+v", winDoc.DNS.Rules)
	}
	singleLabelIdx := -1
	fakeIPIdx := -1
	for idx, dr := range winDoc.DNS.Rules {
		if dr["server"] == compiler.TailscaleDNSTag {
			if regexes, ok := dr["domain_regex"].([]any); ok && len(regexes) == 1 && regexes[0] == "^[^.]+$" {
				singleLabelIdx = idx
			}
		}
		if dr["server"] == compiler.FakeIPDNSTag && fakeIPIdx < 0 {
			fakeIPIdx = idx
		}
	}
	if singleLabelIdx < 0 {
		t.Fatalf("expected single-label domain_regex '^[^.]+$' -> dns-tailscale rule on Windows Tailscale, got: %+v", winDoc.DNS.Rules)
	}
	if fakeIPIdx < 0 || singleLabelIdx >= fakeIPIdx {
		t.Fatalf("single-label DNS rule (idx=%d) must precede dns-fakeip (idx=%d): %+v", singleLabelIdx, fakeIPIdx, winDoc.DNS.Rules)
	}

	// Also verify Global mode + non-TUN NewBox regex compilation with active Windows Tailscale.
	winGlobalNoTUN := winLocal
	winGlobalNoTUN.Mode = config.ModeGlobal
	winGlobalNoTUN.TakeoverMethod = config.TakeoverSystemProxy
	winGlobalPlan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               winGlobalNoTUN,
		Providers:           map[string]*sub.ProviderCache{"main": cache},
		Platform:            compiler.PlatformWindows,
		DisableMixedInbound: true,
		HostNet: sysproxy.HostNetwork{
			TailscaleActive:    true,
			TailscaleInterface: "Tailscale",
			TailscaleIPv4:      "100.101.102.103",
			MagicDNSSuffix:     "tail1234.ts.net",
		},
	})
	if err != nil {
		t.Fatalf("Windows Global + Tailscale Compile failed: %v", err)
	}
	winBox, err := engine.NewBox(ctx, winGlobalPlan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed on Windows Tailscale single-label domain_regex plan: %v", err)
	}
	_ = winBox.Close()

	if got := compiler.Explain(winPlan, compiler.ExplainQuery{Domain: "node-a.tail1234.ts.net"}); got.Source != "tailnet" || got.EffectiveTarget != "direct" {
		t.Fatalf("Explain(node-a.tail1234.ts.net on Windows) = %+v, want tailnet -> direct", got)
	}

	// 2. Android VPN TUN + Embedded tsnet endpoint.
	andLocal := config.DefaultLocalConfig(27894)
	andLocal.SplitTunnelMode = config.SplitTunnelExclude
	andLocal.SplitTunnelApps = []string{"com.tencent.mm"}

	andPlan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:     cfg,
		Local:      andLocal,
		Providers:  map[string]*sub.ProviderCache{"main": cache},
		Platform:   compiler.PlatformAndroid,
		AndroidTUN: true,
		AndroidTailscale: compiler.AndroidTailscaleInput{
			Armed:          true,
			AuthKey:        "tskey-auth-test-123456",
			StateDirectory: "/data/user/0/dev.vane.android/files/tailscale",
			Hostname:       "vane-fold",
		},
	})
	if err != nil {
		t.Fatalf("Android TUN + Tailscale Compile failed: %v", err)
	}

	var andDoc struct {
		Endpoints []map[string]any `json:"endpoints"`
		DNS       struct {
			Servers []map[string]any `json:"servers"`
		} `json:"dns"`
	}
	if err := json.Unmarshal(andPlan.RawJSON, &andDoc); err != nil {
		t.Fatalf("unmarshal andPlan JSON: %v", err)
	}
	if len(andDoc.Endpoints) != 1 || andDoc.Endpoints[0]["type"] != "tailscale" || andDoc.Endpoints[0]["tag"] != compiler.TailscaleEndpointTag {
		t.Fatalf("expected Android tailscale endpoint ep-tailnet, got: %+v", andDoc.Endpoints)
	}
	if td, _ := andDoc.Endpoints[0]["taildrop_directory"].(string); td == "" || td == "/Taildrop" || !strings.HasPrefix(td, "/data/user/0/dev.vane.android/") {
		t.Fatalf("expected app-private taildrop_directory for Android tailscale endpoint, got %q", td)
	}
	if got := compiler.Explain(andPlan, compiler.ExplainQuery{IP: "100.88.1.2"}); got.Source != "tailnet" || got.EffectiveTarget != compiler.TailscaleEndpointTag {
		t.Fatalf("Explain(100.88.1.2 on Android) = %+v, want tailnet -> ep-tailnet", got)
	}

	// 3. Android VPN TUN + Already-enrolled persisted tailscaled.state (HasState=true, AuthKey="").
	stateOnlyPlan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:     cfg,
		Local:      andLocal,
		Providers:  map[string]*sub.ProviderCache{"main": cache},
		Platform:   compiler.PlatformAndroid,
		AndroidTUN: true,
		AndroidTailscale: compiler.AndroidTailscaleInput{
			Armed:          true,
			HasState:       true,
			StateDirectory: "/data/user/0/dev.vane.android/files/core/tailscale",
			Hostname:       "vane-phone",
			MagicDNSSuffix: "tail000000.ts.net",
		},
	})
	if err != nil {
		t.Fatalf("Android persisted-state Tailscale Compile failed: %v", err)
	}
	var stateDoc struct {
		Endpoints []map[string]any `json:"endpoints"`
	}
	if err := json.Unmarshal(stateOnlyPlan.RawJSON, &stateDoc); err != nil {
		t.Fatalf("unmarshal stateOnlyPlan JSON: %v", err)
	}
	if len(stateDoc.Endpoints) != 1 || stateDoc.Endpoints[0]["auth_key"] != nil {
		t.Fatalf("expected persisted-state endpoint without auth_key, got: %+v", stateDoc.Endpoints)
	}
	if got := compiler.Explain(stateOnlyPlan, compiler.ExplainQuery{Domain: "server-a.tail000000.ts.net"}); got.Source != "tailnet" || got.EffectiveTarget != compiler.TailscaleEndpointTag {
		t.Fatalf("Explain(server-a.tail000000.ts.net on Android) = %+v, want tailnet -> ep-tailnet", got)
	}
}

func TestCompileCustomOutboundModeIncludeAndExclude(t *testing.T) {
	ctx := context.Background()
	cache := mustParseNodes(t, "gcp", "GCP", strings.Join([]string{
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.2:8388#US-01",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.3:8388#SG-01",
	}, "\n"))

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "gcp", Name: "GCP", URL: "https://sub.example.com/s"},
		},
		Nodes: []config.InlineNodeConfig{
			{ID: "self-tw", Name: "台湾自建", URI: "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@2.2.2.2:8388#TW-Self"},
		},
		Outbounds: []config.OutboundGroupConfig{
			{
				ID:    "ai-include",
				Name:  "AI 服务",
				Type:  config.OutboundTypeAuto,
				Mode:  config.OutboundModeInclude,
				Nodes: []string{"US-01", "self-tw"}, // match by Name and inline ID
			},
			{
				ID:    "non-hk",
				Name:  "排除香港",
				Type:  config.OutboundTypeAuto,
				Mode:  config.OutboundModeExclude,
				Nodes: []string{"HK-01"},
			},
			{
				ID:    "implicit-include",
				Name:  "隐式勾选",
				Nodes: []string{"SG-01"},
			},
			{
				ID:    "missing-selection",
				Name:  "全失效节点组",
				Mode:  config.OutboundModeInclude,
				Nodes: []string{"NON-EXISTENT-NODE"},
			},
		},
	}

	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               config.DefaultLocalConfig(27895),
		Providers:           map[string]*sub.ProviderCache{"gcp": cache},
		Platform:            compiler.PlatformAndroid,
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile custom include/exclude groups failed: %v", err)
	}

	byID := make(map[string]compiler.GroupView, len(plan.Groups))
	for _, g := range plan.Groups {
		byID[g.ID] = g
	}

	aiGrp, ok := byID["ai-include"]
	if !ok || aiGrp.Mode != "include" || len(aiGrp.Members) != 2 || !slices.Equal(aiGrp.ConfiguredNodes, []string{"US-01", "self-tw"}) {
		t.Fatalf("unexpected ai-include group view: %+v", aiGrp)
	}
	nonHK, ok := byID["non-hk"]
	if !ok || nonHK.Mode != "exclude" || len(nonHK.Members) != 3 || !slices.Equal(nonHK.ConfiguredNodes, []string{"HK-01"}) {
		t.Fatalf("unexpected non-hk group view: %+v", nonHK)
	}
	for _, m := range nonHK.Members {
		if strings.Contains(m, "HK-01") {
			t.Fatalf("non-hk exclude group failed to exclude HK-01: %v", nonHK.Members)
		}
	}
	impGrp, ok := byID["implicit-include"]
	if !ok || impGrp.Mode != "include" || len(impGrp.Members) != 1 {
		t.Fatalf("unexpected implicit-include group view: %+v", impGrp)
	}
	if _, exists := byID["missing-selection"]; exists {
		t.Fatal("0-node missing-selection group must be omitted with warning")
	}

	boxInst, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed: %v", err)
	}
	_ = boxInst.Close()
}

func TestCompileTUNHardeningDNSHijackDoTRejectMTUAndExplainMatrix(t *testing.T) {
	ctx := context.Background()
	assetsDir := repoResourcesDir(t)

	gcpCache := mustParseNodes(t, "gcp", "GCP", strings.Join([]string{
		"hy2://password@203.0.113.10:443?sni=example.com#GCP-Hy2",
		"vless://11111111-1111-1111-1111-111111111111@203.0.113.11:443?security=reality&sni=www.microsoft.com&pbk=cHVibGlja2V5MTIzNDU2Nzg5MDEyMzQ1Njc4OTAxMjM&fp=chrome#GCP-Reality",
	}, "\n"))
	usCache := mustParseNodes(t, "us", "US", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@198.51.100.20:8388#US-Res-01")

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "gcp", Name: "GCP Taiwan", Badge: "GCP", URL: "https://sub1.example.com/s"},
			{ID: "us", Name: "US Residential", Badge: "US", URL: "https://sub2.example.com/s"},
		},
		Outbounds: []config.OutboundGroupConfig{
			{
				ID:        "ai",
				Name:      "AI 服务",
				Type:      config.OutboundTypeAuto,
				Providers: []string{"us"},
			},
		},
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"ruleset:ads"}, To: "block"},
			{Match: config.MatchList{"ruleset:ai"}, To: "ai"},
			{Match: config.MatchList{"ruleset:steam-cn"}, To: "direct"},
		},
	}

	local := config.DefaultLocalConfig(17891)
	local.TakeoverEnabled = true
	local.TakeoverMethod = config.TakeoverTUN

	andPlan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:     cfg,
		Local:      local,
		Providers:  map[string]*sub.ProviderCache{"gcp": gcpCache, "us": usCache},
		Platform:   compiler.PlatformAndroid,
		AssetsDir:  assetsDir,
		AndroidTUN: true,
	})
	if err != nil {
		t.Fatalf("Android TUN Compile failed: %v", err)
	}

	winPlan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:    cfg,
		Local:     local,
		Providers: map[string]*sub.ProviderCache{"gcp": gcpCache, "us": usCache},
		Platform:  compiler.PlatformWindows,
		AssetsDir: assetsDir,
	})
	if err != nil {
		t.Fatalf("Windows TUN Compile failed: %v", err)
	}

	for label, p := range map[string]*compiler.CompilePlan{"android": andPlan, "windows": winPlan} {
		var doc struct {
			Inbounds []map[string]any `json:"inbounds"`
			DNS      struct {
				Strategy string           `json:"strategy"`
				Rules    []map[string]any `json:"rules"`
			} `json:"dns"`
			Route struct {
				Rules []map[string]any `json:"rules"`
			} `json:"route"`
		}
		if err := json.Unmarshal(p.RawJSON, &doc); err != nil {
			t.Fatalf("%s unmarshal raw JSON: %v", label, err)
		}

		// 1. TUN MTU must be explicitly capped at 1400 (preventing 9000/65535 PMTU blackholes on 5G + Hysteria2 QUIC).
		foundTUN := false
		for _, ib := range doc.Inbounds {
			if ib["type"] == "tun" {
				foundTUN = true
				if ib["mtu"] != float64(compiler.DefaultTUNMTU) {
					t.Fatalf("%s TUN mtu = %v, want %d", label, ib["mtu"], compiler.DefaultTUNMTU)
				}
			}
		}
		if !foundTUN {
			t.Fatalf("%s missing tun inbound", label)
		}

		// 2. DNS strategy must be prefer_ipv4 and HTTPS/SVCB queries must get instant NOERROR NODATA before Fake-IP.
		if doc.DNS.Strategy != "prefer_ipv4" {
			t.Fatalf("%s dns.strategy = %q, want prefer_ipv4", label, doc.DNS.Strategy)
		}
		nDNS := len(doc.DNS.Rules)
		if nDNS < 2 {
			t.Fatalf("%s expected >=2 dns.rules, got %d", label, nDNS)
		}
		svcbRule := doc.DNS.Rules[nDNS-2]
		fakeRule := doc.DNS.Rules[nDNS-1]
		if svcbRule["action"] != "predefined" || svcbRule["rcode"] != "NOERROR" {
			t.Fatalf("%s expected HTTPS/SVCB predefined NOERROR rule before Fake-IP, got %+v", label, svcbRule)
		}
		if fakeRule["server"] != compiler.FakeIPDNSTag {
			t.Fatalf("%s expected last DNS rule to target %s, got %+v", label, compiler.FakeIPDNSTag, fakeRule)
		}

		// 3. Top route.rules must hijack port 53 in 0ms, fast-reject DoT (:853) to virtual TUN DNS peers with no_drop=true, then sniff + hijack protocol=dns.
		if len(doc.Route.Rules) < 4 {
			t.Fatalf("%s expected >=4 route.rules, got %d", label, len(doc.Route.Rules))
		}
		r0, r1, r2, r3 := doc.Route.Rules[0], doc.Route.Rules[1], doc.Route.Rules[2], doc.Route.Rules[3]
		if r0["port"] != float64(53) || r0["action"] != "hijack-dns" {
			t.Fatalf("%s route.rules[0] = %+v, want port=53 hijack-dns", label, r0)
		}
		if r1["port"] != float64(853) || r1["action"] != "reject" || r1["no_drop"] != true {
			t.Fatalf("%s route.rules[1] = %+v, want port=853 reject no_drop=true", label, r1)
		}
		if r2["action"] != "sniff" {
			t.Fatalf("%s route.rules[2] = %+v, want action=sniff", label, r2)
		}
		if r3["protocol"] != "dns" || r3["action"] != "hijack-dns" {
			t.Fatalf("%s route.rules[3] = %+v, want protocol=dns hijack-dns", label, r3)
		}
	}

	// 4. Explain verification across all 12 critical platform domains against real .srs rule-sets.
	cases := []struct {
		domain     string
		wantTarget string
		wantSource string
	}{
		{domain: "x.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "twitter.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "api.x.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "pbs.twimg.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "www.youtube.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "googlevideo.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "www.google.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "github.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "chatgpt.com", wantTarget: "ai", wantSource: "route#2"},
		{domain: "claude.ai", wantTarget: "ai", wantSource: "route#2"},
		{domain: "gemini.google.com", wantTarget: "ai", wantSource: "route#2"},
		{domain: "ai.com", wantTarget: "ai", wantSource: "route#2"},
		{domain: "openai-api.arkoselabs.com", wantTarget: "ai", wantSource: "route#2"},
		{domain: "v0.dev", wantTarget: "ai", wantSource: "route#2"},
		{domain: "alibaba.cdn.steampipe.steamcontent.com", wantTarget: "direct", wantSource: "route#3"},
		{domain: "cdn-ali.content.steamchina.com", wantTarget: "direct", wantSource: "route#3"},
		{domain: "st.dl.pinyuncloud.com", wantTarget: "direct", wantSource: "route#3"},
		{domain: "store.steampowered.com", wantTarget: "proxy", wantSource: "final"},
		{domain: "bilibili.com", wantTarget: "direct", wantSource: "cn-default"},
	}
	for _, tc := range cases {
		got := compiler.Explain(andPlan, compiler.ExplainQuery{Domain: tc.domain})
		if got.Action != "route" || got.EffectiveTarget != tc.wantTarget || got.Source != tc.wantSource {
			t.Errorf("Explain(%s) = %+v, want action=route target=%s source=%s", tc.domain, got, tc.wantTarget, tc.wantSource)
		}
	}
	// Built-in ruleset:ai must also match official Anthropic & OpenAI direct IP CIDRs,
	// and built-in ruleset:ads must block curated domestic AdX & PCDN domains without false positives.
	if gotIP := compiler.Explain(andPlan, compiler.ExplainQuery{IP: "160.79.104.10"}); gotIP.Action != "route" || gotIP.EffectiveTarget != "ai" || gotIP.Source != "route#2" {
		t.Errorf("Explain(Anthropic IP 160.79.104.10) = %+v, want route#2 -> ai", gotIP)
	}
	if gotAd := compiler.Explain(andPlan, compiler.ExplainQuery{Domain: "api-access.pangolin-sdk-toutiao2.com"}); gotAd.Action != "reject" || gotAd.Source != "route#1" {
		t.Errorf("Explain(Pangolin Ad SDK) = %+v, want route#1 -> reject", gotAd)
	}
	if gotPCDN := compiler.Explain(andPlan, compiler.ExplainQuery{Domain: "apd-pcdnwxnat.teg.tencent-cloud.net"}); gotPCDN.Action != "reject" || gotPCDN.Source != "route#1" {
		t.Errorf("Explain(PCDN domain) = %+v, want route#1 -> reject", gotPCDN)
	}
	if gotSafeJD := compiler.Explain(andPlan, compiler.ExplainQuery{Domain: "mapi.m.jd.com"}); gotSafeJD.Action == "reject" {
		t.Errorf("Explain(mapi.m.jd.com) must NEVER be false-positive blocked by ruleset:ads: %+v", gotSafeJD)
	}
}

func TestRouteExcludeExemptionAndWhiteBoxInspectRoute(t *testing.T) {
	ctx := context.Background()
	assetsDir := repoResourcesDir(t)

	gcpCache := mustParseNodes(t, "gcp", "GCP", "hy2://password@203.0.113.10:443?sni=example.com#GCP-Hy2")
	usCache := mustParseNodes(t, "us", "US", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@198.51.100.20:8388#US-Res-01")

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "gcp", Name: "GCP", URL: "https://sub1.example.com/s"},
			{ID: "us", Name: "US", URL: "https://sub2.example.com/s"},
		},
		Outbounds: []config.OutboundGroupConfig{
			{ID: "ai", Name: "AI 服务", Type: config.OutboundTypeAuto, Providers: []string{"us"}},
		},
		Routes: []config.RouteRuleConfig{
			{
				Match:   config.MatchList{"ruleset:ads"},
				Exclude: config.MatchList{"domain:addata.jd.com"},
				To:      "block",
			},
			{
				Match:   config.MatchList{"ruleset:ai", "suffix:my-private-llm.io"},
				Exclude: config.MatchList{"domain:client-api.arkoselabs.com"},
				To:      "ai",
			},
			{
				Match: config.MatchList{"ruleset:steam-cn"},
				To:    "direct",
			},
		},
	}

	local := config.DefaultLocalConfig(27898)
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Providers:           map[string]*sub.ProviderCache{"gcp": gcpCache, "us": usCache},
		Platform:            compiler.PlatformAndroid,
		AssetsDir:           assetsDir,
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile with route Exclude failed: %v", err)
	}

	// 1. sing-box engine must parse & initialize logical AND + invert rules in both route.rules and dns.rules!
	boxInst, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed with route Exclude: %v\nJSON:\n%s", err, string(plan.RawJSON))
	}
	_ = boxInst.Close()

	// 2. Exempted domains must skip the route, while non-exempted siblings still match!
	if gotExAd := compiler.Explain(plan, compiler.ExplainQuery{Domain: "addata.jd.com"}); gotExAd.Action == "reject" {
		t.Fatalf("exempted addata.jd.com should NOT be rejected by route#1: %+v", gotExAd)
	}
	if gotOtherAd := compiler.Explain(plan, compiler.ExplainQuery{Domain: "dsp-x.jd.com"}); gotOtherAd.Action != "reject" || gotOtherAd.Source != "route#1" {
		t.Fatalf("non-exempted dsp-x.jd.com must still be rejected by route#1: %+v", gotOtherAd)
	}
	if gotExAI := compiler.Explain(plan, compiler.ExplainQuery{Domain: "client-api.arkoselabs.com"}); gotExAI.EffectiveTarget == "ai" {
		t.Fatalf("exempted client-api.arkoselabs.com should fall through to proxy instead of ai: %+v", gotExAI)
	}
	if gotSiblingAI := compiler.Explain(plan, compiler.ExplainQuery{Domain: "openai-api.arkoselabs.com"}); gotSiblingAI.EffectiveTarget != "ai" {
		t.Fatalf("sibling openai-api.arkoselabs.com must still hit ai: %+v", gotSiblingAI)
	}
	if gotAddedAI := compiler.Explain(plan, compiler.ExplainQuery{Domain: "chat.my-private-llm.io"}); gotAddedAI.EffectiveTarget != "ai" {
		t.Fatalf("added suffix:my-private-llm.io must hit ai: %+v", gotAddedAI)
	}

	// 3. White-box InspectRoute unpacks .srs + inline supplements + user added/excluded + live probe verdicts!
	aiView, err := compiler.InspectRoute(plan, 1, "", 50)
	if err != nil {
		t.Fatalf("InspectRoute(ai) error: %v", err)
	}
	if aiView.BuiltinTotal < 200 || len(aiView.Sources) < 4 {
		t.Fatalf("expected unpacked AI .srs + supplements (>=200 rules, >=4 sources), got total=%d sources=%+v", aiView.BuiltinTotal, aiView.Sources)
	}
	if len(aiView.AddedRules) != 1 || aiView.AddedRules[0] != "suffix:my-private-llm.io" {
		t.Fatalf("unexpected AddedRules: %+v", aiView.AddedRules)
	}
	if len(aiView.ExcludedRules) != 1 || aiView.ExcludedRules[0] != "domain:client-api.arkoselabs.com" {
		t.Fatalf("unexpected ExcludedRules: %+v", aiView.ExcludedRules)
	}

	// Probe matched inside binary .srs -> reports exact unpacked token!
	matchedProbe, err := compiler.InspectRoute(plan, 1, "api.openai.com", 30)
	if err != nil || matchedProbe.Probe == nil || matchedProbe.Probe.Status != "matched" || !strings.Contains(matchedProbe.Probe.MatchedToken, "openai") {
		t.Fatalf("expected matched probe for api.openai.com, got %+v (err=%v)", matchedProbe.Probe, err)
	}

	// Probe exempted domain -> reports excluded!
	excludedProbe, err := compiler.InspectRoute(plan, 1, "client-api.arkoselabs.com", 30)
	if err != nil || excludedProbe.Probe == nil || excludedProbe.Probe.Status != "excluded" {
		t.Fatalf("expected excluded probe for client-api.arkoselabs.com, got %+v (err=%v)", excludedProbe.Probe, err)
	}

	// Probe unmatched new domain -> suggests canonical suffix:new-ai.org!
	unmatchedProbe, err := compiler.InspectRoute(plan, 1, "new-ai.org", 30)
	if err != nil || unmatchedProbe.Probe == nil || unmatchedProbe.Probe.Status != "unmatched" || unmatchedProbe.Probe.SuggestedToken != "suffix:new-ai.org" {
		t.Fatalf("expected unmatched probe suggesting suffix:new-ai.org, got %+v (err=%v)", unmatchedProbe.Probe, err)
	}
}

func TestCompileProviderProxyServerNameserverAndDetourResolverStrip(t *testing.T) {
	ctx := context.Background()

	psnsCache := mustParseNodes(t, "yaoyao", "瑶瑶", strings.Join([]string{
		"anytls://pw@hk01.edge.example.com:27002?sni=inner.example.com#🇭🇰 香港 01",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@198.51.100.55:8388#🇺🇸 美国直连IP",
	}, "\n"))
	psnsCache.ProxyServerNameservers = []string{
		"https://dns-auth.example.com:8446/dns-query/secret-sub-token",
	}

	otherCache := mustParseNodes(t, "tag", "TAG", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@jp.tag.example.com:8388#🇯🇵 东京 01")

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "yaoyao", Name: "瑶瑶领先", Badge: "瑶瑶", URL: "https://sub1.example.com/s"},
			{ID: "tag", Name: "TAG", Badge: "TAG", URL: "https://sub2.example.com/s"},
		},
		Outbounds: []config.OutboundGroupConfig{
			{
				ID:   "chain-hk",
				Name: "链式香港落地",
				Type: config.OutboundTypeDetour,
				Node: "yaoyao:🇭🇰 香港 01",
				Via:  "auto",
			},
		},
	}

	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               config.DefaultLocalConfig(27895),
		Providers:           map[string]*sub.ProviderCache{"yaoyao": psnsCache, "tag": otherCache},
		Platform:            compiler.PlatformWindows,
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile with ProxyServerNameservers failed: %v", err)
	}

	var doc struct {
		DNS struct {
			Servers []map[string]any `json:"servers"`
		} `json:"dns"`
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal RawJSON: %v", err)
	}

	const wantPSNSTag = "dns-psns-yaoyao"
	var psnsSrv map[string]any
	for _, srv := range doc.DNS.Servers {
		if srv["tag"] == wantPSNSTag {
			psnsSrv = srv
			break
		}
	}
	if psnsSrv == nil {
		t.Fatalf("missing %s in dns.servers: %+v", wantPSNSTag, doc.DNS.Servers)
	}
	if psnsSrv["type"] != "https" ||
		psnsSrv["server"] != "dns-auth.example.com" ||
		psnsSrv["server_port"] != float64(8446) ||
		psnsSrv["path"] != "/dns-query/secret-sub-token" ||
		psnsSrv["domain_resolver"] != compiler.DirectDNSTag {
		t.Fatalf("unexpected %s server config: %+v", wantPSNSTag, psnsSrv)
	}

	byTag := make(map[string]map[string]any, len(doc.Outbounds))
	for _, ob := range doc.Outbounds {
		if tag, _ := ob["tag"].(string); tag != "" {
			byTag[tag] = ob
		}
	}

	// Domain-addressed node from yaoyao gets domain_resolver = dns-psns-yaoyao.
	if got := byTag["yaoyao:🇭🇰 香港 01"]["domain_resolver"]; got != wantPSNSTag {
		t.Fatalf("yaoyao domain node domain_resolver = %v, want %s", got, wantPSNSTag)
	}
	// IP-literal node from yaoyao does NOT get domain_resolver.
	if got := byTag["yaoyao:🇺🇸 美国直连IP"]["domain_resolver"]; got != nil {
		t.Fatalf("yaoyao IP-literal node should omit domain_resolver, got %v", got)
	}
	// Node from another provider does NOT get yaoyao's domain_resolver.
	if got := byTag["tag:🇯🇵 东京 01"]["domain_resolver"]; got != nil {
		t.Fatalf("other provider node unexpectedly got domain_resolver = %v", got)
	}
	// Detour clone ("chain-hk" via "auto") MUST strip local dns-psns-* so landing hostname resolves over tunnel!
	if got := byTag["chain-hk"]["domain_resolver"]; got != nil {
		t.Fatalf("detour outbound must strip local dns-psns resolver, got %v", got)
	}

	instance, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed on PSNS compiled plan: %v", err)
	}
	_ = instance.Close()
}

func TestAndroidTUNGooglePlaySplitBrainHTTPProxyAndAnyTLSUDPReject(t *testing.T) {
	ctx := context.Background()
	assetsDir := repoResourcesDir(t)

	anytlsNoUDPYAML := `
proxies:
  - name: "🇺🇸 美国 AnyTLS 01"
    type: anytls
    server: us01.anytls.example.com
    port: 443
    password: secret
    sni: us01.anytls.example.com
    udp: false
`
	parsed, err := sub.ParseSubscription(ctx, []byte(anytlsNoUDPYAML), "main", "主力")
	if err != nil {
		t.Fatalf("ParseSubscription(anytls udp:false): %v", err)
	}
	if len(parsed.Nodes) != 1 || !parsed.Nodes[0].UDPDisabled {
		t.Fatalf("expected 1 node with UDPDisabled=true, got %+v", parsed.Nodes)
	}

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "main", Name: "主力", URL: "https://sub.example.com/clash"},
		},
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"ruleset:ads"}, To: "block"},
		},
	}
	local := config.DefaultLocalConfig(17890)
	local.TakeoverEnabled = true
	local.TakeoverMethod = config.TakeoverTUN

	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:     cfg,
		Local:      local,
		Providers:  map[string]*sub.ProviderCache{"main": {ProviderID: "main", Nodes: parsed.Nodes}},
		Platform:   compiler.PlatformAndroid,
		AssetsDir:  assetsDir,
		AndroidTUN: true,
		ListenAddr: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Compile AndroidTUN failed: %v", err)
	}

	// 1. China-ROM GMS Google Play domains (services.googleapis.cn / www.gstatic.cn) must NOT
	// be hijacked by built-in geosite-cn -> direct when user has default vane.yaml, while
	// genuine domestic CN domains (connect.rom.miui.com) still route direct.
	for _, gDomain := range []string{
		"services.googleapis.cn",
		"googleapis.cn",
		"www.gstatic.cn",
		"play-fe.googleapis.com",
		"r1---sn-ab5sznlk.xn--ngstr-lra8j.com",
	} {
		got := compiler.Explain(plan, compiler.ExplainQuery{Domain: gDomain, App: "com.android.vending"})
		if got.EffectiveTarget != "proxy" {
			t.Fatalf("Explain(%s) effectiveTarget = %q (source=%s), want \"proxy\"", gDomain, got.EffectiveTarget, got.Source)
		}
	}
	if miui := compiler.Explain(plan, compiler.ExplainQuery{Domain: "connect.rom.miui.com"}); miui.EffectiveTarget != "direct" {
		t.Fatalf("Explain(connect.rom.miui.com) effectiveTarget = %q, want \"direct\"", miui.EffectiveTarget)
	}

	// User-explicit route for googleapis.cn -> direct must still win over built-in Google Play CN protection.
	cfgOverride := &config.Config{
		Providers: cfg.Providers,
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"suffix:googleapis.cn"}, To: "direct"},
		},
	}
	planOverride, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:     cfgOverride,
		Local:      local,
		Providers:  map[string]*sub.ProviderCache{"main": {ProviderID: "main", Nodes: parsed.Nodes}},
		Platform:   compiler.PlatformAndroid,
		AssetsDir:  assetsDir,
		AndroidTUN: true,
		ListenAddr: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Compile override failed: %v", err)
	}
	if ov := compiler.Explain(planOverride, compiler.ExplainQuery{Domain: "services.googleapis.cn"}); ov.EffectiveTarget != "direct" || ov.Source != "route#1" {
		t.Fatalf("explicit user route for googleapis.cn must win, got %+v", ov)
	}

	// 2. Android tun-in must attach platform.http_proxy pointing to 127.0.0.1:17890 so Android
	// ConnectivityManager / Cronet (Google Play Store) uses local TCP HTTP CONNECT, and pure
	// udp:false pools must emit fast QUIC UDP:443 reject before final.
	var doc struct {
		Inbounds []map[string]any `json:"inbounds"`
		Route    struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal RawJSON: %v", err)
	}
	var tunIn map[string]any
	for _, ib := range doc.Inbounds {
		if ib["tag"] == "tun-in" {
			tunIn = ib
			break
		}
	}
	if tunIn == nil {
		t.Fatal("missing tun-in inbound")
	}
	plat, _ := tunIn["platform"].(map[string]any)
	hp, _ := plat["http_proxy"].(map[string]any)
	if hp == nil || hp["enabled"] != true || hp["server"] != "127.0.0.1" || hp["server_port"] != float64(17890) {
		t.Fatalf("expected tun-in.platform.http_proxy enabled on 127.0.0.1:17890, got %+v", tunIn["platform"])
	}

	foundQUICReject := false
	for _, r := range doc.Route.Rules {
		if r["network"] == "udp" && r["port"] == float64(443) && r["action"] == "reject" {
			foundQUICReject = true
			break
		}
	}
	if !foundQUICReject {
		t.Fatalf("expected fast QUIC UDP:443 reject rule when all pool nodes have udp:false, rules=%+v", doc.Route.Rules)
	}

	instance, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed on AndroidTUN plan: %v", err)
	}
	_ = instance.Close()
}

func TestCompileClashDialerProxyChainsFailClosed(t *testing.T) {
	ctx := context.Background()
	proxyYAML := func(name, server, authUser, dialer string) string {
		block := fmt.Sprintf(`  - name: %q
    type: http
    server: %s
    port: 8080
    username: %s
    password: pass
`, name, server, authUser)
		if dialer != "" {
			block += fmt.Sprintf("    dialer-proxy: %q\n", dialer)
		}
		return block
	}

	mainYAML := "proxies:\n" +
		// Intentionally put dependents before their targets to exercise forward references.
		proxyYAML("ISP-A", "198.51.100.10", "isp-a", "VPS-A") +
		proxyYAML("VPS-A", "203.0.113.10", "vps-a", "") +
		proxyYAML("VPS-B", "203.0.113.11", "vps-b", "") +
		proxyYAML("ISP-B", "198.51.100.11", "isp-b", "VPS-B") +
		proxyYAML("Exit-Multi", "198.51.100.12", "exit-multi", "Mid-C") +
		proxyYAML("Mid-C", "203.0.113.12", "mid-c", "VPS-A") +
		proxyYAML("Missing-Target", "198.51.100.13", "missing", "Ghost") +
		proxyYAML("Depends-Missing", "198.51.100.14", "dep-missing", "Missing-Target") +
		proxyYAML("Self-Loop", "198.51.100.15", "self", "Self-Loop") +
		proxyYAML("Cycle-A", "198.51.100.16", "cycle-a", "Cycle-B") +
		proxyYAML("Cycle-B", "198.51.100.17", "cycle-b", "Cycle-A") +
		proxyYAML("Depends-Cycle", "198.51.100.18", "dep-cycle", "Cycle-A")
	backupYAML := "proxies:\n" +
		proxyYAML("VPS-A", "203.0.113.40", "backup-vps-a", "") +
		proxyYAML("ISP-Backup", "198.51.100.40", "backup-isp", "VPS-A")

	mainCache := mustParseNodes(t, "main", "主力", mainYAML)
	backupCache := mustParseNodes(t, "backup", "备用", backupYAML)
	if len(mainCache.Nodes) != 12 || len(backupCache.Nodes) != 2 {
		t.Fatalf("unexpected parsed cache sizes main=%d backup=%d", len(mainCache.Nodes), len(backupCache.Nodes))
	}

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "main", Name: "主力", Badge: "主力", URL: "https://main.example/sub"},
			{ID: "backup", Name: "备用", Badge: "备用", URL: "https://backup.example/sub"},
		},
	}
	local := config.DefaultLocalConfig(0)
	local.MixedPort = 27891
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Providers:           map[string]*sub.ProviderCache{"main": mainCache, "backup": backupCache},
		Platform:            compiler.PlatformWindows,
		AssetsDir:           repoResourcesDir(t),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	validNames := map[string]string{
		"main:ISP-A":        "main:VPS-A",
		"main:VPS-A":        "",
		"main:VPS-B":        "",
		"main:ISP-B":        "main:VPS-B",
		"main:Exit-Multi":   "main:Mid-C",
		"main:Mid-C":        "main:VPS-A",
		"backup:VPS-A":      "",
		"backup:ISP-Backup": "backup:VPS-A",
	}
	if len(plan.Nodes) != len(validNames) {
		t.Fatalf("expected %d valid nodes, got %d: %+v", len(validNames), len(plan.Nodes), plan.Nodes)
	}
	tagByID := make(map[string]string, len(plan.Nodes))
	for _, node := range plan.Nodes {
		tagByID[node.ID] = node.Tag
		if _, ok := validNames[node.ID]; !ok {
			t.Errorf("invalid or cross-provider node unexpectedly entered active pool: %+v", node)
		}
	}
	invalid := []string{
		"Missing-Target", "Depends-Missing", "Self-Loop", "Cycle-A", "Cycle-B", "Depends-Cycle",
	}
	for _, name := range invalid {
		if _, ok := tagByID["main:"+name]; ok {
			t.Errorf("invalid dialer-proxy node %q must not enter the active pool or auto group", name)
		}
	}
	warnings := strings.Join(plan.Warnings, "\n")
	for _, want := range []string{
		`node "Missing-Target" skipped: dialer-proxy target "Ghost" not found in the same provider`,
		`node "Depends-Missing" skipped: dialer-proxy target "Missing-Target" was skipped`,
		`node "Self-Loop" skipped: self-loop on dialer-proxy "Self-Loop"`,
		`node "Cycle-A" skipped: circular dialer-proxy chain`,
		`node "Cycle-B" skipped: circular dialer-proxy chain`,
		`node "Depends-Cycle" skipped: circular dialer-proxy chain`,
	} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing warning %q in:\n%s", want, warnings)
		}
	}

	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal compiled raw JSON: %v", err)
	}
	outbounds := make(map[string]map[string]any, len(doc.Outbounds))
	for _, ob := range doc.Outbounds {
		tag, _ := ob["tag"].(string)
		outbounds[tag] = ob
	}
	for name, wantViaName := range validNames {
		tag := tagByID[name]
		if tag == "" {
			t.Fatalf("missing active node for %q", name)
		}
		ob, ok := outbounds[tag]
		if !ok {
			t.Fatalf("compiled outbound for %q (tag %q) not found", name, tag)
		}
		if wantViaName == "" {
			if _, exists := ob["detour"]; exists {
				t.Errorf("root node %q unexpectedly has detour: %+v", name, ob)
			}
			continue
		}
		viaTag := tagByID[wantViaName]
		if viaTag == "" {
			t.Fatalf("missing target node for %q -> %q", name, wantViaName)
		}
		if ob["detour"] != viaTag {
			t.Errorf("node %q detour = %v, want %q", name, ob["detour"], viaTag)
		}
	}
	// Both providers own a node named VPS-A. Backup's chain must bind to the
	// backup node's final tag, never to main's identically named node.
	backupRootTag := tagByID["backup:VPS-A"]
	backupISPTag := tagByID["backup:ISP-Backup"]
	if backupRootTag == "" || backupISPTag == "" {
		t.Fatalf("backup tags not found: root=%q isp=%q", backupRootTag, backupISPTag)
	}
	if backupISPTag == tagByID["main:VPS-A"] || backupRootTag == tagByID["main:VPS-A"] {
		t.Errorf("backup tags collided with main: backup root=%q backup isp=%q main root=%q", backupRootTag, backupISPTag, tagByID["main:VPS-A"])
	}
	if got := outbounds[backupISPTag]["detour"]; got != backupRootTag {
		t.Errorf("backup chain detour = %v, want backup root %q (must not bind to main)", got, backupRootTag)
	}
	if got := outbounds[backupRootTag]["detour"]; got != nil {
		t.Errorf("backup root unexpectedly chained: %v", got)
	}

	// The built-in auto group must advertise only nodes that survived validation.
	foundAuto := false
	for _, group := range plan.Groups {
		if group.ID != "auto" {
			continue
		}
		foundAuto = true
		if len(group.Members) != len(validNames) {
			t.Errorf("auto group members = %d, want %d: %v", len(group.Members), len(validNames), group.Members)
		}
	}
	if !foundAuto {
		t.Fatal("built-in auto group missing")
	}

	instance, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox rejected compiled dialer-proxy chains: %v\n%s", err, plan.RawJSON)
	}
	_ = instance.Close()
}
