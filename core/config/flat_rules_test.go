package config_test

import (
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestOrderedRuleTableMutationsAndValidation(t *testing.T) {
	raw := []byte(`# my only rule table
explicit_routing: true
providers: []
nodes: []
outbounds: []
rules: []
`)
	rows := []config.IndividualRuleConfig{
		{Value: "suffix:first.example", To: "block"},
		{Value: "suffix:second.example", To: "direct"},
		{Value: "regex:^ad[0-9]+\\.example$", To: "proxy"},
	}
	out, err := config.AppendRules(raw, rows)
	if err != nil {
		t.Fatalf("AppendRules: %v", err)
	}
	cfg, err := config.ParseAndValidate(out)
	if err != nil {
		t.Fatalf("ParseAndValidate: %v", err)
	}
	if len(cfg.Rules) != 3 || cfg.Rules[0].Value != rows[0].Value || cfg.Rules[0].To != "block" || cfg.Rules[2].To != "proxy" {
		t.Fatalf("unexpected rows: %+v", cfg.Rules)
	}
	if !strings.Contains(string(out), "# my only rule table") || !strings.Contains(string(out), "  - value: suffix:first.example\n    to: block") {
		t.Fatalf("unexpected canonical YAML:\n%s", out)
	}
	if len(cfg.Routes) != 0 {
		t.Fatal("new ordered rules must not populate legacy route groups")
	}
	targeted, err := config.SetRuleTarget(out, 1, "block")
	if err != nil {
		t.Fatalf("SetRuleTarget: %v", err)
	}
	moved, err := config.MoveRule(targeted, 2, -1)
	if err != nil {
		t.Fatalf("MoveRule: %v", err)
	}
	cfg, err = config.ParseAndValidate(moved)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Rules[0].To != "block" || cfg.Rules[1].To != "proxy" || cfg.Rules[2].To != "block" || !strings.HasPrefix(cfg.Rules[1].Value, "regex:") {
		t.Fatalf("retarget/move wrong: %+v", cfg.Rules)
	}
	removed, err := config.RemoveRuleAt(moved, 1, rows[2].Value)
	if err != nil {
		t.Fatalf("RemoveRuleAt: %v", err)
	}
	if _, err := config.RemoveRuleAt(moved, 1, "suffix:stale.example"); err == nil {
		t.Fatal("stale expected value must be rejected")
	}
	cfg, _ = config.ParseAndValidate(removed)
	if len(cfg.Rules) != 2 || cfg.Rules[1].Value != rows[1].Value {
		t.Fatalf("remove wrong: %+v", cfg.Rules)
	}
	// Removing all rows is valid and means unmatched traffic follows main outbound.
	last, err := config.RemoveRuleAt(removed, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	last, err = config.RemoveRuleAt(last, 0, "")
	if err != nil {
		t.Fatalf("remove final row: %v", err)
	}
	cfg, err = config.ParseAndValidate(last)
	if err != nil || len(cfg.Rules) != 0 {
		t.Fatalf("empty table invalid: rules=%d err=%v", len(cfg.Rules), err)
	}
	// Storage rejects grouping in the new table and ruleset references.
	if _, err := config.AppendRules(raw, []config.IndividualRuleConfig{{Value: "ruleset:ads", To: "block"}}); err == nil {
		t.Fatal("ruleset reference was accepted as a stored row")
	}
	if _, err := config.ParseAndValidate([]byte("explicit_routing: true\nrules:\n  - value: suffix:a.example\n    to: block\nroutes:\n  - match: suffix:b.example\n    to: direct\n")); err == nil {
		t.Fatal("rules and legacy routes were accepted together")
	}
}
