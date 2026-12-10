// Engine driver selection, startup, hot reload, restart, and orderly shutdown.
package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/routes"
	"github.com/vane-proxy/vane/core/service"
)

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
