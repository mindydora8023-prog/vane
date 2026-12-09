package monitor

import (
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/platform"
)

func TestDecideUntaken(t *testing.T) {
	// Not taking over is a choice, not a fault: no alert, and the light says
	// exactly that.
	d := Decide(Input{TakeoverEnabled: false, EngineRunning: true})
	if d.Health != HealthUntaken {
		t.Fatalf("health: %q", d.Health)
	}
	if len(d.Alerts) != 0 {
		t.Fatalf("an untaken Vane must be quiet: %+v", d.Alerts)
	}
}

func TestDecideHealthy(t *testing.T) {
	d := Decide(Input{
		TakeoverEnabled: true, EngineRunning: true,
		SysProxyStatus: platform.EntryActive,
	})
	if d.Health != HealthOK {
		t.Fatalf("health: %q", d.Health)
	}
	if len(d.Alerts) != 0 {
		t.Fatalf("a healthy Vane must be quiet: %+v", d.Alerts)
	}
}

func TestDecideEngineDownIsError(t *testing.T) {
	d := Decide(Input{TakeoverEnabled: true, EngineRunning: false, EngineError: "exited"})
	if d.Health != HealthError {
		t.Fatalf("health: %q", d.Health)
	}
	if len(d.Alerts) != 1 || d.Alerts[0].Code != "engine_down" {
		t.Fatalf("alerts: %+v", d.Alerts)
	}
	if d.Alerts[0].Action != ActionRestartEngine {
		t.Fatalf("action: %q", d.Alerts[0].Action)
	}
	if d.Alerts[0].Severity != SeverityCritical {
		t.Fatalf("severity: %q", d.Alerts[0].Severity)
	}
}

func TestDecideTamperedProxyIsError(t *testing.T) {
	// The important case: the user believes traffic is proxied, and it is not.
	d := Decide(Input{
		TakeoverEnabled: true, EngineRunning: true,
		SysProxyStatus: platform.EntryTampered,
	})
	if d.Health != HealthError {
		t.Fatalf("health: %q", d.Health)
	}
	if d.Alerts[0].Code != "sysproxy_tampered" {
		t.Fatalf("alerts: %+v", d.Alerts)
	}
	if d.Alerts[0].Action != ActionRepairSysProxy {
		t.Fatalf("action: %q", d.Alerts[0].Action)
	}
}

func TestDecideUnreadableProxyIsDegraded(t *testing.T) {
	// Not knowing is different from knowing it is wrong.
	d := Decide(Input{
		TakeoverEnabled: true, EngineRunning: true,
		SysProxyStatus: platform.EntryError,
	})
	if d.Health != HealthDegraded {
		t.Fatalf("health: %q", d.Health)
	}
}

func TestDecideFailedGroupIsDegraded(t *testing.T) {
	d := Decide(Input{
		TakeoverEnabled: true, EngineRunning: true,
		SysProxyStatus: platform.EntryActive,
		FailedGroups:   []string{"ai"},
	})
	if d.Health != HealthDegraded {
		t.Fatalf("health: %q", d.Health)
	}
	if d.Alerts[0].GroupID != "ai" {
		t.Fatalf("the alert does not name the group: %+v", d.Alerts[0])
	}
	if d.Alerts[0].Action != ActionPickNode {
		t.Fatalf("action: %q", d.Alerts[0].Action)
	}
}

func TestDecideExpiringProviderIsInfo(t *testing.T) {
	d := Decide(Input{
		TakeoverEnabled: true, EngineRunning: true,
		SysProxyStatus: platform.EntryActive,
		ExpiringProviders: []string{"p1"},
	})
	if d.Health != HealthDegraded {
		t.Fatalf("health: %q", d.Health)
	}
	if d.Alerts[0].Severity != SeverityInfo {
		t.Fatalf("severity: %q", d.Alerts[0].Severity)
	}
}

func TestDecideCriticalOutranksEverything(t *testing.T) {
	d := Decide(Input{
		TakeoverEnabled: true, EngineRunning: true,
		SysProxyStatus:   platform.EntryTampered,
		FailedGroups:     []string{"ai", "dev"},
		ExpiringProviders: []string{"p1"},
	})
	if d.Health != HealthError {
		t.Fatalf("health: %q", d.Health)
	}
	// The important problem is first, and everything is still reported.
	if d.Alerts[0].Code != "sysproxy_tampered" {
		t.Fatalf("the critical alert is not first: %+v", d.Alerts)
	}
	if len(d.Alerts) != 4 {
		t.Fatalf("alerts lost: %d", len(d.Alerts))
	}
}

