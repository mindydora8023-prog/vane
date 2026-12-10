// DevNet overlay, Windows service & UWP loopback status polling, and per-app routing rules.
package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/devnet"
	"github.com/vane-proxy/vane/core/platform"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/service"
)

// initPhase2 wires the Phase 2A pieces. It is called from New.
func (a *App) initPhase2() {
	// The overlay starts with the LAN only: reading a tailnet means running a program,
	// which is not something a constructor does. The user's own choices do apply here,
	// so a settings page opened before the first read is not told their exclusions were
	// ignored.
	local := a.store.Local()
	a.devnetOverlay = devnet.Build(devnet.Env{}, devnet.Options{
		Disabled: local.DevNetDisabled,
		Extra:    local.DevNetExtra,
	})
	a.locator = probe.NewLocator(a.opts.DataDir + "/exit-cache.json")
	a.speedResults = map[string]probe.Result{}
	a.uwp = platform.NewLoopbackManager(nil)
	a.serviceCaller = service.PipeCaller{Timeout: 400 * time.Millisecond}
	a.serviceStatus = api.ServiceStatusView{}
}

// defaultDevNetTimeout bounds one read of the machine's network.
//
// `tailscale status` on a tailnet that is reconnecting can block for as long as the CLI
// decides to wait. That is a settings-page problem at worst and a startup problem at
// first launch, so the read is capped just under two seconds: long enough for a healthy
// tailscale to answer, short enough that a sick one is a logged detail rather than a
// startup nobody can explain.
const defaultDevNetTimeout = 1800 * time.Millisecond

// devnetReadTimeout is the cap for one read.
func (a *App) devnetReadTimeout() time.Duration {
	if a.devnetTimeout > 0 {
		return a.devnetTimeout
	}
	return defaultDevNetTimeout
}

// startPhase2 applies the overlay and starts the background refreshes.
func (a *App) startPhase2(ctx context.Context) {
	// Synchronous and bounded: the engine's first compile has to see the same overlay
	// the system proxy's bypass list does, and a tailnet that is up right now belongs in
	// both.
	a.syncDevNet(ctx)
	if !a.isAndroid() {
		go a.phase2Loop()
	}
}

// phase2Loop refreshes the cached state that Snapshot reads.
//
// Ten seconds is the interval: service presence and UWP exemption counts change when the
// user changes them, and a status card that lags ten seconds is not something anyone can
// notice, while a pipe round-trip twice a second would be.
func (a *App) phase2Loop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	a.refreshServiceStatus()
	a.refreshUWPStatus()

	for {
		select {
		case <-a.shutdownCh:
			return
		case <-ticker.C:
			a.refreshServiceStatus()
			a.refreshUWPStatus()
		}
	}
}

// refreshServiceStatus asks the pipe whether the service is there.
//
// It is a pipe ping with a short timeout, never a call to the Service Control Manager:
// reading the SCM needs rights this process may not have, and a status card must not be
// able to fail for that reason.
func (a *App) refreshServiceStatus() {
	next := api.ServiceStatusView{}
	err := service.Ping(a.serviceCaller)
	switch {
	case err == nil:
		next.PipeReady = true
		next.Running = true
		// A reachable pipe is proof of an installation: the pipe only exists because the
		// service created it.
		next.Installed = true
	case errors.Is(err, service.ErrNoService):
		// Not installed, or installed and stopped. Either way there is no pipe.
	default:
		next.Error = err.Error()
	}

	a.mu.Lock()
	a.serviceStatus = next
	a.mu.Unlock()
}

// refreshUWPStatus reads the loopback exemption state.
//
// Read-only: the enumeration needs no elevation, and nothing here changes the machine.
// The call is made off the snapshot path precisely because it does touch the firewall
// API.
func (a *App) refreshUWPStatus() {
	status := a.uwp.Status()
	a.mu.Lock()
	a.uwpStatus = status
	a.mu.Unlock()
}

// ServiceStatus reports the service's state, refreshing it first.
func (a *App) ServiceStatus() api.ServiceStatusView {
	a.refreshServiceStatus()
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.serviceStatus
}

// DevNetView describes the overlay for the UI.
func (a *App) DevNetView() api.DevNetView {
	a.mu.RLock()
	overlay := a.devnetOverlay
	env := a.devnetEnv
	a.mu.RUnlock()
	return a.buildDevNetView(overlay, env)
}

