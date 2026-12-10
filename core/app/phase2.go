package app

// The Phase 2A surface: probing, the machine's own network, per-app routing, UWP loopback
// and the elevated service's state.
//
// One rule shapes this file: Snapshot() is called once a second and on every request, so
// nothing in it may block. Everything expensive - a pipe round-trip, a FirewallAPI
// enumeration, a `tailscale status` subprocess, a network probe - happens here on an
// explicit call or a background timer, and Snapshot only reads the cached answer under
// the app's own lock.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/devnet"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/platform"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/routes"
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

func isGeneric204URL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(lower, "gstatic.com/generate_204") ||
		strings.Contains(lower, "cp.cloudflare.com/generate_204")
}

// ProbeSpeed measures the nodes of one group, or of every proxy group.
//
// Each target carries its own route's probe URL and expected status, which is the whole
// point: a node is not "working", it is working for a particular site. A group whose
// expected answer is 401 (an API that answers 401 to any unauthenticated request) treats
// 401 as success, and a group whose expected answer is 204 treats it as a refusal.
//
// Probes run through mihomo's /group/{group}/delay endpoint because mihomo omits
// proxy-provider leaf nodes from /proxies/{name}/delay (returning 404). Group probing
// executes concurrently inside mihomo with unified-delay, updates mihomo's delay cache
// and url-test selection, and falls back to per-node /proxies/{name}/delay only when
// the group endpoint returns 404.
func (a *App) ProbeSpeed(ctx context.Context, groupID string) error {
	a.mu.RLock()
	controller := a.controller
	engineErr := a.engineErr
	a.mu.RUnlock()
	if controller == nil || engineErr != "" {
		return errors.New("app: the engine is not running, so there is nothing to test")
	}

	shared := a.store.Shared()
	groups := shared.RouteGroups
	if groupID != "" {
		group, ok := shared.GroupByID(groupID)
		if !ok {
			return fmt.Errorf("app: no route group %q", groupID)
		}
		groups = []config.RouteGroupSpec{group}
	}

	type groupMember struct {
		groupID string
		nodes   []string
		nodeSet map[string]bool
	}
	type candidateGroup struct {
		outboundGroup string
		member        groupMember
		url           string
		expected      string
		refused       string
	}
	type targetSpec struct {
		url      string
		expected string
		refused  string
	}
	type groupTask struct {
		outboundGroup string
		members       []groupMember
		nodes         []string
		nodeSet       map[string]bool
		url           string
		expected      string
		refused       string
	}

	bySpec := map[targetSpec][]candidateGroup{}
	var specOrder []targetSpec
	for _, group := range groups {
		if group.Action != config.ActionProxy {
			continue
		}
		testURL := routeTargetURL(group)
		filter, err := routes.NodeFilterFor(group)
		if err != nil {
			filter = nil
		}
		var nodes []string
		nodeSet := map[string]bool{}
		for _, node := range a.routeNodeNames(group) {
			if filter != nil && !filter.IsEmpty() && !filter.Matches(node) {
				continue
			}
			if !nodeSet[node] {
				nodeSet[node] = true
				nodes = append(nodes, node)
			}
		}
		if len(nodes) == 0 {
			continue
		}
		spec := targetSpec{
			url:      testURL,
			expected: group.ExpectedStatus,
			refused:  group.RefusedStatus,
		}
		if _, seen := bySpec[spec]; !seen {
			specOrder = append(specOrder, spec)
		}
		bySpec[spec] = append(bySpec[spec], candidateGroup{
			outboundGroup: routes.OutboundAuto(group.ID),
			member: groupMember{
				groupID: group.ID,
				nodes:   nodes,
				nodeSet: nodeSet,
			},
			url:      testURL,
			expected: group.ExpectedStatus,
			refused:  group.RefusedStatus,
		})
	}
	if len(specOrder) == 0 {
		return nil
	}

	isSubset := func(nodes []string, superset map[string]bool) bool {
		for _, n := range nodes {
			if !superset[n] {
				return false
			}
		}
		return true
	}

	var tasks []*groupTask
	for _, spec := range specOrder {
		candidates := bySpec[spec]
		// Larger node pools first so subset groups (e.g. a filtered AI group) reuse the
		// superset's single /group/.../delay probe without issuing a duplicate engine call.
		sort.SliceStable(candidates, func(i, j int) bool {
			return len(candidates[i].member.nodes) > len(candidates[j].member.nodes)
		})
		var specTasks []*groupTask
		for _, cand := range candidates {
			var host *groupTask
			for _, existing := range specTasks {
				if isSubset(cand.member.nodes, existing.nodeSet) {
					host = existing
					break
				}
			}
			if host != nil {
				host.members = append(host.members, cand.member)
				continue
			}
			t := &groupTask{
				outboundGroup: cand.outboundGroup,
				members:       []groupMember{cand.member},
				nodes:         cand.member.nodes,
				nodeSet:       cand.member.nodeSet,
				url:           cand.url,
				expected:      cand.expected,
				refused:       cand.refused,
			}
			specTasks = append(specTasks, t)
			tasks = append(tasks, t)
		}
	}

	const probeTimeout = 5 * time.Second
	concurrency := shared.General.SpeedTestConcurrency
	if concurrency <= 0 {
		concurrency = 8
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, task := range tasks {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(task *groupTask) {
			defer wg.Done()
			defer func() { <-sem }()

			if ctx.Err() != nil {
				return
			}

			okDelays, err := controller.TestGroupDelay(ctx, task.outboundGroup, task.url, probeTimeout, task.expected)
			if ctx.Err() != nil {
				return
			}
			if engine.IsNotFound(err) {
				prober := &controllerProber{controller: controller, timeout: probeTimeout}
				targets := make([]probe.Target, len(task.nodes))
				for i, node := range task.nodes {
					targets[i] = probe.Target{
						Node:     node,
						URL:      task.url,
						Expected: task.expected,
						Refused:  task.refused,
					}
				}
				_ = probe.RunTargets(ctx, targets, concurrency, func(pctx context.Context, target probe.Target) probe.Result {
					if pctx.Err() != nil {
						return probe.Result{Node: target.Node, Status: probe.StatusTimeout, Error: "已取消", TestedAt: time.Now().UnixMilli()}
					}
					res := prober.probe(pctx, target)
					if pctx.Err() != nil {
						return res
					}
					a.mu.Lock()
					for _, m := range task.members {
						if m.nodeSet[res.Node] {
							a.speedResults[m.groupID+"\x00"+res.Node] = res
						}
					}
					a.mu.Unlock()
					return res
				})
				a.broadcastSnapshot()
				return
			}
			if err != nil {
				nowMs := time.Now().UnixMilli()
				a.mu.Lock()
				for _, m := range task.members {
					for _, node := range m.nodes {
						a.speedResults[m.groupID+"\x00"+node] = probe.Result{
							Node:     node,
							Status:   probe.StatusError,
							Error:    err.Error(),
							TestedAt: nowMs,
						}
					}
				}
				a.mu.Unlock()
				a.broadcastSnapshot()
				return
			}

			type refusedHit struct {
				code  int
				delay int
			}
			refusedByNode := map[string]refusedHit{}

			missing := 0
			for _, node := range task.nodes {
				if okDelays[node] <= 0 {
					missing++
				}
			}
			if missing > 0 && (strings.TrimSpace(task.refused) != "" || !isGeneric204URL(task.url)) {
				for _, code := range refusalCodes(task.refused) {
					if probe.MatchesExpected(task.expected, code) {
						continue
					}
					if ctx.Err() != nil {
						return
					}
					refDelays, refErr := controller.TestGroupDelay(ctx, task.outboundGroup, task.url, probeTimeout, strconv.Itoa(code))
					if ctx.Err() != nil {
						return
					}
					if refErr != nil {
						continue
					}
					newlyAccounted := 0
					for _, node := range task.nodes {
						if okDelays[node] > 0 {
							continue
						}
						if _, already := refusedByNode[node]; already {
							continue
						}
						if d := refDelays[node]; d > 0 {
							refusedByNode[node] = refusedHit{code: code, delay: d}
							newlyAccounted++
						}
					}
					missing -= newlyAccounted
					if missing <= 0 {
						break
					}
				}
			}

			nowMs := time.Now().UnixMilli()
			okHTTP := expectedStatusNumber(task.expected)
			resByNode := make(map[string]probe.Result, len(task.nodes))
			for _, node := range task.nodes {
				if d := okDelays[node]; d > 0 {
					resByNode[node] = probe.Result{
						Node:       node,
						Status:     probe.StatusOK,
						DelayMs:    d,
						HTTPStatus: okHTTP,
						TestedAt:   nowMs,
					}
				} else if hit, refused := refusedByNode[node]; refused {
					resByNode[node] = probe.Result{
						Node:       node,
						Status:     probe.StatusRefused,
						DelayMs:    hit.delay,
						HTTPStatus: hit.code,
						Error:      fmt.Sprintf("站点拒绝该节点位置（HTTP %d）", hit.code),
						TestedAt:   nowMs,
					}
				} else {
					resByNode[node] = probe.Result{
						Node:     node,
						Status:   probe.StatusTimeout,
						Error:    "请求超时",
						TestedAt: nowMs,
					}
				}
			}
			a.mu.Lock()
			for _, m := range task.members {
				for _, node := range m.nodes {
					a.speedResults[m.groupID+"\x00"+node] = resByNode[node]
				}
			}
			a.mu.Unlock()
			a.broadcastSnapshot()
		}(task)
	}
	wg.Wait()
	return nil
}

// routeNodeNames lists a group's nodes as the engine reported them.
func (a *App) routeNodeNames(group config.RouteGroupSpec) []string {
	a.mu.RLock()
	providerNodes := a.providerNodes
	a.mu.RUnlock()

	var names []string
	for _, id := range group.ProviderFilter {
		names = append(names, providerNodes[id]...)
	}
	if len(group.ProviderFilter) == 0 {
		for _, nodes := range providerNodes {
			names = append(names, nodes...)
		}
	}
	sort.Strings(names)
	return names
}

// controllerProber measures a target through the engine's own controller.
//
// The controller is used rather than an HTTP client through the mixed port because it
// reports which node answered: a request through the port would be routed by the
// selector, which is a different question.
type controllerProber struct {
	controller *engine.Controller
	timeout    time.Duration
}

// probe measures one target through the controller.
//
// mihomo's delay endpoint takes an `expected` status and answers with a delay only when
// the site's answer matched it. That is what makes refusal detection possible: a request
// that gets 403 where 204 was expected is reported as a failed delay, and re-probing with
// expected=403 turns the same node into a success. A node is not broken; the site is
// refusing its location, and saying so is the difference between a useful list and a
// misleading one.
//
// The expectation is tried first and alone, and 401 is never treated as a refusal unless
// the route says it is. An API answers 401 to any request without a key, so a node that
// gets 401 from api.openai.com is working; re-probing it as a refusal would report a
// healthy node as a region block.
func (p *controllerProber) probe(ctx context.Context, target probe.Target) probe.Result {
	out := probe.Result{Node: target.Node, TestedAt: time.Now().UnixMilli()}
	if target.URL == "" {
		target.URL = "http://www.gstatic.com/generate_204"
	}

	// 1. The route's own expectation. A match here is the answer, full stop.
	delay, err := p.controller.TestDelay(ctx, target.Node, target.URL, p.timeout, target.Expected)
	if err == nil && delay.Delay > 0 {
		out.Status = probe.StatusOK
		out.DelayMs = delay.Delay
		out.HTTPStatus = expectedStatusNumber(target.Expected)
		return out
	}

	// The caller gave up: no point spending more requests on its behalf.
	if ctx.Err() != nil {
		out.Status = probe.StatusTimeout
		out.Error = "已取消"
		return out
	}

	// If the first probe already timed out (504 / deadline exceeded), do not waste
	// another full timeout probing refusal status codes.
	if err != nil && isDelayTimeout(err) {
		out.Status = probe.StatusTimeout
		out.Error = err.Error()
		return out
	}

	// 2. Was it a refusal rather than a failure? Only the codes this route names as a
	// refusal are tried, and a code the route already expects is skipped: the two
	// cannot both describe the same answer.
	for _, code := range refusalCodes(target.Refused) {
		if probe.MatchesExpected(target.Expected, code) {
			continue
		}
		refused, refusedErr := p.controller.TestDelay(ctx, target.Node, target.URL, p.timeout, strconv.Itoa(code))
		if refusedErr == nil && refused.Delay > 0 {
			out.Status = probe.StatusRefused
			out.DelayMs = refused.Delay
			out.HTTPStatus = code
			out.Error = fmt.Sprintf("站点拒绝该节点位置（HTTP %d）", code)
			return out
		}
		if ctx.Err() != nil {
			break
		}
	}

	// 3. Neither worked: it is a timeout or an outright failure.
	if err != nil {
		out.Status = classifyDelayError(err)
		out.Error = err.Error()
		return out
	}
	out.Status = probe.StatusError
	out.Error = "节点没有响应"
	return out
}

// refusalCodes is the status codes worth re-probing as a refusal.
//
// A route that names none refuses on 403 alone: 403 is what a site sends to a place it
// does not serve. 401 is deliberately not in the default, because an API answers 401 to
// any request without a key and a node that gets one is healthy.
func refusalCodes(refused string) []int {
	spec := strings.TrimSpace(refused)
	if spec == "" {
		spec = probe.DefaultRefusedStatus
	}
	var codes []int
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == '/' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if lo, hi, ok := strings.Cut(part, "-"); ok {
			low, errLow := strconv.Atoi(strings.TrimSpace(lo))
			high, errHigh := strconv.Atoi(strings.TrimSpace(hi))
			// A range is expanded only when it is small: re-probing 200 codes is not
			// a speed test, it is a denial of service against the node.
			if errLow == nil && errHigh == nil && low <= high && high-low < 16 {
				for code := low; code <= high; code++ {
					codes = append(codes, code)
				}
			}
			continue
		}
		if code, err := strconv.Atoi(part); err == nil {
			codes = append(codes, code)
		}
	}
	return codes
}

