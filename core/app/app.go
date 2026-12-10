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
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	"github.com/vane-proxy/vane/core/ruleset"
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
	probePorts      []int
	probeSlots      chan int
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
	trafficSaveAt   time.Time
	trafficSavedUp  int64
	trafficSavedDn  int64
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

// startEngine compiles the config and starts the engine, and keeps the controller
// it needs to talk to it.
func (a *App) startEngine(ctx context.Context) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.startEngineLocked(ctx)
}

func (a *App) startEngineLocked(ctx context.Context) error {
	if a.shuttingDown.Load() {
		return errors.New("app: shutting down")
	}
	controllerAddr, err := engine.PickFreeLoopbackAddr()
	if err != nil {
		return err
	}
	secret := randomToken()

	shared := a.store.Shared()
	local := a.store.Local()
	if a.opts.MixedPort != 0 {
		local.MixedPort = a.opts.MixedPort
	}

	// Both are read under the lock: the DevNet refresh and the node map are written
	// from other goroutines, and a bare read here would race with them.
	a.mu.RLock()
	providerNodes := a.providerNodes
	devnetOverlay := a.devnetOverlay
	a.mu.RUnlock()

	probePorts := a.ensureProbePorts()

	res, err := routes.Compile(routes.CompileInput{
		Shared:            shared,
		Local:             local,
		AssetsDir:         a.opts.AssetsDir,
		AssetsOverrideDir: a.assetsUpdater.Dir(),
		RuleSetsDir:       filepath.Join(a.opts.DataDir, "rulesets"),
		ProvidersDir:      filepath.Join(a.opts.DataDir, "providers"),
		WorkDir:           a.workDir,
		ControllerAddr:    controllerAddr,
		ControllerSecret:  secret,
		PinnedNode:        local.FixedNodes,
		ProviderNodes:     providerNodes,
		DevNet:            devnetOverlay,
		TUNFileDescriptor: a.tunFileDescriptor(),
		Platform:          a.opts.Platform,
		Tailscale:         a.tailnetEgress(),
		ProbePorts:        probePorts,
	})
	if err != nil {
		return err
	}
	a.redactCompileWarnings(res)

	// Which driver runs the engine depends on what the config asks for. TUN needs the
	// elevated service, because a TUN device needs rights this process does not have;
	// everything else runs the engine directly.
	//
	// Under --no-system-proxy the service is never used: a development run must not be
	// able to take the machine's traffic by installing a TUN device.
	//
	// A driver supplied by the caller is used as it is, for every mode. Android has no
	// service and no executable: its driver links mihomo into the process, so there is
	// nothing to choose between.
	driver := a.driver
	if a.useServiceDriver(local) {
		driver = a.newServiceDriver()
	}

	info, err := driver.Start(ctx, engine.RunConfig{
		ConfigBytes:      res.ConfigYAML,
		WorkDir:          a.workDir,
		ControllerAddr:   controllerAddr,
		ControllerSecret: secret,
		Mode:             engineMode(local.TakeoverMethod),
		BinaryPath:       a.opts.BinaryPath,
	})
	if err != nil {
		a.mu.Lock()
		a.compileResult = res
		a.mu.Unlock()
		return err
	}

	a.mu.Lock()
	ctrl := engine.NewController(info.ControllerEndpoint, info.ControllerSecret)
	a.controller = ctrl
	a.pd.reset()
	a.controllerAddr = info.ControllerEndpoint
	a.controllerSecret = info.ControllerSecret
	a.activeDriver = driver
	a.compileResult = res
	a.engineErr = ""
	a.lastSampleAt = time.Time{}
	a.lastUp = 0
	a.lastDown = 0
	a.mu.Unlock()
	a.mon.ResetRun()

	// The engine lost its node names on a restart, so they are read back, and
	// route selectors are reconciled against shared.json's Policy so stale
	// cache.db entries never trap an auto/fallback group on a single node.
	a.refreshProviderNodes(ctx)
	a.reconcileRouteSelectors(ctx)
	a.cancelAllAutoProbes()
	a.startLogStream(ctrl)
	a.startTrafficStream(ctrl)
	return nil
}

// refreshProviderNodes asks the engine which nodes each provider has, so a route's
// node list is real rather than empty.
func (a *App) refreshProviderNodes(ctx context.Context) {
	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller == nil {
		return
	}
	// One fast read, so a start or reload is never delayed by a busy engine. If it
	// comes back with no nodes, a short background retry fills the map without
	// blocking the caller: the window after a reload is exactly when a single read
	// can fail.
	if a.readProviderNodes(ctx, controller) {
		return
	}
	go func() {
		rctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		for attempt := 0; attempt < 8; attempt++ {
			select {
			case <-rctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
			if a.readProviderNodes(rctx, controller) {
				a.broadcastSnapshot()
				return
			}
		}
	}()
}

// readProviderNodes performs one read and returns whether it found any node.
//
// It prefers the per-provider endpoint, which names exactly which nodes belong to
// which provider; the flat proxy table does not always expose provider nodes as
// top-level entries. A flat-table suffix match is the fallback.
func (a *App) readProviderNodes(ctx context.Context, controller *engine.Controller) bool {
	shared := a.store.Shared()
	nodes := map[string][]string{}
	if provNames, err := controller.GetProviderProxies(ctx); err == nil {
		for _, p := range shared.Providers {
			if names := provNames[routes.ProviderNameFor(p.FileName)]; len(names) > 0 {
				nodes[p.ID] = append([]string(nil), names...)
			}
		}
	} else if proxies, perr := controller.GetProxies(ctx); perr == nil {
		for _, p := range shared.Providers {
			var names []string
			for name := range proxies {
				if p.Suffix != "" && len(name) > len(p.Suffix) &&
					name[len(name)-len(p.Suffix):] == p.Suffix {
					names = append(names, name)
				}
			}
			if len(names) > 0 {
				nodes[p.ID] = names
			}
		}
	} else {
		return false
	}
	a.mu.Lock()
	a.providerNodes = nodes
	a.mu.Unlock()
	return len(nodes) > 0
}

// tickLoop pushes a throughput sample and a tick event every second, and resets
// today's totals at local midnight.
func (a *App) tickLoop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.shutdownCh:
			return
		case now := <-ticker.C:
			a.tick(now)
		}
	}
}

