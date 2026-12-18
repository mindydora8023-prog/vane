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

type failClosedDoc struct {
	Outbounds []map[string]any `json:"outbounds"`
	DNS       struct {
		Servers []map[string]any `json:"servers"`
		Rules   []map[string]any `json:"rules"`
		Final   string           `json:"final"`
	} `json:"dns"`
	Route struct {
		Rules []map[string]any `json:"rules"`
		Final string           `json:"final"`
	} `json:"route"`
}

func decodeFailClosedDoc(t *testing.T, plan *compiler.CompilePlan) failClosedDoc {
	t.Helper()
	var doc failClosedDoc
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal RawJSON: %v\n%s", err, string(plan.RawJSON))
	}
	return doc
}

func jsonStringSlice(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func hasWildcardRejectLast(rules []map[string]any) bool {
	if len(rules) == 0 {
		return false
	}
	last := rules[len(rules)-1]
	return len(last) == 1 && last["action"] == "reject"
}

func findRuleIndex(rules []map[string]any, match func(map[string]any) bool) int {
	for i, rule := range rules {
		if match(rule) {
			return i
		}
	}
	return -1
}

func findLastRuleIndexBefore(rules []map[string]any, end int, match func(map[string]any) bool) int {
	if end > len(rules) {
		end = len(rules)
	}
	for i := end - 1; i >= 0; i-- {
		if match(rules[i]) {
			return i
		}
	}
	return -1
}

func TestProxyFailClosedNonEmptyPoolExcludesDirectMainAndKeepsRoutes(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{
		ExplicitRouting: true,
		// A synced or device-local direct preference must never re-enable
		// direct as a member/selection of the proxy selector under fail-closed.
		MainOutbound: "direct",
		Nodes: []config.InlineNodeConfig{
			{ID: "self-us", Name: "US Self", URI: "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@3.3.3.3:8388#US-Self"},
		},
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"domain:direct.example.com"}, To: "direct"},
			{Match: config.MatchList{"domain:proxy.example.com"}, To: "proxy"},
		},
	}
	local := config.DefaultLocalConfig(27894)
	local.MainOutbound = "direct"
	local.Selected = map[string]string{"proxy": "direct"}

	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Platform:            compiler.PlatformWindows,
		AssetsDir:           repoResourcesDir(t),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile strict non-empty pool failed: %v", err)
	}
	if !plan.ProxyFailClosed || plan.MainOutbound != "proxy" {
		t.Fatalf("plan = failClosed:%v main:%q, want true/proxy", plan.ProxyFailClosed, plan.MainOutbound)
	}
	var proxyGroup *compiler.GroupView
	for i := range plan.Groups {
		if plan.Groups[i].ID == "proxy" {
			proxyGroup = &plan.Groups[i]
			break
		}
	}
	if proxyGroup == nil {
		t.Fatal("proxy selector missing")
	}
	for _, member := range proxyGroup.Members {
		if strings.EqualFold(member, "direct") {
			t.Fatalf("proxy selector still exposes direct member under fail-closed: %v", proxyGroup.Members)
		}
	}
	if proxyGroup.Selected == "direct" || plan.Selections["proxy"] == "direct" || plan.Selections["proxy"] == "" {
		t.Fatalf("proxy selection = group:%q plan:%q, must be a real proxy member", proxyGroup.Selected, plan.Selections["proxy"])
	}

	doc := decodeFailClosedDoc(t, plan)
	var rawProxy map[string]any
	for _, ob := range doc.Outbounds {
		if ob["tag"] == "proxy" {
			rawProxy = ob
			break
		}
	}
	if rawProxy == nil {
		t.Fatal("raw proxy outbound missing")
	}
	for _, member := range jsonStringSlice(rawProxy["outbounds"]) {
		if member == "direct" {
			t.Fatalf("raw proxy selector includes direct: %v", rawProxy["outbounds"])
		}
	}

	if plan.Routes[0].Action != "route" || plan.Routes[0].EffectiveTarget != "direct" {
		t.Fatalf("explicit direct route changed: %+v", plan.Routes[0])
	}
	if plan.Routes[1].Action != "route" || plan.Routes[1].EffectiveTarget != "proxy" || plan.Routes[1].Degraded {
		t.Fatalf("proxy route degraded unexpectedly: %+v", plan.Routes[1])
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "direct.example.com"}); got.Action != "route" || got.EffectiveTarget != "direct" {
		t.Fatalf("Explain(direct.example.com) = %+v, want direct", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "proxy.example.com"}); got.Action != "route" || got.EffectiveTarget != "proxy" || got.SelectedNode == "direct" {
		t.Fatalf("Explain(proxy.example.com) = %+v, want proxy chain not direct", got)
	}
	for _, entry := range []string{"direct", "block", "reject"} {
		for _, member := range jsonStringSlice(rawProxy["outbounds"]) {
			if member == entry {
				t.Fatalf("raw proxy selector includes non-proxy member %q: %v", entry, rawProxy["outbounds"])
			}
		}
	}
}

