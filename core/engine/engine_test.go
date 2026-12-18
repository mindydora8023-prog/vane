package engine_test

import (
	"context"
	"runtime"
	"testing"

	"github.com/vane-proxy/vane/core/engine"
)

func TestPlatformTailscaleGate(t *testing.T) {
	if runtime.GOOS == "windows" && engine.TailscaleEnabled {
		t.Fatal("Windows builds must never enable with_tailscale (host native Tailscale is used instead)")
	}
}

func TestNewBoxV112NativeRuleActionsAndDNSTransport(t *testing.T) {
	// Validates sing-box v1.14+ native DNS transport schema ("type": "local" / "https")
	// and native route actions ("sniff", "hijack-dns", "reject", "resolve", "route")
	// without binding any host port or mutating host network state.
	const configJSON = `{
		"log": {
			"disabled": true
		},
		"dns": {
			"servers": [
				{
					"type": "local",
					"tag": "dns-local"
				},
				{
					"type": "https",
					"tag": "dns-remote",
					"server": "1.1.1.1",
					"server_port": 443
				}
			],
			"final": "dns-local"
		},
		"outbounds": [
			{
				"type": "direct",
				"tag": "direct"
			}
		],
		"route": {
			"rules": [
				{
					"action": "sniff"
				},
				{
					"protocol": "dns",
					"action": "hijack-dns"
				},
				{
					"domain": ["ads.invalid"],
					"action": "reject"
				},
				{
					"domain": ["resolve.invalid"],
					"action": "resolve",
					"server": "dns-local"
				},
				{
					"domain": ["example.com"],
					"action": "route",
					"outbound": "direct"
				}
			],
			"final": "direct"
		}
	}`

	ctx := context.Background()
	opts, err := engine.UnmarshalOptions(ctx, []byte(configJSON))
	if err != nil {
		t.Fatalf("UnmarshalOptions failed: %v", err)
	}

	instance, err := engine.NewBox(ctx, opts)
	if err != nil {
		t.Fatalf("NewBox failed: %v", err)
	}
	if err := instance.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
}