// tick performs one second of work.
func (a *App) tick(now time.Time) {
	// Midnight: today's totals start again.
	if now.Day() != a.todayAnchor.Day() || now.Month() != a.todayAnchor.Month() ||
		now.Year() != a.todayAnchor.Year() {
		a.mon.ResetToday()
		a.todayAnchor = now
		a.mon.SaveToday(a.trafficStatsPath(), now.Format("2006-01-02"))
		a.trafficSaveAt = now
		a.trafficSavedUp = 0
		a.trafficSavedDn = 0
	}

	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()

	var upBps, downBps int64
	var conns int
	routeNodes := map[string]api.TickRoute{}
	proxyChanged := false

	if controller != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		proxies, err := controller.GetAllProxies(ctx)
		if err != nil {
			cancel()
			// The engine stopped answering. That is the state the status light is
			// for, so it is recorded rather than logged and forgotten.
			if a.setEngineErr(err) {
				a.broadcastSnapshot()
			}
			return
		}
		routeStats := a.routeStats(proxies)
		for groupID, stat := range routeStats {
			routeNodes[groupID] = api.TickRoute{
				Node: stat.node, Delay: stat.delay, FailedNodes: stat.failed,
			}
		}
		a.observeActiveNodes(routeStats)
		// The engine moves on its own (url-test picks, health checks refresh delays); the
		// node grid is built from the snapshot, so it must be rebuilt when that happens.
		proxyChanged = a.pd.changed(a.proxyStateDigest(proxies))
		conn, connErr := controller.GetConnections(ctx)
		cancel()
		if connErr == nil {
			conns = len(conn.Connections)
			records := make([]monitor.ConnRecord, 0, len(conn.Connections))
			for _, c := range conn.Connections {
				rec := monitor.ConnRecord{
					ID:          c.ID,
					Upload:      c.Upload,
					Download:    c.Download,
					Chains:      c.Chains,
					Rule:        c.Rule,
					RulePayload: c.RulePayload,
					Network:     c.Metadata.Network,
					Host:        c.Metadata.Host,
					DestIP:      c.Metadata.DestinationIP,
					DestPort:    c.Metadata.DestinationPort,
					Process:     c.Metadata.Process,
					SourceIP:    c.Metadata.SourceIP,
					RouteGroup:  monitor.RouteGroupFromChains(c.Chains),
				}
				if started, parseErr := time.Parse(time.RFC3339, c.Start); parseErr == nil {
					rec.Started = started.UnixMilli()
				}
				records = append(records, rec)
			}
			a.mon.SyncLiveConnections(now, records)

			// The engine reports cumulative bytes for this run, so a rate is the
			// difference since the last reading. A closing connection takes its
			// bytes out of the sum, which is why a negative difference reads as
			// zero rather than as negative traffic.
			a.mu.Lock()
			sameRun := a.controller == controller
			prevSampleAt := a.lastSampleAt
			prevUp := a.lastUp
			prevDown := a.lastDown
			if sameRun {
				a.lastSampleAt = now
				a.lastUp = conn.UploadTotal
				a.lastDown = conn.DownloadTotal
			}
			a.mu.Unlock()
			if sameRun && !prevSampleAt.IsZero() {
				elapsed := now.Sub(prevSampleAt)
				upBps = rate(prevUp, conn.UploadTotal, elapsed)
				downBps = rate(prevDown, conn.DownloadTotal, elapsed)
				a.mon.AddTraffic(
					maxInt64(0, conn.UploadTotal-prevUp),
					maxInt64(0, conn.DownloadTotal-prevDown),
				)
			}
		}
		// Prefer mihomo's /traffic stream instantaneous rate when fresh (within 2.5s),
		// because /connections uploadTotal/downloadTotal deltas can jitter or read 0
		// when short-lived connections open and close between 1Hz polls.
		if ts := a.liveTrafficAt.Load(); ts > 0 && now.UnixMilli()-ts <= 2500 {
			streamUp := a.liveUpBps.Load()
			streamDown := a.liveDownBps.Load()
			if streamUp > 0 || streamDown > 0 || (upBps == 0 && downBps == 0) {
				upBps = streamUp
				downBps = streamDown
			}
		}
		if a.setEngineErr(nil) || proxyChanged {
			a.broadcastSnapshot()
		}
	}

	a.mon.SetActive(conns)

	counters := a.mon.Counters()
	if now.Sub(a.trafficSaveAt) >= 30*time.Second &&
		(counters.UpToday != a.trafficSavedUp || counters.DownToday != a.trafficSavedDn) {
		a.mon.SaveToday(a.trafficStatsPath(), a.todayAnchor.Format("2006-01-02"))
		a.trafficSaveAt = now
		a.trafficSavedUp = counters.UpToday
		a.trafficSavedDn = counters.DownToday
	}
	sample := monitor.Sample{TS: now.UnixMilli(), UpBps: upBps, DownBps: downBps}
	a.mon.PushSample(now, upBps, downBps)

	a.broadcast(api.Event{
		Type: api.EventTick,
		Tick: &api.Tick{
			TS:         now.UnixMilli(),
			Counters:   counters,
			Sample:     sample,
			RouteNodes: routeNodes,
		},
	})
}

// maxInt64 returns the larger of two values.
func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// routeStats reads each route group's node and delay out of the proxy table.
type routeStat struct {
	node   string
	delay  int
	failed int
}

func routeTargetURL(g config.RouteGroupSpec) string {
	if g.TargetURL != "" {
		return g.TargetURL
	}
	return "http://www.gstatic.com/generate_204"
}

// resolveCurrentNode follows nested proxy groups (selector -> url-test/fallback)
// down to the active leaf proxy and reads its latest measured delay for targetURL.
func resolveCurrentNode(proxies engine.Proxies, start, targetURL string) (node string, delay int, failed bool) {
	cur := start
	if cur == "" || proxies == nil {
		return cur, 0, false
	}
	seen := map[string]bool{}
	for step := 0; step < 8; step++ {
		if seen[cur] {
			break
		}
		seen[cur] = true
		p, ok := proxies[cur]
		if !ok || p.Now == "" || p.Now == cur {
			break
		}
		cur = p.Now
	}
	if p, ok := proxies[cur]; ok {
		if d, tested := p.LatestDelay(targetURL); tested {
			return cur, d, d <= 0
		}
	}
	return cur, 0, false
}

func (a *App) speedResultFallback(groupID, name string) (delay int, failed bool, testedAt int64, ok bool) {
	if name == "" {
		return 0, false, 0, false
	}
	a.mu.RLock()
	res, found := a.speedResults[groupID+"\x00"+name]
	a.mu.RUnlock()
	if !found {
		return 0, false, 0, false
	}
	switch res.Status {
	case probe.StatusOK, probe.StatusRefused:
		return res.DelayMs, false, res.TestedAt, true
	default:
		return 0, true, res.TestedAt, true
	}
}

func (a *App) resolveRouteNodeDelay(proxies engine.Proxies, groupID, name, targetURL string) (delay int, failed bool) {
	fbDelay, fbFailed, fbAt, fbOK := a.speedResultFallback(groupID, name)
	if p, ok := proxies[name]; ok {
		if entry, tested := p.LatestDelayEntry(targetURL); tested {
			if fbOK && fbAt > entry.Time.UnixMilli() {
				return fbDelay, fbFailed
			}
			return entry.Delay, entry.Delay <= 0
		}
	}
	if fbOK {
		return fbDelay, fbFailed
	}
	return 0, false
}

func (a *App) routeStats(proxies engine.Proxies) map[string]routeStat {
	out := map[string]routeStat{}
	shared := a.store.Shared()
	for _, g := range shared.RouteGroups {
		if g.Action != config.ActionProxy {
			continue
		}
		selector, ok := proxies[routes.OutboundSelector(g.ID)]
		if !ok {
			continue
		}
		targetURL := routeTargetURL(g)
		node, _, _ := resolveCurrentNode(proxies, selector.Now, targetURL)
		delay, failed := a.resolveRouteNodeDelay(proxies, g.ID, node, targetURL)
		stat := routeStat{node: node, delay: delay}
		if failed {
			stat.failed = 1
		}
		out[g.ID] = stat
	}
	return out
}

// watchdogLoop measures the system proxy every two seconds, so a change by another
// program is noticed while the user is still wondering why nothing loads.
func (a *App) watchdogLoop() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	last := ""
	for {
		select {
		case <-a.shutdownCh:
			return
		case <-ticker.C:
			status := a.proxy.Check()
			if string(status) != last {
				last = string(status)
				a.broadcastSnapshot()
			}
		}
	}
}

// Subscribe returns a channel of events and a function to stop receiving them.
func (a *App) Subscribe() (<-chan api.Event, func()) {
	events := make(chan api.Event, 8)

	a.subMu.Lock()
	id := a.nextSub
	a.nextSub++
	a.subscribers[id] = events
	a.subMu.Unlock()

	// The first event is always a whole snapshot, so a client that connects late is
	// not left with only the ticks.
	select {
	case events <- api.Event{Type: api.EventSnapshot, Snapshot: a.Snapshot()}:
	default:
	}

	return events, func() {
		a.subMu.Lock()
		delete(a.subscribers, id)
		a.subMu.Unlock()
	}
}