func TestProxyFailClosedEmptyPoolRejectsOnlyProxyIntent(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{
		ExplicitRouting: true,
		Routes: []config.RouteRuleConfig{
			{Match: config.MatchList{"domain:direct.example.com"}, To: "direct"},
			{Match: config.MatchList{"domain:proxy.example.com"}, To: "proxy"},
			{Match: config.MatchList{"domain:missing.example.com"}, To: "removed-group"},
			{Match: config.MatchList{"domain:block.example.com"}, To: "block"},
		},
	}
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               config.DefaultLocalConfig(27895),
		Platform:            compiler.PlatformWindows,
		AssetsDir:           t.TempDir(),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile strict empty pool failed: %v", err)
	}
	if !plan.ProxyFailClosed || plan.MainOutbound != "block" || len(plan.Groups) != 0 {
		t.Fatalf("strict empty plan = failClosed:%v main:%q groups:%d, want true/block/0", plan.ProxyFailClosed, plan.MainOutbound, len(plan.Groups))
	}
	if len(plan.Warnings) == 0 || !strings.Contains(strings.Join(plan.Warnings, "\n"), "proxy_fail_closed") {
		t.Fatalf("expected fail-closed warning, got %v", plan.Warnings)
	}
	wantRoutes := []struct {
		action    string
		effective string
		degraded  bool
	}{
		{"route", "direct", false},
		{"reject", "block", true},
		{"reject", "block", true},
		{"reject", "block", false},
	}
	for i, want := range wantRoutes {
		rv := plan.Routes[i]
		if rv.Action != want.action || rv.EffectiveTarget != want.effective || rv.Degraded != want.degraded {
			t.Errorf("route[%d] = %+v, want action=%s effective=%s degraded=%v", i, rv, want.action, want.effective, want.degraded)
		}
	}

	doc := decodeFailClosedDoc(t, plan)
	if !hasWildcardRejectLast(doc.Route.Rules) {
		t.Fatalf("route.rules must end with wildcard reject, got last=%v", doc.Route.Rules[len(doc.Route.Rules)-1])
	}
	if !hasWildcardRejectLast(doc.DNS.Rules) {
		t.Fatalf("dns.rules must end with wildcard reject, got last=%v", doc.DNS.Rules[len(doc.DNS.Rules)-1])
	}
	if doc.Route.Final != "direct" || doc.DNS.Final != "dns-direct" {
		t.Fatalf("placeholder finals = route:%q dns:%q, want direct/dns-direct before catch-all reject", doc.Route.Final, doc.DNS.Final)
	}
	for _, server := range doc.DNS.Servers {
		if server["tag"] == compiler.RemoteDNSTag {
			t.Fatalf("strict empty pool must not emit dns-remote without a proxy detour: %v", server)
		}
	}
	lastRoute := len(doc.Route.Rules) - 1
	lastDNS := len(doc.DNS.Rules) - 1
	routeDirect := findRuleIndex(doc.Route.Rules, func(r map[string]any) bool {
		return r["action"] == "route" && r["outbound"] == "direct" && strings.Contains(strings.Join(jsonStringSlice(r["domain"]), ","), "direct.example.com")
	})
	if routeDirect < 0 || routeDirect >= lastRoute {
		t.Fatalf("explicit direct route must precede catch-all reject: direct=%d last=%d", routeDirect, lastRoute)
	}
	dnsDirect := findRuleIndex(doc.DNS.Rules, func(r map[string]any) bool {
		return r["action"] == "route" && r["server"] == compiler.DirectDNSTag && strings.Contains(strings.Join(jsonStringSlice(r["domain"]), ","), "direct.example.com")
	})
	if dnsDirect < 0 || dnsDirect >= lastDNS {
		t.Fatalf("explicit direct DNS rule must precede catch-all reject: direct=%d last=%d", dnsDirect, lastDNS)
	}
	if idx := findRuleIndex(doc.Route.Rules, func(r map[string]any) bool {
		return r["action"] == "reject" && strings.Contains(strings.Join(jsonStringSlice(r["domain"]), ","), "proxy.example.com")
	}); idx < 0 || idx >= lastRoute {
		t.Fatalf("proxy route must compile to reject before catch-all: idx=%d", idx)
	}
	if idx := findRuleIndex(doc.DNS.Rules, func(r map[string]any) bool {
		return r["action"] == "reject" && strings.Contains(strings.Join(jsonStringSlice(r["domain"]), ","), "proxy.example.com")
	}); idx < 0 || idx >= lastDNS {
		t.Fatalf("proxy DNS must compile to reject before catch-all: idx=%d", idx)
	}

	wantExplain := map[string]struct {
		action string
		eff    string
	}{
		"direct.example.com":    {"route", "direct"},
		"proxy.example.com":     {"reject", "block"},
		"missing.example.com":   {"reject", "block"},
		"block.example.com":     {"reject", "block"},
		"unmatched.example.com": {"reject", "block"},
	}
	for domain, want := range wantExplain {
		got := compiler.Explain(plan, compiler.ExplainQuery{Domain: domain})
		if got.Action != want.action || got.EffectiveTarget != want.eff {
			t.Errorf("Explain(%s) = %+v, want action=%s effective=%s", domain, got, want.action, want.eff)
		}
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "proxy.example.com"}); !got.Degraded {
		t.Errorf("proxy rejection must be marked degraded/reasoned: %+v", got)
	}

	boxInst, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox failed on strict empty plan: %v\n%s", err, string(plan.RawJSON))
	}
	if err := boxInst.Start(); err != nil {
		t.Fatalf("engine start failed on strict empty plan: %v", err)
	}
	if err := boxInst.Close(); err != nil {
		t.Fatalf("engine close failed: %v", err)
	}
}

