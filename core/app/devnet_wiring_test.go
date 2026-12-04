package app

// The DevNet wiring: when the machine's own network is read, what the system proxy's
// bypass list gets from it, and when that list may be rewritten.
//
// The bug these tests are about was invisible to a unit test of either half: the overlay
// knew about the tailnet and the proxy manager knew how to write a bypass list, but
// nothing connected them, so `vane.exe on` wrote a list with no tailnet in it and a
// tailnet that came up after Vane was never captured at all. Each test here therefore
// asserts the join - the compiled config AND the written state - rather than one side.

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/platform"
)

// tailscaleSuffix is the test tailnet's MagicDNS suffix.
const tailscaleSuffix = "tail000000.ts.net"

// tailscaleJSON is what `tailscale status --json` answers for one state.
//
// The peer is a named machine covered by the suffix, so the only per-address exclusion it
// contributes is this machine's own tailnet address - which is what makes
// `route-exclude-address` observable.
func tailscaleJSON(running bool) []byte {
	state := "Stopped"
	if running {
		state = "Running"
	}
	body := map[string]any{
		"BackendState": state,
		"TailscaleIPs": []string{"100.100.1.1"},
		"CurrentTailnet": map[string]any{
			"Name":            "example.ts.net",
			"MagicDNSSuffix":  tailscaleSuffix + ".",
			"MagicDNSEnabled": running,
		},
		"Peer": map[string]any{
			"nodekey:1": map[string]any{
				"HostName":     "nas",
				"DNSName":      "nas." + tailscaleSuffix + ".",
				"TailscaleIPs": []string{"100.100.1.2"},
			},
		},
	}
	encoded, _ := json.Marshal(body)
	return encoded
}

// memSysProxyBackend is the machine's proxy setting in memory.
//
// It is used instead of the real WinINet backend so `go test` can never change this
// machine's proxy - the same reason the package has a no-op backend - while still letting
// a test see exactly what would have been written.
type memSysProxyBackend struct {
	mu     sync.Mutex
	state  platform.SysProxyState
	writes []platform.SysProxyState
}

// Read returns the current state.
func (b *memSysProxyBackend) Read() (platform.SysProxyState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state, nil
}

// Write applies a state and records it.
func (b *memSysProxyBackend) Write(state platform.SysProxyState) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state = state
	b.writes = append(b.writes, state)
	return nil
}

// Describe names the mechanism.
func (b *memSysProxyBackend) Describe() string { return "memory" }

// current is the state as it stands.
func (b *memSysProxyBackend) current() platform.SysProxyState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// writeCount is how many writes have happened.
func (b *memSysProxyBackend) writeCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.writes)
}

// recordingDriver stands in for mihomo, recording every config it was handed.
//
// The controller endpoints are real ones on a local listener, because the app reads its
// provider node names back from the engine after every start and reload; a driver that
// answered nothing would make those reads fail for a reason unrelated to the test.
type recordingDriver struct {
	mu      sync.Mutex
	starts  [][]byte
	reloads [][]byte
	server  *httptest.Server
}

// newRecordingDriver starts the stand-in controller and returns the driver over it.
func newRecordingDriver(t *testing.T) *recordingDriver {
	t.Helper()

	mux := http.NewServeMux()
	empty := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	mux.HandleFunc("/proxies", empty(`{"proxies":{}}`))
	mux.HandleFunc("/connections", empty(`{"downloadTotal":0,"uploadTotal":0,"connections":[]}`))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &recordingDriver{server: server}
}

// Start records the config and reports a controller the app can reach.
func (d *recordingDriver) Start(_ context.Context, cfg engine.RunConfig) (engine.RunningInfo, error) {
	d.mu.Lock()
	d.starts = append(d.starts, append([]byte(nil), cfg.ConfigBytes...))
	d.mu.Unlock()
	return engine.RunningInfo{
		ControllerEndpoint: strings.TrimPrefix(d.server.URL, "http://"),
		ControllerSecret:   "test-secret",
		PID:                4242,
		Mode:               cfg.Mode,
		StartedAt:          time.Now(),
	}, nil
}