// broadcast sends an event to every subscriber. A subscriber whose buffer is full
// misses the event rather than slowing the tick loop: a stalled UI must not stall
// the proxy.
func (a *App) broadcast(event api.Event) {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	for _, ch := range a.subscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

// broadcastSnapshot sends a new snapshot to every subscriber.
func (a *App) broadcastSnapshot() {
	a.mu.Lock()
	a.revision++
	a.mu.Unlock()
	a.broadcast(api.Event{Type: api.EventSnapshot, Snapshot: a.Snapshot()})
}

// BroadcastSnapshot sends a new snapshot to every connected UI. It is exported for
// the API, whose handlers change the store directly and then need the client to
// see it.
func (a *App) BroadcastSnapshot() { a.broadcastSnapshot() }

// Snapshot builds the whole first-screen state.
func (a *App) Snapshot() *api.Snapshot {
	a.mu.RLock()
	controller := a.controller
	engineErr := a.engineErr
	res := a.compileResult
	revision := a.revision
	// The Phase 2A blocks are copied under the same lock that guards them: they are
	// written by the background loop, and reading the fields directly below would be a
	// race the snapshot path cannot afford.
	devnetOverlay := a.devnetOverlay
	devnetEnv := a.devnetEnv
	uwpStatus := a.uwpStatus
	serviceStatus := a.serviceStatus
	providerNodes := a.providerNodes
	a.mu.RUnlock()

	shared := a.store.Shared()
	local := a.store.Local()

	snap := &api.Snapshot{
		InstanceID:    a.instanceID,
		Revision:      revision,
		GeneratedAt:   time.Now().UnixMilli(),
		Version:       a.opts.Version,
		Mode:          api.ProxyMode(local.Mode),
		LockEffective: local.LockEffective(),
		LockWarning:   local.LockWarning(),
		Health:        api.HealthUntaken,
		Alerts:        []api.AlertView{},
		Entries:       []api.EntryView{},
		Providers:      []api.ProviderView{},
		Routes:         []api.RouteView{},
		ServiceCatalog: make([]api.ServiceView, 0, len(routes.Catalog())),
		Speed:         a.mon.Window(),
		Counters:      a.mon.Counters(),
		Sync:          a.SyncView(),
		// Always a list, never nil: the UI reads it as an array on every paint, and nil
		// would serialise as absent rather than empty.
		MCPApprovals: a.MCPApprovalsView(),
	}
	for _, svc := range routes.Catalog() {
		snap.ServiceCatalog = append(snap.ServiceCatalog, api.ServiceView{ID: svc.ID, Name: svc.Name})
	}
	if snap.Speed == nil {
		snap.Speed = []monitor.Sample{}
	}
	// The Phase 2A blocks come from the copies taken under the lock above: this function
	// runs once a second, so a pipe round-trip or a firewall enumeration here would be a
	// stall in the overview.
	snap.DevNet = a.buildDevNetView(devnetOverlay, devnetEnv)
	// The phone's own tailnet. Cheap by construction: no Keystore round trip and no DNS
	// lookup, because a snapshot is rebuilt on every tick and the switch has to be
	// answerable without touching either.
	snap.Tailnet = a.TailnetSummary()
	snap.UWPLoopback = api.UWPLoopbackView{
		Supported: uwpStatus.Supported,
		Total:     uwpStatus.Total,
		Exempted:  uwpStatus.Exempted,
		Error:     uwpStatus.Error,
	}
	snap.Service = serviceStatus
	snap.RuleAssets = a.ruleAssetsView()
	snap.BandwidthProbe = a.bandwidthProbeStatus()
	if res != nil {
		snap.ImportedRouting = res.ImportedRouting
	}

	snap.Takeover = api.TakeoverView{
		Enabled:       local.TakeoverEnabled,
		Method:        local.TakeoverMethod,
		EngineRunning: controller != nil && engineErr == "",
		EngineError:   engineErr,
		MixedPort:     a.mixedPort(),
		ProxyBackend:  a.proxy.Backend(),
		NoSystemProxy: a.opts.NoSystemProxy,
	}
	// The stored takeover flag is the request; the tunnel being up is the fact. Where the
	// platform can report the fact (Android's VpnService), the snapshot states the fact so
	// the switch reflects a live tunnel rather than a stale local.json.
	if a.opts.TunnelActive != nil {
		snap.Takeover.Enabled = a.opts.TunnelActive()
	}

	// The platform block is what lets one document serve two UIs. Android reports no
	// system proxy, no elevated service, no UWP and no MCP, because none of those exist
	// there - and a page that draws them anyway would be offering switches that do
	// nothing.
	snap.Capabilities = platformCapabilities(a.isAndroid())
	if a.isAndroid() {
		// Android has exactly one takeover mechanism. The stored method is normalised at
		// startup, but the view is forced here too: a snapshot is a statement about this
		// device, and "system-proxy" on a phone is never true.
		snap.Takeover.Method = config.TakeoverTUN
		snap.Takeover.ProxyBackend = "vpn"
	}

	if a.isAndroid() {
		// No WinINet entry, and no "system proxy" row at all: there is nothing on this
		// platform for the row to measure. The tunnel row is the only interception path.
		tunStatus := api.EntryUnused
		if snap.Takeover.Enabled {
			tunStatus = api.EntryActive
		}
		snap.Entries = append(snap.Entries, api.EntryView{
			Kind:   "tun",
			Label:  "VPN 隧道",
			Status: tunStatus,
			Detail: androidTunnelDetail(snap.Takeover.Enabled),
		})
	} else {
		// Entries: the system proxy's measured state, and the local port.
		sysStatus, sysErr := a.proxy.Status()
		snap.Entries = append(snap.Entries, api.EntryView{
			Kind:   "system-proxy",
			Label:  "系统代理",
			Status: sysStatus,
			Detail: entryDetail(sysStatus, a.mixedPort(), sysErr),
			Server: fmt.Sprintf("127.0.0.1:%d", a.mixedPort()),
		})
		if local.TakeoverMethod == config.TakeoverTUN && local.TakeoverEnabled {
			snap.Entries = append(snap.Entries, api.EntryView{
				Kind: "tun", Label: "TUN",
				Status: api.EntryActive, Detail: "TUN 已接管流量。",
			})
		}
	}
	snap.Entries = append(snap.Entries, api.EntryView{
		Kind:   "port",
		Label:  "本地端口",
		Status: api.EntryActive,
		Detail: fmt.Sprintf("监听 127.0.0.1:%d", a.mixedPort()),
		Server: fmt.Sprintf("127.0.0.1:%d", a.mixedPort()),
	})

	// Providers.
	metas, _ := provider.LoadMeta(a.opts.DataDir)
	for _, p := range shared.Providers {
		view := api.ProviderView{
			ID: p.ID, Name: p.Name, Kind: p.Kind, Enabled: p.Enabled,
			URL: p.URL, Links: append([]string(nil), p.Links...), UpdateHours: p.UpdateHours,
			HasImportedRouting: p.HasImportedRouting,
			DialerProxy:        p.DialerProxy,
		}
		if meta, ok := metas[p.ID]; ok {
			view.NodeCount = meta.NodeCount
			view.FetchedAt = meta.Fetched.UnixMilli()
			view.LastError = meta.LastError
			view.Usage = api.UsageView{
				Used: meta.Usage.Used(), Total: meta.Usage.Total,
				Remaining: meta.Usage.Remaining(),
			}
			if !meta.Usage.Expire.IsZero() {
				view.Usage.ExpireAt = meta.Usage.Expire.UnixMilli()
			}
		}
		snap.Providers = append(snap.Providers, view)
	}

	// Routes.
	var proxies engine.Proxies
	if controller != nil && engineErr == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		proxies, _ = controller.GetAllProxies(ctx)
		cancel()
		if proxies != nil {
			// The grid built below is what the next tick compares against.
			a.pd.store(a.proxyStateDigest(proxies))
		}
	}
	shadowed := map[string]map[string]string{}
	for _, g := range shared.RouteGroups {
		shadowed[g.ID] = routes.FindShadowed(g.Rules)
	}
	rsMetas, _ := ruleset.LoadMeta(a.opts.DataDir)
	for _, g := range shared.RouteGroups {
		snap.Routes = append(snap.Routes, a.routeView(g, proxies, shadowed[g.ID], res, providerNodes, rsMetas))
	}

	// Which groups have no working node, for the status light.
	var failedGroups []string
	var expiring []string
	for _, r := range snap.Routes {
		if r.Action == config.ActionProxy && len(r.Nodes) > 0 && r.FailedNodes == len(r.Nodes) {
			failedGroups = append(failedGroups, r.ID)
		}
	}
	for _, p := range snap.Providers {
		if !p.Enabled {
			continue
		}
		expiringSoon := p.Usage.ExpireAt > 0 && time.Until(time.UnixMilli(p.Usage.ExpireAt)) < 72*time.Hour
		lowQuota := p.Usage.Total > 0 && p.Usage.Remaining*10 <= p.Usage.Total
		if expiringSoon || lowQuota {
			label := p.Name
			if label == "" {
				label = p.ID
			}
			expiring = append(expiring, label)
		}
	}

	// The health decision asks about the system proxy, which Android does not have. A
	// no-op reading is fed in rather than skipping the decision: the engine and provider
	// parts of it still apply, and "unused" is exactly what an absent mechanism looks
	// like.
	sysStatus := api.EntryStatus(platform.EntryUnused)
	if !a.isAndroid() {
		status, _ := a.proxy.Status()
		sysStatus = status
	}

	decision := monitor.Decide(monitor.Input{
		TakeoverEnabled:   snap.Takeover.Enabled,
		EngineRunning:     controller != nil && engineErr == "",
		EngineError:       engineErr,
		SysProxyStatus:    sysStatus,
		FailedGroups:      failedGroups,
		ExpiringProviders: expiring,
	})
	snap.Health = decision.Health
	snap.Alerts = decision.Alerts
	if snap.Alerts == nil {
		snap.Alerts = []api.AlertView{}
	}
	return snap
}

