package app

// Automatic exit verification and avoidance of bad exits.
//
// Whenever a route group lands on a node - the user picked it, the engine just started,
// or an automatic group drifted onto it - the core measures where that node exits, once
// per cache lifetime. A node measured as exiting in CN, or somewhere other than its name
// claims, is replaced at runtime by a better node of the same group.
//
// The switch only moves mihomo's selector: shared.json is never rewritten, so an
// automatic group stays automatic and nothing is synced. Only a group that is already
// fixed has its pinned node updated, which is what "fixed" means.
//
// Nothing here blocks a caller. Probes and replacements run in goroutines; the only
// work done inline (inside tick and the selection handlers) is map and cache lookups.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/routes"
)

const (
	// autoVerifyMaxHops bounds one chain of replacements, so a group whose every node
	// is bad ends with a message instead of a loop.
	autoVerifyMaxHops = 3
	// autoVerifyTimeout bounds one automatic probe.
	autoVerifyTimeout = 12 * time.Second
	// autoVerifyCooldown is how long a node that failed an automatic probe is left
	// alone, so a dead node is not probed again on every tick.
	autoVerifyCooldown = 5 * time.Minute
)

// exitAnomaly says what is wrong with a measured exit. The zero value is "nothing".
type exitAnomaly struct {
	kind     string // "cn" or "spoof"
	expected string
	actual   string
}

func (x exitAnomaly) bad() bool { return x.kind != "" }

func (x exitAnomaly) label() string {
	if x.kind == "cn" {
		return "实测送中 (CN)"
	}
	return fmt.Sprintf("实测出口伪装 (%s→%s)", x.expected, x.actual)
}

// classifyExit judges a measurement. Only a real probe counts: a guess from the name
// is not evidence of anything. CN wins over a mismatch.
func classifyExit(node string, info probe.ExitInfo) exitAnomaly {
	return classifyExitWithPolicy(node, info, "strict")
}

func classifyExitWithPolicy(node string, info probe.ExitInfo, policy string) exitAnomaly {
	if policy == "off" {
		return exitAnomaly{}
	}
	if info.Source != probe.SourceProbe || strings.TrimSpace(info.Country) == "" {
		return exitAnomaly{}
	}
	actual := strings.ToUpper(strings.TrimSpace(info.Country))
	expected := strings.ToUpper(probe.CountryFromName(node))
	if actual == "CN" {
		return exitAnomaly{kind: "cn", expected: expected, actual: actual}
	}
	if policy != "cn-only" && expected != "" && expected != actual {
		return exitAnomaly{kind: "spoof", expected: expected, actual: actual}
	}
	return exitAnomaly{}
}

func (a *App) badExitPolicy() string {
	p := strings.TrimSpace(a.store.Shared().General.AutoAvoidBadExit)
	if p == "" {
		return "strict"
	}
	return p
}

// avoidanceReq is the state of one chain of replacements.
type avoidanceReq struct {
	origExpected string
	hops         int
	maxHops      int
	tried        map[string]bool
}

func newAvoidanceReq(node string) avoidanceReq {
	return avoidanceReq{
		origExpected: strings.ToUpper(probe.CountryFromName(node)),
		maxHops:      autoVerifyMaxHops,
	}
}

type autoProbeJob struct {
	cancel  context.CancelFunc
	waiters map[string]avoidanceReq // by group id
}

// autoVerifyState is everything the feature remembers. The zero value is usable.
// Its mutex is a leaf lock: nothing else is acquired, and no I/O is done, while it is held.
type autoVerifyState struct {
	mu sync.Mutex
	wg sync.WaitGroup

	probing   map[string]int           // in-flight exit probes per node, of any origin
	jobs      map[string]*autoProbeJob // automatic probes, by node
	groupNode map[string]string        // group -> node an automatic probe is waiting on
	failedAt  map[string]time.Time     // node -> last failed automatic probe
	kept      map[string]string        // group -> node the user kept despite a known bad exit
	exhausted map[string]string        // group -> bad node nothing could replace
	busy      map[string]string        // group -> bad node a replacement is being found for
	noticeAt  map[string]time.Time     // notice key -> when it was last sent

	now     func() time.Time
	probeFn func(ctx context.Context, node string) (probe.ExitInfo, error) // test hook
}

