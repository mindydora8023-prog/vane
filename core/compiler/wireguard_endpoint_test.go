package compiler_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/sub"
)

func TestCompileWireGuardNodeAsEndpoint(t *testing.T) {
	ctx := context.Background()
	keyA := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	keyB := base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210"))

	// Mixed provider: one regular outbound node plus one WireGuard node.
	cache := mustParseNodes(t, "main", "主力", strings.Join([]string{
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01",
		"wireguard://" + url.QueryEscape(keyA) + "@198.51.100.40:51820?address=10.0.0.5%2F32&publickey=" + url.QueryEscape(keyB) + "&mtu=1400&reserved=0,0,0#DE-WG",
	}, "\n"))
	if len(cache.Nodes) != 2 {
		t.Fatalf("expected 2 parsed nodes, got %d: %+v", len(cache.Nodes), cache.Nodes)
	}
	for _, n := range cache.Nodes {
		if n.Protocol == "wireguard" && !n.Endpoint {
			t.Fatalf("wireguard node %q was not marked as an endpoint", n.ID)
		}
		if n.Protocol != "wireguard" && n.Endpoint {
			t.Fatalf("non-wireguard node %q was unexpectedly marked as an endpoint", n.ID)
		}
	}

	cfg := &config.Config{
		Providers: []config.ProviderConfig{{ID: "main", Name: "主力", Badge: "主力", URL: "https://sub.example.com/s"}},
		Routes:    []config.RouteRuleConfig{{Match: config.MatchList{"domain:example.org"}, To: "proxy"}},
	}
	local := config.DefaultLocalConfig(0)
	local.MixedPort = 27893
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:              cfg,
		Local:               local,
		Providers:           map[string]*sub.ProviderCache{"main": cache},
		Platform:            compiler.PlatformWindows,
		AssetsDir:           repoResourcesDir(t),
		DisableMixedInbound: true,
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if len(plan.Nodes) != 2 {
		t.Fatalf("expected 2 active nodes, got %d: %+v", len(plan.Nodes), plan.Nodes)
	}

	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
		Endpoints []map[string]any `json:"endpoints"`
	}
	if err := json.Unmarshal(plan.RawJSON, &doc); err != nil {
		t.Fatalf("unmarshal plan RawJSON: %v", err)
	}
	var wgTag string
	for _, n := range plan.Nodes {
		if n.Protocol == "wireguard" {
			wgTag = n.Tag
		}
	}
	if wgTag == "" {
		t.Fatalf("wireguard node missing from plan.Nodes: %+v", plan.Nodes)
	}
	var wgEndpoint map[string]any
	for _, ob := range doc.Outbounds {
		if typ, _ := ob["type"].(string); typ == "wireguard" {
			t.Fatalf("wireguard must not be emitted as an outbound: %+v", ob)
		}
	}
	for _, ep := range doc.Endpoints {
		if typ, _ := ep["type"].(string); typ == "wireguard" && ep["tag"] == wgTag {
			wgEndpoint = ep
		}
	}
	if wgEndpoint == nil {
		t.Fatalf("wireguard endpoint %q missing from endpoints: %+v", wgTag, doc.Endpoints)
	}
	peers, _ := wgEndpoint["peers"].([]any)
	if len(peers) != 1 {
		t.Fatalf("wireguard endpoint peers = %+v, want one peer", wgEndpoint["peers"])
	}
	peer, _ := peers[0].(map[string]any)
	if peer["address"] != "198.51.100.40" || peer["public_key"] != keyB {
		t.Fatalf("unexpected wireguard peer: %+v", peer)
	}
	if _, legacy := wgEndpoint["local_address"]; legacy {
		t.Fatalf("legacy local_address leaked into endpoint: %+v", wgEndpoint)
	}

	// The auto URLTest group must include both the regular node and the endpoint tag.
	var autoMembers []string
	for _, ob := range doc.Outbounds {
		if ob["tag"] == "auto" {
			if raw, ok := ob["outbounds"].([]any); ok {
				for _, item := range raw {
					if s, ok := item.(string); ok {
						autoMembers = append(autoMembers, s)
					}
				}
			}
		}
	}
	if !slicesContains(autoMembers, wgTag) || len(autoMembers) != 2 {
		t.Fatalf("auto group members = %v, want both nodes including endpoint %q", autoMembers, wgTag)
	}

	instance, err := engine.NewBox(ctx, plan.Options)
	if err != nil {
		t.Fatalf("engine.NewBox rejected compiled plan with WireGuard endpoint: %v\n%s", err, plan.RawJSON)
	}
	if err := instance.Close(); err != nil {
		t.Fatalf("close compiled instance: %v", err)
	}
}

func slicesContains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