// routeView builds one route's row.
func (a *App) routeView(g config.RouteGroupSpec, proxies engine.Proxies,
	shadowed map[string]string, res *routes.CompileResult, providerNodes map[string][]string, rsMetas map[string]ruleset.Meta) api.RouteView {

	shared := a.store.Shared()
	view := api.RouteView{
		ID: g.ID, Name: g.Name, Action: g.Action, Policy: g.Policy,
		RejectDrop: g.RejectDrop,
		TargetURL: g.TargetURL, ExpectedStatus: g.ExpectedStatus, RefusedStatus: g.RefusedStatus,
		Outbound:       routes.OutboundSelector(g.ID),
		Locked:         g.Locked,
		Builtin:        g.Builtin,
		SelectionMode:  g.SelectionMode,
		SelectedNodes:  append([]string{}, g.SelectedNodes...),
		IncludeFilter:  g.IncludeFilter,
		ExcludeFilter:  g.ExcludeFilter,
		FilterRegex:    g.FilterRegex,
		ProviderFilter: append([]string{}, g.ProviderFilter...),
		Nodes:          []api.NodeView{},
		PoolNodes:      []api.NodeView{},
		Services:       []api.ServiceView{},
		Rules:          []api.RuleView{},
		RuleSets:       []api.RuleSetView{},
	}
	if g.Action != config.ActionProxy {
		view.Outbound = string(g.Action)
	}
	// The full pool and the count the current selection keeps. The editor renders
	// its checkbox list from PoolNodes and greys a SelectedNodes entry not in it.
	if g.Action == config.ActionProxy {
		pool, _ := poolForGroup(shared, providerNodes, proxies, g)
		view.MatchedNodes = matchedNodeCount(g, pool)
		selected := make(map[string]bool, len(g.SelectedNodes))
		for _, name := range g.SelectedNodes {
			selected[name] = true
		}
		for _, name := range pool {
			node := api.NodeView{Name: name, Selected: selected[name]}
			if p, ok := proxies[name]; ok && len(p.History) > 0 {
				node.Delay = p.History[len(p.History)-1].Delay
				node.Failed = node.Delay <= 0
			}
			view.PoolNodes = append(view.PoolNodes, node)
		}
	}
	if res != nil {
		for _, plan := range res.Groups {
			if plan.ID == g.ID {
				view.RuleCount = plan.RuleCount
				view.LockEffective = plan.LockEffective
				break
			}
		}
	}
	if g.Locked && !view.LockEffective {
		view.LockWarning = a.store.Local().LockWarning()
	}

	for _, ref := range g.Services {
		if svc, ok := routes.ServiceByID(string(ref)); ok {
			view.Services = append(view.Services, api.ServiceView{ID: svc.ID, Name: svc.Name})
		}
	}

	// The user's rules, with their shadow marks.
	for _, rule := range g.Rules {
		rv := api.RuleView{
			ID: rule.ID, Text: rule.Text, Type: rule.Type, Value: rule.Value,
			Resolve: rule.Resolve, Disabled: rule.Disabled, Drop: rule.Drop,
			ShadowedReason: shadowed[rule.ID],
		}
		view.Rules = append(view.Rules, rv)
	}

	// The external rule sets belonging to this group.
	for _, rs := range a.store.Shared().RuleSets {
		if rs.GroupID != g.ID {
			continue
		}
		meta := rsMetas[rs.ID]
		var updatedAt int64
		if !meta.UpdatedAt.IsZero() {
			updatedAt = meta.UpdatedAt.UnixMilli()
		}
		view.RuleSets = append(view.RuleSets, api.RuleSetView{
			ID: rs.ID, Name: rs.Name, GroupID: rs.GroupID, Enabled: rs.Enabled, URL: rs.URL,
			RuleCount: meta.RuleCount, Skipped: meta.Skipped, UpdatedAt: updatedAt, LastError: meta.LastError,
		})
	}

	// The nodes it can choose from, and the one in use.
	if proxies != nil && g.Action == config.ActionProxy {
		if selector, ok := proxies[routes.OutboundSelector(g.ID)]; ok {
			targetURL := routeTargetURL(g)
			currentNode, _, _ := resolveCurrentNode(proxies, selector.Now, targetURL)
			currentDelay, _ := a.resolveRouteNodeDelay(proxies, g.ID, currentNode, targetURL)
			view.CurrentNode = currentNode
			view.CurrentDelay = currentDelay
			// The selector's members are the automatic groups; the nodes come from
			// those groups' own lists.
			seen := map[string]bool{}
			for _, member := range selector.All {
				sub, ok := proxies[member]
				if !ok {
					continue
				}
				// An automatic group's members are the nodes.
				candidates := sub.All
				if len(candidates) == 0 {
					candidates = []string{member}
				}
				for _, name := range candidates {
					if seen[name] || name == "DIRECT" || name == "REJECT" ||
						name == routes.OutboundAuto(g.ID) || name == routes.OutboundFallback(g.ID) {
						continue
					}
					seen[name] = true
					delay, failed := a.resolveRouteNodeDelay(proxies, g.ID, name, targetURL)
					node := api.NodeView{
						Name:     name,
						Selected: name == currentNode,
						Delay:    delay,
						Failed:   failed,
					}
					// The probe's opinion, from the cache: a refusal is not a failure, and
					// where the node exits is worth showing beside its delay.
					refused, httpStatus, country, colo, ip, warp, source := a.nodeProbeView(g.ID, name)
					node.Refused = refused
					node.HTTPStatus = httpStatus
					node.ExitCountry = country
					node.ExitColo = colo
					node.ExitIP = ip
					node.ExitWarp = warp
					node.ExitSource = source
					node.ExitProbing = a.isExitProbing(name)
					a.fillBandwidth(&node)
					if node.Failed {
						view.FailedNodes++
					}
					view.Nodes = append(view.Nodes, node)
				}
			}
		}
	}
	return view
}

// platformCapabilities answers what the reporting platform can do.
//
// Written as a plain function of one boolean rather than as a table keyed by name: there
// are exactly two platforms, and a table would invite a third entry that nobody tests.
func platformCapabilities(android bool) api.PlatformCapabilities {
	if android {
		return api.PlatformCapabilities{
			Platform:       "android",
			SystemProxy:    false,
			WindowsService: false,
			UWPLoopback:    false,
			// No MCP endpoint on the phone: there is no local agent host to serve and no
			// console to approve a tool call from.
			MCP:            false,
			AppSplitTunnel: true,
			VpnConsent:     true,
		}
	}
	return api.PlatformCapabilities{
		Platform:       "windows",
		SystemProxy:    true,
		WindowsService: true,
		UWPLoopback:    true,
		MCP:            true,
		AppSplitTunnel: false,
		VpnConsent:     false,
	}
}

// androidTunnelDetail words the VPN row, which is the only interception path there.
func androidTunnelDetail(enabled bool) string {
	if enabled {
		return "VPN 已接管全部流量。"
	}
	return "未开启 VPN，流量未经 Vane。"
}

// entryDetail words an entry's status.
func entryDetail(status api.EntryStatus, port int, errText string) string {
	switch status {
	case api.EntryActive:
		return fmt.Sprintf("指向 127.0.0.1:%d", port)
	case api.EntryTampered:
		return "已被其他程序改掉，流量没有经过 Vane"
	case api.EntryError:
		if errText != "" {
			return errText
		}
		return "读取失败"
	}
	return "未使用"
}

// --- mutations --------------------------------------------------------------

// useServiceDriver reports whether the current settings ask for the elevated service.
//
// A caller-supplied driver wins over everything: Android links mihomo into the app, so
// there is nothing to choose between. A --no-system-proxy run never uses it either, so a
// development run cannot install a TUN device behind the user's back.
func (a *App) useServiceDriver(local config.LocalConfig) bool {
	return a.opts.Driver == nil && !a.isAndroid() &&
		local.TakeoverEnabled && local.TakeoverMethod == config.TakeoverTUN &&
		!a.opts.NoSystemProxy
}

// newServiceDriver builds the elevated driver, through the test seam when there is one.
func (a *App) newServiceDriver() engine.Driver {
	if a.serviceDriverFactory != nil {
		return a.serviceDriverFactory()
	}
	return service.NewServiceDriver(a.opts.Version)
}

// currentDriver is the driver that owns the running engine.
//
// Nil activeDriver means the engine has not been started yet, or the local driver started
// it. Reading it matters after a takeover switch: a reload sent to the driver that is no
// longer running would either fail or, worse, talk to a dead engine.
func (a *App) currentDriver() engine.Driver {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.activeDriver != nil {
		return a.activeDriver
	}
	return a.driver
}

