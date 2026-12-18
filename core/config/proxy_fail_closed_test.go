package config_test

import (
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestProxyFailClosedDefaultsTrueAndExplicitFalseRoundTrips(t *testing.T) {
	omitted, err := config.ParseAndValidate([]byte("explicit_routing: true\nroutes: []\n"))
	if err != nil {
		t.Fatalf("ParseAndValidate omitted: %v", err)
	}
	if omitted.ProxyFailClosed != nil || !omitted.ProxyFailClosedEnabled() {
		t.Fatalf("omitted proxy_fail_closed = %v (enabled=%v), want nil/default true", omitted.ProxyFailClosed, omitted.ProxyFailClosedEnabled())
	}

	defaultCfg, err := config.ParseAndValidate(config.DefaultYAML())
	if err != nil {
		t.Fatalf("ParseAndValidate DefaultYAML: %v", err)
	}
	if defaultCfg.ProxyFailClosed == nil || !*defaultCfg.ProxyFailClosed || !defaultCfg.ProxyFailClosedEnabled() {
		t.Fatalf("DefaultYAML proxy_fail_closed = %v, want explicit true", defaultCfg.ProxyFailClosed)
	}

	explicitFalse, err := config.ParseAndValidate([]byte("proxy_fail_closed: false\nroutes: []\n"))
	if err != nil {
		t.Fatalf("ParseAndValidate explicit false: %v", err)
	}
	if explicitFalse.ProxyFailClosed == nil || *explicitFalse.ProxyFailClosed || explicitFalse.ProxyFailClosedEnabled() {
		t.Fatalf("explicit false proxy_fail_closed = %v (enabled=%v), want false", explicitFalse.ProxyFailClosed, explicitFalse.ProxyFailClosedEnabled())
	}
	redacted := explicitFalse.Redacted()
	if redacted.ProxyFailClosed == nil || *redacted.ProxyFailClosed || redacted.ProxyFailClosedEnabled() {
		t.Fatalf("Redacted lost proxy_fail_closed=false: %v", redacted.ProxyFailClosed)
	}
	if redacted.ProxyFailClosed == explicitFalse.ProxyFailClosed {
		t.Fatal("Redacted must deep-copy ProxyFailClosed pointer")
	}
}
