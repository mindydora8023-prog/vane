package app

// Switching the takeover method at runtime, which is the one operation that moves the
// engine between two drivers.
//
// The bugs these tests are about were structural rather than subtle: the mode was
// hard-coded to system-proxy so the elevated service refused every TUN start, the driver
// that started the engine was never remembered so a reload reached the wrong one, and a
// failed TUN attempt had no rollback. None of that is visible in the compiled config, so
// every test here asserts on what the two drivers were actually asked to do.

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/vane-proxy/vane/core/service"
)

// scriptedDriver is a driver that records the mode it was started with.
//
// It answers the controller's own endpoints from a local listener because the app reads
// provider node names back after every start and reload; a driver that answered nothing
// would fail those reads for a reason unrelated to the switch.
type scriptedDriver struct {
	mu      sync.Mutex
	modes   []engine.Mode
	reloads int
	stops   int
	// startErr makes Start fail, for the rollback test.
	startErr error
	// endpoint is the controller address handed back on a successful start.
	endpoint string
}

// newScriptedDriver starts the stand-in controller and returns the driver over it.
func newScriptedDriver(t *testing.T) *scriptedDriver {
	t.Helper()

	mux := http.NewServeMux()
	empty := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	mux.HandleFunc("/proxies", empty(`{"proxies":{}}`))
	mux.HandleFunc("/connections", empty(`{"downloadTotal":0,"uploadTotal":0,"connections":[]}`))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &scriptedDriver{endpoint: strings.TrimPrefix(server.URL, "http://")}
}

func (d *scriptedDriver) Start(_ context.Context, cfg engine.RunConfig) (engine.RunningInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.startErr != nil {
		return engine.RunningInfo{}, d.startErr
	}
	d.modes = append(d.modes, cfg.Mode)
	return engine.RunningInfo{
		ControllerEndpoint: d.endpoint,
		ControllerSecret:   "test-secret",
		PID:                4242,
		Mode:               cfg.Mode,
		StartedAt:          time.Now(),
	}, nil
}

func (d *scriptedDriver) Reload(context.Context, []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reloads++
	return nil
}

func (d *scriptedDriver) Stop(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stops++
	return nil
}

func (d *scriptedDriver) Status(context.Context) (engine.DriverStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return engine.DriverStatus{Running: len(d.modes) > 0}, nil
}

// snapshot is the counters a test asserts on, taken under the lock.
func (d *scriptedDriver) snapshot() (modes []engine.Mode, reloads, stops int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]engine.Mode(nil), d.modes...), d.reloads, d.stops
}

// fakeServiceCaller stands in for the service's pipe.
type fakeServiceCaller struct {
	// ping is what a ping answers with; nil means the service is there.
	ping error
}

func (f fakeServiceCaller) Call(_ context.Context, req service.Request) (service.Response, error) {
	if req.Op == service.OpPing && f.ping != nil {
		return service.Response{}, f.ping
	}
	return service.Response{OK: true, Running: true, PID: 4242, Mode: string(engine.ModeTUN)}, nil
}