// stopActiveEngine stops whichever driver owns the engine and forgets the handshake.
func (a *App) stopActiveEngine(ctx context.Context) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.stopActiveEngineLocked(ctx)
}

func (a *App) stopActiveEngineLocked(ctx context.Context) error {
	a.mu.RLock()
	driver := a.activeDriver
	if driver == nil {
		driver = a.driver
	}
	running := a.controller != nil
	cancelLogs := a.logStreamCancel
	cancelTraffic := a.trafficStreamCancel
	a.mu.RUnlock()

	if cancelLogs != nil {
		cancelLogs()
	}
	if cancelTraffic != nil {
		cancelTraffic()
	}

	if running {
		if err := driver.Stop(ctx); err != nil && !errors.Is(err, engine.ErrNotRunning) {
			return err
		}
	}

	a.mu.Lock()
	a.controller = nil
	a.controllerAddr = ""
	a.controllerSecret = ""
	a.activeDriver = nil
	a.logStreamCancel = nil
	a.logStreamSubLevel = ""
	a.trafficStreamCancel = nil
	a.lastSampleAt = time.Time{}
	a.lastUp = 0
	a.lastDown = 0
	a.mu.Unlock()
	a.liveTrafficAt.Store(0)
	a.liveUpBps.Store(0)
	a.liveDownBps.Store(0)
	a.mon.ResetRun()
	return nil
}

// SetTakeover turns takeover on or off.
//
// Switching the method is not a config edit: a system-proxy run and a TUN run are served
// by different drivers, so the engine is stopped and started again. That is why the order
// below is the safety property, not an implementation detail:
//
//  1. the service is preflighted before anything is stopped, so a machine without it is
//     refused while its traffic is still flowing;
//  2. a failed start rolls back to the previous method and restarts the previous driver,
//     so a TUN attempt that cannot come up leaves the machine where it was;
//  3. the system proxy is released only after the TUN engine is up, and re-acquired only
//     when the system proxy is the method being entered.
func (a *App) SetTakeover(enabled bool, method config.TakeoverMethod) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.shuttingDown.Load() {
		return errors.New("app: shutting down")
	}

	prevLocal := a.store.Local()
	targetMethod := method
	if targetMethod == "" {
		targetMethod = prevLocal.TakeoverMethod
	}
	if targetMethod == "" {
		targetMethod = config.TakeoverSystemProxy
	}
	if a.isAndroid() {
		// An Android client cannot choose a method: there is one, and it is the VPN.
		// Coercing here rather than refusing keeps a settings page written against the
		// shared contract usable on the phone.
		targetMethod = config.TakeoverTUN
	}

	nextLocal := prevLocal
	nextLocal.TakeoverEnabled = enabled
	nextLocal.TakeoverMethod = targetMethod

	prevUseService := a.useServiceDriver(prevLocal)
	nextUseService := a.useServiceDriver(nextLocal)

	if prevUseService != nextUseService {
		return a.switchTakeoverDriverLocked(enabled, prevLocal, nextLocal)
	}

	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = enabled
		c.TakeoverMethod = targetMethod
		return nil
	}); err != nil {
		return err
	}

	if enabled {
		// A tailnet can come up after Vane did. It is read here, before anything is
		// written or compiled, so the first takeover already carries its bypass entries
		// and its DIRECT rules instead of learning them on the next refresh.
		a.syncDevNet(context.Background())
	}

	holdSystemProxy := enabled && targetMethod == config.TakeoverSystemProxy && !a.opts.NoSystemProxy
	if holdSystemProxy {
		if err := a.proxy.Enable(nil); err != nil {
			return err
		}
	}
	// A TUN run does not need the registry, and leaving it pointed at Vane's mixed port
	// would add a second interception path nobody asked for. Only a run that was holding
	// the proxy is released: a machine Vane never held keeps whatever it had.
	wasHoldingProxy := prevLocal.TakeoverEnabled &&
		prevLocal.TakeoverMethod == config.TakeoverSystemProxy && !a.opts.NoSystemProxy
	if (!enabled || (targetMethod == config.TakeoverTUN && wasHoldingProxy)) && !a.opts.NoSystemProxy {
		if err := a.proxy.Disable(); err != nil {
			a.opts.Log.Printf("disable system proxy: %v", err)
		}
	}

	// TUN changes the compiled config, so the engine is reloaded either way.
	if err := a.reloadBackgroundLocked(); err != nil {
		a.opts.Log.Printf("reload after takeover change: %v", err)
	}
	a.broadcastSnapshot()
	return nil
}

// switchTakeoverDriverLocked moves the engine between the local process and the elevated service.
// Caller must hold a.lifecycleMu.
//
// Both directions are the same three steps in a different order: stop the driver that owns
// the engine, start the one the new method wants, and only then move the system proxy. The
// order is what keeps a failure from leaving the machine with no interception at all.
func (a *App) switchTakeoverDriverLocked(enabled bool, prevLocal, nextLocal config.LocalConfig) error {
	if a.shuttingDown.Load() {
		return errors.New("app: shutting down")
	}

	enteringService := a.useServiceDriver(nextLocal)

	if enteringService {
		// Preflight before anything is stopped: a machine without the service gets a
		// clear refusal while its traffic still flows through the old driver.
		if err := service.Ping(a.serviceCaller); err != nil {
			return fmt.Errorf("app: the elevated service is not ready for TUN: %w", err)
		}
	}

	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = enabled
		c.TakeoverMethod = nextLocal.TakeoverMethod
		return nil
	}); err != nil {
		return err
	}

	if enabled {
		a.syncDevNet(context.Background())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := a.stopActiveEngineLocked(ctx); err != nil {
		a.restoreTakeover(prevLocal)
		a.broadcastSnapshot()
		return fmt.Errorf("app: stop the engine before switching takeover: %w", err)
	}

	if err := a.startEngineLocked(ctx); err != nil {
		if enteringService {
			// The TUN engine could not come up. The previous method is restored and its
			// engine restarted, so the machine ends where it started rather than with no
			// proxy at all.
			a.restoreTakeover(prevLocal)
			rollbackErr := a.startEngineLocked(ctx)
			if rollbackErr != nil {
				a.setEngineErr(rollbackErr)
				a.opts.Log.Printf("rollback engine did not start: %v", rollbackErr)
			} else {
				a.setEngineErr(nil)
			}
			if prevLocal.TakeoverEnabled && prevLocal.TakeoverMethod == config.TakeoverSystemProxy && !a.opts.NoSystemProxy {
				if proxyErr := a.proxy.Enable(nil); proxyErr != nil {
					a.opts.Log.Printf("rollback system proxy: %v", proxyErr)
				}
			}
			a.broadcastSnapshot()
			return fmt.Errorf("app: start the elevated TUN engine: %w", err)
		}
		a.setEngineErr(err)
		a.broadcastSnapshot()
		return err
	}

	if enteringService {
		// The TUN engine owns the machine's traffic now; the registry entry would be a
		// second path that Vane no longer needs.
		if !a.opts.NoSystemProxy {
			if err := a.proxy.Disable(); err != nil {
				a.opts.Log.Printf("disable system proxy for a TUN run: %v", err)
			}
		}
		a.broadcastSnapshot()
		return nil
	}

	acquireSystemProxy := enabled && nextLocal.TakeoverMethod == config.TakeoverSystemProxy && !a.opts.NoSystemProxy
	if acquireSystemProxy {
		if err := a.proxy.Enable(nil); err != nil {
			a.broadcastSnapshot()
			return err
		}
	}
	if !enabled && !a.opts.NoSystemProxy {
		if err := a.proxy.Disable(); err != nil {
			a.opts.Log.Printf("disable system proxy: %v", err)
		}
	}
	a.broadcastSnapshot()
	return nil
}

// restoreTakeover puts the previous method back after a switch failed.
func (a *App) restoreTakeover(prevLocal config.LocalConfig) {
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = prevLocal.TakeoverEnabled
		c.TakeoverMethod = prevLocal.TakeoverMethod
		return nil
	}); err != nil {
		a.opts.Log.Printf("restore the takeover settings: %v", err)
	}
}