func (s *autoVerifyState) lock() {
	s.mu.Lock()
	if s.probing == nil {
		s.probing = map[string]int{}
		s.jobs = map[string]*autoProbeJob{}
		s.groupNode = map[string]string{}
		s.failedAt = map[string]time.Time{}
		s.kept = map[string]string{}
		s.exhausted = map[string]string{}
		s.busy = map[string]string{}
		s.noticeAt = map[string]time.Time{}
	}
}

func (s *autoVerifyState) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// detachLocked stops a group waiting for a probe, cancelling the probe if no group
// waits on it any more.
func (s *autoVerifyState) detachLocked(groupID string) {
	node := s.groupNode[groupID]
	delete(s.groupNode, groupID)
	if node == "" {
		return
	}
	if job := s.jobs[node]; job != nil {
		delete(job.waiters, groupID)
		if len(job.waiters) == 0 {
			job.cancel()
			delete(s.jobs, node)
		}
	}
}

// beginExitProbe and endExitProbe count probes in flight so a snapshot can say which
// nodes are being verified. They do not broadcast: a batch of a hundred probes would
// otherwise rebuild the snapshot two hundred times.
func (a *App) beginExitProbe(node string) {
	a.av.lock()
	a.av.probing[node]++
	a.av.mu.Unlock()
}

func (a *App) endExitProbe(node string) {
	a.av.lock()
	if a.av.probing[node] > 1 {
		a.av.probing[node]--
	} else {
		delete(a.av.probing, node)
	}
	a.av.mu.Unlock()
}

func (a *App) isExitProbing(node string) bool {
	a.av.lock()
	defer a.av.mu.Unlock()
	return a.av.probing[node] > 0
}

