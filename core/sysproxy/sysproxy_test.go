package sysproxy

import (
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
)

// trapRegistryBackend fails the test immediately if any registry method is invoked.
// Used to prove NoSystemProxy: true never touches the host machine's HKCU or HKEY_USERS.
type trapRegistryBackend struct {
	t *testing.T
}

func (b *trapRegistryBackend) Supported() bool { return true }
func (b *trapRegistryBackend) ReadCurrentUser() (ProxySetting, error) {
	b.t.Fatalf("trapRegistryBackend: ReadCurrentUser called under NoSystemProxy=true")
	return ProxySetting{}, nil
}
func (b *trapRegistryBackend) WriteCurrentUser(ProxySetting) error {
	b.t.Fatalf("trapRegistryBackend: WriteCurrentUser called under NoSystemProxy=true")
	return nil
}
func (b *trapRegistryBackend) ReadUserSID(string) (ProxySetting, error) {
	b.t.Fatalf("trapRegistryBackend: ReadUserSID called under NoSystemProxy=true")
	return ProxySetting{}, nil
}
func (b *trapRegistryBackend) WriteUserSID(string, ProxySetting) error {
	b.t.Fatalf("trapRegistryBackend: WriteUserSID called under NoSystemProxy=true")
	return nil
}
func (b *trapRegistryBackend) NotifyChanged() error {
	b.t.Fatalf("trapRegistryBackend: NotifyChanged called under NoSystemProxy=true")
	return nil
}

// memRegistryBackend simulates HKCU and HKEY_USERS\<SID> in memory without touching OS state.
type memRegistryBackend struct {
	current       ProxySetting
	users         map[string]ProxySetting
	writesCU      int
	writesSID     int
	notifyCalls   int
}

func newMemRegistryBackend() *memRegistryBackend {
	return &memRegistryBackend{
		users: make(map[string]ProxySetting),
	}
}

func (m *memRegistryBackend) Supported() bool { return true }

func (m *memRegistryBackend) ReadCurrentUser() (ProxySetting, error) {
	return m.current, nil
}

func (m *memRegistryBackend) WriteCurrentUser(s ProxySetting) error {
	m.current = s
	m.writesCU++
	return nil
}

func (m *memRegistryBackend) ReadUserSID(sid string) (ProxySetting, error) {
	s, ok := m.users[sid]
	if !ok {
		return ProxySetting{}, os.ErrNotExist
	}
	return s, nil
}

func (m *memRegistryBackend) WriteUserSID(sid string, s ProxySetting) error {
	if _, ok := m.users[sid]; !ok {
		return os.ErrNotExist
	}
	m.users[sid] = s
	m.writesSID++
	return nil
}

func (m *memRegistryBackend) NotifyChanged() error {
	m.notifyCalls++
	return nil
}

func TestNoSystemProxyHardGate(t *testing.T) {
	trap := &trapRegistryBackend{t: t}
	mgr := NewManager(Options{
		NoSystemProxy: true,
		Backend:       trap,
	})

	if !mgr.NoSystemProxy() {
		t.Fatalf("expected NoSystemProxy() == true")
	}
	if err := mgr.Apply(17891, []string{"*.ts.net"}); err != nil {
		t.Fatalf("Apply under NoSystemProxy returned error: %v", err)
	}
	if err := mgr.Disable(17891); err != nil {
		t.Fatalf("Disable under NoSystemProxy returned error: %v", err)
	}
	if err := mgr.ForceDisable(); err != nil {
		t.Fatalf("ForceDisable under NoSystemProxy returned error: %v", err)
	}
	if err := mgr.DisableForSID("S-1-5-21-111-222-333-1001", 17891); err != nil {
		t.Fatalf("DisableForSID under NoSystemProxy returned error: %v", err)
	}
	st, err := mgr.Inspect(17891)
	if err != nil {
		t.Fatalf("Inspect under NoSystemProxy returned error: %v", err)
	}
	if st.State != StateUnused || !st.NoSystemProxy {
		t.Fatalf("unexpected status under NoSystemProxy: %+v", st)
	}
}

