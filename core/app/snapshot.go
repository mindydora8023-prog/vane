// Periodic tick loop, provider node hydration, event broadcasting, and Snapshot assembly.
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/monitor"
	"github.com/vane-proxy/vane/core/platform"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/provider"
	"github.com/vane-proxy/vane/core/routes"
	"github.com/vane-proxy/vane/core/ruleset"
)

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
		InstanceID:     a.instanceID,
		Revision:       revision,
		GeneratedAt:    time.Now().UnixMilli(),
		Version:        a.opts.Version,
		Mode:           api.ProxyMode(local.Mode),
		LockEffective:  local.LockEffective(),
		LockWarning:    local.LockWarning(),
		Health:         api.HealthUntaken,
		Alerts:         []api.AlertView{},
		Entries:        []api.EntryView{},
		Providers:      []api.ProviderView{},
		Routes:         []api.RouteView{},
		ServiceCatalog: make([]api.ServiceView, 0, len(routes.Catalog())),
		Speed:          a.mon.Window(),
		Counters:       a.mon.Counters(),
		Sync:           a.SyncView(),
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
		TargetURL:  g.TargetURL, ExpectedStatus: g.ExpectedStatus, RefusedStatus: g.RefusedStatus,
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
