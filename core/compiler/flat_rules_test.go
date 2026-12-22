package compiler_test

import (
	"context"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sub"
)

func TestOrderedRuleTableEachRowOwnsTargetAndPriority(t *testing.T) {
	assets := repoResourcesDir(t)
	cfg := &config.Config{
		ExplicitRouting: true,
		Providers:       []config.ProviderConfig{{ID: "p1", Name: "P1", URL: "https://sub.example.test/s"}},
		Rules: []config.IndividualRuleConfig{
			{Value: "suffix:blocked.example", To: "block"},
			{Value: "suffix:direct.example", To: "direct"},
			{Value: "regex:^ads?[0-9]+\\.regex\\.example$", To: "block"},
			{Value: "suffix:blocked.example", To: "direct"}, // later duplicate is shadowed by row 0
			{Value: "suffix:proxy-override.example", To: "proxy"},
			{Value: "suffix:disabled.example", To: "block", Disabled: true},
		},
	}
	local := config.DefaultLocalConfig(18023)
	cache := mustParseNodes(t, "p1", "P1", "ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@198.51.100.20:8388#US-01")
	plan, err := compiler.Compile(context.Background(), compiler.CompileInput{
		Config: cfg, Local: local, Providers: map[string]*sub.ProviderCache{"p1": cache},
		Platform: compiler.PlatformWindows, AssetsDir: assets, DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile flat rules: %v", err)
	}
	if !plan.FlatRules || plan.RuleCount != 6 || len(plan.RuleTargets) != 3 {
		t.Fatalf("flat summary wrong: flat=%v total=%d targets=%+v", plan.FlatRules, plan.RuleCount, plan.RuleTargets)
	}
	// Adjacent same-target rows are coalesced only inside the compiler.
	if len(plan.Routes) != 5 {
		t.Fatalf("expected 5 internal coalesced matchers for alternating targets, got %d", len(plan.Routes))
	}
	cases := []struct {
		domain string
		target string
		source string
		action string
	}{
		{"api.blocked.example", "block", "rule#1", "reject"},
		{"x.direct.example", "direct", "rule#2", "route"},
		{"ad42.regex.example", "block", "rule#3", "reject"},
		{"x.proxy-override.example", "proxy", "rule#5", "route"},
		{"x.disabled.example", "proxy", "final", "route"},
		{"unmatched.example", "proxy", "final", "route"},
	}
	for _, tc := range cases {
		got := compiler.Explain(plan, compiler.ExplainQuery{Domain: tc.domain})
		if got.Source != tc.source || got.EffectiveTarget != tc.target || got.Action != tc.action {
			t.Errorf("Explain(%s) = source=%q target=%q action=%q, want %q/%q/%q", tc.domain, got.Source, got.EffectiveTarget, got.Action, tc.source, tc.target, tc.action)
		}
	}
}
