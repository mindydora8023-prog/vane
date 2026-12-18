package compiler

import (
	"encoding/json"
	"fmt"
	"strings"
)

// GuardPlanFileName is the shared file in the Android data directory where the
// proxy-engine process publishes the latest guard plan for the resident guard.
const GuardPlanFileName = "guard-plan.json"

// BuildAndroidSplitConfigs transforms the full compiled Android TUN plan into:
//   - guardRaw: a resident sing-box plan owning TUN + app mixed inbound. It keeps
//     direct/reject decisions and sends every non-direct route to a local SOCKS
//     outbound tagged "proxy" that connects to the restartable engine process.
//   - engineRaw: a proxy-only sing-box plan with no TUN inbound listening on
//     127.0.0.1:enginePort. Direct route actions are rewritten to reject so an
//     engine-side mistake can never leak a guard-forwarded flow directly.
func BuildAndroidSplitConfigs(fullRawJSON []byte, enginePort uint16) (guardRaw []byte, engineRaw []byte, err error) {
	if enginePort == 0 {
		return nil, nil, fmt.Errorf("compiler: split engine port must be non-zero")
	}
	guard, err := buildGuardDoc(fullRawJSON, enginePort)
	if err != nil {
		return nil, nil, err
	}
	engineDoc, err := buildEngineDoc(fullRawJSON, enginePort)
	if err != nil {
		return nil, nil, err
	}
	guardRaw, err = json.MarshalIndent(guard, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("compiler: marshal guard plan: %w", err)
	}
	engineRaw, err = json.MarshalIndent(engineDoc, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("compiler: marshal engine plan: %w", err)
	}
	return guardRaw, engineRaw, nil
}

func buildGuardDoc(fullRawJSON []byte, enginePort uint16) (map[string]any, error) {
	var root map[string]any
	if err := json.Unmarshal(fullRawJSON, &root); err != nil {
		return nil, fmt.Errorf("compiler: decode full plan for guard: %w", err)
	}

	// The guard must not race the engine over cache.db / endpoints.
	delete(root, "experimental")
	delete(root, "endpoints")

	root["outbounds"] = []any{
		map[string]any{"type": "direct", "tag": "direct"},
		map[string]any{
			"type":        "socks",
			"tag":         "proxy",
			"server":      "127.0.0.1",
			"server_port": float64(enginePort),
			"version":     "5",
			"network":     []any{"tcp", "udp"},
		},
	}

	route, _ := root["route"].(map[string]any)
	if route == nil {
		return nil, fmt.Errorf("compiler: full plan has no route map")
	}
	if rules, ok := route["rules"].([]any); ok {
		for _, rawRule := range rules {
			rule, _ := rawRule.(map[string]any)
			if rule == nil {
				continue
			}
			action, _ := rule["action"].(string)
			if action != "route" {
				continue
			}
			outbound, _ := rule["outbound"].(string)
			if outbound != "" && outbound != "direct" {
				rule["outbound"] = "proxy"
			}
		}
	}
	if final, _ := route["final"].(string); final != "" && final != "direct" {
		route["final"] = "proxy"
	}

	dns, _ := root["dns"].(map[string]any)
	if dns == nil {
		return nil, fmt.Errorf("compiler: full plan has no dns map")
	}
	if servers, ok := dns["servers"].([]any); ok {
		kept := make([]any, 0, len(servers))
		for _, rawServer := range servers {
			server, _ := rawServer.(map[string]any)
			if server == nil {
				continue
			}
			tag, _ := server["tag"].(string)
			if strings.HasPrefix(tag, ProviderPSNSDNSPrefix) {
				// Provider PSNS servers are only referenced by proxy node
				// outbounds, which do not exist in the guard instance.
				continue
			}
			if tag == TailscaleDNSTag {
				// The embedded tsnet endpoint lives in the engine process.
				// Forward MagicDNS queries through the engine instead of
				// keeping a second tailscale endpoint in the guard.
				server = map[string]any{
					"type":        "udp",
					"tag":         TailscaleDNSTag,
					"server":      "100.100.100.100",
					"server_port": float64(53),
					"detour":      "proxy",
				}
			}
			switch tag {
			case RemoteDNSTag:
				server["detour"] = "proxy"
			case DirectDNSTag, LocalDNSTag, FakeIPDNSTag, TailscaleDNSTag:
				// direct / local / fakeip / rewritten tailscale
			default:
				if strings.HasPrefix(tag, "dns-route-") {
					server["detour"] = "proxy"
				}
			}
			kept = append(kept, server)
		}
		dns["servers"] = kept
	}
	return root, nil
}

func buildEngineDoc(fullRawJSON []byte, enginePort uint16) (map[string]any, error) {
	var root map[string]any
	if err := json.Unmarshal(fullRawJSON, &root); err != nil {
		return nil, fmt.Errorf("compiler: decode full plan for engine: %w", err)
	}

	// Engine owns no TUN. It only serves a loopback SOCKS/HTTP mixed inbound for
	// the guard. The app-facing mixed port is served by the guard process.
	inbounds, _ := root["inbounds"].([]any)
	newInbounds := make([]any, 0, 1)
	hasMixed := false
	for _, rawInbound := range inbounds {
		inbound, _ := rawInbound.(map[string]any)
		if inbound == nil {
			continue
		}
		typ, _ := inbound["type"].(string)
		if typ == "tun" {
			continue
		}
		if typ == "mixed" {
			inbound["listen"] = "127.0.0.1"
			inbound["listen_port"] = float64(enginePort)
			inbound["tag"] = "engine-mixed-in"
			hasMixed = true
		}
		newInbounds = append(newInbounds, inbound)
	}
	if !hasMixed {
		newInbounds = append(newInbounds, map[string]any{
			"type":        "mixed",
			"tag":         "engine-mixed-in",
			"listen":      "127.0.0.1",
			"listen_port": float64(enginePort),
		})
	}
	root["inbounds"] = newInbounds

	route, _ := root["route"].(map[string]any)
	if route == nil {
		return nil, fmt.Errorf("compiler: full plan has no route map")
	}
	rawRules, _ := route["rules"].([]any)
	newRules := make([]any, 0, len(rawRules)+1)
	for _, rawRule := range rawRules {
		rule, _ := rawRule.(map[string]any)
		if rule == nil {
			continue
		}
		action, _ := rule["action"].(string)
		if action == "hijack-dns" {
			// DNS is handled by the guard; raw DNS forwarded by the guard (for
			// example MagicDNS to the embedded tailnet) must pass through.
			continue
		}
		if action == "route" {
			outbound, _ := rule["outbound"].(string)
			if outbound == "direct" {
				// Engine must never honor a direct route: reject the flow.
				delete(rule, "outbound")
				rule["action"] = "reject"
			}
		}
		newRules = append(newRules, rule)
	}
	route["rules"] = newRules
	if final, _ := route["final"].(string); final == "direct" {
		if !lastRuleIsWildcardReject(newRules) {
			newRules = append(newRules, map[string]any{"action": "reject"})
			route["rules"] = newRules
		}
	}
	return root, nil
}

func lastRuleIsWildcardReject(rules []any) bool {
	if len(rules) == 0 {
		return false
	}
	last, _ := rules[len(rules)-1].(map[string]any)
	if last == nil || len(last) != 1 {
		return false
	}
	action, _ := last["action"].(string)
	return action == "reject"
}