// switchableApp is an app whose two drivers and service caller are all in memory.
//
// opts.Driver is left nil on purpose: that is the only way useServiceDriver answers true,
// and it is what makes the switch reachable. The local driver is then installed by hand,
// exactly as New would have done for a real process-backed run.
func switchableApp(t *testing.T, caller service.Caller) (*App, *scriptedDriver, *scriptedDriver, *memSysProxyBackend) {
	t.Helper()

	assets := filepath.Join("..", "..", "resources")
	if _, err := os.Stat(filepath.Join(assets, "geo", "geoip.metadb")); err != nil {
		t.Skip("rule data not downloaded; run scripts/fetch-core.ps1")
	}

	userDriver := newScriptedDriver(t)
	elevatedDriver := newScriptedDriver(t)
	backend := &memSysProxyBackend{state: baselineProxy()}

	a, err := New(Options{
		DataDir:       t.TempDir(),
		AssetsDir:     assets,
		NoSystemProxy: true,
		Version:       "test",
		Log:           discardLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	a.driver = userDriver
	a.proxy = platform.NewProxyManager(backend, a.opts.DataDir, a.mixedPort())
	a.opts.NoSystemProxy = false
	a.uwp = platform.NewLoopbackManager(fakeLoopback{})
	a.serviceCaller = caller
	a.serviceDriverFactory = func() engine.Driver { return elevatedDriver }
	// A DevNet read is a subprocess in production; a test wants the LAN-only overlay
	// without waiting for one.
	a.devnetExec = devnetFunc(func() []byte { return tailscaleJSON(false) })

	t.Cleanup(func() { _ = a.Shutdown(context.Background()) })
	return a, userDriver, elevatedDriver, backend
}

func TestEngineModeMapsTheTakeoverMethod(t *testing.T) {
	// The elevated service refuses anything but TUN, so a hard-coded system-proxy answer
	// made every TUN start a refusal. This is the mapping that has to hold.
	if got := engineMode(config.TakeoverTUN); got != engine.ModeTUN {
		t.Errorf("engineMode(tun) = %q, want %q", got, engine.ModeTUN)
	}
	for _, method := range []config.TakeoverMethod{config.TakeoverSystemProxy, ""} {
		if got := engineMode(method); got != engine.ModeSystemProxy {
			t.Errorf("engineMode(%q) = %q, want %q", method, got, engine.ModeSystemProxy)
		}
	}
}

func TestSetTakeoverToTUNWithoutTheServiceKeepsTheLocalEngine(t *testing.T) {
	a, userDriver, elevatedDriver, backend := switchableApp(t, fakeServiceCaller{ping: service.ErrNoService})
	startApp(t, a)

	writes := backend.writeCount()
	err := a.SetTakeover(true, config.TakeoverTUN)
	if err == nil {
		t.Fatal("a TUN switch without the service should be refused")
	}
	if !errors.Is(err, service.ErrNoService) {
		t.Errorf("error = %v, want it to wrap %v", err, service.ErrNoService)
	}

	// The refusal is the whole point of the preflight: nothing may have been stopped.
	if _, _, stops := userDriver.snapshot(); stops != 0 {
		t.Errorf("the local engine was stopped %d times before the service was proven", stops)
	}
	if modes, _, _ := elevatedDriver.snapshot(); len(modes) != 0 {
		t.Errorf("the elevated driver was started anyway: %v", modes)
	}
	if got := a.Store().Local().TakeoverMethod; got != config.TakeoverSystemProxy {
		t.Errorf("takeover method = %q, want it unchanged", got)
	}
	if got, want := backend.writeCount(), writes; got != want {
		t.Errorf("the system proxy was written %d times, want %d", got-want, 0)
	}
	if !backend.current().Enabled {
		t.Error("the machine's proxy setting was released by a switch that never happened")
	}
}

func TestSetTakeoverToTUNSwitchesTheDriverAndKeepsItForLaterCalls(t *testing.T) {
	a, userDriver, elevatedDriver, backend := switchableApp(t, fakeServiceCaller{})
	startApp(t, a)

	// Start from a held system proxy, which is the state a user switches from.
	if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
		t.Fatalf("SetTakeover(system-proxy): %v", err)
	}
	if !backend.current().Enabled {
		t.Fatal("the system proxy was not taken before the TUN switch")
	}

	if err := a.SetTakeover(true, config.TakeoverTUN); err != nil {
		t.Fatalf("SetTakeover(tun): %v", err)
	}

	if _, _, stops := userDriver.snapshot(); stops == 0 {
		t.Error("the local engine was never stopped, so two engines are running")
	}
	modes, _, _ := elevatedDriver.snapshot()
	if len(modes) != 1 || modes[0] != engine.ModeTUN {
		t.Fatalf("the elevated driver started with %v, want one TUN start", modes)
	}
	// A TUN run does not need the registry, so the setting goes back to what the machine
	// had before Vane touched it rather than staying pointed at a port a TUN TUN does
	// not need. "Released" therefore means "no longer Vane's", not "switched off": the
	// machine's own baseline was an enabled proxy on another port.
	if got := backend.current().Server; got != baselineProxy().Server {
		t.Errorf("system proxy server = %q, want the machine's own %q", got, baselineProxy().Server)
	}
	if got := a.Store().Local().TakeoverMethod; got != config.TakeoverTUN {
		t.Errorf("takeover method = %q, want tun", got)
	}

	// Every later call has to reach the driver that owns the engine.
	userReloadsBefore := reloadCount(userDriver)
	if err := a.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if _, reloads, _ := elevatedDriver.snapshot(); reloads != 1 {
		t.Errorf("the elevated driver was reloaded %d times, want 1", reloads)
	}
	if got := reloadCount(userDriver); got != userReloadsBefore {
		t.Errorf("the local driver was reloaded %d times after it stopped, want 0", got-userReloadsBefore)
	}

	// And back: the local driver comes up again in the mode it serves.
	if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
		t.Fatalf("SetTakeover(system-proxy): %v", err)
	}
	if _, _, stops := elevatedDriver.snapshot(); stops == 0 {
		t.Error("the elevated engine was never stopped when leaving TUN")
	}
	modes, _, _ = userDriver.snapshot()
	if len(modes) != 2 || modes[1] != engine.ModeSystemProxy {
		t.Fatalf("the local driver restarted with %v, want a system-proxy start", modes)
	}
	if got, want := backend.current().Server, fmt.Sprintf("127.0.0.1:%d", a.MixedPort()); got != want {
		t.Errorf("system proxy server = %q, want Vane's %q", got, want)
	}

	// A shutdown in TUN mode must stop the elevated engine, not the local one.
	if err := a.SetTakeover(true, config.TakeoverTUN); err != nil {
		t.Fatalf("SetTakeover(tun) again: %v", err)
	}
	_, _, before := elevatedDriver.snapshot()
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, _, after := elevatedDriver.snapshot(); after <= before {
		t.Error("Shutdown did not stop the engine the elevated service owns")
	}
}