// Repair re-points the system proxy at Vane.
func (a *App) Repair() error {
	if a.isAndroid() {
		return fmt.Errorf("app: this platform has no system proxy to repair; interception is the VPN")
	}
	if a.opts.NoSystemProxy {
		return fmt.Errorf("app: this run was started with --no-system-proxy, so it will not touch the system proxy")
	}
	if err := a.proxy.Repair(nil); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// SetMode switches the engine's mode.
func (a *App) SetMode(mode config.EngineMode) error {
	switch mode {
	case config.EngineModeRule, config.EngineModeGlobal, config.EngineModeDirect:
	default:
		return fmt.Errorf("app: unknown mode %q", mode)
	}
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.Mode = mode
		return nil
	}); err != nil {
		return err
	}
	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := controller.SetMode(ctx, string(mode)); err != nil {
			// The mode is saved even if the engine did not take it; the next
			// reload applies it from the config.
			a.opts.Log.Printf("set mode on the engine: %v", err)
		}
	}
	a.broadcastSnapshot()
	return nil
}

// SelectNode points a route group at a node, or back at an automatic group,
// keeping the group's Policy and FixedNodes synchronized with the choice.
func (a *App) SelectNode(groupID, target string) error {
	g, ok := a.store.Shared().GroupByID(groupID)
	if !ok {
		return fmt.Errorf("app: no route group %q", groupID)
	}
	if g.Action != config.ActionProxy {
		return fmt.Errorf("app: %q does not choose a node", g.Name)
	}

	outbound := target
	newPolicy := config.PolicyFixed
	switch target {
	case api.TargetAuto:
		outbound = routes.OutboundAuto(groupID)
		newPolicy = config.PolicyAuto
	case api.TargetFallback:
		outbound = routes.OutboundFallback(groupID)
		newPolicy = config.PolicyFallback
	}

	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// A selector move needs no reload, which is why choosing a node is instant and
		// why open connections survive it.
		if err := controller.SelectProxy(ctx, routes.OutboundSelector(groupID), outbound); err != nil {
			return err
		}
	}

	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		if newPolicy == config.PolicyFixed {
			if c.FixedNodes == nil {
				c.FixedNodes = map[string]string{}
			}
			c.FixedNodes[groupID] = target
		} else {
			delete(c.FixedNodes, groupID)
		}
		return nil
	}); err != nil {
		return err
	}

	if g.Policy != newPolicy {
		if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
			for i := range c.RouteGroups {
				if c.RouteGroups[i].ID == groupID {
					c.RouteGroups[i].Policy = newPolicy
					return nil
				}
			}
			return fmt.Errorf("app: no route group %q", groupID)
		}); err != nil {
			return err
		}
		a.scheduleAutoSync()
	}

	a.broadcastSnapshot()
	a.onSelection(groupID, target, newPolicy == config.PolicyFixed)
	return nil
}

// SetPolicy changes how a group picks its node.
func (a *App) SetPolicy(groupID string, policy config.Policy) error {
	switch policy {
	case config.PolicyAuto:
		return a.SelectNode(groupID, api.TargetAuto)
	case config.PolicyFallback:
		return a.SelectNode(groupID, api.TargetFallback)
	case config.PolicyFixed:
	default:
		return fmt.Errorf("app: unknown policy %q", policy)
	}

	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID == groupID {
				if c.RouteGroups[i].Action != config.ActionProxy {
					return fmt.Errorf("app: %q does not choose a node", c.RouteGroups[i].Name)
				}
				c.RouteGroups[i].Policy = config.PolicyFixed
				return nil
			}
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return err
	}

	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var target string
		if proxies, err := controller.GetAllProxies(ctx); err == nil {
			if sel, ok := proxies[routes.OutboundSelector(groupID)]; ok {
				leaf, _, _ := resolveCurrentNode(proxies, sel.Now, "")
				if leaf != "" && leaf != routes.OutboundAuto(groupID) && leaf != routes.OutboundFallback(groupID) {
					target = leaf
				}
			}
		}
		if target == "" {
			if pinned := a.store.Local().FixedNodes[groupID]; pinned != "" && pinned != api.TargetAuto && pinned != api.TargetFallback {
				target = pinned
			}
		}
		if target != "" {
			if err := controller.SelectProxy(ctx, routes.OutboundSelector(groupID), target); err != nil {
				a.opts.Log.Printf("pin node after policy change: %v", err)
			} else {
				_ = a.store.UpdateLocal(func(c *config.LocalConfig) error {
					if c.FixedNodes == nil {
						c.FixedNodes = map[string]string{}
					}
					c.FixedNodes[groupID] = target
					return nil
				})
				a.onSelection(groupID, target, false)
			}
		}
	}

	a.scheduleAutoSync()
	a.broadcastSnapshot()
	return nil
}

// reconcileRouteSelectors aligns mihomo's selector groups with shared.json's
// Policy (overriding stale selections persisted in cache.db).
func (a *App) reconcileRouteSelectors(ctx context.Context) {
	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller == nil {
		return
	}
	proxies, err := controller.GetProxies(ctx)
	if err != nil {
		return
	}
	shared := a.store.Shared()
	fixedNodes := a.store.Local().FixedNodes
	for _, g := range shared.RouteGroups {
		if g.Action != config.ActionProxy {
			continue
		}
		var desired string
		switch g.Policy {
		case config.PolicyAuto:
			desired = routes.OutboundAuto(g.ID)
		case config.PolicyFallback:
			desired = routes.OutboundFallback(g.ID)
		case config.PolicyFixed:
			pinned := fixedNodes[g.ID]
			if pinned == "" || pinned == api.TargetAuto || pinned == api.TargetFallback {
				continue
			}
			desired = pinned
		default:
			continue
		}
		sel, ok := proxies[routes.OutboundSelector(g.ID)]
		if !ok || sel.Now == desired {
			continue
		}
		if err := controller.SelectProxy(ctx, routes.OutboundSelector(g.ID), desired); err != nil {
			a.opts.Log.Printf("reconcile selector %s -> %s: %v", g.ID, desired, err)
		}
	}
}

// SetLock turns a group's exit lock on or off and says whether it can be kept.
func (a *App) SetLock(groupID string, locked bool) (warning string, err error) {
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID == groupID {
				c.RouteGroups[i].Locked = locked
				return nil
			}
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return "", err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return "", err
	}
	a.broadcastSnapshot()

	if locked {
		// The boundary, said once: a lock is only a promise under TUN or a VPN.
		if warning := a.store.Local().LockWarning(); warning != "" {
			return warning, nil
		}
	}
	return "", nil
}

// Reorder sets the route group order.
func (a *App) Reorder(ids []string) error {
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		if len(ids) != len(c.RouteGroups) {
			return fmt.Errorf("app: the new order names %d groups, there are %d", len(ids), len(c.RouteGroups))
		}
		byID := map[string]config.RouteGroupSpec{}
		for _, g := range c.RouteGroups {
			byID[g.ID] = g
		}
		next := make([]config.RouteGroupSpec, 0, len(ids))
		for _, id := range ids {
			g, ok := byID[id]
			if !ok {
				return fmt.Errorf("app: no route group %q", id)
			}
			next = append(next, g)
			delete(byID, id)
		}
		if len(byID) != 0 {
			return errors.New("app: the new order leaves a group out")
		}
		c.RouteGroups = next
		return nil
	}); err != nil {
		return err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// AddRule adds a rule to a group.
func (a *App) AddRule(groupID, text string, drop bool) (api.RuleView, error) {
	baseID := "r-" + shortHash(text+groupID)
	rule, err := routes.NewUserRule(baseID, text)
	if err != nil {
		return api.RuleView{}, err
	}
	if groupID == config.GroupDefault {
		// The fallback group catches everything, so a rule in it could never
		// change an outcome.
		return api.RuleView{}, errors.New("app: 其他流量 不接受规则，它的规则不会改变任何去向")
	}
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID == groupID {
				// Avoid ID collisions if identical rule text is added twice.
				exists := func(candidate string) bool {
					for _, existing := range c.RouteGroups[i].Rules {
						if existing.ID == candidate {
							return true
						}
					}
					return false
				}
				if exists(rule.ID) {
					for n := 2; ; n++ {
						cand := fmt.Sprintf("%s-%d", baseID, n)
						if !exists(cand) {
							rule.ID = cand
							break
						}
					}
				}
				// REJECT-DROP only exists in a reject group; elsewhere the flag is ignored.
				rule.Drop = drop && c.RouteGroups[i].Action == config.ActionReject
				c.RouteGroups[i].Rules = append(c.RouteGroups[i].Rules, rule)
				return nil
			}
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return api.RuleView{}, err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return api.RuleView{}, err
	}
	a.broadcastSnapshot()
	return api.RuleView{
		ID: rule.ID, Text: rule.Text, Type: rule.Type, Value: rule.Value,
		Resolve: rule.Resolve, Disabled: rule.Disabled, Drop: rule.Drop,
	}, nil
}

