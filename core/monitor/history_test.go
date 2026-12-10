package monitor

import (
	"fmt"
	"testing"
	"time"
)

func TestParseMihomoConnLog(t *testing.T) {
	rec, ok := ParseMihomoConnLog("[TCP] 127.0.0.1:54321 --> api.openai.com:443 match DomainSuffix(openai.com) using vane-ai[vane-ai-auto[JP-01]]")
	if !ok {
		t.Fatal("expected match log line to parse")
	}
	if rec.Network != "tcp" || rec.SourceIP != "127.0.0.1" || rec.Host != "api.openai.com" || rec.DestPort != "443" {
		t.Fatalf("unexpected endpoint fields: %+v", rec)
	}
	if rec.Rule != "DomainSuffix" || rec.RulePayload != "openai.com" {
		t.Fatalf("unexpected rule: %+v", rec)
	}
	if rec.RouteGroup != "ai" {
		t.Fatalf("want routeGroup ai, got %q (chains=%v)", rec.RouteGroup, rec.Chains)
	}
	if len(rec.Chains) != 3 || rec.Chains[0] != "JP-01" || rec.Chains[2] != "vane-ai" {
		t.Fatalf("unexpected chains: %v", rec.Chains)
	}

	// Unmatched rule
	rec2, ok := ParseMihomoConnLog("[UDP] 198.18.0.1:1000 --> 8.8.8.8:53 doesn't match any rule using DIRECT")
	if !ok {
		t.Fatal("expected doesn't match line to parse")
	}
	if rec2.DestIP != "8.8.8.8" || rec2.Host != "" || rec2.Rule != "Match" || len(rec2.Chains) != 1 || rec2.Chains[0] != "DIRECT" {
		t.Fatalf("unexpected no-match record: %+v", rec2)
	}

	// Dial error (legacy suffix format)
	rec3, ok := ParseMihomoConnLog("[TCP] 127.0.0.1:54321 --> claude.ai:443 dial vane-ai[US-01] error: i/o timeout")
	if !ok {
		t.Fatal("expected dial error line to parse")
	}
	if rec3.Error != "i/o timeout" || rec3.RouteGroup != "ai" || rec3.Host != "claude.ai" {
		t.Fatalf("unexpected dial error record: %+v", rec3)
	}

	// Dial error (mihomo v1.18+ prefix format with process and match rule)
	rec4, ok := ParseMihomoConnLog("[TCP] dial vane-dev (match RuleSet/geosite-google) 127.0.0.1:51779(chrome.exe) --> www.google.com:443 error: gcp.example.com:443 connect error: context deadline exceeded")
	if !ok {
		t.Fatal("expected mihomo v1.18+ dial error line to parse")
	}
	if rec4.RouteGroup != "dev" || rec4.Host != "www.google.com" || rec4.DestPort != "443" || rec4.Process != "chrome.exe" || rec4.Rule != "RuleSet" || rec4.RulePayload != "geosite-google" || rec4.Error != "gcp.example.com:443 connect error: context deadline exceeded" {
		t.Fatalf("unexpected v1.18+ dial error record: %+v", rec4)
	}
}

func TestSyncLiveAndCloseCalculatesDurationAndDedupesLog(t *testing.T) {
	m := New()
	t0 := time.UnixMilli(1_000_000)

	// Log line arrives first for short or live connection.
	logRec, ok := ParseMihomoConnLog("[TCP] 127.0.0.1:5000 --> github.com:443 match RuleSet(geosite-github) using vane-dev[SG-01]")
	if !ok {
		t.Fatal("parse failed")
	}
	m.RecordLogConnection(t0, logRec)

	// Live poll 200ms later sees the same connection with traffic and process name; should absorb log record.
	t1 := t0.Add(200 * time.Millisecond)
	m.SyncLiveConnections(t1, []ConnRecord{{
		ID:       "conn-1",
		Started:  t0.UnixMilli(),
		Upload:   512,
		Download: 4096,
		Chains:   []string{"SG-01", "vane-dev"},
		Rule:     "RuleSet",
		Network:  "tcp",
		Host:     "github.com",
		DestPort: "443",
		Process:  "git.exe",
	}})

	hist := m.ConnHistory(0)
	if len(hist) != 1 {
		t.Fatalf("expected deduplicated history length 1, got %d: %+v", len(hist), hist)
	}
	if !hist[0].Active || hist[0].Source != "live" || hist[0].Process != "git.exe" {
		t.Fatalf("unexpected active merged record: %+v", hist[0])
	}

	// Probe internal traffic is ignored.
	m.RecordLogConnection(t1, ConnRecord{
		Network: "tcp",
		Host:    "www.cloudflare.com",
		Chains:  []string{"HK-01", "vane-probe-sel-0"},
	})
	if len(m.ConnHistory(0)) != 1 {
		t.Fatal("expected probe traffic to be filtered out")
	}

	// Live poll 1.5s later sees conn-1 gone -> marked closed with durationMs=1500.
	t2 := t0.Add(1500 * time.Millisecond)
	m.SyncLiveConnections(t2, nil)

	hist = m.ConnHistory(0)
	if len(hist) != 1 || hist[0].Active || hist[0].ClosedAt != t2.UnixMilli() || hist[0].DurationMs != 1500 {
		t.Fatalf("expected closed record with 1500ms duration, got %+v", hist)
	}

	m.ClearConnHistory()
	if len(m.ConnHistory(0)) != 0 {
		t.Fatal("expected empty history after ClearConnHistory")
	}
}

func TestConnHistoryCapsAt500(t *testing.T) {
	m := New()
	base := time.UnixMilli(2_000_000)
	for i := 0; i < ConnHistoryCap+25; i++ {
		m.RecordLogConnection(base.Add(time.Duration(i)*time.Second), ConnRecord{
			Network:  "tcp",
			Host:     fmt.Sprintf("host-%d.example.com", i),
			DestPort: "443",
			Chains:   []string{"DIRECT"},
		})
	}
	hist := m.ConnHistory(0)
	if len(hist) != ConnHistoryCap {
		t.Fatalf("want %d entries, got %d", ConnHistoryCap, len(hist))
	}
	if hist[0].Host != fmt.Sprintf("host-%d.example.com", ConnHistoryCap+24) {
		t.Fatalf("expected newest entry first, got %s", hist[0].Host)
	}
}