func TestWindowKeepsLastMinute(t *testing.T) {
	m := New()
	base := time.Unix(0, 0)
	for i := 0; i < 10; i++ {
		m.PushSample(base.Add(time.Duration(i)*time.Second), int64(i), int64(i*2))
	}
	got := m.Window()
	if len(got) != 10 {
		t.Fatalf("want 10 samples, got %d", len(got))
	}
	if got[0].UpBps != 0 || got[9].UpBps != 9 {
		t.Fatalf("samples out of order: %+v", got)
	}

	// Push past the window: the oldest must drop and order must hold.
	for i := 10; i < WindowSize+5; i++ {
		m.PushSample(base.Add(time.Duration(i)*time.Second), int64(i), 0)
	}
	got = m.Window()
	if len(got) != WindowSize {
		t.Fatalf("want %d samples, got %d", WindowSize, len(got))
	}
	if got[0].UpBps != 5 {
		t.Fatalf("oldest kept sample: want 5, got %d", got[0].UpBps)
	}
	if got[len(got)-1].UpBps != int64(WindowSize+4) {
		t.Fatalf("newest sample: got %d", got[len(got)-1].UpBps)
	}
	for i := 1; i < len(got); i++ {
		if got[i].TS <= got[i-1].TS {
			t.Fatalf("samples are not in time order at %d", i)
		}
	}
}

func TestWindowEmpty(t *testing.T) {
	if got := New().Window(); len(got) != 0 {
		t.Fatalf("want empty, got %d", len(got))
	}
}

func TestLogRingDropsOldest(t *testing.T) {
	m := New()
	base := time.Unix(0, 0)
	for i := 0; i < LogCap+20; i++ {
		m.PushLog(base, "info", "line")
	}
	got := m.Logs("")
	if len(got) != LogCap {
		t.Fatalf("want %d lines, got %d", LogCap, len(got))
	}
	// The ring must be full of real lines, not the empty slots.
	for _, entry := range got {
		if entry.Payload == "" {
			t.Fatal("an empty slot was returned as a log line")
		}
	}
}

func TestLogsFilterByLevel(t *testing.T) {
	m := New()
	base := time.Unix(0, 0)
	m.PushLog(base, "debug", "d")
	m.PushLog(base, "info", "i")
	m.PushLog(base, "warning", "w")
	m.PushLog(base, "error", "e")

	if got := m.Logs(""); len(got) != 4 {
		t.Fatalf("all levels: got %d", len(got))
	}
	if got := m.Logs("warning"); len(got) != 2 {
		t.Fatalf("warning and above: got %d", len(got))
	}
	if got := m.Logs("error"); len(got) != 1 {
		t.Fatalf("error only: got %d", len(got))
	}
	// mihomo sometimes says "warn" for "warning".
	m.PushLog(base, "warn", "w2")
	if got := m.Logs("warning"); len(got) != 3 {
		t.Fatalf("warn was not treated as warning: got %d", len(got))
	}
}

func TestLogsAreChronological(t *testing.T) {
	m := New()
	base := time.Unix(0, 0)
	for i := 0; i < 5; i++ {
		m.PushLog(base.Add(time.Duration(i)*time.Second), "info", string(rune('a'+i)))
	}
	got := m.Logs("")
	for i := 1; i < len(got); i++ {
		if got[i].TS < got[i-1].TS {
			t.Fatalf("logs are not chronological at %d", i)
		}
	}
}

func TestCounters(t *testing.T) {
	m := New()
	m.AddTraffic(100, 200)
	m.AddTraffic(50, 25)
	m.SetActive(3)

	c := m.Counters()
	if c.UpToday != 150 || c.DownToday != 225 {
		t.Fatalf("today: %+v", c)
	}
	if c.UpRun != 150 || c.DownRun != 225 {
		t.Fatalf("run: %+v", c)
	}
	if c.ActiveConns != 3 {
		t.Fatalf("conns: %d", c.ActiveConns)
	}

	m.ResetToday()
	c = m.Counters()
	if c.UpToday != 0 || c.DownToday != 0 {
		t.Fatalf("today was not reset: %+v", c)
	}
	// The per-run totals must survive a midnight reset.
	if c.UpRun != 150 {
		t.Fatalf("run total was cleared by a day reset: %+v", c)
	}

	m.ResetRun()
	if c := m.Counters(); c.UpRun != 0 {
		t.Fatalf("run was not reset: %+v", c)
	}
}

func TestMonitorIsSafeForConcurrentUse(t *testing.T) {
	// The tick loop writes while the API reads; -race is what really checks this.
	m := New()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			m.PushSample(time.Now(), int64(i), int64(i))
			m.PushLog(time.Now(), "info", "x")
			m.AddTraffic(1, 1)
		}
	}()
	for i := 0; i < 200; i++ {
		_ = m.Window()
		_ = m.Logs("")
		_ = m.Counters()
	}
	<-done
}

func TestTodayTrafficPersistence(t *testing.T) {
	path := t.TempDir() + "/traffic-stats.json"
	m := New()
	m.AddTraffic(1234, 5678)
	m.SaveToday(path, "2026-12-09")

	// Same day restores persisted counters.
	m2 := New()
	m2.LoadToday(path, "2026-12-09")
	c := m2.Counters()
	if c.UpToday != 1234 || c.DownToday != 5678 {
		t.Fatalf("restored counters = %+v, want Up=1234 Down=5678", c)
	}

	// Next day starts fresh from zero.
	m3 := New()
	m3.LoadToday(path, "2026-12-10")
	c3 := m3.Counters()
	if c3.UpToday != 0 || c3.DownToday != 0 {
		t.Fatalf("next-day counters should start at 0, got %+v", c3)
	}
}
