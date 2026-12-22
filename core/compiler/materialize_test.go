package compiler_test

import (
	"context"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sub"
)

func TestMaterializedRuleSetsBecomeIndependentUserTokens(t *testing.T) {
	assets := repoResourcesDir(t)
	ads, err := compiler.ExpandRulesetSnapshot(assets, "ads")
	if err != nil {
		t.Fatalf("ExpandRulesetSnapshot(ads): %v", err)
	}
	if len(ads) != 1019 {
		t.Fatalf("ads snapshot count = %d, want 1019 (individual tokens including the domain_regex rule)", len(ads))
	}
	if compiler.ContainsRulesetReference(ads) {
		t.Fatal("expanded ads snapshot still contains a ruleset reference")
	}
	hasRegex := false
	for _, tok := range ads {
		if strings.HasPrefix(tok, "regex:") {
			hasRegex = true
		}
	}
	if !hasRegex {
		t.Fatal("ads snapshot dropped domain_regex instead of materializing it as an individual rule")
	}

	mixed := config.MatchList{"suffix:manual.example", "ruleset:ads", "suffix:manual.example"}
	got, err := compiler.MaterializeMatchList(assets, mixed)
	if err != nil {
		t.Fatalf("MaterializeMatchList: %v", err)
	}
	if len(got) != len(ads)+1 || got[0] != "suffix:manual.example" {
		t.Fatalf("manual token and imported snapshot were not flattened into one peer list: len=%d first=%q", len(got), got[0])
	}
	if compiler.ContainsRulesetReference(got) {
		t.Fatal("materialized mixed list still contains ruleset references")
	}
}

func TestMaterializedDirectSnapshotPreservesRoutingAndRegex(t *testing.T) {
	assets := repoResourcesDir(t)
	expand := func(names ...string) config.MatchList {
		t.Helper()
		out, err := compiler.MaterializeMatchList(assets, config.MatchList(names))
		if err != nil {
			t.Fatalf("MaterializeMatchList(%v): %v", names, err)
		}
		return out
	}
	ads := expand("ruleset:ads")
	direct := expand("ruleset:private", "ruleset:steam-cn", "ruleset:cn")
	if len(direct) != 115767 {
		t.Fatalf("direct snapshot count = %d, want 115767 individual rules", len(direct))
	}
	cfg := &config.Config{
		ExplicitRouting: true,
		Providers:       []config.ProviderConfig{{ID: "p1", Name: "P1", URL: "https://sub.example.test/s"}},
		Routes: []config.RouteRuleConfig{
			{Match: ads, To: "block"},
			// Explicit higher-priority individual rules replace the old exclude field.
			{Match: config.MatchList{"suffix:workbuddy.ai", "suffix:codebuddy.ai", "suffix:googleapis.cn", "suffix:gstatic.cn"}, To: "proxy"},
			{Match: direct, To: "direct"},
		},
	}
	local := config.DefaultLocalConfig(18023)
	cache := mustParseNodes(t, "p1", "P1", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@198.51.100.20:8388#US-01")
	plan, err := compiler.Compile(context.Background(), compiler.CompileInput{
		Config: cfg, Local: local, Providers: map[string]*sub.ProviderCache{"p1": cache},
		Platform: compiler.PlatformWindows, AssetsDir: assets, DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile materialized policy: %v", err)
	}
	if len(plan.Routes) != 3 || plan.Routes[0].RuleCount != 1019 || plan.Routes[2].RuleCount != 115767 {
		t.Fatalf("unexpected compiled rule rows: %+v", plan.Routes)
	}
	for i, want := range []int{1019, 4, 115767} {
		if plan.Routes[i].RuleCount != want {
			t.Errorf("routes[%d].RuleCount=%d want %d", i, plan.Routes[i].RuleCount, want)
		}
	}
	cases := []struct {
		domain string
		action string
		target string
	}{
		{"adv.sec.miui.com", "reject", "block"},
		{"speed.coe.ad.us.prod.hosts.ooklaserver.net", "reject", "block"},
		{"www.baidu.com", "route", "direct"},
		{"st.dl.eccdnx.com", "route", "direct"},
		{"router", "route", "direct"}, // from the materialized regex:^[a-z](...)?$ private rule
		{"www.googleapis.cn", "route", "proxy"},
		{"workbuddy.ai", "route", "proxy"},
	}
	for _, tc := range cases {
		got := compiler.Explain(plan, compiler.ExplainQuery{Domain: tc.domain})
		if got.Action != tc.action || got.EffectiveTarget != tc.target {
			t.Errorf("Explain(%s) = action %q target %q source %q, want %q/%q", tc.domain, got.Action, got.EffectiveTarget, got.Source, tc.action, tc.target)
		}
	}
}
