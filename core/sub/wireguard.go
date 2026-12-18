package sub

import (
	"fmt"
	"strings"
)

// defaultWireGuardAllowedIPs routes all forwarded traffic through the peer.
// sing-box 1.14 requires every WireGuard peer to declare allowed_ips; the
// legacy outbound implicitly carried the whole tunnel.
var defaultWireGuardAllowedIPs = []string{"0.0.0.0/0", "::/0"}

// buildWireGuardEndpoint returns sing-box 1.14+ endpoint JSON for a WireGuard
// node. Since sing-box 1.13 the legacy "wireguard" outbound no longer exists;
// WireGuard is an endpoint listed under "endpoints" and referenced by tag.
func buildWireGuardEndpoint(
	server string,
	port uint16,
	localAddrs []string,
	privateKey string,
	publicKey string,
	preSharedKey string,
	reserved []int,
	mtu uint32,
) map[string]any {
	allowedIPs := append([]string(nil), defaultWireGuardAllowedIPs...)
	peer := map[string]any{
		"address":     server,
		"port":        port,
		"public_key":  publicKey,
		"allowed_ips": allowedIPs,
	}
	if strings.TrimSpace(preSharedKey) != "" {
		peer["pre_shared_key"] = strings.TrimSpace(preSharedKey)
	}
	if len(reserved) > 0 {
		peer["reserved"] = reserved
	}
	endpoint := map[string]any{
		"type":        "wireguard",
		"address":     append([]string(nil), localAddrs...),
		"private_key": strings.TrimSpace(privateKey),
		"peers":       []any{peer},
	}
	if mtu > 0 {
		endpoint["mtu"] = mtu
	}
	return endpoint
}

// normalizeWireGuardEndpointMap upgrades a legacy inline/native sing-box
// WireGuard outbound map to the 1.14 endpoint schema. Already-modern endpoint
// maps are copied through unchanged so validation remains the single judge of
// their fields.
func normalizeWireGuardEndpointMap(raw map[string]any) (map[string]any, error) {
	if raw == nil {
		return nil, fmt.Errorf("wireguard: empty node definition")
	}
	typ, _ := raw["type"].(string)
	if !strings.EqualFold(strings.TrimSpace(typ), "wireguard") {
		return raw, nil
	}
	out := make(map[string]any, len(raw)+4)
	for k, v := range raw {
		out[k] = v
	}
	_, hasLegacyLocal := raw["local_address"]
	if _, hasPeers := raw["peers"]; hasPeers && !hasLegacyLocal {
		return out, nil
	}

	server := strVal(raw, "server")
	port := uint16Val(raw, "server_port")
	privateKey := strVal(raw, "private_key")
	publicKey := strVal(raw, "peer_public_key")
	if port == 0 {
		return nil, fmt.Errorf("wireguard: missing or invalid server_port")
	}
	if server == "" {
		return nil, fmt.Errorf("wireguard: missing server")
	}
	if privateKey == "" || publicKey == "" {
		return nil, fmt.Errorf("wireguard: private_key and peer_public_key are required")
	}

	var localAddrs []string
	appendPrefix := func(value any) error {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			return nil
		}
		pfx, perr := normalizeCIDRPrefix(text)
		if perr != nil {
			return perr
		}
		localAddrs = append(localAddrs, pfx)
		return nil
	}
	switch local := raw["local_address"].(type) {
	case string:
		for _, part := range strings.Split(local, ",") {
			if perr := appendPrefix(part); perr != nil {
				return nil, perr
			}
		}
	case []string:
		for _, part := range local {
			if perr := appendPrefix(part); perr != nil {
				return nil, perr
			}
		}
	case []any:
		for _, part := range local {
			if perr := appendPrefix(part); perr != nil {
				return nil, perr
			}
		}
	}
	if len(localAddrs) == 0 {
		return nil, fmt.Errorf("wireguard: local_address is required")
	}

	reserved, err := parseWGReserved(raw["reserved"])
	if err != nil {
		return nil, err
	}
	var mtu uint32
	if n := intVal(raw, "mtu"); n > 0 {
		mtu = uint32(n)
	}
	preSharedKey := strVal(raw, "pre_shared_key")

	delete(out, "local_address")
	delete(out, "server")
	delete(out, "server_port")
	delete(out, "peer_public_key")
	delete(out, "pre_shared_key")
	delete(out, "reserved")
	delete(out, "mtu")
	endpoint := buildWireGuardEndpoint(server, port, localAddrs, privateKey, publicKey, preSharedKey, reserved, mtu)
	for k, v := range endpoint {
		out[k] = v
	}
	return out, nil
}