// canAutoVerify reports whether a probe can run at all. Without it - no engine, no
// probe listeners - every entry point is a no-op, so an engine that is not up is never
// waited on.
func (a *App) canAutoVerify() bool {
	if a.av.probeFn != nil {
		return true
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.controller != nil && a.engineErr == "" && len(a.probePorts) > 0 && a.probeSlots != nil
}

func (a *App) goAuto(fn func()) {
	if a.shuttingDown.Load() {
		return
	}
	a.av.wg.Add(1)
	go func() {
		defer a.av.wg.Done()
		fn()
	}()
}

// waitAutoVerify blocks until every background step has finished. Tests use it.
func (a *App) waitAutoVerify() { a.av.wg.Wait() }

func (a *App) notice(text string) {
	a.broadcast(api.Event{Type: api.EventNotice, Notice: &api.NoticeEvent{Kind: "warn", Text: text}})
}

// noticeDedupWindow is how long an identical notice is held back. Several route groups
// often sit on the same bad node, and each would otherwise announce it again.
const noticeDedupWindow = 3 * time.Second

// noticeOnce sends a notice unless one with the same key went out a moment ago.
func (a *App) noticeOnce(key, text string) {
	s := &a.av
	s.lock()
	now := s.clock()
	if prev, ok := s.noticeAt[key]; ok && now.Sub(prev) < noticeDedupWindow {
		s.mu.Unlock()
		return
	}
	s.noticeAt[key] = now
	s.mu.Unlock()
	a.notice(text)
}

// cancelAllAutoProbes forgets everything in flight. A reload or restart describes a
// different engine, and the next tick starts over from what it reports.
func (a *App) cancelAllAutoProbes() {
	a.av.lock()
	for node, job := range a.av.jobs {
		job.cancel()
		delete(a.av.jobs, node)
	}
	a.av.groupNode = map[string]string{}
	a.av.kept = map[string]string{}
	a.av.exhausted = map[string]string{}
	a.av.noticeAt = map[string]time.Time{}
	a.av.mu.Unlock()
}

func isLeafNode(groupID, name string) bool {
	switch name {
	case "", "DIRECT", "REJECT", api.TargetAuto, api.TargetFallback,
		routes.OutboundAuto(groupID), routes.OutboundFallback(groupID):
		return false
	}
	return true
}

// onSelection is called after a group's node or policy was changed by a request.
// manual is true when the user named a concrete node: that choice is respected even
// when the node is already known to exit badly.
func (a *App) onSelection(groupID, target string, manual bool) {
	a.av.lock()
	a.av.detachLocked(groupID)
	delete(a.av.kept, groupID)
	delete(a.av.exhausted, groupID)
	a.av.mu.Unlock()

	if isLeafNode(groupID, target) {
		if manual {
			a.av.lock()
			delete(a.av.failedAt, target)
			a.av.mu.Unlock()
		}
		a.evaluateActive(groupID, target, manual, newAvoidanceReq(target))
		return
	}
	// auto / fallback: the node is whatever the engine picks, which is a network read.
	a.goAuto(func() {
		if node := a.liveNode(groupID); node != "" {
			a.evaluateActive(groupID, node, false, newAvoidanceReq(node))
		}
	})
}

// liveNode reads the node a group is using right now from the engine.
func (a *App) liveNode(groupID string) string {
	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller == nil {
		return ""
	}
	g, ok := a.store.Shared().GroupByID(groupID)
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	proxies, err := controller.GetAllProxies(ctx)
	if err != nil {
		return ""
	}
	selector, ok := proxies[routes.OutboundSelector(groupID)]
	if !ok {
		return ""
	}
	node, _, _ := resolveCurrentNode(proxies, selector.Now, routeTargetURL(g))
	return node
}

// observeActiveNodes is called every tick with the node each group is using. It only
// reads maps and the cache; anything slower is handed to a goroutine.
func (a *App) observeActiveNodes(stats map[string]routeStat) {
	if !a.canAutoVerify() {
		return
	}
	for groupID, st := range stats {
		node := st.node
		if !isLeafNode(groupID, node) {
			continue
		}
		a.av.lock()
		if kept := a.av.kept[groupID]; kept != "" {
			if kept == node {
				a.av.mu.Unlock()
				continue
			}
			delete(a.av.kept, groupID)
		}
		if ex := a.av.exhausted[groupID]; ex != "" {
			if ex == node {
				a.av.mu.Unlock()
				continue
			}
			delete(a.av.exhausted, groupID)
		}
		skip := a.av.groupNode[groupID] == node || a.av.busy[groupID] == node
		a.av.mu.Unlock()
		if skip {
			continue
		}
		a.evaluateActive(groupID, node, false, newAvoidanceReq(node))
	}
}

// evaluateActive decides what a group sitting on node needs: nothing, a probe, or a
// replacement. It does no network I/O itself.
func (a *App) evaluateActive(groupID, node string, manual bool, req avoidanceReq) {
	if !a.canAutoVerify() {
		return
	}
	if info, ok := a.locator.Cached(node); ok {
		an := classifyExitWithPolicy(node, info, a.badExitPolicy())
		if !an.bad() {
			a.av.lock()
			delete(a.av.exhausted, groupID)
			a.av.mu.Unlock()
			return
		}
		if manual {
			a.av.lock()
			a.av.kept[groupID] = node
			a.av.mu.Unlock()
			a.notice(fmt.Sprintf("%s：%s %s，保持当前手动选择", a.groupName(groupID), node, an.label()))
			return
		}
		a.startAvoid(groupID, node, an, req)
		return
	}
	if !manual {
		a.av.lock()
		failed, ok := a.av.failedAt[node]
		cooling := ok && a.av.clock().Sub(failed) < autoVerifyCooldown
		a.av.mu.Unlock()
		if cooling {
			return
		}
	}
	a.attachProbe(groupID, node, req)
}

func (a *App) groupName(groupID string) string {
	if g, ok := a.store.Shared().GroupByID(groupID); ok && g.Name != "" {
		return g.Name
	}
	return groupID
}

// attachProbe makes a group wait on an automatic probe of node, starting the probe if
// none is running. Groups on the same node share one probe.
func (a *App) attachProbe(groupID, node string, req avoidanceReq) {
	s := &a.av
	s.lock()
	if prev := s.groupNode[groupID]; prev != "" && prev != node {
		s.detachLocked(groupID)
	}
	job := s.jobs[node]
	var ctx context.Context
	if job == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), autoVerifyTimeout)
		job = &autoProbeJob{cancel: cancel, waiters: map[string]avoidanceReq{}}
		s.jobs[node] = job
	}
	job.waiters[groupID] = req
	s.groupNode[groupID] = node
	s.mu.Unlock()

	if ctx != nil {
		go func() {
			select {
			case <-a.shutdownCh:
				job.cancel()
			case <-ctx.Done():
			}
		}()
		a.goAuto(func() { a.runAutoProbe(ctx, node, job) })
	}
}

