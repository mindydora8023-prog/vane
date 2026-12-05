package main

// The bridge, exercised on a workstation.
//
// These tests start the real mihomo engine in this process, which is the only way to know
// that the pieces fit: the config the compiler writes, the driver that applies it, the
// controller it starts, and the API server that sits in front of both. On Windows they run
// with -tags "with_gvisor,cmfa" like the CI build, so a build-tag mistake surfaces here
// rather than on a phone.
//
// The one thing they cannot test is a TUN descriptor, because opening a real one needs
// root. So the VPN transition is tested for its bookkeeping - the store's takeover flag,
// the descriptor the compiler sees - and the engine's own handling of a descriptor is left
// to the device.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/routes"
)

// testRootDir is this test binary's own temporary root.
//
// It exists instead of t.TempDir() because mihomo is a process global and keeps working
// after a test returns: an in-flight DNS or fallback goroutine can reach
// mmdb.IPInstance() a moment later, and that call opens geoip.metadb from the engine's
// home directory. With t.TempDir() Go deletes that directory the instant the test
// returns, so the engine's own late call finds nothing and - being mihomo - calls
// log.Fatalln, which kills the test binary from a goroutine that has nothing to do with
// the test that just passed.
//
// A directory that lives until the process exits is what a phone has: :vpn owns one
// filesDir/data/core for the whole life of the process. The tests get the same
// guarantee, and still leave nothing behind.
var testRootDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "vane-bridge-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create the test root: %v\n", err)
		os.Exit(1)
	}
	testRootDir = dir
	code := m.Run()
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintf(os.Stderr, "remove the test root %s: %v\n", dir, err)
	}
	os.Exit(code)
}

// testTempDir makes a directory that outlives the test but not the process.
func testTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(testRootDir, "case-*")
	if err != nil {
		t.Fatalf("create a test directory: %v", err)
	}
	return dir
}

// testAssets finds the rule data the compiler stages.
//
// The shipped assets are gitignored, so a checkout may not have them and CI fetches them
// into the Android asset directory instead. Either location is the real data; the
// placeholder below is the last resort, and only works for a config that never asks a
// GEOIP rule to match.
func testAssets(t *testing.T) string {
	t.Helper()

	candidates := []string{
		filepath.Join("..", "..", "resources"),
		filepath.Join("..", "..", "android", "app", "src", "main", "assets", "vane"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(filepath.Join(candidate, "geo", "geoip.metadb")); err == nil {
			return candidate
		}
	}

	dir := testTempDir(t)
	for _, sub := range []string{"geo", "rules"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	// A placeholder database: the compiler copies it, and the engine does not read it
	// until a GEOIP rule matches, which none of these configs does.
	if err := os.WriteFile(filepath.Join(dir, "geo", "geoip.metadb"), []byte("test"), 0o644); err != nil {
		t.Fatalf("write geoip.metadb: %v", err)
	}
	shared := config.DefaultShared()
	names := map[string]bool{}
	for _, group := range shared.RouteGroups {
		for _, ref := range group.Services {
			names[string(ref)] = true
		}
	}
	// The default config's services map to these files; a missing one is a warning, not a
	// failure, so an empty placeholder is enough.
	for name := range names {
		file := "geosite-" + name + ".mrs"
		if err := os.WriteFile(filepath.Join(dir, "rules", file), []byte("test"), 0o644); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "rules", "geoip-cn.mrs"), []byte("test"), 0o644); err != nil {
		t.Fatalf("write geoip-cn.mrs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rules", "geoip-private.mrs"), []byte("test"), 0o644); err != nil {
		t.Fatalf("write geoip-private.mrs: %v", err)
	}
	return dir
}

// testConfig compiles a minimal config the embedded engine can run without a phone.
//
// No TUN and no proxy port conflict: it listens on a chosen loopback port, so the test can
// assert that the controller answered rather than that something did.
func testConfig(t *testing.T, workDir, controllerAddr, secret string) []byte {
	t.Helper()
	shared := config.DefaultShared()
	local := config.NewLocal()
	// A free mixed port, not the default: a test must never bind 17890, because the
	// developer's own client may be using it and a failure there would look like a
	// compile bug.
	local.MixedPort = freePort(t)

	res, err := compileForTest(t, workDir, shared, local, controllerAddr, secret)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return res
}

// compileForTest builds the document through the real compiler.
//
// A hand-written YAML would have tested the engine and nothing else. The compiler decides
// which rule files are staged, what the rule providers point at and what the DNS block
// says; a driver started on a document the compiler never produces is a driver tested
// against a fiction, and the difference would show up on the phone instead of here.
//
// workDir is the caller's, not a fresh temporary directory: the compiler stages
// geoip.metadb and ./rules/*.mrs into it, and the engine resolves those paths against its
// own home directory. Compiling into one directory and starting the engine on another
// would produce a config whose providers point at files that are not there - which is
// exactly the failure this signature prevents.
func compileForTest(t *testing.T, workDir string, shared config.SharedConfig, local config.LocalConfig, addr, secret string) ([]byte, error) {
	t.Helper()
	res, err := routes.Compile(routes.CompileInput{
		Shared:           shared,
		Local:            local,
		AssetsDir:        testAssets(t),
		WorkDir:          workDir,
		ControllerAddr:   addr,
		ControllerSecret: secret,
	})
	if err != nil {
		return nil, err
	}
	// The engine resolves geoip.metadb and ./rules/*.mrs against its home directory,
	// which is the work directory. Asserting the staged files exist here turns a missing
	// asset into a test failure that names the file, instead of mihomo's fatal
	// "Can't load MMDB" several layers later.
	for _, staged := range res.StagedAssets {
		path := filepath.Join(workDir, staged)
		if strings.HasSuffix(staged, ".metadb") {
			path = filepath.Join(workDir, staged)
		} else if strings.HasSuffix(staged, ".mrs") {
			path = filepath.Join(workDir, "rules", staged)
		}
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("the compiler reported staging %q but %s is missing: %w", staged, path, err)
		}
	}
	return res.ConfigYAML, nil
}