// buildDevNetView merges the platform devnet overlay with the Android built-in Tailscale
// state when running on Android, so the LAN/overlay screen and Tailscale screen agree.
func (a *App) buildDevNetView(overlay devnet.Overlay, env devnet.Env) api.DevNetView {
	view := devnetView(overlay, env)
	if a.isAndroid() {
		tn := a.TailnetSummary()
		if tn.Active {
			view.TailscaleRunning = true
			if view.TailscaleSuffix == "" {
				view.TailscaleSuffix = tn.Suffix
			}
		}
	}
	return view
}

// devnetView summarises an overlay for the UI.
func devnetView(overlay devnet.Overlay, env devnet.Env) api.DevNetView {
	bypass := make([]string, len(overlay.Bypass))
	copy(bypass, overlay.Bypass)
	rules := make([]string, 0, len(overlay.Rules))
	for _, r := range overlay.Rules {
		rules = append(rules, r.Text)
	}
	view := api.DevNetView{
		Enabled:          !overlay.Empty(),
		TailscaleRunning: env.Tailscale.Running,
		TailscaleSuffix:  env.Tailscale.Suffix,
		PeerCount:        len(env.Tailscale.Peers),
		RuleCount:        len(overlay.Rules),
		Bypass:           bypass,
		Rules:            rules,
	}
	// Counted from the bypass list, which is where the LAN and tailnet entries both land.
	view.LanBypassCount = len(overlay.Bypass)
	return view
}

// RefreshDevNet re-reads the machine's network and rebuilds the overlay.
//
// Everything the overlay feeds is updated together when it actually changed: the engine's
// config and, when Vane holds the system proxy, the registry list behind it. Reloading on
// every read would drop connections for nothing, so a poll that finds the same network
// does neither.
func (a *App) RefreshDevNet(ctx context.Context) (api.DevNetView, error) {
	changed, overlay, env := a.syncDevNet(ctx)

	var repairErr, reloadErr error
	if changed {
		// A bypass list that says the tailnet goes direct while the registry still sends
		// it to the proxy is the bug this covers: the overlay changed, so the list WinINet
		// reads has to be rewritten now rather than on the next takeover.
		if a.shouldRepairSystemProxy() {
			repairErr = a.proxy.Repair(nil)
		}
		reloadErr = a.reload(ctx)
	}

	a.broadcastSnapshot()
	view := a.buildDevNetView(overlay, env)
	if reloadErr != nil {
		return view, reloadErr
	}
	if repairErr != nil {
		return view, repairErr
	}
	return view, nil
}

// syncDevNet rebuilds the overlay from a bounded read and applies it everywhere but the
// registry, and reports whether it changed.
//
// A failed or slow read is not a reason to lose the LAN rules that already work: the
// machine's own ranges are facts, and only the tailnet half depends on the read.
func (a *App) syncDevNet(ctx context.Context) (bool, devnet.Overlay, devnet.Env) {
	local := a.store.Local()
	options := devnet.Options{
		// The scenarios a user turned off, and the entries they added. Both live in
		// local.json: what a machine's network is, is a fact about the machine.
		Disabled: local.DevNetDisabled,
		Extra:    local.DevNetExtra,
	}

	env, err := a.readDevNetEnv(ctx)
	if err != nil {
		a.opts.Log.Printf("devnet: %v; the LAN ranges are still applied", err)
		env = devnet.Env{}
	}

	overlay := devnet.Build(env, options)

	a.mu.Lock()
	previous := a.devnetOverlay.Fingerprint()
	a.devnetOverlay = overlay
	a.devnetEnv = env
	a.mu.Unlock()

	// The system proxy's bypass list is the overlay's, minus what WinINet cannot take:
	// an IPv6 literal in that list is either ignored or truncated mid-entry. Recording
	// it here does not write the registry; the next write picks it up.
	if !a.opts.NoSystemProxy {
		if err := a.proxy.SetExtraBypass(overlay.WindowBypass()); err != nil {
			a.opts.Log.Printf("apply the bypass list: %v", err)
		}
	}

	return overlay.Fingerprint() != previous, overlay, env
}

// shouldRepairSystemProxy says whether the registry may be rewritten right now.
//
// Three conditions, each of which has caused a bug in a proxy client before:
//
//   - --no-system-proxy forbids every write, by contract.
//   - Vane must actually hold the setting: writing it while takeover is off would point
//     a machine at a proxy the user did not ask for.
//   - It must be the system-proxy method. Under TUN the registry is not how traffic
//     arrives, and writing it would add a second, unasked-for interception path.
//
// The status is the fourth: Repair rewrites Vane's own list, so it is only correct when
// that list is still the one in place. A reading of tampered means someone else set the
// proxy, and their setting is theirs.
func (a *App) shouldRepairSystemProxy() bool {
	if a.opts.NoSystemProxy || a.isAndroid() {
		return false
	}
	local := a.store.Local()
	if !local.TakeoverEnabled || local.TakeoverMethod != config.TakeoverSystemProxy {
		return false
	}
	status, _ := a.proxy.Status()
	return status == platform.EntryActive
}

