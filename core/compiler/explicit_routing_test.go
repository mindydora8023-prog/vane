package compiler_test

import (
	"context"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sub"
)

func compileExplicitTestPlan(t *testing.T, routes []config.RouteRuleConfig) *compiler.CompilePlan {
	t.Helper()
	cache := mustParseNodes(t, "main", "test", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#Node-A")
	cfg := &config.Config{
		ExplicitRouting: true,
		Providers:       []config.ProviderConfig{{ID: "main", URL: "https://example.invalid/sub"}},
		Routes:          routes,
	}
	local := config.DefaultLocalConfig(0)
	local.MixedPort = 27891
	plan, err := compiler.Compile(context.Background(), compiler.CompileInput{
		Config: cfg, Local: local, Providers: map[string]*sub.ProviderCache{"main": cache},
		Platform: compiler.PlatformWindows, AssetsDir: repoResourcesDir(t), DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile explicit plan: %v", err)
	}
	return plan
}

func TestExplicitRoutingStartsWithoutOpinionatedDefaults(t *testing.T) {
	plan := compileExplicitTestPlan(t, nil)
	if len(plan.Routes) != 0 {
		t.Fatalf("explicit empty config exposed hidden routes: %+v", plan.Routes)
	}
	for _, q := range []compiler.ExplainQuery{
		{Domain: "www.baidu.com"}, {Domain: "api.openai.com"}, {Domain: "workbuddy.ai"}, {IP: "192.168.1.1"},
	} {
		got := compiler.Explain(plan, q)
		if got.Source != "final" || got.EffectiveTarget != "proxy" {
			t.Errorf("Explain(%+v) = %s -> %s, want final -> proxy with no installed policies", q, got.Source, got.EffectiveTarget)
		}
	}
}

func TestExplicitRoutingDirectPackCanExcludeWorkBuddyWithoutOverride(t *testing.T) {
	routes := []config.RouteRuleConfig{
		{Match: config.MatchList{"ruleset:private"}, To: "direct"},
		{Match: config.MatchList{"suffix:ads.google.com"}, To: "block"},
		{Match: config.MatchList{"suffix:steamcontent.com"}, To: "direct"},
		{Match: config.MatchList{"suffix:googleapis.cn", "suffix:gstatic.cn"}, To: "proxy"},
		{Match: config.MatchList{"ruleset:cn"}, Exclude: config.MatchList{"suffix:workbuddy.ai", "suffix:codebuddy.ai"}, To: "direct"},
	}
	plan := compileExplicitTestPlan(t, routes)
	cases := []struct {
		domain string
		source string
		target string
	}{
		{"www.baidu.com", "route#5", "direct"},
		{"workbuddy.ai", "final", "proxy"},
		{"codebuddy.ai", "final", "proxy"},
		{"www.googleapis.cn", "route#4", "proxy"},
		{"ads.google.com", "route#2", "block"},
		{"steamcontent.com", "route#3", "direct"},
	}
	for _, tc := range cases {
		got := compiler.Explain(plan, compiler.ExplainQuery{Domain: tc.domain})
		if got.Source != tc.source || got.EffectiveTarget != tc.target {
			t.Errorf("Explain(%s) = %s -> %s, want %s -> %s", tc.domain, got.Source, got.EffectiveTarget, tc.source, tc.target)
		}
	}
}

func TestBlockThenDirectThenDefaultProxyWithAtomicRulesOnly(t *testing.T) {
	raw := []byte(`
explicit_routing: true
providers:
  - id: main
    url: https://example.invalid/sub
routing:
  block:
    - suffix:ads.google.com
  direct:
    - match: ["suffix:baidu.com", "suffix:workbuddy.ai", "suffix:codebuddy.ai"]
      exclude: ["suffix:workbuddy.ai", "suffix:codebuddy.ai"]
`)
	cfg, err := config.ParseAndValidate(raw)
	if err != nil {
		t.Fatalf("ParseAndValidate grouped routing: %v", err)
	}
	if !cfg.ExplicitRouting || cfg.Routing == nil || len(cfg.Routes) != 0 {
		t.Fatalf("unexpected grouped config: %+v", cfg)
	}
	cache := mustParseNodes(t, "main", "test", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#Node-A")
	local := config.DefaultLocalConfig(0)
	local.MixedPort = 27891
	plan, err := compiler.Compile(context.Background(), compiler.CompileInput{
		Config: cfg, Local: local, Providers: map[string]*sub.ProviderCache{"main": cache},
		Platform: compiler.PlatformWindows, AssetsDir: repoResourcesDir(t), DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile grouped plan: %v", err)
	}
	if len(plan.Routes) != 2 {
		t.Fatalf("expected two atomic rules, got %+v", plan.Routes)
	}
	wantGroups := []string{"block", "direct"}
	for i, want := range wantGroups {
		if plan.Routes[i].Group != want {
			t.Errorf("route[%d].Group=%q want %q", i, plan.Routes[i].Group, want)
		}
	}
	cases := []struct{ domain, source, target string }{
		{"ads.google.com", "route#1", "block"},
		{"www.baidu.com", "route#2", "direct"},
		{"workbuddy.ai", "final", "proxy"},
		{"codebuddy.ai", "final", "proxy"},
	}
	for _, tc := range cases {
		got := compiler.Explain(plan, compiler.ExplainQuery{Domain: tc.domain})
		if got.Source != tc.source || got.EffectiveTarget != tc.target {
			t.Errorf("Explain(%s)=%s->%s want %s->%s", tc.domain, got.Source, got.EffectiveTarget, tc.source, tc.target)
		}
	}
}

func TestGroupedRoutingRejectsTemplatesAndProxyRules(t *testing.T) {
	for _, raw := range []string{
		"explicit_routing: true\nrouting:\n  block:\n    - ruleset:ads\n",
		"explicit_routing: true\nrouting:\n  proxy:\n    - suffix:example.com\n",
	} {
		if _, err := config.ParseAndValidate([]byte(raw)); err == nil {
			t.Errorf("expected rejection for %q", raw)
		}
	}
}