// SetRejectDrop switches a reject group between REJECT and REJECT-DROP.
func (a *App) SetRejectDrop(groupID string, drop bool) error {
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID != groupID {
				continue
			}
			if c.RouteGroups[i].Action != config.ActionReject {
				return fmt.Errorf("app: %q 不是拦截组，没有静音丢弃选项", groupID)
			}
			c.RouteGroups[i].RejectDrop = drop
			return nil
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// SetRouteServices replaces the built-in services attached to one route group.
func (a *App) SetRouteServices(groupID string, services []string) error {
	if groupID == config.GroupDefault {
		return fmt.Errorf("app: 兜底路由组不支持绑定内置服务")
	}
	cleaned := make([]config.ServiceRef, 0, len(services))
	seen := make(map[string]bool, len(services))
	for _, raw := range services {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if !routes.KnownService(id) {
			return fmt.Errorf("app: 未知内置服务 %q", id)
		}
		seen[id] = true
		cleaned = append(cleaned, config.ServiceRef(id))
	}
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID != groupID {
				continue
			}
			c.RouteGroups[i].Services = cleaned
			return nil
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// SetRuleDrop switches one rule of a reject group between REJECT and REJECT-DROP.
func (a *App) SetRuleDrop(groupID, ruleID string, drop bool) error {
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID != groupID {
				continue
			}
			if c.RouteGroups[i].Action != config.ActionReject {
				return fmt.Errorf("app: %q 不是拦截组，没有静音丢弃选项", groupID)
			}
			rules := c.RouteGroups[i].Rules
			for j := range rules {
				if rules[j].ID == ruleID {
					rules[j].Drop = drop
					return nil
				}
			}
			return fmt.Errorf("app: no rule %q in %q", ruleID, groupID)
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// FlushCache clears the engine's DNS and fake-IP caches. Connections stay open: only
// future lookups are affected.
func (a *App) FlushCache(ctx context.Context) error {
	a.mu.RLock()
	controller := a.controller
	engineErr := a.engineErr
	a.mu.RUnlock()
	if controller == nil || engineErr != "" {
		return errors.New("app: 内核没有在运行，没有缓存可清")
	}
	fakeErr := controller.FlushFakeIP(ctx)
	dnsErr := controller.FlushDNS(ctx)
	switch {
	case fakeErr == nil && dnsErr == nil:
		return nil
	case fakeErr != nil && dnsErr != nil:
		if engine.IsNotFound(fakeErr) && engine.IsNotFound(dnsErr) {
			return errors.New("app: 当前内核不支持清理缓存")
		}
		return fakeErr
	case fakeErr != nil && !engine.IsNotFound(fakeErr):
		return fakeErr
	case dnsErr != nil && !engine.IsNotFound(dnsErr):
		return dnsErr
	}
	return nil
}

// RemoveRule deletes a rule.
func (a *App) RemoveRule(groupID, ruleID string) error {
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		for i := range c.RouteGroups {
			if c.RouteGroups[i].ID != groupID {
				continue
			}
			rules := c.RouteGroups[i].Rules
			for j := range rules {
				if rules[j].ID == ruleID {
					c.RouteGroups[i].Rules = append(rules[:j], rules[j+1:]...)
					return nil
				}
			}
			return fmt.Errorf("app: no rule %q in %q", ruleID, groupID)
		}
		return fmt.Errorf("app: no route group %q", groupID)
	}); err != nil {
		return err
	}
	a.scheduleAutoSync()
	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// TestAddress answers where a host would go, using the same rule order the
// compiler produces (including DevNet, Tailnet, custom rule sets, and default fallback).
func (a *App) TestAddress(host string) (api.RuleTestResult, error) {
	shared := a.store.Shared()
	local := a.store.Local()
	local.MixedPort = a.mixedPort()

	a.mu.RLock()
	devnetRules := a.devnetOverlay.Rules
	a.mu.RUnlock()

	result := routes.ExplainHostFull(shared, local, devnetRules, a.tailnetEgress(), filepath.Join(a.opts.DataDir, "rulesets"), host)
	out := api.RuleTestResult{
		Host: host, GroupID: result.GroupID, GroupName: result.GroupName,
		Action: result.Action, Outbound: result.Outbound, Note: result.Note,
	}
	if result.Matched != nil {
		out.Matched = &api.RuleTestHit{Rule: result.Matched.Rule, Source: result.Matched.Source}
	}
	return out, nil
}

// QueryDNS resolves a host through the running engine's DNS resolver and flags Fake-IP answers.
func (a *App) QueryDNS(ctx context.Context, name, qtype string) (api.DNSQueryResult, error) {
	a.mu.RLock()
	controller := a.controller
	engineErr := a.engineErr
	a.mu.RUnlock()
	if controller == nil || engineErr != "" {
		return api.DNSQueryResult{}, errors.New("app: 内核未运行，无法查询 DNS")
	}
	if qtype == "" {
		qtype = "A"
	}
	ans, err := controller.QueryDNS(ctx, name, qtype)
	if err != nil {
		return api.DNSQueryResult{}, err
	}
	_, fakeNet, _ := net.ParseCIDR("198.18.0.0/16")
	records := make([]api.DNSQueryRecord, 0, len(ans.Answer))
	isFake := false
	for _, r := range ans.Answer {
		records = append(records, api.DNSQueryRecord{
			Name: r.Name, Type: r.Type, TTL: r.TTL, Data: r.Data,
		})
		if fakeNet != nil {
			if ip := net.ParseIP(r.Data); ip != nil && fakeNet.Contains(ip) {
				isFake = true
			}
		}
	}
	return api.DNSQueryResult{
		Name:     name,
		Type:     qtype,
		Status:   ans.Status,
		Answers:  records,
		IsFakeIP: isFake,
	}, nil
}

func (a *App) trafficStatsPath() string {
	return filepath.Join(a.opts.DataDir, "traffic-stats.json")
}

// reload recompiles and applies the config, keeping the controller address and
// secret so the engine is reachable before and after.
func (a *App) reload(ctx context.Context) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	return a.reloadLocked(ctx)
}

func (a *App) reloadLocked(ctx context.Context) error {
	if a.shuttingDown.Load() {
		return nil
	}
	shared := a.store.Shared()
	local := a.store.Local()
	if a.opts.MixedPort != 0 {
		local.MixedPort = a.opts.MixedPort
	}

	a.mu.RLock()
	controllerAddr := a.controllerAddr
	secret := a.controllerSecret
	// Read under the same lock as the addresses: a reload rebuilds the config from
	// these, and a bare read races with refreshProviderNodes writing them.
	providerNodes := a.providerNodes
	devnetOverlay := a.devnetOverlay
	a.mu.RUnlock()
	if controllerAddr == "" {
		// Nothing running to reload; keep the proxy port aligned if held and let the
		// next start compile fresh.
		if a.proxy != nil {
			_ = a.proxy.SetPort(a.mixedPort())
		}
		return nil
	}

	// Recompile with the same address, so a reload does not need a new handshake.
	res, err := routes.Compile(routes.CompileInput{
		Shared:            shared,
		Local:             local,
		AssetsDir:         a.opts.AssetsDir,
		AssetsOverrideDir: a.assetsUpdater.Dir(),
		RuleSetsDir:       filepath.Join(a.opts.DataDir, "rulesets"),
		ProvidersDir:      filepath.Join(a.opts.DataDir, "providers"),
		WorkDir:           a.workDir,
		ControllerAddr:    controllerAddr,
		ControllerSecret:  secret,
		PinnedNode:        local.FixedNodes,
		ProviderNodes:     providerNodes,
		DevNet:            devnetOverlay,
		TUNFileDescriptor: a.tunFileDescriptor(),
		Platform:          a.opts.Platform,
		Tailscale:         a.tailnetEgress(),
		ProbePorts:        a.ensureProbePorts(),
	})
	if err != nil {
		return err
	}
	a.redactCompileWarnings(res)
	if err := a.currentDriver().Reload(ctx, res.ConfigYAML); err != nil {
		return err
	}
	a.mu.Lock()
	a.compileResult = res
	a.mu.Unlock()
	if a.proxy != nil {
		if err := a.proxy.SetPort(a.mixedPort()); err != nil {
			a.opts.Log.Printf("update system proxy port: %v", err)
		}
	}
	// The reload may have introduced a provider the engine has never reported nodes
	// for, so the map is rebuilt from the engine rather than left describing the
	// providers that existed at startup. Without this a newly added subscription
	// compiles into a config with no candidate nodes for its own group.
	a.refreshProviderNodes(ctx)
	a.reconcileRouteSelectors(ctx)
	a.cancelAllAutoProbes()
	a.syncLogStreamLevel()
	return nil
}

// --- helpers ----------------------------------------------------------------

// tunFileDescriptor reports an already-open TUN device, or 0.
//
// A negative answer is normalised to 0 rather than passed through: a descriptor is a
// small non-negative integer, and a driver that reported -1 would otherwise become a
// TUN block asking for device -1, which fails at engine start rather than here.
func (a *App) tunFileDescriptor() int {
	if a.opts.TUNFileDescriptor == nil {
		return 0
	}
	if fd := a.opts.TUNFileDescriptor(); fd > 0 {
		return fd
	}
	return 0
}

// RestartEngine stops the engine and starts it again, without touching the API server.
//
// It exists for one transition: the VPN being switched on or off. Both change the
// compiled config in a way a reload cannot express - a TUN device appears or goes away -
// and both must leave runtime.json, the WebSocket subscribers and the token alone, so a
// connected UI does not see the core as having restarted.
//
// A failure is not rolled back: the caller's descriptor may already be owned by the
// engine, and pretending the old state survived would be worse than reporting it.
func (a *App) RestartEngine(ctx context.Context) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.shuttingDown.Load() {
		return errors.New("app: shutting down")
	}

	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()

	if controller != nil {
		if err := a.stopActiveEngineLocked(ctx); err != nil {
			return fmt.Errorf("app: stop the engine for a restart: %w", err)
		}
	}

	if err := a.startEngineLocked(ctx); err != nil {
		a.setEngineErr(err)
		return err
	}
	a.broadcastSnapshot()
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

func (a *App) ensureProbePorts() []int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.probePorts) > 0 {
		return append([]int(nil), a.probePorts...)
	}
	count := 4
	if a.isAndroid() {
		count = 2
	}
	var ports []int
	for i := 0; i < count; i++ {
		addr, err := engine.PickFreeLoopbackAddr()
		if err != nil {
			continue
		}
		_, portStr, err := net.SplitHostPort(addr)
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 {
			continue
		}
		ports = append(ports, port)
	}
	if len(ports) > 0 {
		a.probePorts = ports
		a.probeSlots = make(chan int, len(ports))
		for i := range ports {
			a.probeSlots <- i
		}
	}
	return append([]int(nil), a.probePorts...)
}