// devnetProbe is one read's outcome, sent from the goroutine that ran it.
type devnetProbe struct {
	env devnet.Env
	err error
}

// funcRunner adapts a function to the detector's runner interface.
type funcRunner func(name string, args ...string) ([]byte, error)

// Run executes the command.
func (f funcRunner) Run(name string, args ...string) ([]byte, error) { return f(name, args...) }

// readDevNetEnv reads the machine's network with a hard timeout.
//
// The timeout is enforced here rather than by the runner alone: a command that ignores
// its context - and a stub in a test certainly can - would otherwise hold up a startup
// or a settings request for as long as it liked. The work therefore runs on its own
// goroutine and the caller stops waiting at the deadline. The channel is buffered so
// that goroutine can always finish and exit instead of blocking forever.
func (a *App) readDevNetEnv(ctx context.Context) (devnet.Env, error) {
	// Android has no desktop `tailscale` CLI to ask; the VPN is the interception, and a
	// failed spawn per refresh would only fill the log.
	if a.isAndroid() && a.devnetExec == nil {
		return devnet.Env{}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := a.devnetReadTimeout()
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	run := a.devnetExec
	if run == nil {
		run = func(c context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(c, name, args...).Output()
		}
	}

	results := make(chan devnetProbe, 1)
	go func() {
		info, err := devnet.Detector{Runner: funcRunner(func(name string, args ...string) ([]byte, error) {
			return run(probeCtx, name, args...)
		})}.Tailscale()
		results <- devnetProbe{env: devnet.Env{Tailscale: info}, err: err}
	}()

	select {
	case result := <-results:
		if result.err == nil {
			return result.env, nil
		}
		// Not installed is the normal case on a machine without Tailscale: not an
		// error, just no tailnet.
		if errors.Is(result.err, exec.ErrNotFound) || errors.Is(result.err, devnet.ErrNoTailscale) {
			return devnet.Env{}, nil
		}
		return devnet.Env{}, result.err
	case <-probeCtx.Done():
		return devnet.Env{}, fmt.Errorf("tailscale status did not answer within %v: %w", timeout, probeCtx.Err())
	}
}

// AddAppRule sends one program's traffic to one route group.
func (a *App) AddAppRule(groupID, process string) error {
	process = strings.TrimSpace(process)
	if process == "" {
		return errors.New("app: no process name")
	}
	if _, ok := a.store.Shared().GroupByID(groupID); !ok {
		return fmt.Errorf("app: no route group %q", groupID)
	}

	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		for i := range c.AppRules {
			if strings.EqualFold(c.AppRules[i].Process, process) {
				// Replacing rather than duplicating: a process can only go one way, and
				// two rules for it would make which one wins a question about order.
				// The index is used rather than the loop's copy, which would be written
				// to a temporary and thrown away.
				c.AppRules[i].GroupID = groupID
				return nil
			}
		}
		c.AppRules = append(c.AppRules, config.AppRule{GroupID: groupID, Process: process})
		return nil
	}); err != nil {
		return err
	}

	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// DeleteAppRule removes a program's rule.
func (a *App) DeleteAppRule(process string) error {
	removed := false
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		kept := c.AppRules[:0]
		for _, rule := range c.AppRules {
			if strings.EqualFold(rule.Process, process) {
				removed = true
				continue
			}
			kept = append(kept, rule)
		}
		c.AppRules = kept
		return nil
	}); err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("app: no app rule for %q", process)
	}

	if err := a.reloadBackground(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// ExemptUWPLoopback exempts every app container that is not exempted yet.
//
// It refuses under --no-system-proxy: the exemption is a machine-wide security setting,
// and a development run must not be able to change it by pressing a button.
func (a *App) ExemptUWPLoopback() (int, error) {
	if a.opts.NoSystemProxy {
		return 0, errors.New("app: 安全调试模式（--no-system-proxy）下禁止修改 UWP 回环豁免；" +
			"这是整机级安全设置，开发运行不应改动它。")
	}
	added, err := a.uwp.ExemptAll()
	if err != nil {
		return 0, err
	}
	a.refreshUWPStatus()
	a.broadcastSnapshot()
	return added, nil
}
