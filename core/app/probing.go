// Native group speed probing, exit IP/colo detection, and probe result caching.
package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/routes"
)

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