func TestApplyInspectAndSafeDisable(t *testing.T) {
	mem := newMemRegistryBackend()
	mgr := NewManager(Options{Backend: mem})

	st, err := mgr.Inspect(17890)
	if err != nil {
		t.Fatalf("initial Inspect: %v", err)
	}
	if st.State != StateUnused {
		t.Fatalf("want StateUnused, got %s", st.State)
	}

	if err := mgr.Apply(0, nil); err == nil {
		t.Fatalf("expected Apply(0) to fail")
	}

	if err := mgr.Apply(17890, []string{"*.ts.net", "node-a.tail123.ts.net", "<local>"}); err != nil {
		t.Fatalf("Apply(17890): %v", err)
	}
	if !mem.current.Enabled || mem.current.Server != "127.0.0.1:17890" {
		t.Fatalf("unexpected current setting after Apply: %+v", mem.current)
	}
	if !strings.HasSuffix(mem.current.Override, ";*.ts.net;node-a.tail123.ts.net;<local>") {
		t.Fatalf("unexpected ProxyOverride: %q", mem.current.Override)
	}
	if strings.Count(mem.current.Override, "<local>") != 1 {
		t.Fatalf("expected exactly one <local>, got %q", mem.current.Override)
	}
	if mem.notifyCalls != 1 {
		t.Fatalf("want 1 NotifyChanged call, got %d", mem.notifyCalls)
	}

	st, err = mgr.Inspect(17890)
	if err != nil {
		t.Fatalf("Inspect(17890): %v", err)
	}
	if st.State != StateActive || st.Server != "127.0.0.1:17890" {
		t.Fatalf("want StateActive on 17890, got %+v", st)
	}

	// Simulate another proxy tool (e.g. port 7890) taking over HKCU.
	mem.current.Server = "127.0.0.1:7890"
	st, err = mgr.Inspect(17890)
	if err != nil {
		t.Fatalf("Inspect tampered: %v", err)
	}
	if st.State != StateTampered {
		t.Fatalf("want StateTampered when pointing to 7890, got %s", st.State)
	}

	// Safe Disable(17890) MUST NOT kill the third-party proxy on 7890.
	prevWrites := mem.writesCU
	if err := mgr.Disable(17890); err != nil {
		t.Fatalf("Disable(17890) on third-party port: %v", err)
	}
	if !mem.current.Enabled || mem.writesCU != prevWrites {
		t.Fatalf("Disable(17890) accidentally disabled third-party proxy on 7890")
	}

	// ForceDisable resets unconditionally.
	if err := mgr.ForceDisable(); err != nil {
		t.Fatalf("ForceDisable: %v", err)
	}
	if mem.current.Enabled {
		t.Fatalf("expected ProxyEnable=false after ForceDisable")
	}

	// Matching port Disable works cleanly (including per-scheme WinINet strings).
	mem.current = ProxySetting{
		Enabled:  true,
		Server:   "http=127.0.0.1:17890;https=127.0.0.1:17890",
		Override: "<local>",
	}
	if err := mgr.Disable(17890); err != nil {
		t.Fatalf("Disable(17890) on per-scheme server: %v", err)
	}
	if mem.current.Enabled {
		t.Fatalf("expected per-scheme matching server to be disabled")
	}
}

func TestDisableForSIDSession0Fallback(t *testing.T) {
	const userSID = "S-1-5-21-3623811015-3361044348-30300820-1013"
	const unmountedSID = "S-1-5-21-3623811015-3361044348-30300820-9999"

	mem := newMemRegistryBackend()
	mgr := NewManager(Options{Backend: mem})

	// Reject malformed / traversal SIDs.
	if err := mgr.DisableForSID(`S-1-5-21\..\Evil`, 17890); err == nil {
		t.Fatalf("expected malformed SID to be rejected")
	}

	// Unmounted user hive should succeed quietly without error.
	if err := mgr.DisableForSID(unmountedSID, 17890); err != nil {
		t.Fatalf("unmounted SID hive should not fail cleanup: %v", err)
	}

	// Third-party proxy port under HKEY_USERS\<SID> must not be clobbered.
	mem.users[userSID] = ProxySetting{
		Enabled:  true,
		Server:   "127.0.0.1:7890",
		Override: "<local>",
	}
	if err := mgr.DisableForSID(userSID, 17890); err != nil {
		t.Fatalf("DisableForSID third-party port: %v", err)
	}
	if !mem.users[userSID].Enabled {
		t.Fatalf("DisableForSID must not disable third-party port 7890")
	}

	// Own instance port under HKEY_USERS\<SID> is cleanly reset to ProxyEnable=0.
	mem.users[userSID] = ProxySetting{
		Enabled:  true,
		Server:   "127.0.0.1:17890",
		Override: "localhost;<local>",
	}
	if err := mgr.DisableForSID(userSID, 17890); err != nil {
		t.Fatalf("DisableForSID own port: %v", err)
	}
	if mem.users[userSID].Enabled {
		t.Fatalf("expected HKEY_USERS\\%s ProxyEnable=0", userSID)
	}
	if mem.users[userSID].Server != "127.0.0.1:17890" {
		t.Fatalf("expected ProxyServer string preserved on disable, got %q", mem.users[userSID].Server)
	}
}