func (a *App) runAutoProbe(ctx context.Context, node string, job *autoProbeJob) {
	defer job.cancel()
	s := &a.av

	a.beginExitProbe(node)
	a.broadcastSnapshot()
	info, err := a.probeNodeExit(ctx, node)
	a.endExitProbe(node)
	if !a.shuttingDown.Load() {
		a.broadcastSnapshot()
	}

	s.lock()
	if s.jobs[node] == job {
		delete(s.jobs, node)
	}
	waiters := job.waiters
	job.waiters = nil
	for groupID := range waiters {
		if s.groupNode[groupID] == node {
			delete(s.groupNode, groupID)
		}
	}
	if err != nil {
		// A cancelled probe is a decision of ours, not a fact about the node.
		if ctx.Err() != context.Canceled {
			s.failedAt[node] = s.clock()
		}
	} else {
		delete(s.failedAt, node)
	}
	s.mu.Unlock()

	if err != nil {
		return
	}
	an := classifyExitWithPolicy(node, info, a.badExitPolicy())
	if !an.bad() {
		return
	}
	for groupID, req := range waiters {
		a.avoidIfStill(groupID, node, an, req)
	}
}

func (a *App) startAvoid(groupID, node string, an exitAnomaly, req avoidanceReq) {
	s := &a.av
	s.lock()
	if s.busy[groupID] == node {
		s.mu.Unlock()
		return
	}
	s.busy[groupID] = node
	s.mu.Unlock()
	a.goAuto(func() {
		defer func() {
			s.lock()
			delete(s.busy, groupID)
			s.mu.Unlock()
		}()
		a.avoidIfStill(groupID, node, an, req)
	})
}

// avoidIfStill replaces node only if the group is still on it: a probe takes seconds,
// and the user may have chosen something else in the meantime.
func (a *App) avoidIfStill(groupID, node string, an exitAnomaly, req avoidanceReq) {
	if a.liveNode(groupID) != node {
		return
	}
	a.av.lock()
	kept := a.av.kept[groupID] == node
	a.av.mu.Unlock()
	if kept {
		return
	}
	a.avoid(groupID, node, an, req)
}

type avoidCandidate struct {
	name   string
	delay  int
	failed bool
}

// groupCandidates lists the nodes a group can use, with their measured delay.
func (a *App) groupCandidates(proxies engine.Proxies, g config.RouteGroupSpec) []avoidCandidate {
	selector, ok := proxies[routes.OutboundSelector(g.ID)]
	if !ok {
		return nil
	}
	targetURL := routeTargetURL(g)
	seen := map[string]bool{}
	var out []avoidCandidate
	for _, member := range selector.All {
		names := []string{member}
		if sub, ok := proxies[member]; ok && len(sub.All) > 0 {
			names = sub.All
		}
		for _, name := range names {
			if seen[name] || !isLeafNode(g.ID, name) {
				continue
			}
			seen[name] = true
			delay, failed := a.resolveRouteNodeDelay(proxies, g.ID, name, targetURL)
			out = append(out, avoidCandidate{name: name, delay: delay, failed: failed})
		}
	}
	return out
}

