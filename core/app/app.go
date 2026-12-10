// Package app wires the parts together and owns the lifecycle: pick ports, start
// the engine, serve the API, tick once a second, and put everything back on the
// way out.
//
// It is the only package that knows about all the others, which keeps the
// knowledge in one place instead of spread through the API handlers.
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/assets"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/devnet"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/monitor"
	"github.com/vane-proxy/vane/core/platform"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/provider"
	"github.com/vane-proxy/vane/core/routes"
	"github.com/vane-proxy/vane/core/runtimeinfo"
	"github.com/vane-proxy/vane/core/service"
	vanesync "github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/tailnet"
)

// Options configure one run.
type Options struct {
	// DataDir holds the settings, provider downloads and runtime.json.
	DataDir string
	// AssetsDir holds the shipped rule data: rules/, geo/geoip.metadb.
	AssetsDir string
	// BinaryPath is the engine executable.
	BinaryPath string
	// NoSystemProxy forbids every read and write of the machine's proxy. Every
	// development and test run sets it.
	NoSystemProxy bool
	// MixedPort overrides the configured proxy port, for a run that must not
	// take the configured one.
	MixedPort int
	// Version is reported by the API.
	Version string
	// Log receives the core's own diagnostics, not the engine's.
	Log *log.Logger
	// Driver overrides how the engine is run. Nil means the Windows process driver,
	// which is what every other caller wants.
	//
	// It exists because Android links mihomo into the app: there is no executable to
	// spawn, and the TUN device arrives as a descriptor rather than a name. Rather than
	// teach this package about Android, the caller supplies a driver that already knows.
	Driver engine.Driver
	// TUNFileDescriptor reports an already-open TUN device, or 0.
	//
	// It is a function rather than a value because the answer changes while the core
	// runs: the VPN can be switched on and off without restarting the API, and each
	// recompile has to see the current descriptor. Nil means "this platform has no
	// descriptor", which is the Windows case.
	TUNFileDescriptor func() int
	// TunnelActive reports whether the platform's tunnel device is *actually* in use
	// right now, as opposed to the takeover flag stored in local.json, which is only a
	// request. Android supplies it (the VpnService's live descriptor) so a snapshot can
	// never claim a takeover the :vpn process is not performing; a process killed with
	// the switch on leaves local.json saying true while no device exists, and a UI that
	// trusted the file would draw an on switch over a dead tunnel. Nil means "trust the
	// stored flag", which is the Windows case.
	TunnelActive func() bool
	// Platform names the platform this run is on: "windows" or "android". An empty
	// value means Windows, which is what every caller but the Android bridge wants.
	//
	// It is an explicit string rather than a build tag because the same source has to
	// answer the snapshot's capability block, and a build tag would make that answer
	// unavailable to a test running on this machine.
	Platform string
	// SecretBox protects the sync credentials. Nil means the platform default, which is
	// DPAPI on Windows and a refusing stub elsewhere.
	//
	// Android supplies its own, because DPAPI does not exist there and the key has to
	// live in the Android Keystore - inside the :vpn process, never in the UI process.
	SecretBox platform.SecretBox
}

