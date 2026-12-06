package app

// Download-bandwidth tests.
//
// They are separate from latency tests on purpose: a latency test costs a few hundred
// bytes, a bandwidth test downloads megabytes through a node. So it only ever runs when
// asked for, one node at a time, through one isolated probe listener - user traffic and
// the route selectors are never touched.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/probe"
	"github.com/vane-proxy/vane/core/routes"
)

// bandwidthProbeStatus is the running test, for the snapshot.
func (a *App) bandwidthProbeStatus() api.BandwidthProbeStatus {
	a.bwMu.Lock()
	defer a.bwMu.Unlock()
	return a.bwStatus
}

// fillBandwidth adds a node's cached measurement and whether it is being measured now.
func (a *App) fillBandwidth(node *api.NodeView) {
	if info, ok := a.bandwidthStore.Get(node.Name); ok {
		node.BandwidthBps = info.BytesPerSec
		node.BandwidthAt = info.TestedAt
		node.BandwidthError = info.Error
	}
	st := a.bandwidthProbeStatus()
	node.BandwidthProbing = st.Running && st.Current == node.Name
}

// bandwidthNodesFor lists the nodes worth testing in a group: those whose latency test
// did not fail or get refused. If that would leave nothing - the group was never tested -
// every node is tested, because "unknown" is not "bad".
func (a *App) bandwidthNodesFor(groupID string) []string {
	all := a.collectBatchProbeNodes(api.ExitBatchRequest{GroupID: groupID})
	a.mu.RLock()
	defer a.mu.RUnlock()
	var usable []string
	for _, name := range all {
		if r, ok := a.speedResults[groupID+"\x00"+name]; ok && r.Status != probe.StatusOK {
			continue
		}
		usable = append(usable, name)
	}
	if len(usable) == 0 {
		return all
	}
	return usable
}

// bandwidthMeasurer returns the function that measures one node, and a release function.
func (a *App) bandwidthMeasurer(ctx context.Context) (func(context.Context, string) (probe.BandwidthInfo, error), func(), error) {
	if a.bwProbeFn != nil {
		return a.bwProbeFn, func() {}, nil
	}
	a.mu.RLock()
	controller := a.controller
	engineErr := a.engineErr
	probePorts := append([]int(nil), a.probePorts...)
	probeSlots := a.probeSlots
	a.mu.RUnlock()
	if controller == nil || engineErr != "" || len(probePorts) == 0 || probeSlots == nil {
		return nil, nil, errors.New("app: 内核没有在运行，无法测带宽")
	}
	var slot int
	select {
	case slot = <-probeSlots:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	release := func() { probeSlots <- slot }
	addr := fmt.Sprintf("127.0.0.1:%d", probePorts[slot])
	measure := func(ctx context.Context, node string) (probe.BandwidthInfo, error) {
		if err := controller.SelectProxy(ctx, routes.ProbeSelectorName(slot), node); err != nil {
			return probe.BandwidthInfo{TestedAt: time.Now().UnixMilli(), Error: err.Error()}, err
		}
		return probe.MeasureBandwidth(ctx, addr, "", 0, 0)
	}
	return measure, release, nil
}

// ProbeBandwidth measures one node, or every usable node of one group, strictly one at a
// time. Each result is stored and broadcast as it arrives, so a UI shows progress without
// waiting for the whole run.
func (a *App) ProbeBandwidth(ctx context.Context, req api.BandwidthProbeRequest) (api.BandwidthProbeResult, error) {
	node := strings.TrimSpace(req.Node)
	group := strings.TrimSpace(req.GroupID)
	if (node == "") == (group == "") {
		return api.BandwidthProbeResult{}, errors.New("app: 需要且只能指定一个节点或一个路由组")
	}
	var nodes []string
	if node != "" {
		nodes = []string{node}
	} else {
		nodes = a.bandwidthNodesFor(group)
		if len(nodes) == 0 {
			return api.BandwidthProbeResult{}, errors.New("app: 这个路由组没有可测的节点")
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	a.bwMu.Lock()
	if a.bwStatus.Running {
		a.bwMu.Unlock()
		return api.BandwidthProbeResult{}, errors.New("app: 带宽测速正在进行中")
	}
	a.bwStatus = api.BandwidthProbeStatus{Running: true, GroupID: group, Total: len(nodes)}
	a.bwCancel = cancel
	a.bwMu.Unlock()
	defer func() {
		a.bwMu.Lock()
		a.bwStatus = api.BandwidthProbeStatus{}
		a.bwCancel = nil
		a.bwMu.Unlock()
		a.broadcastSnapshot()
	}()

	measure, release, err := a.bandwidthMeasurer(runCtx)
	if err != nil {
		return api.BandwidthProbeResult{}, err
	}
	defer release()

	out := api.BandwidthProbeResult{Results: []api.BandwidthProbeItem{}}
	for _, name := range nodes {
		if runCtx.Err() != nil {
			out.Cancelled = true
			break
		}
		a.bwMu.Lock()
		a.bwStatus.Current = name
		a.bwMu.Unlock()
		a.broadcastSnapshot()

		info, err := measure(runCtx, name)
		if runCtx.Err() != nil {
			// Whatever the interrupted download reported is not a measurement.
			out.Cancelled = true
			break
		}
		if err != nil {
			out.Failed++
			if info.Error == "" {
				info.Error = err.Error()
			}
			if info.TestedAt == 0 {
				info.TestedAt = time.Now().UnixMilli()
			}
		}
		a.bandwidthStore.Set(name, info)
		out.Results = append(out.Results, api.BandwidthProbeItem{
			Node: name, BytesPerSec: info.BytesPerSec, Bytes: info.Bytes,
			DurationMs: info.DurationMs, TestedAt: info.TestedAt, Error: info.Error,
		})
		a.bwMu.Lock()
		a.bwStatus.Completed++
		a.bwMu.Unlock()
		a.broadcastSnapshot()
	}
	return out, nil
}

// CancelBandwidthProbe stops a running test; the in-flight download is abandoned.
func (a *App) CancelBandwidthProbe() {
	a.bwMu.Lock()
	cancel := a.bwCancel
	a.bwMu.Unlock()
	if cancel != nil {
		cancel()
	}
}