// freePort asks the operating system for a port nothing is listening on.
func freePort(t *testing.T) int {
	t.Helper()
	addr, err := engine.PickFreeLoopbackAddr()
	if err != nil {
		t.Fatalf("pick a free port: %v", err)
	}
	_, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split %q: %v", addr, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse %q: %v", portText, err)
	}
	return port
}

// waitReady polls the controller until it answers, or fails the test.
func waitReady(t *testing.T, addr, secret string) {
	t.Helper()
	controller := engine.NewController(addr, secret)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := controller.WaitForController(ctx, 20*time.Second); err != nil {
		t.Fatalf("the controller at %s never answered: %v", addr, err)
	}
}

func TestEmbeddedDriverLifecycleAndController(t *testing.T) {
	addr, err := engine.PickFreeLoopbackAddr()
	if err != nil {
		t.Fatalf("pick a port: %v", err)
	}
	secret := "test-secret"
	workDir := testTempDir(t)
	configBytes := testConfig(t, workDir, addr, secret)

	driver := NewEmbeddedDriver()

	// The hooks are installed before the start, because mihomo reads them when a socket
	// is created: installing them afterwards would leave the first connections exposed.
	var protectedCalls int
	driver.SetHooks(
		func(int) bool { protectedCalls++; return true },
		func(string, string, int, string, int) string { return "dev.vane.android" },
	)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	info, err := driver.Start(ctx, engine.RunConfig{
		ConfigBytes:      configBytes,
		WorkDir:          workDir,
		ControllerAddr:   addr,
		ControllerSecret: secret,
		Mode:             engine.ModeSystemProxy,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if info.ControllerEndpoint != addr {
		t.Errorf("endpoint = %q, want %q", info.ControllerEndpoint, addr)
	}
	if info.PID != 0 {
		t.Errorf("an embedded engine has no PID, got %d", info.PID)
	}

	controller := engine.NewController(addr, secret)

	// The controller answers, which proves the apply started the HTTP server.
	version, err := controller.Version(ctx)
	if err != nil {
		t.Fatalf("the controller did not answer /version: %v", err)
	}
	if strings.TrimSpace(version.Version) == "" {
		t.Error("the controller reported no version")
	}

	// The proxy table is readable, which is what every screen depends on.
	proxies, err := controller.GetProxies(ctx)
	if err != nil {
		t.Fatalf("the controller did not answer /proxies: %v", err)
	}
	if len(proxies) == 0 {
		t.Error("the proxy table is empty")
	}

	// PATCH /configs is the embed-mode check. Under the cmfa build's default the endpoint
	// is not registered at all, so a successful mode switch is proof that the driver
	// turned embed mode off - which is the one difference between a phone and the
	// Windows build that the UI would notice.
	if err := controller.SetMode(ctx, engine.ProxyModeGlobal); err != nil {
		t.Fatalf("the mode switch was refused, so embed mode was left on: %v", err)
	}

	// A reload keeps the controller where it was.
	if err := driver.Reload(ctx, configBytes); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	waitReady(t, addr, secret)

	status, err := driver.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.Running {
		t.Error("Status reports not running after a successful start")
	}

	// A second start without a stop is refused: two applies over one TUN device is how a
	// phone ends up with two readers of the same descriptor.
	if _, err := driver.Start(ctx, engine.RunConfig{
		ConfigBytes: configBytes, WorkDir: workDir,
		ControllerAddr: addr, ControllerSecret: secret, Mode: engine.ModeSystemProxy,
	}); err == nil {
		t.Error("a second Start was accepted")
	}

	if err := driver.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// Stop is idempotent: Android revokes a VPN and then destroys the service.
	if err := driver.Stop(ctx); err != nil {
		t.Fatalf("Stop twice: %v", err)
	}
	if err := driver.Reload(ctx, configBytes); err != engine.ErrNotRunning {
		t.Errorf("Reload after Stop = %v, want ErrNotRunning", err)
	}
}

// TestEmbeddedDriverRestartsCleanly covers the transition the phone actually makes.
//
// Turning the VPN on is a stop followed by a start, because the descriptor arrives only
// when the platform establishes the tunnel: a driver that could start once and never
// again would work in every test and fail the first time a user toggled the switch.
func TestEmbeddedDriverRestartsCleanly(t *testing.T) {
	driver := NewEmbeddedDriver()
	driver.SetHooks(
		func(int) bool { return true },
		func(string, string, int, string, int) string { return "" },
	)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	for cycle := 1; cycle <= 2; cycle++ {
		addr, err := engine.PickFreeLoopbackAddr()
		if err != nil {
			t.Fatalf("cycle %d: pick a port: %v", cycle, err)
		}
		secret := fmt.Sprintf("test-secret-%d", cycle)
		workDir := testTempDir(t)
		configBytes := testConfig(t, workDir, addr, secret)

		if _, err := driver.Start(ctx, engine.RunConfig{
			ConfigBytes:      configBytes,
			WorkDir:          workDir,
			ControllerAddr:   addr,
			ControllerSecret: secret,
			Mode:             engine.ModeTUN,
		}); err != nil {
			t.Fatalf("cycle %d: Start: %v", cycle, err)
		}

		// A fresh controller answering on the port of this cycle is the proof that the
		// restart re-bound the listener rather than leaving the previous one behind.
		controller := engine.NewController(addr, secret)
		if _, err := controller.WaitForController(ctx, 20*time.Second); err != nil {
			t.Fatalf("cycle %d: the controller did not answer: %v", cycle, err)
		}
		if _, err := controller.Version(ctx); err != nil {
			t.Fatalf("cycle %d: /version: %v", cycle, err)
		}

		if err := driver.Stop(ctx); err != nil {
			t.Fatalf("cycle %d: Stop: %v", cycle, err)
		}
		status, err := driver.Status(ctx)
		if err != nil {
			t.Fatalf("cycle %d: Status: %v", cycle, err)
		}
		if status.Running {
			t.Fatalf("cycle %d: still running after Stop", cycle)
		}
	}
}

func TestBridgeInitServesLocalAPIWithoutVPN(t *testing.T) {
	dataDir := testTempDir(t)
	assetsDir := testAssets(t)

	b := NewBridge()
	if err := b.Init(dataDir, assetsDir, nil, nil); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() {
		if err := b.Shutdown(); err != nil {
			t.Logf("Shutdown: %v", err)
		}
	})

	endpoint := b.APIEndpoint()
	if endpoint == "" {
		t.Fatal("the API endpoint is empty")
	}
	token := b.APIToken()
	if token == "" {
		t.Fatal("the API token is empty")
	}
	if b.IsVPNRunning() {
		t.Error("the VPN reports running before it was started")
	}

	// The snapshot is what the whole UI is built from, and it must answer before the VPN
	// exists - that is the state a user is in while choosing a node.
	snapshot := getSnapshot(t, endpoint, token)
	if snapshot.Health == "" {
		t.Error("the snapshot has no health")
	}
	takeover, ok := snapshot.Takeover.(map[string]any)
	if !ok {
		t.Fatalf("takeover = %T", snapshot.Takeover)
	}
	if enabled, _ := takeover["enabled"].(bool); enabled {
		t.Error("takeover is on before the VPN was started")
	}
	if noSystemProxy, _ := takeover["noSystemProxy"].(bool); !noSystemProxy {
		t.Error("the Android bridge must always run with no system proxy")
	}

	// The method is the VPN's, and stays the VPN's while stopped. This is the bug that
	// shipped in 3A: the stop path wrote "system-proxy", so a stopped phone reported a
	// Windows mechanism it does not have.
	if method, _ := takeover["method"].(string); method != string(config.TakeoverTUN) {
		t.Errorf("takeover.method = %q, want %q", method, config.TakeoverTUN)
	}
	if backend, _ := takeover["proxyBackend"].(string); backend != "vpn" {
		t.Errorf("proxyBackend = %q, want vpn", backend)
	}

	// The capability block is what the Android page keys its navigation on.
	caps := snapshot.Capabilities
	if caps["platform"] != "android" {
		t.Errorf("capabilities.platform = %v", caps["platform"])
	}
	for _, name := range []string{"systemProxy", "windowsService", "uwpLoopback", "mcp"} {
		if on, _ := caps[name].(bool); on {
			t.Errorf("capabilities.%s is true on Android", name)
		}
	}
	if on, _ := caps["appSplitTunnel"].(bool); !on {
		t.Error("capabilities.appSplitTunnel is false on Android")
	}

	// And no system-proxy row exists to render.
	for _, entry := range snapshot.Entries {
		if entry["kind"] == "system-proxy" {
			t.Errorf("the Android snapshot carries a system-proxy entry: %v", entry)
		}
	}

	// The resolver list the platform reports is accepted and remembered. The addresses
	// are made up, which is fine: nothing resolves through them in this test, and the
	// point is that the call does not fail.
	if err := b.UpdateNetworks("223.5.5.5, 119.29.29.29\n1.1.1.1"); err != nil {
		t.Fatalf("UpdateNetworks: %v", err)
	}
	if got := b.UnderlyingDNS(); got != "223.5.5.5,119.29.29.29,1.1.1.1" {
		t.Errorf("UnderlyingDNS = %q", got)
	}

	// An empty list is a real answer - a network with no resolvers - and must be accepted
	// rather than skipped, or the engine would keep the previous network's servers.
	if err := b.UpdateNetworks(""); err != nil {
		t.Fatalf("UpdateNetworks with no addresses: %v", err)
	}
	if got := b.UnderlyingDNS(); got != "" {
		t.Errorf("UnderlyingDNS after an empty update = %q, want empty", got)
	}
}

// snapshotShape is the part of the snapshot this test reads.
type snapshotShape struct {
	InstanceID   string           `json:"instanceId"`
	Version      string           `json:"version"`
	Health       string           `json:"health"`
	Mode         string           `json:"mode"`
	Capabilities map[string]any   `json:"capabilities"`
	Takeover     any              `json:"takeover"`
	Entries      []map[string]any `json:"entries"`
	Routes       []any            `json:"routes"`
	Alerts       []any            `json:"alerts"`
	Sync         map[string]any   `json:"sync"`
}

// getSnapshot reads the snapshot over loopback with the token.
func getSnapshot(t *testing.T, endpoint, token string) snapshotShape {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+endpoint+"/v1/snapshot", nil)
	if err != nil {
		t.Fatalf("build the request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/snapshot: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read the body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/snapshot = %d: %s", resp.StatusCode, body)
	}

	var snapshot snapshotShape
	if err := json.Unmarshal(body, &snapshot); err != nil {
		t.Fatalf("the snapshot is not JSON: %v", err)
	}
	return snapshot
}