func TestProxyFailClosedEmptyPoolPreservesBuiltinDirectButRejectsBuiltinProxyDomains(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{} // legacy built-in CN/private direct rules (ExplicitRouting=false)
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               config.DefaultLocalConfig(27896),
		Platform:            compiler.PlatformWindows,
		AssetsDir:           repoResourcesDir(t),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile strict empty legacy-policy plan failed: %v", err)
	}
	if !plan.ProxyFailClosed || plan.MainOutbound != "block" {
		t.Fatalf("plan = failClosed:%v main:%q, want true/block", plan.ProxyFailClosed, plan.MainOutbound)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "www.baidu.com"}); got.Action != "route" || got.EffectiveTarget != "direct" || got.Source != "cn-default" {
		t.Fatalf("Explain(www.baidu.com) = %+v, want cn-default direct", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{IP: "192.168.1.1"}); got.Action != "route" || got.EffectiveTarget != "direct" || got.Source != "private" {
		t.Fatalf("Explain(192.168.1.1) = %+v, want private direct", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "github.com"}); got.Action != "reject" || got.EffectiveTarget != "block" {
		t.Fatalf("Explain(github.com) = %+v, want final reject", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "services.googleapis.cn"}); got.Action != "reject" || got.EffectiveTarget != "block" || got.Source != "google-play-cn" {
		t.Fatalf("Explain(services.googleapis.cn) = %+v, want google-play-cn reject", got)
	}

	doc := decodeFailClosedDoc(t, plan)
	lastRoute := len(doc.Route.Rules) - 1
	lastDNS := len(doc.DNS.Rules) - 1
	if !hasWildcardRejectLast(doc.Route.Rules) || !hasWildcardRejectLast(doc.DNS.Rules) {
		t.Fatal("strict empty plan must end both rule lists with wildcard reject")
	}
	routeGoogle := findRuleIndex(doc.Route.Rules, func(r map[string]any) bool {
		return r["action"] == "reject" && strings.Contains(strings.Join(jsonStringSlice(r["domain_suffix"]), ","), "googleapis.cn")
	})
	routeCN := findLastRuleIndexBefore(doc.Route.Rules, lastRoute, func(r map[string]any) bool {
		return r["action"] == "route" && r["outbound"] == "direct" && len(jsonStringSlice(r["rule_set"])) > 0
	})
	if routeGoogle < 0 || routeCN < 0 || !(routeGoogle < routeCN && routeCN < lastRoute) {
		t.Fatalf("route order google-reject(%d) < cn-direct(%d) < catch-all(%d) violated", routeGoogle, routeCN, lastRoute)
	}
	dnsGoogle := findRuleIndex(doc.DNS.Rules, func(r map[string]any) bool {
		return r["action"] == "reject" && strings.Contains(strings.Join(jsonStringSlice(r["domain_suffix"]), ","), "googleapis.cn")
	})
	dnsCN := findLastRuleIndexBefore(doc.DNS.Rules, lastDNS, func(r map[string]any) bool {
		return r["action"] == "route" && r["server"] == compiler.DirectDNSTag && len(jsonStringSlice(r["rule_set"])) > 0
	})
	if dnsGoogle < 0 || dnsCN < 0 || !(dnsGoogle < dnsCN && dnsCN < lastDNS) {
		t.Fatalf("DNS order google-reject(%d) < cn-direct(%d) < catch-all(%d) violated", dnsGoogle, dnsCN, lastDNS)
	}
}