func TestDetectHostNetworkWithAndWithoutTailscale(t *testing.T) {
	// Case 1: Standard LAN only (no active Tailscale interface).
	// 100.64.0.0/10 and fd7a:115c:a1e0::/48 MUST NOT appear in TUNExcludePrefixes.
	lanOnly := []InterfaceSnapshot{
		{
			Name:     "Loopback Pseudo-Interface 1",
			Up:       true,
			Loopback: true,
			Addrs:    []netip.Addr{netip.MustParseAddr("127.0.0.1")},
		},
		{
			Name:  "WLAN",
			Up:    true,
			Addrs: []netip.Addr{netip.MustParseAddr("192.168.31.50"), netip.MustParseAddr("fe80::1234")},
		},
		{
			// Down Tailscale adapter must NOT trigger TailscaleActive.
			Name:  "Tailscale",
			Up:    false,
			Addrs: []netip.Addr{netip.MustParseAddr("100.101.102.103")},
		},
	}

	netNoTS := detectHostNetwork(lanOnly, func() string { return "tail99.ts.net" })
	if netNoTS.TailscaleActive {
		t.Fatalf("expected TailscaleActive=false when Tailscale NIC is down")
	}
	if slices.Contains(netNoTS.TUNExcludePrefixes, "100.64.0.0/10") ||
		slices.Contains(netNoTS.TUNExcludePrefixes, "fd7a:115c:a1e0::/48") {
		t.Fatalf("CGNAT/Tailscale prefixes leaked without active Tailscale: %v", netNoTS.TUNExcludePrefixes)
	}
	for _, required := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7"} {
		if !slices.Contains(netNoTS.TUNExcludePrefixes, required) {
			t.Fatalf("missing required base LAN exclude %s in %v", required, netNoTS.TUNExcludePrefixes)
		}
	}

	// Verify all returned prefixes are valid canonical CIDRs for sing-box route_exclude_address.
	for _, raw := range netNoTS.TUNExcludePrefixes {
		pfx, err := netip.ParsePrefix(raw)
		if err != nil || pfx.Masked() != pfx {
			t.Fatalf("non-canonical or invalid CIDR %q: %v", raw, err)
		}
	}

	// Case 2: Active Tailscale interface with 100.64.0.0/10 IPv4 and MagicDNS suffix.
	withTS := append(slices.Clone(lanOnly[:2]), InterfaceSnapshot{
		Name: "Tailscale",
		Up:   true,
		Addrs: []netip.Addr{
			netip.MustParseAddr("100.88.42.9"),
			netip.MustParseAddr("fd7a:115c:a1e0::1234"),
		},
	})
	netTS := detectHostNetwork(withTS, func() string {
		return ExtractMagicDNSSuffix("lan, TailABC12.ts.net.; localdomain")
	})
	if !netTS.TailscaleActive {
		t.Fatalf("expected TailscaleActive=true")
	}
	if netTS.TailscaleInterface != "Tailscale" {
		t.Fatalf("want TailscaleInterface=Tailscale, got %q", netTS.TailscaleInterface)
	}
	if netTS.TailscaleIPv4 != "100.88.42.9" {
		t.Fatalf("want TailscaleIPv4=100.88.42.9, got %q", netTS.TailscaleIPv4)
	}
	if netTS.MagicDNSSuffix != "tailabc12.ts.net" {
		t.Fatalf("want MagicDNSSuffix=tailabc12.ts.net, got %q", netTS.MagicDNSSuffix)
	}
	if !slices.Contains(netTS.TUNExcludePrefixes, "100.64.0.0/10") ||
		!slices.Contains(netTS.TUNExcludePrefixes, "fd7a:115c:a1e0::/48") {
		t.Fatalf("expected Tailscale prefixes in TUNExcludePrefixes, got %v", netTS.TUNExcludePrefixes)
	}
	for _, raw := range netTS.TUNExcludePrefixes {
		pfx, err := netip.ParsePrefix(raw)
		if err != nil || pfx.Masked() != pfx {
			t.Fatalf("non-canonical or invalid CIDR %q: %v", raw, err)
		}
	}

	// Case 3: ISP / campus Wi-Fi physical NIC (e.g. WLAN) assigned a 100.64.0.0/10
	// CGNAT IPv4 WITHOUT a "Tailscale" interface name and WITHOUT Tailscale's
	// fd7a:115c:a1e0::/48 ULA MUST NOT trigger TailscaleActive or exclude 100.64.0.0/10.
	cgnatWLAN := []InterfaceSnapshot{
		{
			Name:     "Loopback Pseudo-Interface 1",
			Up:       true,
			Loopback: true,
			Addrs:    []netip.Addr{netip.MustParseAddr("127.0.0.1")},
		},
		{
			Name: "WLAN",
			Up:   true,
			Addrs: []netip.Addr{
				netip.MustParseAddr("100.64.1.5"),
				netip.MustParseAddr("fe80::abcd"),
			},
		},
	}
	netCGNAT := detectHostNetwork(cgnatWLAN, func() string { return "campus.ts.net" })
	if netCGNAT.TailscaleActive {
		t.Fatalf("expected TailscaleActive=false on plain WLAN with ISP CGNAT 100.64.1.5, got %+v", netCGNAT)
	}
	if netCGNAT.TailscaleIPv4 != "" || netCGNAT.TailscaleInterface != "" || netCGNAT.MagicDNSSuffix != "" {
		t.Fatalf("expected empty Tailscale metadata on plain CGNAT WLAN, got %+v", netCGNAT)
	}
	if slices.Contains(netCGNAT.TUNExcludePrefixes, "100.64.0.0/10") ||
		slices.Contains(netCGNAT.TUNExcludePrefixes, "fd7a:115c:a1e0::/48") {
		t.Fatalf("TUNExcludePrefixes must not contain 100.64.0.0/10 or fd7a::/48 on ISP CGNAT: %v", netCGNAT.TUNExcludePrefixes)
	}

	// Case 4: Custom-named tunnel interface carrying Tailscale's fd7a:115c:a1e0::/48 ULA
	// plus 100.64.1.5 still detects TailscaleActive=true and extracts TailscaleIPv4.
	renamedTS := []InterfaceSnapshot{
		{
			Name: "utun7",
			Up:   true,
			Addrs: []netip.Addr{
				netip.MustParseAddr("100.64.1.5"),
				netip.MustParseAddr("fd7a:115c:a1e0::5"),
			},
		},
	}
	netRenamedTS := detectHostNetwork(renamedTS, nil)
	if !netRenamedTS.TailscaleActive || netRenamedTS.TailscaleIPv4 != "100.64.1.5" {
		t.Fatalf("expected TailscaleActive=true with TailscaleIPv4=100.64.1.5 on fd7a: ULA NIC, got %+v", netRenamedTS)
	}
}