// expectedStatusNumber reports the code an expectation describes, for the UI's badge.
//
// An expectation like "200-299" reports its lower bound; an empty one reports 204, which
// is what a generate_204 probe expects.
func expectedStatusNumber(expected string) int {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return 204
	}
	if code, err := strconv.Atoi(expected); err == nil {
		return code
	}
	if lo, _, ok := strings.Cut(expected, "-"); ok {
		if code, err := strconv.Atoi(strings.TrimSpace(lo)); err == nil {
			return code
		}
	}
	return 0
}

// isDelayTimeout reports whether err indicates the delay test itself timed out
// (as opposed to an HTTP status mismatch reported by mihomo as 503).
func isDelayTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || engine.IsGatewayTimeout(err) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// classifyDelayError turns a controller error into a probe status.
func classifyDelayError(err error) probe.Status {
	if isDelayTimeout(err) {
		return probe.StatusTimeout
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "timeout") || strings.Contains(message, "deadline"):
		return probe.StatusTimeout
	default:
		return probe.StatusError
	}
}

// ProbeExit asks where a node appears from, routing through an isolated probe
// listener so user traffic and group selectors are never disturbed.
func (a *App) ProbeExit(ctx context.Context, node string) (api.ExitProbeResult, error) {
	node = strings.TrimSpace(node)
	if node == "" {
		return api.ExitProbeResult{}, errors.New("app: no node named")
	}

	info, err := a.probeNodeExit(ctx, node)
	if err != nil {
		// A failed probe still has an answer worth returning: the guess from the name,
		// labelled as a guess.
		guess := a.locator.Guess(node, node)
		return exitProbeResult(node, guess), err
	}
	a.broadcastSnapshot()
	return exitProbeResult(node, info), nil
}

