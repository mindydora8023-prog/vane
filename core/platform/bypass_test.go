package platform

// The extra bypass list: the machine's own network must reach the proxy's exception list,
// and IPv6 must not, because WinINet cannot carry it.

import (
	"strings"
	"testing"
)

func TestSetExtraBypassReachesTheTarget(t *testing.T) {
	manager := NewProxyManager(NoopSysProxyBackend{}, t.TempDir(), 17890)

	// A LAN entry and a tailnet host, plus an IPv6 literal that must not survive.
	if err := manager.SetExtraBypass([]string{"192.168.0.0/16", ".tail1a2b3.ts.net", "fd7a:115c:a1e0::1/128"}); err != nil {
		t.Fatalf("SetExtraBypass: %v", err)
	}

	target := manager.Target(nil)
	// WinINet has no CIDR syntax: the formatter rewrites a /16 into its wildcard form.
	// That conversion is the reason this list is not the overlay's list verbatim.
	for _, want := range []string{"192.168.*", "tail1a2b3.ts.net"} {
		if !strings.Contains(target.Bypass, want) {
			t.Errorf("the bypass list is missing %q: %q", want, target.Bypass)
		}
	}
	// WinINet's list is an IPv4 surface: a v6 literal there is ignored or, worse, cut in
	// the middle of an entry.
	if strings.Contains(target.Bypass, "fd7a:") {
		t.Errorf("an IPv6 entry reached the system proxy bypass list: %q", target.Bypass)
	}
}

func TestSetExtraBypassMergesWithACallerList(t *testing.T) {
	manager := NewProxyManager(NoopSysProxyBackend{}, t.TempDir(), 17890)
	if err := manager.SetExtraBypass([]string{"10.0.0.0/8"}); err != nil {
		t.Fatalf("SetExtraBypass: %v", err)
	}

	target := manager.Target([]string{".corp.internal"})
	for _, want := range []string{"10.*", "corp.internal"} {
		if !strings.Contains(target.Bypass, want) {
			t.Errorf("the bypass list is missing %q: %q", want, target.Bypass)
		}
	}
}

func TestMergeBypassDropsDuplicates(t *testing.T) {
	merged := mergeBypass(
		[]string{"192.168.0.0/16", ".local"},
		[]string{".local", "10.0.0.0/8", "  "},
	)

	seen := map[string]int{}
	for _, entry := range merged {
		seen[entry]++
	}
	for entry, count := range seen {
		if count > 1 {
			t.Errorf("%q appears %d times", entry, count)
		}
	}
	if len(merged) != 3 {
		t.Errorf("merged = %v, want 3 entries", merged)
	}
	// The first list's order is kept, for a human reading the setting.
	if merged[0] != "192.168.0.0/16" || merged[1] != ".local" {
		t.Errorf("the first list's order was not preserved: %v", merged)
	}
}

func TestExtraBypassSurvivesAReSet(t *testing.T) {
	manager := NewProxyManager(NoopSysProxyBackend{}, t.TempDir(), 17890)

	if err := manager.SetExtraBypass([]string{"10.0.0.0/8"}); err != nil {
		t.Fatalf("SetExtraBypass: %v", err)
	}
	// A refresh replaces the list rather than appending to it, or a removed tailnet would
	// stay bypassed forever.
	if err := manager.SetExtraBypass([]string{"172.16.0.0/12"}); err != nil {
		t.Fatalf("SetExtraBypass: %v", err)
	}

	target := manager.Target(nil)
	if strings.Contains(target.Bypass, "10.*") {
		t.Errorf("the old list was kept: %q", target.Bypass)
	}
	// A /12 is exactly 172.16.* through 172.31.*, and dropping it would send the whole
	// LAN to the proxy. Both ends are checked, because a range that is one octet short
	// at either edge is the same class of mistake as not writing it at all.
	for _, want := range []string{"172.16.*", "172.31.*"} {
		if !strings.Contains(target.Bypass, want) {
			t.Errorf("the /12 is missing %q: %q", want, target.Bypass)
		}
	}
	for _, unwanted := range []string{"172.15.*", "172.32.*"} {
		if strings.Contains(target.Bypass, unwanted) {
			t.Errorf("the /12 captured %q, which is outside it: %q", unwanted, target.Bypass)
		}
	}
	// What must survive is the base list, which is always written.
	if !strings.Contains(target.Bypass, "localhost") {
		t.Errorf("the base list was lost: %q", target.Bypass)
	}
}

// recordingBackend is an in-memory stand-in for the machine's setting. Enable and Repair
// are the calls that actually write, so a test that only inspected Target(nil) could pass
// while the write path silently dropped the machine's own network.
type recordingBackend struct {
	state SysProxyState
	// writes counts the writes, so a test can tell a no-op from a write.
	writes int
}

func (b *recordingBackend) Read() (SysProxyState, error) { return b.state, nil }

func (b *recordingBackend) Write(state SysProxyState) error {
	b.state = state
	b.writes++
	return nil
}

func (b *recordingBackend) Describe() string { return "recording" }

func TestEnableAndRepairWriteExtraBypass(t *testing.T) {
	backend := &recordingBackend{}
	manager := NewProxyManager(backend, t.TempDir(), 17890)

	// A LAN entry, a tailnet host, and an IPv6 literal that WinINet cannot carry.
	if err := manager.SetExtraBypass([]string{"192.168.0.0/16", ".tail1a2b3.ts.net", "fd7a:115c:a1e0::1/128"}); err != nil {
		t.Fatalf("SetExtraBypass: %v", err)
	}

	if err := manager.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	for _, want := range []string{"192.168.*", "tail1a2b3.ts.net"} {
		if !strings.Contains(backend.state.Bypass, want) {
			t.Errorf("Enable wrote a bypass list missing %q: %q", want, backend.state.Bypass)
		}
	}
	if strings.Contains(backend.state.Bypass, "fd7a:") {
		t.Errorf("Enable wrote an IPv6 entry to the system proxy bypass list: %q", backend.state.Bypass)
	}
	if !strings.Contains(backend.state.Server, ":17890") {
		t.Errorf("Enable wrote the wrong server: %q", backend.state.Server)
	}

	// Somebody else changes the setting: the repair path must put Vane's setting back,
	// still carrying the machine's own network.
	backend.state = SysProxyState{Enabled: true, Server: "127.0.0.1:7899", Bypass: "<local>"}
	if err := manager.Repair(nil); err != nil {
		t.Fatalf("Repair: %v", err)
	}
	for _, want := range []string{"192.168.*", "tail1a2b3.ts.net"} {
		if !strings.Contains(backend.state.Bypass, want) {
			t.Errorf("Repair wrote a bypass list missing %q: %q", want, backend.state.Bypass)
		}
	}
	if strings.Contains(backend.state.Bypass, "fd7a:") {
		t.Errorf("Repair wrote an IPv6 entry to the system proxy bypass list: %q", backend.state.Bypass)
	}
	if !strings.Contains(backend.state.Server, ":17890") {
		t.Errorf("Repair wrote the wrong server: %q", backend.state.Server)
	}
}
