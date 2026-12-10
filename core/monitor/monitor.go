// Package monitor holds the numbers the first screen shows: throughput over the
// last minute, today's totals, the live connections, and the one status light.
//
// The status light is measured, not assumed. Vane never reports "normal" because
// a switch is on; it reports it because the engine answers, the entry actually
// carries traffic, and the routes' nodes are reachable. That distinction is the
// whole point of the light: a client that says "connected" while nothing works
// is worse than one that says nothing.
package monitor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vane-proxy/vane/core/platform"
)

// Health is the one status light.
type Health string

const (
	// HealthUntaken means the user turned takeover off. Traffic may still be
	// flowing through the local port, which is why the throughput and connection
	// views keep working in this state.
	HealthUntaken Health = "untaken"
	// HealthOK means an entry is carrying traffic and the engine is answering.
	HealthOK Health = "ok"
	// HealthDegraded means it works but something is wrong: a route's nodes are
	// failing, the entry was changed by another program, a provider is expiring.
	HealthDegraded Health = "degraded"
	// HealthError means traffic cannot go where the user expects.
	HealthError Health = "error"
)

// Severity orders alerts.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// AlertAction is what the user can do about an alert. It is a code the UI maps to
// a button, not a sentence: the UI owns the wording.
type AlertAction string

const (
	// ActionNone means there is nothing to press.
	ActionNone AlertAction = ""
	// ActionRepairSysProxy re-points the system proxy at Vane.
	ActionRepairSysProxy AlertAction = "repair_sysproxy"
	// ActionRestartEngine restarts the engine, for a core that is not answering.
	ActionRestartEngine AlertAction = "restart_engine"
	// ActionOpenProviders opens the provider list, for an expiring subscription.
	ActionOpenProviders AlertAction = "open_providers"
	// ActionPickNode opens a route's node list, for a route whose nodes all fail.
	ActionPickNode AlertAction = "pick_node"
)

// Alert is one thing worth telling the user. Alerts appear only when there is
// something to say; a healthy Vane shows none.
type Alert struct {
	// Code is a stable identifier, so the UI can word it and tests can assert on
	// it without matching prose.
	Code     string      `json:"code"`
	Severity Severity    `json:"severity"`
	Message  string      `json:"message"`
	Action   AlertAction `json:"action"`
	// GroupID is set when the alert is about one route group.
	GroupID string `json:"groupId,omitempty"`
}

// Sample is one second of throughput.
type Sample struct {
	// TS is the sample time, in Unix milliseconds, so the chart does not depend on
	// the reader's clock agreeing with the writer's.
	TS      int64 `json:"ts"`
	UpBps   int64 `json:"upBps"`
	DownBps int64 `json:"downBps"`
}

// WindowSize is how many seconds the throughput chart holds: one minute at one
// sample a second, which is what fits the first screen without scrolling.
const WindowSize = 60

// LogCap is how many log lines are kept in memory. Enough to explain a failure,
// few enough that a chatty engine cannot grow the core without bound.
const LogCap = 500

// LogEntry is one engine log line.
type LogEntry struct {
	TS      int64  `json:"ts"`
	Level   string `json:"level"`
	Payload string `json:"payload"`
}

// Counters are today's and this run's totals.
type Counters struct {
	// UpToday and DownToday reset at local midnight.
	UpToday   int64 `json:"upToday"`
	DownToday int64 `json:"downToday"`
	// UpRun and DownRun are since the engine started.
	UpRun   int64 `json:"upRun"`
	DownRun int64 `json:"downRun"`
	// ActiveConns is the live connection count.
	ActiveConns int `json:"activeConns"`
}

// Input is everything the status decision needs. It is a plain struct rather
// than a set of accessors so the decision can be tested exhaustively without a
// running engine.
type Input struct {
	// TakeoverEnabled is whether the user asked Vane to intercept traffic.
	TakeoverEnabled bool
	// EngineRunning is whether the engine answers its controller.
	EngineRunning bool
	// EngineError is why it does not, when known.
	EngineError string
	// SysProxyStatus is what the machine's proxy setting actually is.
	SysProxyStatus platform.EntryStatus
	// FailedGroups are route groups whose nodes are all failing.
	FailedGroups []string
	// ExpiringProviders are providers close to their expiry or quota.
	ExpiringProviders []string
}