// desiredLogStreamLevel returns the mihomo /logs stream level to subscribe to.
// We keep at least "info" on the wire so ParseMihomoConnLog continues capturing
// short-lived connection history, while filtering stored log entries strictly by
// shared.General.LogLevel before pushing them to Monitor.
func (a *App) desiredLogStreamLevel() string {
	lvl := strings.ToLower(strings.TrimSpace(a.store.Shared().General.LogLevel))
	if lvl == "debug" {
		return "debug"
	}
	return "info"
}

func (a *App) syncLogStreamLevel() {
	want := a.desiredLogStreamLevel()
	a.mu.RLock()
	ctrl := a.controller
	cur := a.logStreamSubLevel
	a.mu.RUnlock()
	if ctrl != nil && cur != want {
		a.startLogStream(ctrl)
	}
}

func (a *App) startLogStream(controller *engine.Controller) {
	if controller == nil {
		return
	}
	subLevel := a.desiredLogStreamLevel()
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	prev := a.logStreamCancel
	a.logStreamCancel = cancel
	a.logStreamSubLevel = subLevel
	a.mu.Unlock()
	if prev != nil {
		prev()
	}
	go a.logStreamLoop(ctx, controller, subLevel)
}

func (a *App) logStreamLoop(ctx context.Context, controller *engine.Controller, subLevel string) {
	backoff := 500 * time.Millisecond
	for {
		if ctx.Err() != nil || a.shuttingDown.Load() {
			return
		}
		err := controller.StreamLogs(ctx, subLevel, func(raw json.RawMessage) error {
			var entry engine.LogEntry
			if unmarshalErr := json.Unmarshal(raw, &entry); unmarshalErr != nil {
				return nil
			}
			now := time.Now()
			if entry.Payload != "" {
				payload := a.redactTailnet(entry.Payload)
				benignIPv6 := isBenignIPv6ProbeNoise(payload)
				level := entry.Type
				if benignIPv6 {
					level = "debug"
				}
				configuredLevel := a.store.Shared().General.LogLevel
				if monitor.LevelAtLeast(level, configuredLevel) {
					a.mon.PushLog(now, level, payload)
				}
				if !benignIPv6 {
					if rec, ok := monitor.ParseMihomoConnLog(payload); ok {
						a.mon.RecordLogConnection(now, rec)
						if isRuntimeDialFailure(rec) {
							a.scheduleDialFailureReprobe(rec.RouteGroup, now)
						}
					}
				}
			}
			backoff = 500 * time.Millisecond
			return nil
		})
		if ctx.Err() != nil || a.shuttingDown.Load() {
			return
		}
		if err != nil {
			a.opts.Log.Printf("log stream ended (%v); retrying", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-a.shutdownCh:
			return
		case <-time.After(backoff):
		}
		if backoff < 3*time.Second {
			backoff *= 2
			if backoff > 3*time.Second {
				backoff = 3 * time.Second
			}
		}
	}
}

const dialFailReprobeCooldown = 30 * time.Second

// isBenignIPv6ProbeNoise identifies Windows NCSI IPv6-only connectivity probes that
// always fail DNS resolution when mihomo runs with ipv6: false. Downgrading them to
// debug keeps the default warning log focused on actionable issues.
func isBenignIPv6ProbeNoise(payload string) bool {
	lower := strings.ToLower(payload)
	if !strings.Contains(lower, "dns resolve failed") {
		return false
	}
	return strings.Contains(lower, "ipv6.msftconnecttest.com") ||
		strings.Contains(lower, "ipv6.msftncsi.com")
}

func isRuntimeDialFailure(rec monitor.ConnRecord) bool {
	if rec.RouteGroup == "" || rec.Error == "" {
		return false
	}
	lower := strings.ToLower(rec.Error)
	return strings.Contains(lower, "context deadline exceeded") ||
		strings.Contains(lower, "connect error") ||
		strings.Contains(lower, "i/o timeout") ||
		strings.Contains(lower, "connection refused")
}

// scheduleDialFailureReprobe triggers a throttled background speed re-probe for a route
// group whose active node just failed a real dial, so stale green latencies are refreshed
// and url-test/fallback groups can move off a broken node quickly.
func (a *App) scheduleDialFailureReprobe(groupID string, now time.Time) {
	if groupID == "" || a.shuttingDown.Load() {
		return
	}
	a.dialFailProbeMu.Lock()
	if a.dialFailProbeAt == nil {
		a.dialFailProbeAt = map[string]time.Time{}
	}
	if last, ok := a.dialFailProbeAt[groupID]; ok && now.Sub(last) < dialFailReprobeCooldown {
		a.dialFailProbeMu.Unlock()
		return
	}
	a.dialFailProbeAt[groupID] = now
	a.dialFailProbeMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = a.ProbeSpeed(ctx, groupID)
	}()
}

func (a *App) startTrafficStream(controller *engine.Controller) {
	if controller == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	prev := a.trafficStreamCancel
	a.trafficStreamCancel = cancel
	a.mu.Unlock()
	if prev != nil {
		prev()
	}
	a.liveTrafficAt.Store(0)
	a.liveUpBps.Store(0)
	a.liveDownBps.Store(0)
	go a.trafficStreamLoop(ctx, controller)
}

func (a *App) trafficStreamLoop(ctx context.Context, controller *engine.Controller) {
	backoff := 500 * time.Millisecond
	for {
		if ctx.Err() != nil || a.shuttingDown.Load() {
			return
		}
		err := controller.StreamTraffic(ctx, func(raw json.RawMessage) error {
			var sample engine.Traffic
			if unmarshalErr := json.Unmarshal(raw, &sample); unmarshalErr != nil {
				return nil
			}
			a.liveUpBps.Store(maxInt64(0, sample.Up))
			a.liveDownBps.Store(maxInt64(0, sample.Down))
			a.liveTrafficAt.Store(time.Now().UnixMilli())
			backoff = 500 * time.Millisecond
			return nil
		})
		if ctx.Err() != nil || a.shuttingDown.Load() {
			return
		}
		if err != nil {
			// Quiet retry: mock controllers in tests may not expose /traffic.
			backoff = min(backoff*2, 3*time.Second)
		}
		select {
		case <-ctx.Done():
			return
		case <-a.shutdownCh:
			return
		case <-time.After(backoff):
		}
	}
}
