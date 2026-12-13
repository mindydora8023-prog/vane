package androidbind

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	stdos "os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
)

func TestDeriveTunDNSServers(t *testing.T) {
	// 1. Default sing-box Android TUN case: DNSServers is empty, derive peer IPs from /30 and /126.
	opts := &tun.Options{
		MTU:          1400,
		Inet4Address: []netip.Prefix{netip.MustParsePrefix("172.19.0.1/30")},
		Inet6Address: []netip.Prefix{netip.MustParsePrefix("fdfe:dcba:9876::1/126")},
	}
	got := deriveTunDNSServers(opts)
	want := []string{"172.19.0.2", "fdfe:dcba:9876::2"}
	if !slices.Equal(got, want) {
		t.Fatalf("deriveTunDNSServers() = %v, want %v", got, want)
	}

	// 2. Explicit DNSServers take precedence when populated.
	explicit := &tun.Options{
		Inet4Address: []netip.Prefix{netip.MustParsePrefix("172.19.0.1/30")},
		DNSServers:   []netip.Addr{netip.MustParseAddr("1.1.1.1")},
	}
	if gotExplicit := deriveTunDNSServers(explicit); !slices.Equal(gotExplicit, []string{"1.1.1.1"}) {
		t.Fatalf("deriveTunDNSServers(explicit) = %v, want [1.1.1.1]", gotExplicit)
	}

	// 3. Single-host /32 and /128 prefixes have no peer address and must not overflow subnet.
	hostOnly := &tun.Options{
		Inet4Address: []netip.Prefix{netip.MustParsePrefix("172.19.0.1/32")},
		Inet6Address: []netip.Prefix{netip.MustParsePrefix("fdfe:dcba:9876::1/128")},
	}
	if gotHostOnly := deriveTunDNSServers(hostOnly); len(gotHostOnly) != 0 {
		t.Fatalf("deriveTunDNSServers(/32,/128) = %v, want empty", gotHostOnly)
	}
}

func TestUpdateDefaultInterfaceDeduplicates5GCapabilitiesCallbacks(t *testing.T) {
	adp := newAndroidPlatformAdapter(nil)
	mon := adp.CreateDefaultInterfaceMonitor(nil)

	notifyCount := 0
	el := mon.RegisterCallback(func(_ *control.Interface, _ int) {
		notifyCount++
	})
	defer mon.UnregisterCallback(el)

	// Switch from initial wlan0 (index 1) to 5G wwan3 (index 24) -> interface changed!
	if !adp.updateDefaultInterface("wwan3", 24, true, false) {
		t.Fatal("expected interface change wlan0 -> wwan3 to return true")
	}
	if notifyCount != 1 {
		t.Fatalf("notifyCount = %d, want 1", notifyCount)
	}

	// Repeated 5G signal-strength / bandwidth callbacks with identical wwan3 state -> must be no-op!
	for i := 0; i < 5; i++ {
		if adp.updateDefaultInterface("wwan3", 24, true, false) {
			t.Fatalf("duplicate wwan3 callback #%d must return false (no network reset)", i+1)
		}
	}
	if notifyCount != 1 {
		t.Fatalf("notifyCount after duplicate callbacks = %d, want 1", notifyCount)
	}

	// Metadata-only change (e.g. metered flag toggle on same interface) updates state without tearing down interface monitor.
	if adp.updateDefaultInterface("wwan3", 24, false, false) {
		t.Fatal("metadata-only update on same wwan3 interface must not report physical interface switch")
	}
	if notifyCount != 1 {
		t.Fatalf("notifyCount after metadata-only update = %d, want 1", notifyCount)
	}

	// Switch back to wlan0 (index 30) -> interface changed!
	if !adp.updateDefaultInterface("wlan0", 30, false, false) {
		t.Fatal("expected interface change wwan3 -> wlan0 to return true")
	}
	if notifyCount != 2 {
		t.Fatalf("notifyCount = %d, want 2", notifyCount)
	}
}

type noopBridge struct{}

func (noopBridge) ProtectSocket(fd int32) error              { return nil }
func (noopBridge) OpenTun(optionsJSON string) (int32, error) { return -1, nil }
func (noopBridge) FindConnectionOwner(int32, string, int32, string, int32) (int32, error) {
	return -1, nil
}
func (noopBridge) PackageNameByUID(uid int32) (string, error) { return "", nil }
func (noopBridge) SealSecret(plain []byte) ([]byte, error)    { return plain, nil }
func (noopBridge) OpenSecret(sealed []byte) ([]byte, error)   { return sealed, nil }
func (noopBridge) OnEvent(eventType, payloadJSON string)      {}
func (noopBridge) WriteLog(message string)                    {}

