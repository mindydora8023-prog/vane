package config_test

import (
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestIndividualRuleAppendRemoveAndRegexRoundTrip(t *testing.T) {
	raw := []byte(`# user comment stays
explicit_routing: true
providers: []
nodes: []
outbounds: []
routes:
  - match: suffix:first.example
    to: direct
`)
	next, err := config.AppendRouteRules(raw, 0, []string{
		"suffix:first.example", "regex:^ads?[0-9]+\\.example\\.com$", "suffix:second.example",
		"suffix:r1.example", "suffix:r2.example", "suffix:r3.example", "suffix:r4.example", "suffix:r5.example", "suffix:r6.example",
	})
	if err != nil {
		t.Fatalf("AppendRouteRules: %v", err)
	}
	cfg, err := config.ParseAndValidate(next)
	if err != nil {
		t.Fatalf("ParseAndValidate: %v", err)
	}
	got := []string(cfg.Routes[0].Match)
	want := []string{"suffix:first.example", "regex:^ads?[0-9]+\\.example\\.com$", "suffix:second.example", "suffix:r1.example", "suffix:r2.example", "suffix:r3.example", "suffix:r4.example", "suffix:r5.example", "suffix:r6.example"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("match after append = %v, want %v", got, want)
	}
	if !strings.Contains(string(next), "# user comment stays") {
		t.Fatal("comment lost after rule append")
	}
	if strings.Count(string(next), "\n      - ") != 9 {
		t.Fatalf("large-ish individual rule list should use readable block lines:\n%s", next)
	}
	if _, err := config.AppendRouteRules(next, 0, []string{"ruleset:ads"}); err == nil {
		t.Fatal("storage layer accepted a raw ruleset reference instead of individual rules")
	}
	afterRemove, err := config.RemoveRouteRule(next, 0, "regex:^ads?[0-9]+\\.example\\.com$")
	if err != nil {
		t.Fatalf("RemoveRouteRule: %v", err)
	}
	cfg, err = config.ParseAndValidate(afterRemove)
	if err != nil {
		t.Fatalf("parse after remove: %v", err)
	}
	if len(cfg.Routes[0].Match) != 8 || cfg.Routes[0].Match[0] != "suffix:first.example" || cfg.Routes[0].Match[1] != "suffix:second.example" {
		t.Fatalf("unexpected match after removing regex row: %v", cfg.Routes[0].Match)
	}
	if _, err := config.RemoveRouteRule(raw, 0, "suffix:first.example"); err == nil {
		t.Fatal("removing the final rule must fail instead of producing an empty match-all")
	}
}