func TestProxyFailClosedEmptyPoolGlobalTUNSkipsGenericFakeIPAndRejects(t *testing.T) {
	ctx := context.Background()
	local := config.DefaultLocalConfig(27897)
	local.Mode = config.ModeGlobal
	local.TakeoverEnabled = true
	local.TakeoverMethod = config.TakeoverTUN
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              &config.Config{},
		Local:               local,
		Platform:            compiler.PlatformWindows,
		AssetsDir:           repoResourcesDir(t),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile strict empty global TUN failed: %v", err)
	}
	if !plan.ProxyFailClosed || !plan.FakeIPEnabled || plan.MainOutbound != "block" {
		t.Fatalf("plan = failClosed:%v fakeIP:%v main:%q, want true/true/block", plan.ProxyFailClosed, plan.FakeIPEnabled, plan.MainOutbound)
	}
	doc := decodeFailClosedDoc(t, plan)
	if !hasWildcardRejectLast(doc.Route.Rules) || !hasWildcardRejectLast(doc.DNS.Rules) {
		t.Fatal("strict empty global TUN must end route/DNS rules with catch-all reject")
	}
	for _, rule := range doc.DNS.Rules {
		if rule["server"] == compiler.FakeIPDNSTag {
			t.Fatalf("generic fake-IP rule must be skipped when proxy is unavailable under fail-closed: %v", rule)
		}
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "unmatched.example.com"}); got.Action != "reject" || got.EffectiveTarget != "block" || got.Source != "mode:global" {
		t.Fatalf("Explain(unmatched global) = %+v, want mode:global reject", got)
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{IP: "192.168.1.1"}); got.Action != "route" || got.EffectiveTarget != "direct" {
		t.Fatalf("Explain(private) = %+v, want direct private rule unaffected", got)
	}
}

func TestProxyFailClosedEmptyPoolDirectModeRemainsDirect(t *testing.T) {
	ctx := context.Background()
	local := config.DefaultLocalConfig(27898)
	local.Mode = config.ModeDirect
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              &config.Config{},
		Local:               local,
		Platform:            compiler.PlatformWindows,
		AssetsDir:           repoResourcesDir(t),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile strict empty direct mode failed: %v", err)
	}
	if plan.MainOutbound != "direct" || plan.Mode != config.ModeDirect {
		t.Fatalf("plan main=%q mode=%q, want direct/direct", plan.MainOutbound, plan.Mode)
	}
	doc := decodeFailClosedDoc(t, plan)
	if hasWildcardRejectLast(doc.Route.Rules) || hasWildcardRejectLast(doc.DNS.Rules) {
		t.Fatal("mode=direct must not install fail-closed catch-all reject rules")
	}
	if got := compiler.Explain(plan, compiler.ExplainQuery{Domain: "anything.example.com"}); got.Action != "route" || got.EffectiveTarget != "direct" {
		t.Fatalf("Explain(anything in mode direct) = %+v, want direct", got)
	}
}
