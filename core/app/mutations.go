// User-initiated state mutations: takeover, routing policies, rules, DNS & cache operations.
package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/routes"
	"github.com/vane-proxy/vane/core/service"
)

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