// Decision is the status light and the alerts behind it.
type Decision struct {
	Health Health  `json:"health"`
	Alerts []Alert `json:"alerts"`
}

// Decide turns measurements into a status and its alerts.
//
// The order is deliberate: a broken engine outranks a changed proxy, which
// outranks a route with no working node, which outranks a subscription expiring.
// Only the most important problem is stated first, because a list of five alarms
// is a list nobody reads.
func Decide(in Input) Decision {
	var alerts []Alert

	if !in.TakeoverEnabled {
		// Not taking over is not a fault. Traffic may still be reaching Vane
		// through its port, so no alert is raised for it.
		return Decision{Health: HealthUntaken}
	}

	if !in.EngineRunning {
		msg := "内核没有在运行，接管无法生效。"
		if in.EngineError != "" {
			msg = "内核没有在运行：" + in.EngineError
		}
		return Decision{
			Health: HealthError,
			Alerts: []Alert{{
				Code: "engine_down", Severity: SeverityCritical,
				Message: msg, Action: ActionRestartEngine,
			}},
		}
	}

	if in.SysProxyStatus == platform.EntryTampered {
		alerts = append(alerts, Alert{
			Code: "sysproxy_tampered", Severity: SeverityCritical,
			Message: "系统代理被其他程序改掉了，流量没有经过 Vane。",
			Action:  ActionRepairSysProxy,
		})
	}
	if in.SysProxyStatus == platform.EntryError {
		alerts = append(alerts, Alert{
			Code: "sysproxy_error", Severity: SeverityWarning,
			Message: "读不到系统代理设置，无法确认流量是否经过 Vane。",
			Action:  ActionRepairSysProxy,
		})
	}

	for _, group := range in.FailedGroups {
		alerts = append(alerts, Alert{
			Code: "group_no_node", Severity: SeverityWarning,
			Message: "这条路由上的节点都不可用。", Action: ActionPickNode, GroupID: group,
		})
	}

	for _, name := range in.ExpiringProviders {
		msg := "有订阅即将到期或流量将尽。"
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			msg = fmt.Sprintf("订阅「%s」即将到期或流量不足。", trimmed)
		}
		alerts = append(alerts, Alert{
			Code: "provider_expiring", Severity: SeverityInfo,
			Message: msg, Action: ActionOpenProviders,
		})
	}

	switch {
	case hasSeverity(alerts, SeverityCritical):
		// Traffic is not going where the user thinks it is.
		return Decision{Health: HealthError, Alerts: alerts}
	case len(alerts) > 0:
		return Decision{Health: HealthDegraded, Alerts: alerts}
	}
	return Decision{Health: HealthOK}
}

func hasSeverity(alerts []Alert, want Severity) bool {
	for _, a := range alerts {
		if a.Severity == want {
			return true
		}
	}
	return false
}

// Monitor holds the rolling figures. It is safe for concurrent use: the tick loop
// writes while the API reads.
type Monitor struct {
	mu sync.Mutex
	// window is a ring of the last WindowSize samples, oldest first.
	window  []Sample
	next    int
	filled  bool
	logs     []LogEntry
	logNext  int
	counters Counters
	history  connHistory
}

// New returns an empty monitor.
func New() *Monitor {
	return &Monitor{
		window: make([]Sample, WindowSize),
		logs:   make([]LogEntry, LogCap),
	}
}

// PushSample records one second of throughput.
func (m *Monitor) PushSample(now time.Time, upBps, downBps int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.window[m.next] = Sample{TS: now.UnixMilli(), UpBps: upBps, DownBps: downBps}
	m.next = (m.next + 1) % WindowSize
	if m.next == 0 {
		m.filled = true
	}
}