// Reload records the config.
func (d *recordingDriver) Reload(_ context.Context, configBytes []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.starts) == 0 {
		return engine.ErrNotRunning
	}
	d.reloads = append(d.reloads, append([]byte(nil), configBytes...))
	return nil
}

// Stop forgets the started state.
func (d *recordingDriver) Stop(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.starts = nil
	return nil
}

// Status reports an engine that is running once it has been started.
func (d *recordingDriver) Status(context.Context) (engine.DriverStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return engine.DriverStatus{Running: len(d.starts) > 0, PID: 4242}, nil
}

// startCount is how many times the engine was started.
func (d *recordingDriver) startCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.starts)
}

// startedConfig is the config the engine was started with.
func (d *recordingDriver) startedConfig() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.starts) == 0 {
		return ""
	}
	return string(d.starts[len(d.starts)-1])
}

// reloadCount is how many reloads were applied.
func (d *recordingDriver) reloadCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.reloads)
}

// lastReload is the config the engine was last reloaded with.
func (d *recordingDriver) lastReload() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.reloads) == 0 {
		return ""
	}
	return string(d.reloads[len(d.reloads)-1])
}

// fakeLoopback is an app-container backend with nothing in it, so a test never opens the
// firewall API.
type fakeLoopback struct{}

func (fakeLoopback) Supported() bool               { return true }
func (fakeLoopback) Containers() ([]string, error) { return nil, nil }
func (fakeLoopback) Exempted() ([]string, error)   { return nil, nil }
func (fakeLoopback) Exempt([]string) error         { return nil }

// baselineProxy is the setting a machine arrives with: another client on its own port.
func baselineProxy() platform.SysProxyState {
	return platform.SysProxyState{
		Enabled: true,
		Server:  "127.0.0.1:7899",
		Bypass:  "localhost;127.*;<local>",
	}
}

