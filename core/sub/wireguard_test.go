package sub_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/vane-proxy/vane/core/sub"
)

func TestWireGuardNodesNormalizeToSingBox114Endpoints(t *testing.T) {
	ctx := context.Background()
	keyA := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	keyB := base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210"))

	// 1. Legacy inline outbound map (vane.yaml nodes[].outbound) is upgraded.
	legacy := map[string]any{
		"type":            "wireguard",
		"server":          "198.51.100.20",
		"server_port":     51820,
		"local_address":   []any{"10.0.0.2/32", "fd00::2/128"},
		"private_key":     keyA,
		"peer_public_key": keyB,
		"pre_shared_key":  keyA,
		"reserved":        []any{1, 2, 3},
		"mtu":             1408,
	}
	inline, err := sub.ConvertInlineNode(ctx, "legacy-wg", "Legacy WG", "", "", legacy)
	if err != nil {
		t.Fatalf("ConvertInlineNode(legacy wireguard): %v", err)
	}
	if !inline.Endpoint || inline.Protocol != "wireguard" {
		t.Fatalf("legacy wireguard not normalized to endpoint: %+v", inline)
	}
	var ep map[string]any
	if err := json.Unmarshal(inline.OutboundJSON, &ep); err != nil {
		t.Fatalf("decode normalized endpoint: %v", err)
	}
	if _, legacyField := ep["local_address"]; legacyField {
		t.Fatalf("legacy local_address survived normalization: %s", inline.OutboundJSON)
	}
	if _, legacyField := ep["peer_public_key"]; legacyField {
		t.Fatalf("legacy peer_public_key survived normalization: %s", inline.OutboundJSON)
	}
	addrs, _ := ep["address"].([]any)
	if len(addrs) != 2 {
		t.Fatalf("endpoint address = %+v, want two prefixes", ep["address"])
	}
	peers, _ := ep["peers"].([]any)
	if len(peers) != 1 {
		t.Fatalf("endpoint peers = %+v, want one peer", ep["peers"])
	}
	peer, _ := peers[0].(map[string]any)
	if peer["address"] != "198.51.100.20" || peer["port"] != float64(51820) || peer["public_key"] != keyB {
		t.Fatalf("unexpected endpoint peer: %+v", peer)
	}
	if peer["pre_shared_key"] != keyA {
		t.Fatalf("pre_shared_key not moved into peer: %+v", peer)
	}
	if allowed, _ := peer["allowed_ips"].([]any); len(allowed) != 2 || allowed[0] != "0.0.0.0/0" || allowed[1] != "::/0" {
		t.Fatalf("default allowed_ips = %+v, want full tunnel", peer["allowed_ips"])
	}

	// 2. Native sing-box JSON with a modern WireGuard endpoint under endpoints.
	native := `{"endpoints":[{"type":"wireguard","tag":"native-wg","address":["10.0.0.3/32"],"private_key":"` + keyA + `","peers":[{"address":"198.51.100.21","port":51820,"public_key":"` + keyB + `","allowed_ips":["0.0.0.0/0","::/0"]}]}],"outbounds":[{"type":"direct","tag":"direct"}]}`
	res, err := sub.ParseSubscription(ctx, []byte(native), "native", "原生")
	if err != nil {
		t.Fatalf("ParseSubscription(native endpoints): %v", err)
	}
	if len(res.Nodes) != 1 || !res.Nodes[0].Endpoint || res.Nodes[0].Protocol != "wireguard" {
		t.Fatalf("native endpoint not extracted as endpoint node: nodes=%+v skipped=%+v", res.Nodes, res.Skipped)
	}
	if err := sub.ValidateNodeJSON(ctx, res.Nodes[0].OutboundJSON, true); err != nil {
		t.Fatalf("native endpoint failed validation: %v", err)
	}
}