// App is one running core.
type App struct {
	opts   Options
	store  *config.Store
	driver engine.Driver
	proxy  *platform.ProxyManager
	mon    *monitor.Monitor

	// workDir is the engine's directory inside the data directory.
	workDir string

	lifecycleMu sync.Mutex
	mu          sync.RWMutex
	// controller is the running engine's client, nil when it is not running.
	controller *engine.Controller
	// activeDriver owns the running engine, or nil when a.driver does. A TUN run is
	// served by the elevated service and a system-proxy run by a local process, so the
	// driver in use is a fact about the current engine rather than about the app: a
	// reload, a restart and a shutdown all have to reach whichever one started it.
	activeDriver engine.Driver
	// serviceDriverFactory builds the elevated driver. Nil means the real one, which is
	// what production wants; a test supplies its own so a driver switch needs no
	// service installed and no pipe.
	serviceDriverFactory func() engine.Driver
	// controllerAddr and controllerSecret are kept here rather than read back from
	// runtime.json, so a reload can reuse the same handshake and a snapshot is
	// never built from a file.
	controllerAddr   string
	controllerSecret string
	// runtime is what was published for clients to find us.
	runtime runtimeinfo.Info
	// engineErr is why the engine is not running.
	engineErr string
	// compileResult is the last compiled plan, for the snapshot's warnings and
	// lock state.
	compileResult *routes.CompileResult
	// providerNodes maps a provider id to the node names the engine reported.
	providerNodes map[string][]string
	// probePorts and probeSlots isolate per-node exit verification on dedicated listeners.
	probePorts          []int
	probeSlots          chan int
	logStreamCancel     context.CancelFunc
	logStreamSubLevel   string
	trafficStreamCancel context.CancelFunc
	liveTrafficAt       atomic.Int64
	liveUpBps           atomic.Int64
	liveDownBps         atomic.Int64
	// instanceID identifies this run. It is generated once, at construction, so two
	// cores - or the same core restarted - are never mistaken for one another.
	instanceID string
	// revision increases with every mutation.
	revision int64

	// --- Phase 2A state, all of it cached so Snapshot never blocks -------------
	// locator caches exit probes per node, in a file under the data directory.
	locator *probe.Locator
	// av is the automatic exit verification and bad-exit avoidance state.
	av autoVerifyState
	// pd remembers the digest of the proxy table the last snapshot was built from, so a
	// tick can tell when the engine moved on its own.
	pd proxyDigestState
	// speedResults is the last speed test per node, keyed by group and name.
	speedResults map[string]probe.Result
	// dialFailProbeMu/At throttle background re-probes triggered by runtime dial timeouts.
	dialFailProbeMu sync.Mutex
	dialFailProbeAt map[string]time.Time
	// devnetOverlay and devnetEnv are the machine's own network, rebuilt on request.
	devnetOverlay devnet.Overlay
	devnetEnv     devnet.Env
	// devnetExec runs the command a DevNet read needs. Nil means the real one, which
	// is what production wants; a test supplies its own so a slow or late-starting
	// Tailscale can be reproduced without one being installed.
	devnetExec func(ctx context.Context, name string, args ...string) ([]byte, error)
	// devnetTimeout bounds that read. Zero means defaultDevNetTimeout.
	devnetTimeout time.Duration
	// uwp reads the loopback exemption state; uwpStatus is the cached answer.
	uwp       *platform.LoopbackManager
	uwpStatus platform.LoopbackStatus
	// serviceCaller and serviceStatus are the elevated service's state, cached.
	serviceCaller service.Caller
	serviceStatus api.ServiceStatusView

	// --- Phase 2B state --------------------------------------------------------
	// syncMgr owns the encrypted snapshot exchange.
	syncMgr *vanesync.Manager
	// mcpBroker is the approval gate for MCP tool calls.
	mcpBroker mcpBroker
	// autoSyncTimer is the debounced automatic sync, nil when none is armed.
	autoSyncTimer *time.Timer
	// runtimePath is where runtime.json lives.
	runtimePath string

	// shuttingDown is set by Shutdown so background loops stop.
	shuttingDown atomic.Bool
	shutdownOnce sync.Once
	// shutdownCh closes on shutdown.
	shutdownCh chan struct{}
	// secretBox protects the sync credentials; never nil after New.
	secretBox platform.SecretBox

	// --- Phase 5C state ---------------------------------------------------------
	// tailnet is the phone's built-in Tailscale enrolment: the sealed auth key and
	// tsnet's state directory. Nil until New, and only ever used on Android.
	tailnet *tailnet.Store
	// tailnetMu guards the two fields below, which are written by a compile and read by
	// a snapshot from a different goroutine.
	tailnetMu sync.RWMutex
	// tailnetKey is the plaintext key the last compile used, kept for one purpose:
	// redacting it out of an engine error. It is never returned, logged or written.
	tailnetKey string
	// tailnetErr is why the enrolment could not be compiled, for the snapshot.
	tailnetErr string

	// subscribers receive events. Each has its own buffered channel; a slow
	// reader drops events rather than blocking the tick loop.
	subscribers map[int]chan api.Event
	nextSub     int
	subMu       sync.Mutex

	// lastSampleAt is when the tick loop last pushed a throughput sample.
	lastSampleAt time.Time
	// lastUp and lastDown are the engine's cumulative byte counters at that time,
	// so a rate is the difference.
	lastUp   int64
	lastDown int64
	// todayAnchor is the local date today's totals belong to.
	todayAnchor time.Time

	// --- rule data refresh and bandwidth tests ---------------------------------
	// assetsUpdater refreshes the rule data into assets-override; assetsUpdating is set
	// while a run is in flight so two cannot overlap.
	assetsUpdater  *assets.Updater
	assetsUpdating atomic.Bool
	// assetsAttemptAt is when an automatic run last started (unix ms), so a network that
	// cannot reach the source is retried hours later rather than every wake-up.
	assetsAttemptAt atomic.Int64
	// bandwidthStore keeps each node's last bandwidth measurement.
	bandwidthStore *probe.BandwidthStore
	// bwMu is a leaf lock for the fields below: nothing else is taken while holding it.
	bwMu     sync.Mutex
	bwStatus api.BandwidthProbeStatus
	bwCancel context.CancelFunc
	// bwProbeFn replaces the measurement in tests.
	bwProbeFn func(ctx context.Context, node string) (probe.BandwidthInfo, error)

	// --- background subscription refresh ---------------------------------------
	providersAutoUpdating atomic.Bool
	providersAutoMu       sync.Mutex
	providersAutoAttempt  map[string]time.Time
	providerFetchFn       func(ctx context.Context, rawURL, proxyAddr string) ([]byte, provider.Usage, error)
	nowFn                 func() time.Time

	// trafficSaveAt throttles persisting today's cumulative counters to traffic-stats.json.
	trafficSaveAt  time.Time
	trafficSavedUp int64
	trafficSavedDn int64
}