// testApp builds an app whose machine-facing pieces are all in memory.
//
// NoSystemProxy is passed to New so the real WinINet backend is never constructed - the
// app is then switched to managed mode with the in-memory backend in its place. That
// ordering is what keeps `go test` from ever touching this machine's proxy setting.
func testApp(t *testing.T) (*App, *recordingDriver, *memSysProxyBackend, *bytes.Buffer) {
	t.Helper()

	assets := filepath.Join("..", "..", "resources")
	if _, err := os.Stat(filepath.Join(assets, "geo", "geoip.metadb")); err != nil {
		t.Skip("rule data not downloaded; run scripts/fetch-core.ps1")
	}

	driver := newRecordingDriver(t)
	backend := &memSysProxyBackend{state: baselineProxy()}
	logs := &bytes.Buffer{}

	a, err := New(Options{
		DataDir:       t.TempDir(),
		AssetsDir:     assets,
		NoSystemProxy: true,
		Version:       "test",
		Driver:        driver,
		Log:           log.New(logs, "", 0),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// The manager the app will use, over the in-memory backend and the real data
	// directory: the "before" file has to be exercised, because restoring it byte for
	// byte is half of what a takeover owes the machine.
	a.proxy = platform.NewProxyManager(backend, a.opts.DataDir, a.mixedPort())
	a.opts.NoSystemProxy = false
	a.uwp = platform.NewLoopbackManager(fakeLoopback{})

	t.Cleanup(func() { _ = a.Shutdown(context.Background()) })
	return a, driver, backend, logs
}

// startApp starts the app and fails the test if it did not.
func startApp(t *testing.T, a *App) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := a.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
}

// devnetFunc is a DevNet read that answers from a closure.
func devnetFunc(read func() []byte) func(context.Context, string, ...string) ([]byte, error) {
	return func(context.Context, string, ...string) ([]byte, error) {
		return read(), nil
	}
}

// flippable answers one state until it is flipped, which is how a tailnet that starts
// after Vane is reproduced.
type flippable struct {
	mu      sync.Mutex
	running bool
}

func (f *flippable) exec(context.Context, string, ...string) ([]byte, error) {
	f.mu.Lock()
	running := f.running
	f.mu.Unlock()
	return tailscaleJSON(running), nil
}

func (f *flippable) flip(running bool) {
	f.mu.Lock()
	f.running = running
	f.mu.Unlock()
}

// containsEntry reports whether a semicolon list carries one entry.
func containsEntry(list, entry string) bool {
	for _, part := range strings.Split(list, ";") {
		if strings.TrimSpace(part) == entry {
			return true
		}
	}
	return false
}

// TestStartPhase2ReadsTailscaleAndSeedsEngineAndProxy is the regression for the first bug.
//
// A tailnet that is up when Vane starts has to be in the very first compiled config and in
// the bypass list the first takeover writes: learning it on a later refresh means a window
// in which MagicDNS names and tailnet addresses are sent to the proxy.
func TestStartPhase2ReadsTailscaleAndSeedsEngineAndProxy(t *testing.T) {
	a, driver, backend, _ := testApp(t)
	a.devnetExec = devnetFunc(func() []byte { return tailscaleJSON(true) })

	startApp(t, a)

	view := a.DevNetView()
	if !view.TailscaleRunning {
		t.Error("the tailnet was not seen at startup")
	}
	if view.TailscaleSuffix != tailscaleSuffix {
		t.Errorf("suffix = %q, want %q", view.TailscaleSuffix, tailscaleSuffix)
	}

	// The engine's first config, not a later reload: a start followed by a reload would
	// still drop the connections the first config did not exclude.
	started := driver.startedConfig()
	if !strings.Contains(started, "DOMAIN-SUFFIX,"+tailscaleSuffix+",DIRECT") {
		t.Errorf("the first config has no DIRECT rule for the tailnet:\n%s", started)
	}
	if !strings.Contains(started, "+."+tailscaleSuffix) {
		t.Errorf("the tailnet is not kept out of the fake-IP pool:\n%s", started)
	}

	if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
		t.Fatalf("SetTakeover: %v", err)
	}

	written := backend.current()
	if !written.Enabled || written.Server != "127.0.0.1:17890" {
		t.Fatalf("the system proxy was not pointed at Vane: %+v", written)
	}
	for _, entry := range []string{
		"*." + tailscaleSuffix,
		"100.64.*",
		"100.127.*",
		"172.16.*",
		"172.31.*",
		"192.168.*",
		"10.*",
		"localhost",
		"<local>",
	} {
		if !containsEntry(written.Bypass, entry) {
			t.Errorf("the bypass list is missing %q: %s", entry, written.Bypass)
		}
	}
	if len(written.Bypass) > 2000 {
		t.Errorf("the bypass list is %d characters, over WinINet's limit", len(written.Bypass))
	}
	if strings.Contains(written.Bypass, "*..") {
		t.Errorf("the bypass list carries a doubled dot: %s", written.Bypass)
	}

	// And off puts the machine back exactly as it was.
	if err := a.SetTakeover(false, ""); err != nil {
		t.Fatalf("SetTakeover(false): %v", err)
	}
	restored := backend.current()
	if restored != baselineProxy() {
		t.Errorf("the setting was not restored byte for byte:\n got %+v\nwant %+v", restored, baselineProxy())
	}
}

// TestStartPhase2HardTimeoutFallsBackToLAN pins the startup budget.
//
// `tailscale status` on a reconnecting tailnet can block for as long as the CLI likes, and
// the engine must not wait for it. The read is capped and a read that overruns falls back
// to the ranges that need no program at all.
func TestStartPhase2HardTimeoutFallsBackToLAN(t *testing.T) {
	a, driver, _, logs := testApp(t)

	// The cap is inside the window a startup can afford, and wide enough for a healthy
	// tailscale to answer.
	budget := a.devnetReadTimeout()
	if budget < 1500*time.Millisecond || budget > 2*time.Second {
		t.Fatalf("the startup read budget is %v, outside 1.5s-2s", budget)
	}
	if budget != defaultDevNetTimeout {
		t.Errorf("the default budget is %v, want %v", budget, defaultDevNetTimeout)
	}

	// A read that ignores its context, which is the worst case the cap exists for.
	release := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	a.devnetTimeout = 80 * time.Millisecond
	a.devnetExec = func(context.Context, string, ...string) ([]byte, error) {
		<-release
		return tailscaleJSON(true), nil
	}

	started := time.Now()
	startApp(t, a)
	elapsed := time.Since(started)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("startup waited %v for a hung tailscale", elapsed)
	}

	view := a.DevNetView()
	if view.TailscaleRunning || view.TailscaleSuffix != "" {
		t.Errorf("a timed-out read produced a tailnet: %+v", view)
	}
	// The LAN needs no program, so it survives the failure.
	if view.RuleCount == 0 || view.LanBypassCount == 0 {
		t.Error("the LAN overlay was lost with the failed read")
	}
	if !strings.Contains(logs.String(), "did not answer within") {
		t.Errorf("the timeout was not logged:\n%s", logs.String())
	}
	// And the engine still came up, on that LAN-only overlay.
	if driver.startCount() != 1 {
		t.Fatalf("engine starts = %d, want 1", driver.startCount())
	}
	if strings.Contains(driver.startedConfig(), tailscaleSuffix) {
		t.Error("the config claims a tailnet the read never produced")
	}
}