func TestRebuildAndFlushCacheDBSeedNetworkManagerInterfaces(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	mixedPort := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	dataDir := t.TempDir()
	cacheDB := filepath.Join(dataDir, "cache.db")
	local := config.DefaultLocalConfig(mixedPort)
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:      &config.Config{},
		Local:       local,
		Platform:    compiler.PlatformAndroid,
		CacheDBPath: cacheDB,
		ListenAddr:  "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	// Enable AutoDetectInterface (as Android TUN mode does) so DefaultDialer requires
	// NetworkManager.NetworkInterfaces() to be seeded on every new Box instance.
	plan.Options.Route.AutoDetectInterface = true

	adp := newAndroidPlatformAdapter(noopBridge{})
	adp.updateDefaultInterface("wwan3", 24, true, false)

	mgr := engine.NewManager(engine.ManagerOptions{
		DataDir:           dataDir,
		PlatformInterface: adp,
	})
	defer func() { _ = mgr.Close() }()

	if err := mgr.Rebuild(ctx, plan.Options, plan.Selections, false); err != nil {
		t.Fatalf("initial Rebuild: %v", err)
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	probeViaProxy := func(stage string) {
		t.Helper()
		tr := &http.Transport{Proxy: http.ProxyURL(proxyURL)}
		defer tr.CloseIdleConnections()
		client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
		resp, derr := client.Get(srv.URL)
		if derr != nil {
			t.Fatalf("%s proxy GET failed (missing seeded NetworkManager interfaces?): %v", stage, derr)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("%s status = %d, want 204", stage, resp.StatusCode)
		}
	}

	probeViaProxy("after-first-rebuild")

	// Rebuild and FlushCacheDB WITHOUT calling updateDefaultInterface again:
	// the new Box's NetworkManager MUST still inherit wwan3 via Initialize/Start!
	if err := mgr.Rebuild(ctx, plan.Options, plan.Selections, false); err != nil {
		t.Fatalf("second Rebuild: %v", err)
	}
	probeViaProxy("after-second-rebuild")

	if err := mgr.FlushCacheDB(ctx, cacheDB, plan.Options, plan.Selections, false); err != nil {
		t.Fatalf("FlushCacheDB: %v", err)
	}
	probeViaProxy("after-flush-cachedb")

	// Also verify closed Box monitors were cleaned up (exactly 1 active monitor).
	adp.mu.Lock()
	activeMonitors := len(adp.monitors)
	adp.mu.Unlock()
	if activeMonitors != 1 {
		t.Fatalf("activeMonitors = %d, want 1 (no leaked monitors across rebuilds)", activeMonitors)
	}
}

func TestMigrateLegacyV1IfNeededSeedsVaneYAMLFromParentFilesDir(t *testing.T) {
	filesDir := t.TempDir()
	coreDir := filepath.Join(filesDir, "core")
	legacyShared := `{
  "schemaVersion": 1,
  "providers": [
    {"id": "main", "name": "主力", "kind": "subscription", "url": "https://sub.example.com/clash", "enabled": true, "updateHours": 24}
  ],
  "routeGroups": []
}`
	if err := stdos.WriteFile(filepath.Join(filesDir, "shared.json"), []byte(legacyShared), 0o600); err != nil {
		t.Fatalf("write legacy shared.json: %v", err)
	}

	migrateLegacyV1IfNeeded(coreDir)

	yamlBytes, err := stdos.ReadFile(filepath.Join(coreDir, config.YAMLFileName))
	if err != nil {
		t.Fatalf("expected migrated vane.yaml in %s: %v", coreDir, err)
	}
	if !strings.Contains(string(yamlBytes), "https://sub.example.com/clash") {
		t.Fatalf("migrated vane.yaml missing provider URL:\n%s", string(yamlBytes))
	}
}

type captureTunBridge struct {
	noopBridge
	lastOptionsJSON string
}

func (b *captureTunBridge) OpenTun(optionsJSON string) (int32, error) {
	b.lastOptionsJSON = optionsJSON
	return -1, fmt.Errorf("expected test stop after payload capture")
}

func TestOpenTunForwardsHTTPProxyPlatformOptions(t *testing.T) {
	bridge := &captureTunBridge{}
	adp := newAndroidPlatformAdapter(bridge)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	mixedPort := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	ctx := context.Background()
	local := config.DefaultLocalConfig(mixedPort)
	plan, err := compiler.Compile(ctx, compiler.CompileInput{
		Config:     &config.Config{},
		Local:      local,
		Platform:   compiler.PlatformAndroid,
		AndroidTUN: true,
		ListenAddr: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	mgr := engine.NewManager(engine.ManagerOptions{
		DataDir:           t.TempDir(),
		PlatformInterface: adp,
	})
	defer func() { _ = mgr.Close() }()

	_ = mgr.Rebuild(ctx, plan.Options, plan.Selections, false)
	wantPort := fmt.Sprintf(`"httpProxyPort":%d`, mixedPort)
	if !strings.Contains(bridge.lastOptionsJSON, `"httpProxyEnabled":true`) ||
		!strings.Contains(bridge.lastOptionsJSON, `"httpProxyServer":"127.0.0.1"`) ||
		!strings.Contains(bridge.lastOptionsJSON, wantPort) {
		t.Fatalf("OpenTun payload missing HTTP proxy options: %s", bridge.lastOptionsJSON)
	}
}