// New loads the settings and prepares the run, without starting the engine.
func New(opts Options) (*App, error) {
	if opts.DataDir == "" {
		return nil, errors.New("app: no data directory")
	}
	if opts.Log == nil {
		opts.Log = log.New(os.Stderr, "vane-core: ", log.LstdFlags)
	}
	store, err := config.OpenStore(opts.DataDir)
	if err != nil {
		return nil, err
	}

	// A port given on the command line wins over the saved one, and is not saved:
	// a run with an override is a run that should not change the settings.
	if opts.MixedPort != 0 {
		local := store.Local()
		local.MixedPort = opts.MixedPort
		// UpdateLocal would write it; this run must not.
		if err := local.Validate(); err != nil {
			return nil, err
		}
	}
	local := store.Local()
	port := local.MixedPort
	if opts.MixedPort != 0 {
		port = opts.MixedPort
	}

	// The backend is chosen here, once, and this is the only place that decides
	// whether the machine may be touched.
	var backend platform.SysProxyBackend
	if opts.NoSystemProxy {
		backend = platform.NoopSysProxyBackend{}
	}

	workDir := filepath.Join(opts.DataDir, "core")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return nil, fmt.Errorf("app: create engine dir: %w", err)
	}

	driver := opts.Driver
	if driver == nil {
		driver = engine.NewProcessDriver()
	}

	a := &App{
		opts:          opts,
		store:         store,
		driver:        driver,
		proxy:         platform.NewProxyManager(backend, opts.DataDir, port),
		mon:           monitor.New(),
		workDir:       workDir,
		providerNodes: map[string][]string{},
		instanceID:    randomToken(),
		shutdownCh:    make(chan struct{}),
		subscribers:   map[int]chan api.Event{},
		revision:      0,
		todayAnchor:   time.Now(),
	}
	a.normalisePlatformTakeover()
	a.mon.LoadToday(a.trafficStatsPath(), a.todayAnchor.Format("2006-01-02"))
	a.assetsUpdater = assets.NewUpdater(filepath.Join(opts.DataDir, "assets-override"))
	a.bandwidthStore = probe.NewBandwidthStore(filepath.Join(opts.DataDir, "bandwidth-cache.json"))
	a.initPhase2()
	a.initPhase2B()
	// The tailnet store is built after the secret box, because it seals with the same
	// Keystore-backed box the sync credentials use. It is constructed on every platform
	// and reaches the filesystem only when a caller in tailnet.go asks it to, which only
	// the Android app does.
	a.tailnet = tailnet.NewStore(opts.DataDir, a.secretBox)
	return a, nil
}

// isAndroid reports whether this run is the Android build.
func (a *App) isAndroid() bool { return a.opts.Platform == "android" }