// ProbeExitBatch probes exit locations concurrently across isolated probe listeners.
func (a *App) ProbeExitBatch(ctx context.Context, req api.ExitBatchRequest) (api.ExitBatchResult, error) {
	a.mu.RLock()
	controller := a.controller
	engineErr := a.engineErr
	probePorts := append([]int(nil), a.probePorts...)
	a.mu.RUnlock()
	if controller == nil || engineErr != "" {
		return api.ExitBatchResult{}, errors.New("app: the engine is not running, so there is nothing to test")
	}

	nodes := a.collectBatchProbeNodes(req)
	if len(nodes) == 0 {
		return api.ExitBatchResult{Results: []api.ExitProbeResult{}}, nil
	}

	results := make([]api.ExitProbeResult, len(nodes))
	var pending []int
	for i, name := range nodes {
		if !req.Force {
			if cached, ok := a.locator.Cached(name); ok {
				results[i] = exitProbeResult(name, cached)
				continue
			}
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return api.ExitBatchResult{Results: results}, nil
	}

	workers := len(probePorts)
	if workers <= 0 {
		workers = 1
	}
	if workers > len(pending) {
		workers = len(pending)
	}

	jobs := make(chan int, len(pending))
	for _, idx := range pending {
		jobs <- idx
	}
	close(jobs)

	var failed atomic.Int64
	var done atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					failed.Add(1)
					results[idx] = exitProbeResult(nodes[idx], a.locator.Guess(nodes[idx], nodes[idx]))
					continue
				}
				info, err := a.probeNodeExit(ctx, nodes[idx])
				if err != nil {
					failed.Add(1)
					results[idx] = exitProbeResult(nodes[idx], a.locator.Guess(nodes[idx], nodes[idx]))
				} else {
					results[idx] = exitProbeResult(nodes[idx], info)
				}
				if done.Add(1)%3 == 0 {
					a.broadcastSnapshot()
				}
			}
		}()
	}
	wg.Wait()
	a.broadcastSnapshot()
	return api.ExitBatchResult{
		Results: results,
		Failed:  int(failed.Load()),
	}, nil
}

