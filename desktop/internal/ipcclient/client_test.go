package ipcclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"runtime"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

func TestClientSubscribeAndRPCs(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe test")
	}

	pipeName := fmt.Sprintf(`\\.\pipe\vane-desktop-test-%d`, time.Now().UnixNano())
	ln, err := ListenLocalTestPipe(pipeName)
	if err != nil {
		t.Fatalf("ListenLocalTestPipe: %v", err)
	}
	defer ln.Close()

	baseSnap := SnapshotView{
		Version:       "2.0.0-alpha.1",
		Platform:      "windows",
		Dev:           true,
		NoSystemProxy: true,
		Running:       true,
		MainOutbound:  "proxy",
		Local:         config.DefaultLocalConfig(17891),
		Providers: []ProviderView{
			{
				ID:        "main",
				Name:      "主力专线",
				Badge:     "主力",
				URL:       "https://sub1.example.com/api/v1/client/subscribe?token=topsecret999",
				Enabled:   true,
				NodeCount: 24,
				LastError: "fetch https://sub1.example.com/api?token=topsecret999 timeout",
			},
		},
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleMockConn(conn, baseSnap)
		}
	}()

	client := NewClient(pipeName)
	client.SetDialTimeout(2 * time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	first := <-events
	if first.Type != EventSnapshot || first.Snapshot == nil {
		t.Fatalf("expected initial snapshot event, got %+v", first)
	}
	if got := first.Snapshot.Providers[0].RedactedURL; got != "https://sub1.example.com" {
		t.Fatalf("RedactedURL = %q, want https://sub1.example.com", got)
	}
	if bytes.Contains([]byte(first.Snapshot.Providers[0].LastError), []byte("topsecret999")) {
		t.Fatalf("LastError leaked secret token: %q", first.Snapshot.Providers[0].LastError)
	}

	tickEv := <-events
	if tickEv.Type != EventTick || tickEv.Tick == nil || tickEv.Tick.DownBps != 204800 {
		t.Fatalf("unexpected tick event: %+v", tickEv)
	}

	// Verify normal RPC round-trip.
	snap, err := client.SetMode(ctx, config.ModeGlobal)
	if err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if snap.Local.Mode != config.ModeGlobal {
		t.Fatalf("mode = %q, want global", snap.Local.Mode)
	}

	// Verify OutboundGroup CRUD RPCs and GroupView Mode/ConfiguredNodes fields.
	upSnap, err := client.UpsertOutboundGroup(ctx, config.OutboundGroupConfig{
		ID:    "ai",
		Name:  "AI 服务",
		Type:  config.OutboundTypeAuto,
		Mode:  config.OutboundModeInclude,
		Nodes: []string{"main:US-01"},
	})
	if err != nil {
		t.Fatalf("UpsertOutboundGroup: %v", err)
	}
	if len(upSnap.Groups) != 1 || upSnap.Groups[0].ID != "ai" || upSnap.Groups[0].Mode != "include" || len(upSnap.Groups[0].ConfiguredNodes) != 1 {
		t.Fatalf("unexpected groups after UpsertOutboundGroup: %+v", upSnap.Groups)
	}
	rmSnap, err := client.RemoveOutboundGroup(ctx, "ai")
	if err != nil || len(rmSnap.Groups) != 0 {
		t.Fatalf("RemoveOutboundGroup: groups=%+v err=%v", rmSnap.Groups, err)
	}

	// Verify InspectRoute and UpdateRouteRules RPCs.
	inspected, err := client.InspectRoute(ctx, 0, "claude.ai", 50)
	if err != nil {
		t.Fatalf("InspectRoute: %v", err)
	}
	if inspected.Index != 0 || inspected.Probe == nil || inspected.Probe.Status != "matched" || len(inspected.BuiltinItems) != 1 {
		t.Fatalf("unexpected RouteInspectView: %+v", inspected)
	}
	updRouteSnap, err := client.UpdateRouteRules(ctx, 0, []string{"ruleset:ai", "suffix:claude.ai"}, []string{"domain:api.example.com"})
	if err != nil {
		t.Fatalf("UpdateRouteRules: %v", err)
	}
	if len(updRouteSnap.Routes) != 1 || len(updRouteSnap.Routes[0].Exclude) != 1 || updRouteSnap.Routes[0].Exclude[0] != "domain:api.example.com" {
		t.Fatalf("unexpected routes after UpdateRouteRules: %+v", updRouteSnap.Routes)
	}

	// Verify ConflictError decoding in RunSync.
	outcome, err := client.RunSync(ctx, "sync", false)
	if err != nil {
		t.Fatalf("RunSync conflict returned unexpected hard error: %v", err)
	}
	if outcome.Conflict == nil || outcome.Conflict.RemoteDevice != "xiaomi-18-fold" {
		t.Fatalf("expected structured ConflictError, got %+v", outcome)
	}
}