type mockUWPBackend struct {
	supported  bool
	containers []string
	exempted   []string
	added      []string
}

func (m *mockUWPBackend) Supported() bool               { return m.supported }
func (m *mockUWPBackend) Containers() ([]string, error) { return m.containers, nil }
func (m *mockUWPBackend) Exempted() ([]string, error)   { return m.exempted, nil }
func (m *mockUWPBackend) Exempt(sids []string) error {
	m.added = append(m.added, sids...)
	m.exempted = append(m.exempted, sids...)
	return nil
}

func TestUWPLoopbackExemption(t *testing.T) {
	sidA := "S-1-15-2-111-222-333-444-555-666-777"
	sidB := "S-1-15-2-999-888-777-666-555-444-333"
	userSID := "S-1-5-21-100-200-300-1001" // non-AppContainer SID must be ignored

	mock := &mockUWPBackend{
		supported:  true,
		containers: []string{sidB, userSID, sidA, sidA},
		exempted:   []string{sidA, "S-1-15-2-404-404"}, // stale uninstalled SID ignored in numerator
	}

	st := UWPLoopbackStatusWith(mock)
	if !st.Supported || st.Total != 2 || st.Exempted != 1 {
		t.Fatalf("unexpected UWPStatus: %+v", st)
	}

	args, err := buildCheckNetIsolationArgs([]string{sidB, sidA, sidB})
	if err != nil || len(args) != 2 {
		t.Fatalf("unexpected CheckNetIsolation args: %v (err=%v)", args, err)
	}
	if _, err := buildCheckNetIsolationArgs([]string{userSID}); err == nil {
		t.Fatalf("expected non-AppContainer SID to be rejected")
	}

	added, err := ExemptAllUWPWith(mock)
	if err != nil || added != 1 {
		t.Fatalf("want 1 newly exempted container, got %d (err=%v)", added, err)
	}
	if len(mock.added) != 1 || mock.added[0] != sidB {
		t.Fatalf("expected only %s to be exempted, got %v", sidB, mock.added)
	}

	// Second call is idempotent (0 newly exempted).
	added, err = ExemptAllUWPWith(mock)
	if err != nil || added != 0 {
		t.Fatalf("want 0 on idempotent ExemptAllUWPWith, got %d (err=%v)", added, err)
	}
}