func TestSetTakeoverToTUNRollsBackWhenTheEngineWillNotStart(t *testing.T) {
	a, userDriver, elevatedDriver, backend := switchableApp(t, fakeServiceCaller{})
	startApp(t, a)
	elevatedDriver.startErr = errors.New("service: no TUN device")

	if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
		t.Fatalf("SetTakeover(system-proxy): %v", err)
	}
	userStarts := len(mustModes(t, userDriver))

	if err := a.SetTakeover(true, config.TakeoverTUN); err == nil {
		t.Fatal("a TUN start that failed should be reported")
	}

	// The machine ends where it started: the method is the one that was in force, and
	// the local engine is running again.
	local := a.Store().Local()
	if !local.TakeoverEnabled || local.TakeoverMethod != config.TakeoverSystemProxy {
		t.Errorf("takeover = (%v, %q), want the previous system-proxy run", local.TakeoverEnabled, local.TakeoverMethod)
	}
	if modes := mustModes(t, userDriver); len(modes) != userStarts+1 {
		t.Errorf("the local engine was started %d times, want %d (one rollback)", len(modes), userStarts+1)
	}
	if !backend.current().Enabled {
		t.Error("the system proxy was not restored with the rollback")
	}
	if got := a.currentDriver(); got == engine.Driver(elevatedDriver) {
		t.Error("the app still treats the elevated driver as the one that owns the engine")
	}
}

// mustModes reads a scripted driver's start modes.
func mustModes(t *testing.T, d *scriptedDriver) []engine.Mode {
	t.Helper()
	modes, _, _ := d.snapshot()
	return modes
}

// reloadCount reads a scripted driver's reload count.
func reloadCount(d *scriptedDriver) int {
	_, reloads, _ := d.snapshot()
	return reloads
}

func TestReloadUpdatesSystemProxyPortWhenMixedPortChanges(t *testing.T) {
	a, _, _, backend := switchableApp(t, fakeServiceCaller{})
	startApp(t, a)

	if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
		t.Fatalf("SetTakeover(system-proxy): %v", err)
	}
	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.MixedPort = 18899
		return nil
	}); err != nil {
		t.Fatalf("UpdateLocal: %v", err)
	}
	if err := a.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if got := backend.current().Server; got != "127.0.0.1:18899" {
		t.Fatalf("system proxy server = %q, want 127.0.0.1:18899", got)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if got := backend.current().Server; got != baselineProxy().Server {
		t.Fatalf("after Shutdown server = %q, want baseline %q", got, baselineProxy().Server)
	}
}
