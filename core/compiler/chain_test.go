package compiler_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/sub"
)

func TestCompileVisualChainGroupOrdersHopsEntryToExit(t *testing.T) {
	ctx := context.Background()
	cache := mustParseNodes(t, "main", "private", strings.Join([]string{
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#Entry-A",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.2:8388#Middle-B",
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.3:8388#Exit-C",
	}, "\n"))
	if len(cache.Nodes) != 3 {
		t.Fatalf("expected 3 parsed nodes, got %d", len(cache.Nodes))
	}

	cfg := &config.Config{
		Providers: []config.ProviderConfig{
			{ID: "main", Name: "main", Badge: "main", URL: "https://main.example/sub"},
		},
		Outbounds: []config.OutboundGroupConfig{
			{
				ID:    "my-chain",
				Name:  "VPS to ISP",
				Type:  config.OutboundTypeChain,
				Nodes: []string{"main:Entry-A", "main:Middle-B", "main:Exit-C"},
			},
			{
				ID:    "missing-chain",
				Type:  config.OutboundTypeChain,
				Nodes: []string{"main:Entry-A", "main:Missing"},
			},
			{
				ID:    "repeated-chain",
				Type:  config.OutboundTypeChain,
				Nodes: []string{"main:Entry-A", "Entry-A"},
			},
			{
				ID:    "short-chain",
				Type:  config.OutboundTypeChain,
				Nodes: []string{"main:Entry-A"},
			},
		},
	}
	local := config.DefaultLocalConfig(0)
	local.MixedPort = 27891
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Providers:           map[string]*sub.ProviderCache{"main": cache},
		Platform:            compiler.PlatformWindows,
		AssetsDir:           repoResourcesDir(t),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if len(plan.Nodes) != 3 {
		t.Fatalf("expected 3 active nodes, got %d", len(plan.Nodes))
	}
	warnings := strings.Join(plan.Warnings, "\n")
	for _, want := range []string{
		`chain outbound "missing-chain" skipped: node "main:Missing" not found`,
		`chain outbound "repeated-chain" skipped: node "Entry-A" resolves to the same endpoint`,
		`chain outbound "short-chain" skipped: at least two nodes are required`,
	} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing warning %q in:\n%s", want, warnings)
		}
	}

	tagByName := map[string]string{}
	for _, node := range plan.Nodes {
		tagByName[node.Name] = node.Tag
	}
	entryTag := tagByName["Entry-A"]
	middleTag := tagByName["Middle-B"]
	exitTag := tagByName["Exit-C"]
	if entryTag == "" || middleTag == "" || exitTag == "" {
		t.Fatalf("missing node tags: %v", tagByName)
	}

	var chain *compiler.GroupView
	for i := range plan.Groups {
		if plan.Groups[i].ID == "my-chain" {
			chain = &plan.Groups[i]
		}
	}
	if chain == nil {
		t.Fatalf("my-chain group missing from plan groups: %+v", plan.Groups)
	}
	if chain.Type != "chain" || chain.Node != exitTag || chain.Selected != exitTag || chain.Via != middleTag {
		t.Fatalf("unexpected chain group view: %+v", chain)
	}
	if len(chain.Members) != 3 || chain.Members[0] != entryTag || chain.Members[1] != middleTag || chain.Members[2] != exitTag {
		t.Fatalf("chain members not in entry-to-exit order: %+v", chain.Members)
	}
	for _, omitted := range []string{"missing-chain", "repeated-chain", "short-chain"} {
		for _, group := range plan.Groups {
			if group.ID == omitted {
				t.Errorf("invalid chain %q unexpectedly emitted", omitted)
			}
		}
	}

	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal compiled JSON: %v", err)
	}
	outbounds := map[string]map[string]any{}
	types := map[string]string{}
	for _, ob := range doc.Outbounds {
		tag, _ := ob["tag"].(string)
		outbounds[tag] = ob
		typ, _ := ob["type"].(string)
		types[tag] = typ
	}
	// Two-hop chain: final clone of Exit-C dials through a private clone of
	// Middle-B, which dials through the original Entry-A node.
	intermediate := "my-chain::hop-2"
	final := outbounds["my-chain"]
	if final == nil {
		t.Fatalf("final chain outbound missing: keys=%v", keysOfMap(outbounds))
	}
	if final["type"] != types[exitTag] || types[exitTag] != "shadowsocks" {
		t.Errorf("final chain outbound must clone exit node type, got %v (exit type %v)", final["type"], types[exitTag])
	}
	if final["detour"] != intermediate {
		t.Errorf("final chain detour = %v, want intermediate %q", final["detour"], intermediate)
	}
	hop := outbounds[intermediate]
	if hop == nil {
		t.Fatalf("intermediate chain outbound %q missing: keys=%v", intermediate, keysOfMap(outbounds))
	}
	if hop["type"] != types[middleTag] || types[middleTag] != "shadowsocks" {
		t.Errorf("intermediate hop must clone middle node type, got %v", hop["type"])
	}
	if hop["detour"] != entryTag {
		t.Errorf("intermediate hop detour = %v, want original entry tag %q", hop["detour"], entryTag)
	}
	if _, exists := outbounds[entryTag]["detour"]; exists {
		t.Errorf("original entry node must stay direct, got %+v", outbounds[entryTag])
	}
	for _, nodeTag := range []string{middleTag, exitTag} {
		if _, exists := outbounds[nodeTag]["detour"]; exists {
			t.Errorf("original node %q must not be rewritten by visual chain", nodeTag)
		}
	}
	// The chain must be directly selectable by the built-in proxy selector.
	var proxyMembers []string
	for _, group := range plan.Groups {
		if group.ID == "proxy" {
			proxyMembers = group.Members
		}
	}
	foundInProxy := false
	for _, member := range proxyMembers {
		if member == "my-chain" {
			foundInProxy = true
			break
		}
	}
	if !foundInProxy {
		t.Errorf("proxy selector missing my-chain: %v", proxyMembers)
	}

	instance, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox rejected compiled chain: %v\n%s", err, plan.RawJSON)
	}
	_ = instance.Close()
}

func keysOfMap(m map[string]map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
