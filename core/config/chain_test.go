package config_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestChainOutboundValidationAndYAMLRoundTrip(t *testing.T) {
	const baseYAML = `providers: []
outbounds:
  # keep this user comment
  - id: manual-chain
    name: private exit chain
    type: chain
    nodes:
      - main:entry
      - main:mid
      - main:exit
routes: []
`
	cfg, err := config.ParseAndValidate([]byte(baseYAML))
	if err != nil {
		t.Fatalf("valid chain rejected: %v", err)
	}
	if len(cfg.Outbounds) != 1 {
		t.Fatalf("expected one outbound, got %+v", cfg.Outbounds)
	}
	chain := cfg.Outbounds[0]
	if chain.Type != config.OutboundTypeChain || !slices.Equal(chain.Nodes, []string{"main:entry", "main:mid", "main:exit"}) {
		t.Fatalf("unexpected normalized chain: %+v", chain)
	}

	for name, yaml := range map[string]string{
		"one-node": `outbounds:
  - id: too-short
    type: chain
    nodes: [main:entry]
`,
		"duplicate-node": `outbounds:
  - id: repeated
    type: chain
    nodes: [main:entry, main:entry]
`,
	} {
		if _, err := config.ParseAndValidate([]byte(yaml)); err == nil {
			t.Errorf("%s chain should be rejected", name)
		}
	}

	updated, err := config.UpsertOutboundGroup([]byte(baseYAML), config.OutboundGroupConfig{
		ID:    "visual-chain",
		Name:  "VPS to ISP",
		Type:  config.OutboundTypeChain,
		Nodes: []string{"main:entry", "main:exit"},
	})
	if err != nil {
		t.Fatalf("UpsertOutboundGroup(chain): %v", err)
	}
	if !strings.Contains(string(updated), "# keep this user comment") {
		t.Fatalf("chain upsert lost user comment:\n%s", updated)
	}
	roundTrip, err := config.ParseAndValidate(updated)
	if err != nil {
		t.Fatalf("updated YAML rejected: %v\n%s", err, updated)
	}
	var found bool
	for _, group := range roundTrip.Outbounds {
		if group.ID == "visual-chain" {
			found = true
			if group.Type != config.OutboundTypeChain || !slices.Equal(group.Nodes, []string{"main:entry", "main:exit"}) {
				t.Fatalf("unexpected persisted chain: %+v", group)
			}
		}
	}
	if !found {
		t.Fatalf("saved chain missing after round trip:\n%s", updated)
	}
}