// normalisePlatformTakeover repairs a takeover method the platform cannot perform.
//
// A local.json written by a Windows run says "system-proxy" because that is what Windows
// has; carried onto a phone it would describe a mechanism Android does not implement, and
// the snapshot would then claim the device intercepts traffic through WinINet. The stored
// method is corrected, not just the view, so the next write cannot revive it.
func (a *App) normalisePlatformTakeover() {
	if !a.isAndroid() || a.store.Local().TakeoverMethod == config.TakeoverTUN {
		return
	}
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		a.opts.Log.Printf("normalise the takeover method: %v", err)
	}
}

// Start brings up the engine, publishes runtime.json and starts the loops.
func (a *App) Start(ctx context.Context) error {
	// A change a previous run did not get to undo is undone before anything else.
	if !a.opts.NoSystemProxy {
		if restored, err := a.proxy.RestoreOnStart(); err != nil {
			a.opts.Log.Printf("restore system proxy: %v", err)
		} else if restored {
			a.opts.Log.Printf("restored the system proxy a previous run left behind")
		}
	}

	// The machine's own network is read before the first compile, so the engine starts
	// with the tailnet's DIRECT rules, fake-IP filter and TUN exclusions already in it.
	// Reading it here is bounded by a hard timeout: a `tailscale status` on a tailnet
	// that is reconnecting must not delay the engine, so a timeout falls back to the
	// LAN-only overlay and says so.
	a.startPhase2(ctx)

	a.lifecycleMu.Lock()
	if err := a.startEngineLocked(ctx); err != nil {
		// A failed engine start is not fatal: the API still serves, so the UI can
		// show why and let the user fix it.
		a.setEngineErr(err)
		a.opts.Log.Printf("engine did not start: %v", err)
	} else {
		// RestoreOnStart undid any crash-leftover proxy setting before the engine
		// started; if the user persisted system-proxy takeover, re-apply it once
		// the local mixed port is actually listening.
		local := a.store.Local()
		if !a.shuttingDown.Load() && !a.isAndroid() && !a.opts.NoSystemProxy &&
			local.TakeoverEnabled && local.TakeoverMethod == config.TakeoverSystemProxy {
			if err := a.proxy.Enable(nil); err != nil {
				a.opts.Log.Printf("enable system proxy on start: %v", err)
			}
		}
	}
	a.lifecycleMu.Unlock()

	// runtime.json is written by PublishRuntime, once the API server has bound its
	// port. Writing it here with a port that had merely been chosen would leave a
	// window in which the file named an address nothing was listening on.
	//
	// The loops start now so the UI sees traffic as soon as it connects.
	go a.tickLoop()
	go a.assetsAutoUpdateLoop()
	go a.providersAutoUpdateLoop()
	if !a.opts.NoSystemProxy {
		go a.watchdogLoop()
	}
	return nil
}

// APIEndpoint is the address the API should listen on, and the token it must
// require. It is only meaningful after PublishRuntime.
func (a *App) APIEndpoint() (string, string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.runtime.APIEndpoint, a.runtime.APIToken
}

// APIToken returns the token the API must require.
func (a *App) APIToken() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.runtime.APIToken
}

// NewToken returns a fresh per-run API token. The caller passes it to the API
// server and to PublishRuntime, so the token in runtime.json is the one the server
// actually checks.
func NewToken() string { return randomToken() }

// Done closes when the app has shut down, so a caller waiting on it exits.
func (a *App) Done() <-chan struct{} { return a.shutdownCh }

// PublishRuntime writes runtime.json for a bound API address.
//
// The address comes from the listener that is actually bound, not from a port
// chosen beforehand, so the file can never name a port nothing is on. The token is
// the caller's, so what the file publishes is what the server requires.
func (a *App) PublishRuntime(apiAddr, token string) error {
	a.mu.RLock()
	controllerAddr := a.controllerAddr
	controllerSecret := a.controllerSecret
	a.mu.RUnlock()

	info := runtimeinfo.Info{
		PID:                os.Getpid(),
		APIEndpoint:        apiAddr,
		APIToken:           token,
		ControllerEndpoint: controllerAddr,
		ControllerSecret:   controllerSecret,
		MixedPort:          a.mixedPort(),
		NoSystemProxy:      a.opts.NoSystemProxy,
		StartedAt:          time.Now(),
	}
	if err := runtimeinfo.Write(a.opts.DataDir, info); err != nil {
		return err
	}
	a.mu.Lock()
	a.runtime = info
	a.runtimePath = runtimeinfo.Path(a.opts.DataDir)
	a.mu.Unlock()
	return nil
}