// pickReplacement chooses the best node to move to, or "" when there is none.
//
// A node is eligible unless it was tried, failed its last delay test, or is already
// known to exit badly. Among the eligible, a node whose name promises the same region
// as the bad one comes first, then one already verified as fine, then the faster one.
func pickReplacement(cands []avoidCandidate, tried map[string]bool, origExpected string,
	cached func(string) (probe.ExitInfo, bool)) string {
	type ranked struct {
		avoidCandidate
		tier, verified int
	}
	var list []ranked
	for _, c := range cands {
		if tried[c.name] || c.failed {
			continue
		}
		r := ranked{avoidCandidate: c, tier: 1, verified: 1}
		if info, ok := cached(c.name); ok {
			if classifyExit(c.name, info).bad() {
				continue
			}
			r.verified = 0
		}
		if origExpected != "" && strings.EqualFold(probe.CountryFromName(c.name), origExpected) {
			r.tier = 0
		}
		list = append(list, r)
	}
	if len(list) == 0 {
		return ""
	}
	sort.SliceStable(list, func(i, j int) bool {
		x, y := list[i], list[j]
		if x.tier != y.tier {
			return x.tier < y.tier
		}
		if x.verified != y.verified {
			return x.verified < y.verified
		}
		if (x.delay > 0) != (y.delay > 0) {
			return x.delay > 0
		}
		if x.delay != y.delay {
			return x.delay < y.delay
		}
		return x.name < y.name
	})
	return list[0].name
}

// avoid moves a group off a bad node.
func (a *App) avoid(groupID, bad string, an exitAnomaly, req avoidanceReq) {
	g, ok := a.store.Shared().GroupByID(groupID)
	if !ok || g.Action != config.ActionProxy {
		return
	}
	giveUp := func(text string) {
		a.av.lock()
		a.av.exhausted[groupID] = bad
		a.av.mu.Unlock()
		if text != "" {
			a.noticeOnce("giveup\x00"+bad, text)
		}
	}
	if req.hops >= req.maxHops {
		giveUp(fmt.Sprintf("%s：%s %s，已连续自动避险 %d 次仍无可用节点，请手动选择", g.Name, bad, an.label(), req.maxHops))
		return
	}

	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	proxies, err := controller.GetAllProxies(ctx)
	if err != nil {
		return
	}

	tried := map[string]bool{bad: true}
	for name := range req.tried {
		tried[name] = true
	}
	pick := pickReplacement(a.groupCandidates(proxies, g), tried, req.origExpected, a.locator.Cached)
	if pick == "" {
		giveUp(fmt.Sprintf("%s：%s %s，当前组无可用替补节点", g.Name, bad, an.label()))
		return
	}
	if err := controller.SelectProxy(ctx, routes.OutboundSelector(groupID), pick); err != nil {
		a.opts.Log.Printf("avoid bad exit %s: select %s: %v", bad, pick, err)
		giveUp("")
		return
	}
	if g.Policy == config.PolicyFixed {
		if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
			if c.FixedNodes == nil {
				c.FixedNodes = map[string]string{}
			}
			c.FixedNodes[groupID] = pick
			return nil
		}); err != nil {
			a.opts.Log.Printf("avoid bad exit %s: pin %s: %v", bad, pick, err)
		}
	}
	a.broadcastSnapshot()
	a.noticeOnce("switch\x00"+bad+"\x00"+pick, fmt.Sprintf("%s：%s %s，已自动切换至 %s", g.Name, bad, an.label(), pick))

	if _, cached := a.locator.Cached(pick); !cached {
		a.attachProbe(groupID, pick, avoidanceReq{
			origExpected: req.origExpected,
			hops:         req.hops + 1,
			maxHops:      req.maxHops,
			tried:        tried,
		})
	}
}
