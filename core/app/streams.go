// Long-lived mihomo log/traffic streams, runtime dial-failure detection, and probe port allocation.
package app

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/monitor"
)

func (a *App) trafficStatsPath() string {
	return filepath.Join(a.opts.DataDir, "traffic-stats.json")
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