func TestBridgeRefusesASecondInit(t *testing.T) {
	dataDir := testTempDir(t)
	b := NewBridge()
	if err := b.Init(dataDir, testAssets(t), nil, nil); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = b.Shutdown() })

	if err := b.Init(dataDir, "", nil, nil); err == nil {
		t.Error("a second Init was accepted")
	}
}

func TestBridgeShutdownIsIdempotent(t *testing.T) {
	b := NewBridge()
	if err := b.Init(testTempDir(t), testAssets(t), nil, nil); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := b.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	// Android revokes a VPN and then destroys the service; a second shutdown must not be
	// an error, or the caller's error handling decides whether the first one worked.
	if err := b.Shutdown(); err != nil {
		t.Fatalf("Shutdown twice: %v", err)
	}
	if b.APIEndpoint() != "" {
		t.Error("the endpoint survived a shutdown")
	}
}

func TestBridgeRefusesABadDescriptor(t *testing.T) {
	b := NewBridge()
	// Not initialised: the honest error, rather than a nil dereference.
	if err := b.StartVPN(0); err == nil {
		t.Error("descriptor 0 was accepted")
	}
	if err := b.StartVPN(-1); err == nil {
		t.Error("a negative descriptor was accepted")
	}
}

func TestSplitListDropsBlanksAndDuplicates(t *testing.T) {
	// A phone reports the same resolver on several networks, and a repeated entry is a
	// duplicate query on every cache miss.
	got := splitList(" 1.1.1.1 , 8.8.8.8\n1.1.1.1;;  8.8.4.4\t")
	want := []string{"1.1.1.1", "8.8.8.8", "8.8.4.4"}
	if len(got) != len(want) {
		t.Fatalf("splitList = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("splitList[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestProtoNumber(t *testing.T) {
	if got := protoNumber("udp"); got != 17 {
		t.Errorf("protoNumber(udp) = %d, want 17", got)
	}
	if got := protoNumber("tcp"); got != 6 {
		t.Errorf("protoNumber(tcp) = %d, want 6", got)
	}
}

// newTestBridge starts a bridge against a fresh data dir and shuts it down on cleanup.
func newTestBridge(t *testing.T) *Bridge {
	t.Helper()
	b := NewBridge()
	if err := b.Init(testTempDir(t), testAssets(t), nil, nil); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() {
		if err := b.Shutdown(); err != nil {
			t.Logf("Shutdown: %v", err)
		}
	})
	return b
}

// TestStopVPNClearsAStaleTakeover is the switch-deadlock regression: a killed process
// leaves local.json saying takeover=true with no descriptor, and the switch-off path calls
// StopVPN with tunFd==0. StopVPN must still clear the flag, or a tap on the switch can
// never leave the on state because the only writer that clears it runs here.
func TestStopVPNClearsAStaleTakeover(t *testing.T) {
	b := newTestBridge(t)
	if err := b.app.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = true
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		t.Fatalf("seed takeover: %v", err)
	}
	if b.IsVPNRunning() {
		t.Fatal("the VPN reports running with no descriptor")
	}
	if err := b.StopVPN(); err != nil {
		t.Fatalf("StopVPN: %v", err)
	}
	if b.app.Store().Local().TakeoverEnabled {
		t.Error("StopVPN left a stale takeover flag set with no descriptor")
	}
}

// TestMarkVPNStoppedRecordsTheReason covers establish()==null and onRevoke: there is no
// descriptor to stop, yet the stored flag must be cleared and the reason made observable.
func TestMarkVPNStoppedRecordsTheReason(t *testing.T) {
	b := newTestBridge(t)
	if err := b.app.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = true
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		t.Fatalf("seed takeover: %v", err)
	}
	if err := b.MarkVPNStopped("establish returned null"); err != nil {
		t.Fatalf("MarkVPNStopped: %v", err)
	}
	if b.app.Store().Local().TakeoverEnabled {
		t.Error("MarkVPNStopped left the takeover flag set")
	}
	if got := b.LastError(); got != "establish returned null" {
		t.Errorf("LastError = %q, want the stopped reason", got)
	}
}

// TestSnapshotTakeoverFollowsTheDescriptor is the single-source-of-truth guard: the
// snapshot must report the live descriptor, never the stored flag. A stale flag with no
// descriptor reads off; a descriptor with no stored flag reads on.
func TestSnapshotTakeoverFollowsTheDescriptor(t *testing.T) {
	b := newTestBridge(t)
	if err := b.app.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = true
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		t.Fatalf("seed takeover: %v", err)
	}
	snap := getSnapshot(t, b.APIEndpoint(), b.APIToken())
	if enabled, _ := snap.Takeover.(map[string]any)["enabled"].(bool); enabled {
		t.Error("snapshot claims takeover with no descriptor (stale flag trusted)")
	}

	b.mu.Lock()
	b.tunFd = 4242
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.tunFd = 0
		b.mu.Unlock()
	}()
	snap = getSnapshot(t, b.APIEndpoint(), b.APIToken())
	if enabled, _ := snap.Takeover.(map[string]any)["enabled"].(bool); !enabled {
		t.Error("snapshot missed a live descriptor")
	}
}
