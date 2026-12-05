package config

import "testing"

// TestFreshInstallDefaultsToSystemProxy locks the factory default for a brand new
// Windows install (no local.json yet). The first-run takeover must be the system
// proxy: it needs no elevation, so a user can start using Vane without a UAC prompt
// and switch to TUN later. Turning takeover on by default would be a switch nobody
// asked Vane to flip.
func TestFreshInstallDefaultsToSystemProxy(t *testing.T) {
	local := NewLocal()
	if local.TakeoverMethod != TakeoverSystemProxy {
		t.Fatalf("fresh install takeover method: want %q, got %q", TakeoverSystemProxy, local.TakeoverMethod)
	}
	if local.TakeoverEnabled {
		t.Fatal("fresh install must not take over traffic before the user asks")
	}
	if local.MixedPort != DefaultMixedPort {
		t.Fatalf("fresh install mixed port: want %d, got %d", DefaultMixedPort, local.MixedPort)
	}
}