func (a *App) probeNodeExit(ctx context.Context, node string) (probe.ExitInfo, error) {
	a.beginExitProbe(node)
	defer a.endExitProbe(node)
	if hook := a.av.probeFn; hook != nil {
		info, err := hook(ctx, node)
		if err == nil {
			a.locator.Store(node, info)
		}
		return info, err
	}

	a.mu.RLock()
	controller := a.controller
	engineErr := a.engineErr
	probePorts := append([]int(nil), a.probePorts...)
	probeSlots := a.probeSlots
	a.mu.RUnlock()

	if controller == nil || engineErr != "" || len(probePorts) == 0 || probeSlots == nil {
		return probe.ExitInfo{Source: probe.SourceUnknown, At: time.Now().UnixMilli()}, errors.New("app: no dedicated exit probe slot is available")
	}
	var slot int
	select {
	case slot = <-probeSlots:
		defer func() { probeSlots <- slot }()
	case <-ctx.Done():
		return probe.ExitInfo{Source: probe.SourceUnknown, At: time.Now().UnixMilli()}, ctx.Err()
	}
	if err := controller.SelectProxy(ctx, routes.ProbeSelectorName(slot), node); err != nil {
		return probe.ExitInfo{Source: probe.SourceUnknown, At: time.Now().UnixMilli()}, err
	}
	proxyAddr := fmt.Sprintf("127.0.0.1:%d", probePorts[slot])
	return a.locator.ProbeDirect(ctx, node, proxyAddr)
}

