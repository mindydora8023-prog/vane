package config_test

import (
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestSetMainOutboundPreservesCommentsAndRoundTrips(t *testing.T) {
	raw := []byte(`# top comment
explicit_routing: true
providers: []
nodes: []
outbounds: []
routes:
  - match: suffix:example.com
    to: direct
# tail comment
`)
	updated, err := config.SetMainOutbound(raw, "acebgp:US-LAX-NTT-HY2")
	if err != nil {
		t.Fatalf("SetMainOutbound: %v", err)
	}
	cfg, err := config.ParseAndValidate(updated)
	if err != nil {
		t.Fatalf("ParseAndValidate updated YAML: %v\n%s", err, updated)
	}
	if cfg.MainOutbound != "acebgp:US-LAX-NTT-HY2" {
		t.Fatalf("MainOutbound=%q", cfg.MainOutbound)
	}
	for _, comment := range []string{"# top comment", "# tail comment"} {
		if !strings.Contains(string(updated), comment) {
			t.Fatalf("lost comment %q:\n%s", comment, updated)
		}
	}

	// Updating the existing key must replace the value without duplicating it.
	updated2, err := config.SetMainOutbound(updated, "direct")
	if err != nil {
		t.Fatalf("SetMainOutbound update: %v", err)
	}
	cfg2, err := config.ParseAndValidate(updated2)
	if err != nil {
		t.Fatalf("ParseAndValidate second update: %v", err)
	}
	if cfg2.MainOutbound != "direct" {
		t.Fatalf("updated MainOutbound=%q", cfg2.MainOutbound)
	}
	if strings.Count(string(updated2), "main_outbound:") != 1 {
		t.Fatalf("main_outbound duplicated:\n%s", updated2)
	}
	if _, err := config.SetMainOutbound(raw, "   "); err == nil {
		t.Fatal("expected empty main_outbound to be rejected")
	}
}