// mixedPort is the port in use, honouring a command-line override.
func (a *App) mixedPort() int {
	if a.opts.MixedPort != 0 {
		return a.opts.MixedPort
	}
	return a.store.Local().MixedPort
}

// MixedPort is the port this run uses, for a banner or a client.
func (a *App) MixedPort() int { return a.mixedPort() }

// setEngineErr records why the engine is not answering and reports whether it changed.
func (a *App) setEngineErr(err error) bool {
	next := ""
	if err != nil {
		// Scrubbed here rather than at each caller: this field is what the snapshot, the log
		// buffer and the MCP bridge all read, and a tailnet credential that reached it once
		// would reach all three.
		next = a.redactTailnet(err.Error())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	changed := a.engineErr != next
	a.engineErr = next
	return changed
}

// Controller is the running engine's client, for the parts of the API that need
// the engine directly.
func (a *App) Controller() *engine.Controller {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.controller
}

// Reload recompiles and applies the config, for a change the API made through the
// store rather than through an app operation.
func (a *App) Reload() error { return a.reloadBackground() }

// Store exposes the settings, for the API's settings handlers.
func (a *App) Store() *config.Store { return a.store }

// Monitor exposes the rolling figures.
func (a *App) Monitor() *monitor.Monitor { return a.mon }

// Shutdown stops the engine, restores the machine and removes runtime.json.
func (a *App) Shutdown(ctx context.Context) error {
	var err error
	a.shutdownOnce.Do(func() {
		a.shuttingDown.Store(true)
		close(a.shutdownCh)
		a.cancelAllAutoProbes()
		a.mu.Lock()
		cancelLogs := a.logStreamCancel
		a.logStreamCancel = nil
		a.logStreamSubLevel = ""
		cancelTraffic := a.trafficStreamCancel
		a.trafficStreamCancel = nil
		a.mu.Unlock()
		if cancelLogs != nil {
			cancelLogs()
		}
		if cancelTraffic != nil {
			cancelTraffic()
		}
		// A pending automatic sync is cancelled before anything else: it would write to
		// a data directory that is being torn down.
		a.stopAutoSync()
		a.mon.SaveToday(a.trafficStatsPath(), a.todayAnchor.Format("2006-01-02"))

		a.lifecycleMu.Lock()
		defer a.lifecycleMu.Unlock()

		// The system proxy goes back before the engine stops, so nothing is left
		// pointing at a port that is closing.
		if !a.opts.NoSystemProxy {
			if proxyErr := a.proxy.Disable(); proxyErr != nil {
				a.opts.Log.Printf("restore system proxy: %v", proxyErr)
				err = proxyErr
			}
		}
		// The driver that owns the engine is the one that has to stop it: a TUN run is
		// served by the elevated service, and stopping the local driver instead would
		// leave the TUN engine running with the machine's proxy already restored.
		stopDriver := a.currentDriver()
		if stopErr := stopDriver.Stop(ctx); stopErr != nil && err == nil {
			err = stopErr
		}
		if removeErr := runtimeinfo.Remove(a.opts.DataDir); removeErr != nil && err == nil {
			err = removeErr
		}
	})
	return err
}

// optionsExtras is where the tick loop's rate accounting lives, kept out of tick
// so the arithmetic is testable.
func rate(previous, current int64, elapsed time.Duration) int64 {
	if elapsed <= 0 {
		return 0
	}
	// A negative difference means a connection closed and took its bytes with it,
	// which is not negative traffic.
	delta := current - previous
	if delta < 0 {
		delta = 0
	}
	return int64(float64(delta) / elapsed.Seconds())
}

// engineMode maps a takeover method onto the engine's own mode.
//
// The mode is not cosmetic: the elevated service refuses anything but TUN, and a TUN config
// handed to a driver that thinks it is a system proxy is a device nobody asked for. So the
// two are told apart here, once, and every driver reads the answer off the run config.
func engineMode(method config.TakeoverMethod) engine.Mode {
	if method == config.TakeoverTUN {
		return engine.ModeTUN
	}
	return engine.ModeSystemProxy
}

// randomToken is a fresh secret for one run, so a stale runtime.json cannot be
// reused.
func randomToken() string {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// A predictable token would be worse than none, but there is nothing to do
		// about a broken entropy source at this point. The API is loopback-only,
		// which is the real boundary.
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}

// shortHash is a short, stable id for a generated object.
func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:4])
}