func (a *App) collectBatchProbeNodes(req api.ExitBatchRequest) []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || name == "DIRECT" || name == "REJECT" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(req.Nodes) > 0 {
		for _, n := range req.Nodes {
			add(n)
		}
		return out
	}

	shared := a.store.Shared()
	groups := shared.RouteGroups
	if req.GroupID != "" {
		if g, ok := shared.GroupByID(req.GroupID); ok {
			groups = []config.RouteGroupSpec{g}
		} else {
			return nil
		}
	}
	for _, g := range groups {
		if g.Action != config.ActionProxy {
			continue
		}
		filter, err := routes.NodeFilterFor(g)
		if err != nil {
			filter = nil
		}
		for _, n := range a.routeNodeNames(g) {
			if filter != nil && !filter.IsEmpty() && !filter.Matches(n) {
				continue
			}
			add(n)
		}
	}
	return out
}

// exitProbeResult converts a probe result to the API's shape.
func exitProbeResult(node string, info probe.ExitInfo) api.ExitProbeResult {
	return api.ExitProbeResult{
		Node:    node,
		Country: info.Country,
		Colo:    info.Colo,
		IP:      info.IP,
		WARP:    info.WARP,
		Source:  info.Source,
		At:      info.At,
	}
}

// nodeProbeView fills a node's probe fields from the cache for one route group.
//
// It is called from Snapshot, so it must not touch the network: every value here comes
// from a map or the locator's in-memory cache. The group is part of the key because the
// same node can be usable for one route and refused by another.
func (a *App) nodeProbeView(groupID, name string) (refused bool, httpStatus int, country, colo, ip string, warp bool, source string) {
	a.mu.RLock()
	result, ok := a.speedResults[groupID+"\x00"+name]
	a.mu.RUnlock()

	if ok {
		refused = result.Status == probe.StatusRefused
		httpStatus = result.HTTPStatus
	}

	// A country from a probe is a measurement; from the name it is a guess, and the UI
	// shows the difference.
	info := a.locator.Guess(name, name)
	return refused, httpStatus, info.Country, info.Colo, info.IP, info.WARP, info.Source
}