// TestSetTakeoverCapturesLateStartingTailscale covers the other order: Vane first, the
// tailnet later.
func TestSetTakeoverCapturesLateStartingTailscale(t *testing.T) {
	a, driver, backend, _ := testApp(t)
	state := &flippable{}
	a.devnetExec = state.exec

	startApp(t, a)
	if a.DevNetView().TailscaleRunning {
		t.Fatal("the tailnet is up before it was started")
	}

	state.flip(true)
	if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
		t.Fatalf("SetTakeover: %v", err)
	}

	written := backend.current()
	if !containsEntry(written.Bypass, "*."+tailscaleSuffix) {
		t.Errorf("the first takeover did not carry the tailnet: %s", written.Bypass)
	}
	reloaded := driver.lastReload()
	if !strings.Contains(reloaded, "DOMAIN-SUFFIX,"+tailscaleSuffix+",DIRECT") {
		t.Errorf("the reloaded config has no DIRECT rule for the tailnet:\n%s", reloaded)
	}
}

// TestRefreshDevNetRepairsSysProxyAndReloadsEngineOnlyWhenEligible is the refresh's
// contract in all four states it can run in.
//
// The list WinINet reads and the rules mihomo follows are two surfaces fed by one overlay.
// A refresh that updated only one of them is exactly how a tailnet ends up proxied while
// the overlay says it is direct - so both are asserted together, and the three states in
// which the registry must be left alone are asserted to be left alone.
func TestRefreshDevNetRepairsSysProxyAndReloadsEngineOnlyWhenEligible(t *testing.T) {
	t.Run("active system proxy", func(t *testing.T) {
		a, driver, backend, _ := testApp(t)
		state := &flippable{}
		a.devnetExec = state.exec

		startApp(t, a)
		if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
			t.Fatalf("SetTakeover: %v", err)
		}
		writes := backend.writeCount()
		reloads := driver.reloadCount()

		state.flip(true)
		view, err := a.RefreshDevNet(context.Background())
		if err != nil {
			t.Fatalf("RefreshDevNet: %v", err)
		}
		if !view.TailscaleRunning {
			t.Error("the refresh did not see the tailnet")
		}

		if got := backend.writeCount(); got != writes+1 {
			t.Fatalf("writes = %d, want %d: the registry was not rewritten", got, writes+1)
		}
		written := backend.current()
		if !containsEntry(written.Bypass, "*."+tailscaleSuffix) {
			t.Errorf("the rewritten bypass list has no tailnet: %s", written.Bypass)
		}
		if len(written.Bypass) > 2000 {
			t.Errorf("the rewritten bypass list is %d characters", len(written.Bypass))
		}

		// What Vane wrote is still what is there: a repair that left the manager
		// believing the setting had been tampered with would make the next watchdog tick
		// raise a false alarm.
		if status, _ := a.proxy.Status(); status != platform.EntryActive {
			t.Errorf("status after repair = %q, want active", status)
		}
		if status := a.proxy.Check(); status != platform.EntryActive {
			t.Errorf("a watchdog read reported %q, want active", status)
		}

		if got := driver.reloadCount(); got != reloads+1 {
			t.Fatalf("reloads = %d, want %d", got, reloads+1)
		}
		if reloaded := driver.lastReload(); !strings.Contains(reloaded, "DOMAIN-SUFFIX,"+tailscaleSuffix+",DIRECT") {
			t.Errorf("the reloaded config has no DIRECT rule for the tailnet:\n%s", reloaded)
		}

		// Nothing changed the second time, so neither surface is touched again: a poll
		// that reloads every time drops connections for nothing.
		if _, err := a.RefreshDevNet(context.Background()); err != nil {
			t.Fatalf("second RefreshDevNet: %v", err)
		}
		if got := backend.writeCount(); got != writes+1 {
			t.Errorf("an unchanged refresh wrote the registry again: %d writes", got)
		}
		if got := driver.reloadCount(); got != reloads+1 {
			t.Errorf("an unchanged refresh reloaded the engine again: %d reloads", got)
		}

		// The repair did not overwrite the state Vane promised to put back.
		if err := a.SetTakeover(false, ""); err != nil {
			t.Fatalf("SetTakeover(false): %v", err)
		}
		if restored := backend.current(); restored != baselineProxy() {
			t.Errorf("the setting was not restored byte for byte:\n got %+v\nwant %+v", restored, baselineProxy())
		}
	})

	t.Run("no system proxy", func(t *testing.T) {
		a, driver, backend, _ := testApp(t)
		a.opts.NoSystemProxy = true
		state := &flippable{}
		a.devnetExec = state.exec

		startApp(t, a)
		if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
			t.Fatalf("SetTakeover: %v", err)
		}
		writes := backend.writeCount()
		reloads := driver.reloadCount()

		state.flip(true)
		if _, err := a.RefreshDevNet(context.Background()); err != nil {
			t.Fatalf("RefreshDevNet: %v", err)
		}
		if got := backend.writeCount(); got != writes {
			t.Errorf("--no-system-proxy wrote the registry %d times", got-writes)
		}
		if got := driver.reloadCount(); got != reloads+1 {
			t.Errorf("reloads = %d, want %d: the config still has to follow the overlay", got, reloads+1)
		}
	})

	t.Run("tun", func(t *testing.T) {
		a, driver, backend, _ := testApp(t)
		state := &flippable{}
		a.devnetExec = state.exec

		startApp(t, a)
		if err := a.SetTakeover(true, config.TakeoverTUN); err != nil {
			t.Fatalf("SetTakeover: %v", err)
		}
		writes := backend.writeCount()
		reloads := driver.reloadCount()

		state.flip(true)
		if _, err := a.RefreshDevNet(context.Background()); err != nil {
			t.Fatalf("RefreshDevNet: %v", err)
		}
		// Under TUN the registry is not how traffic arrives; writing it would add a
		// second interception path nobody asked for.
		if got := backend.writeCount(); got != writes {
			t.Errorf("TUN wrote the system proxy %d times", got-writes)
		}
		if got := driver.reloadCount(); got != reloads+1 {
			t.Fatalf("reloads = %d, want %d", got, reloads+1)
		}
		reloaded := driver.lastReload()
		if !strings.Contains(reloaded, "route-exclude-address:") {
			t.Errorf("the TUN device has no exclusions:\n%s", reloaded)
		}
		// This machine's own tailnet address, which is the exclusion only a live read
		// can produce.
		if !strings.Contains(reloaded, "100.100.1.1/32") {
			t.Errorf("the tailnet address is not excluded from the tunnel:\n%s", reloaded)
		}
		if !strings.Contains(reloaded, "DOMAIN-SUFFIX,"+tailscaleSuffix+",DIRECT") {
			t.Errorf("the tailnet has no DIRECT rule:\n%s", reloaded)
		}
	})

	t.Run("untaken", func(t *testing.T) {
		a, driver, backend, _ := testApp(t)
		state := &flippable{}
		a.devnetExec = state.exec

		startApp(t, a)
		if a.Store().Local().TakeoverEnabled {
			t.Fatal("takeover is on before it was enabled")
		}
		writes := backend.writeCount()
		reloads := driver.reloadCount()

		state.flip(true)
		if _, err := a.RefreshDevNet(context.Background()); err != nil {
			t.Fatalf("RefreshDevNet: %v", err)
		}
		if got := backend.writeCount(); got != writes {
			t.Errorf("a machine Vane does not hold was written %d times", got-writes)
		}
		if got := driver.reloadCount(); got != reloads+1 {
			t.Errorf("reloads = %d, want %d", got, reloads+1)
		}
	})
}