// Window returns the samples in chronological order.
func (m *Monitor) Window() []Sample {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.filled {
		out := make([]Sample, m.next)
		copy(out, m.window[:m.next])
		return out
	}
	out := make([]Sample, 0, WindowSize)
	out = append(out, m.window[m.next:]...)
	out = append(out, m.window[:m.next]...)
	return out
}

// PushLog records one log line, dropping the oldest when full.
func (m *Monitor) PushLog(now time.Time, level, payload string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.logs[m.logNext] = LogEntry{TS: now.UnixMilli(), Level: level, Payload: payload}
	m.logNext = (m.logNext + 1) % LogCap
}

// ClearLogs drops all retained log lines.
func (m *Monitor) ClearLogs() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.logs)
	m.logNext = 0
}

// Logs returns the kept log lines, oldest first, at or above the given level.
// An empty level returns everything.
func (m *Monitor) Logs(level string) []LogEntry {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]LogEntry, 0, LogCap)
	for i := 0; i < LogCap; i++ {
		entry := m.logs[(m.logNext+i)%LogCap]
		if entry.Payload == "" {
			continue
		}
		if level != "" && !LevelAtLeast(entry.Level, level) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// levelRank orders log levels, so "at least warning" is answerable.
var levelRank = map[string]int{"debug": 0, "info": 1, "warning": 2, "error": 3, "silent": 99}

// LevelAtLeast reports whether level is at least as severe as minimum.
func LevelAtLeast(level, minimum string) bool {
	return levelAtLeast(level, minimum)
}

func levelAtLeast(level, minimum string) bool {
	minNorm := normalizeLevel(minimum)
	if minNorm == "silent" {
		return false
	}
	have, ok := levelRank[normalizeLevel(level)]
	if !ok {
		return true
	}
	want, ok := levelRank[minNorm]
	if !ok {
		return true
	}
	return have >= want
}

func normalizeLevel(level string) string {
	level = strings.ToLower(strings.TrimSpace(level))
	// mihomo spells it "warning"; some sources say "warn".
	if level == "warn" {
		return "warning"
	}
	return level
}

// AddTraffic adds one interval's bytes to the totals.
func (m *Monitor) AddTraffic(up, down int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counters.UpToday += up
	m.counters.DownToday += down
	m.counters.UpRun += up
	m.counters.DownRun += down
}

// SetActive resets the connection count.
func (m *Monitor) SetActive(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counters.ActiveConns = n
}

// Counters returns the current totals.
func (m *Monitor) Counters() Counters {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.counters
}

// ResetToday clears today's totals, which the tick loop does at local midnight.
func (m *Monitor) ResetToday() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counters.UpToday = 0
	m.counters.DownToday = 0
}

// ResetRun clears the per-run totals when the engine restarts.
func (m *Monitor) ResetRun() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counters.UpRun = 0
	m.counters.DownRun = 0
}

type persistedTraffic struct {
	Day       string `json:"day"`
	UpToday   int64  `json:"upToday"`
	DownToday int64  `json:"downToday"`
}

// LoadToday restores today's cumulative counters if the saved file matches todayKey ("2006-01-02").
func (m *Monitor) LoadToday(path, todayKey string) {
	if path == "" || todayKey == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved persistedTraffic
	if err := json.Unmarshal(b, &saved); err != nil || saved.Day != todayKey {
		return
	}
	if saved.UpToday < 0 {
		saved.UpToday = 0
	}
	if saved.DownToday < 0 {
		saved.DownToday = 0
	}
	m.mu.Lock()
	m.counters.UpToday = saved.UpToday
	m.counters.DownToday = saved.DownToday
	m.mu.Unlock()
}

// SaveToday atomically persists today's cumulative counters so restarts keep today's ledger.
func (m *Monitor) SaveToday(path, todayKey string) {
	if path == "" || todayKey == "" {
		return
	}
	m.mu.Lock()
	saved := persistedTraffic{
		Day:       todayKey,
		UpToday:   m.counters.UpToday,
		DownToday: m.counters.DownToday,
	}
	m.mu.Unlock()
	b, err := json.Marshal(saved)
	if err != nil {
		return
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".traffic-stats-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
	}
}