func TestClientDaemonUnavailable(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe test")
	}
	client := NewClient(fmt.Sprintf(`\\.\pipe\vane-missing-%d`, time.Now().UnixNano()))
	client.SetDialTimeout(300 * time.Millisecond)

	_, err := client.Snapshot(context.Background())
	if !errors.Is(err, ErrDaemonUnavailable) {
		t.Fatalf("expected ErrDaemonUnavailable, got %v", err)
	}
}

func handleMockConn(conn net.Conn, snap SnapshotView) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	writeJSON := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		_, err = conn.Write(b)
		return err
	}

	for scanner.Scan() {
		var req Request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			return
		}
		switch req.Method {
		case MethodSubscribe:
			s := snap
			_ = writeJSON(StreamEvent{
				Type:      EventSnapshot,
				Timestamp: time.Now().Unix(),
				Snapshot:  &s,
			})
			_ = writeJSON(StreamEvent{
				Type:      EventTick,
				Timestamp: time.Now().Unix(),
				Tick: &TickView{
					Running:     true,
					UpBps:       10240,
					DownBps:     204800,
					ActiveConns: 5,
				},
			})
			time.Sleep(200 * time.Millisecond)
			return
		case MethodModeSet:
			var p struct {
				Mode string `json:"mode"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s := snap
			s.Local.Mode = p.Mode
			res, _ := json.Marshal(s)
			_ = writeJSON(Response{ID: req.ID, OK: true, Result: res})
		case MethodOutboundUpsert:
			var g config.OutboundGroupConfig
			_ = json.Unmarshal(req.Params, &g)
			s := snap
			s.Groups = []GroupView{{
				ID:              g.ID,
				Name:            g.Name,
				Type:            "urltest",
				Mode:            g.Mode,
				ConfiguredNodes: g.Nodes,
				Members:         g.Nodes,
			}}
			res, _ := json.Marshal(s)
			_ = writeJSON(Response{ID: req.ID, OK: true, Result: res})
		case MethodOutboundRemove:
			s := snap
			s.Groups = nil
			res, _ := json.Marshal(s)
			_ = writeJSON(Response{ID: req.ID, OK: true, Result: res})
		case MethodRouteInspect:
			var p struct {
				Index int    `json:"index"`
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			_ = json.Unmarshal(req.Params, &p)
			res, _ := json.Marshal(RouteInspectView{
				Index:         p.Index,
				Match:         []string{"ruleset:ai"},
				BaseRulesets:  []string{"ai"},
				BuiltinTotal:  120,
				FilteredTotal: 1,
				Query:         p.Query,
				Sources:       []RulesetSourceSummary{{Name: "geosite-anthropic.srs", Count: 12}},
				Probe: &RouteProbeVerdict{
					Status:         "matched",
					MatchedToken:   "suffix:claude.ai",
					SuggestedToken: "domain:claude.ai",
				},
				BuiltinItems: []BuiltinRuleItem{{Token: "suffix:claude.ai", Source: "geosite-anthropic.srs"}},
			})
			_ = writeJSON(Response{ID: req.ID, OK: true, Result: res})
		case MethodRouteUpdateRules:
			var p struct {
				Index   int      `json:"index"`
				Match   []string `json:"match"`
				Exclude []string `json:"exclude"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s := snap
			s.Routes = []RouteView{{
				Index:            p.Index,
				Match:            config.MatchList(p.Match),
				Exclude:          p.Exclude,
				ConfiguredTarget: "proxy",
				EffectiveTarget:  "proxy",
				Action:           "route",
			}}
			res, _ := json.Marshal(s)
			_ = writeJSON(Response{ID: req.ID, OK: true, Result: res})
		case MethodSyncRun:
			_ = writeJSON(Response{
				ID:    req.ID,
				OK:    false,
				Error: "sync conflict",
				Conflict: &sync.ConflictError{
					RemoteDevice:    "xiaomi-18-fold",
					RemoteUpdatedAt: 1760000000,
					LocalSHA256:     "aaaa111122223333",
					RemoteSHA256:    "bbbb444455556666",
				},
			})
		default:
			res, _ := json.Marshal(snap)
			_ = writeJSON(Response{ID: req.ID, OK: true, Result: res})
		}
	}
}
