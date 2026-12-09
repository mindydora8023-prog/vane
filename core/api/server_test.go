package api

// The server's tests drive the HTTP surface through a fake app, so they check the
// contract the UI will actually use: status codes, shapes, the bearer token, and
// the WebSocket's first two frames.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/monitor"
)

// fakeApp satisfies App with in-memory state.
type fakeApp struct {
	store  *config.Store
	snap   *Snapshot
	events chan Event
	// mu guards calls: the shutdown handler runs in its own goroutine after the
	// reply is sent, so a test that polls calls while the handler writes them is a
	// genuine race, not a test artefact.
	mu    sync.Mutex
	calls []string
	// lockWarning is what SetLock returns, for the boundary test.
	lockWarning string

	// Phase 2A answers and failures, one field per endpoint.
	probeSpeedErr    error
	probeExitErr     error
	refreshDevNetErr error
	appRuleErr       error
	loopbackErr      error
	loopbackAdded    int
	devnet           DevNetView
	service          ServiceStatusView

	// Phase 5C: the built-in Tailscale client.
	tailnet tailnetState

	// Phase 2B answers and failures.
	syncConfig  SyncConfigView
	syncErr     error
	syncPulled  bool
	syncPreview SyncRestorePreview
	mcpActiveUI bool
	mcpErr      error
	mcpCallErr  error
}

// record appends one call.
func (f *fakeApp) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

// --- Phase 2A methods --------------------------------------------------------
//
// The fake records each one and answers with in-memory state, so the server's tests can
// check the HTTP surface without an engine, a pipe or a firewall.

func (f *fakeApp) ProbeSpeed(_ context.Context, groupID string) error {
	f.record("ProbeSpeed:" + groupID)
	return f.probeSpeedErr
}

func (f *fakeApp) ProbeExit(_ context.Context, node string) (ExitProbeResult, error) {
	f.record("ProbeExit:" + node)
	if f.probeExitErr != nil {
		return ExitProbeResult{Node: node, Country: "HK", Source: "name"}, f.probeExitErr
	}
	return ExitProbeResult{Node: node, Country: "DE", Colo: "FRA", IP: "198.51.100.7", Source: "probe", At: 1}, nil
}

func (f *fakeApp) ProbeExitBatch(_ context.Context, req ExitBatchRequest) (ExitBatchResult, error) {
	f.record("ProbeExitBatch:" + req.GroupID)
	return ExitBatchResult{
		Results: []ExitProbeResult{
			{Node: "HK-01", Country: "HK", Colo: "HKG", IP: "198.51.100.1", Source: "probe", At: 1},
		},
	}, nil
}

func (f *fakeApp) DevNetView() DevNetView {
	f.record("DevNetView")
	return f.devnet
}

func (f *fakeApp) RefreshDevNet(_ context.Context) (DevNetView, error) {
	f.record("RefreshDevNet")
	return f.devnet, f.refreshDevNetErr
}

func (f *fakeApp) AddAppRule(groupID, process string) error {
	f.record("AddAppRule:" + groupID + ":" + process)
	return f.appRuleErr
}

func (f *fakeApp) DeleteAppRule(process string) error {
	f.record("DeleteAppRule:" + process)
	return f.appRuleErr
}

func (f *fakeApp) ExemptUWPLoopback() (int, error) {
	f.record("ExemptUWPLoopback")
	return f.loopbackAdded, f.loopbackErr
}

func (f *fakeApp) ServiceStatus() ServiceStatusView {
	f.record("ServiceStatus")
	return f.service
}

// --- route filters -----------------------------------------------------------

func (f *fakeApp) PreviewRouteFilter(req RouteFilterPreviewRequest) RouteFilterPreview {
	f.record("PreviewRouteFilter:" + req.GroupID)
	return RouteFilterPreview{Total: 3, Matched: 2, Sample: []string{"HK-01", "JP-01"}, Known: true}
}

func (f *fakeApp) SetRouteFilters(groupID string, req RouteFilterRequest) error {
	f.record("SetRouteFilters:" + groupID)
	return nil
}

// --- Phase 2B methods --------------------------------------------------------

func (f *fakeApp) SyncConfigView() SyncConfigView {
	f.record("SyncConfigView")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.syncConfig
}

func (f *fakeApp) UpdateSyncConfig(req SyncConfigRequest) (SyncConfigView, error) {
	f.record("UpdateSyncConfig:" + req.URL)
	if f.syncErr != nil {
		return SyncConfigView{}, f.syncErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.syncConfig.Configured = req.URL != ""
	f.syncConfig.URL = req.URL
	f.syncConfig.HasPassphrase = req.Passphrase != "" || f.syncConfig.HasPassphrase
	return f.syncConfig, nil
}

func (f *fakeApp) ClearSyncConfig() error {
	f.record("ClearSyncConfig")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.syncConfig = SyncConfigView{}
	return f.syncErr
}

func (f *fakeApp) TestSync(_ context.Context, _ *SyncConfigRequest) error {
	f.record("TestSync")
	return f.syncErr
}

func (f *fakeApp) SyncNow(_ context.Context) (bool, error) {
	f.record("SyncNow")
	return f.syncPulled, f.syncErr
}

func (f *fakeApp) ResolveSync(_ context.Context, choice string) (bool, error) {
	f.record("ResolveSync:" + choice)
	return f.syncPulled, f.syncErr
}

func (f *fakeApp) UndoSync(_ context.Context) error {
	f.record("UndoSync")
	return f.syncErr
}

func (f *fakeApp) BackupSync(_ context.Context) error {
	f.record("BackupSync")
	return f.syncErr
}

func (f *fakeApp) PreviewRestoreSync(_ context.Context) (SyncRestorePreview, error) {
	f.record("PreviewRestoreSync")
	return f.syncPreview, f.syncErr
}

func (f *fakeApp) RestoreSync(_ context.Context, mode string) (bool, error) {
	f.record("RestoreSync:" + mode)
	return f.syncPulled, f.syncErr
}

func (f *fakeApp) MCPPolicyView() MCPPolicyView {
	f.record("MCPPolicyView")
	return MCPPolicyView{Tools: []MCPToolPolicyView{}, ActiveUI: f.mcpActiveUI}
}

func (f *fakeApp) UpdateMCPPolicy(tool, policy string) error {
	f.record("UpdateMCPPolicy:" + tool + ":" + policy)
	return f.mcpErr
}

func (f *fakeApp) DecideMCPApproval(id string, approve bool) error {
	f.record("DecideMCPApproval:" + id)
	if f.mcpErr != nil {
		return f.mcpErr
	}
	return nil
}

func (f *fakeApp) ExecuteMCPTool(_ context.Context, tool string, _ map[string]any) (any, error) {
	f.record("ExecuteMCPTool:" + tool)
	if f.mcpCallErr != nil {
		return nil, f.mcpCallErr
	}
	return map[string]any{"tool": tool}, nil
}

// callsSnapshot returns a copy of the recorded calls.
func (f *fakeApp) callsSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func newFakeApp(t *testing.T) *fakeApp {
	t.Helper()
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	return &fakeApp{
		store:  store,
		snap:   &Snapshot{Routes: []RouteView{}, Providers: []ProviderView{}, Alerts: []AlertView{}},
		events: make(chan Event, 4),
	}
}

func (f *fakeApp) Snapshot() *Snapshot { return f.snap }

func (f *fakeApp) Subscribe() (<-chan Event, func()) {
	// One snapshot then one tick, which is what a client must see.
	f.events <- Event{Type: EventSnapshot, Snapshot: f.snap}
	f.events <- Event{Type: EventTick, Tick: &Tick{TS: time.Now().UnixMilli()}}
	return f.events, func() {}
}

func (f *fakeApp) Shutdown(context.Context) error { f.record("shutdown"); return nil }
func (f *fakeApp) SetTakeover(enabled bool, method config.TakeoverMethod) error {
	f.record("takeover")
	return nil
}
func (f *fakeApp) Repair() error { f.record("repair"); return nil }
func (f *fakeApp) SetMode(mode config.EngineMode) error {
	f.record("mode:" + string(mode))
	return nil
}
func (f *fakeApp) SelectNode(groupID, target string) error {
	f.record("select:" + groupID + "=" + target)
	return nil
}
func (f *fakeApp) SetPolicy(groupID string, policy config.Policy) error {
	f.record("policy:" + groupID + "=" + string(policy))
	return nil
}
func (f *fakeApp) SetLock(groupID string, locked bool) (string, error) {
	f.record("lock:" + groupID)
	return f.lockWarning, nil
}
func (f *fakeApp) Reorder(ids []string) error {
	f.record("reorder:" + strings.Join(ids, ","))
	return nil
}
func (f *fakeApp) AddRule(groupID, text string, drop bool) (RuleView, error) {
	f.record(fmt.Sprintf("addrule:%s:%v", groupID, drop))
	return RuleView{ID: "r-1", Text: text, Type: "DOMAIN-SUFFIX", Value: "example.com", Drop: drop}, nil
}
func (f *fakeApp) SetRuleDrop(groupID, ruleID string, drop bool) error {
	f.record(fmt.Sprintf("ruledrop:%s/%s:%v", groupID, ruleID, drop))
	return nil
}
func (f *fakeApp) SetRejectDrop(groupID string, drop bool) error {
	f.record(fmt.Sprintf("rejectdrop:%s:%v", groupID, drop))
	return nil
}
func (f *fakeApp) SetRouteServices(groupID string, services []string) error {
	f.record("SetRouteServices:" + groupID + ":" + strings.Join(services, ","))
	return nil
}
func (f *fakeApp) FlushCache(_ context.Context) error {
	f.record("FlushCache")
	return nil
}
func (f *fakeApp) UpdateRuleAssets(_ context.Context) (RuleAssetsUpdateResult, error) {
	f.record("UpdateRuleAssets")
	return RuleAssetsUpdateResult{Checked: 16, Updated: 2, Unchanged: 14, UpdatedAt: 7}, nil
}
func (f *fakeApp) ProbeBandwidth(_ context.Context, req BandwidthProbeRequest) (BandwidthProbeResult, error) {
	f.record("ProbeBandwidth:" + req.Node + "|" + req.GroupID)
	return BandwidthProbeResult{Results: []BandwidthProbeItem{{Node: "HK-01", BytesPerSec: 1 << 20}}}, nil
}
func (f *fakeApp) CancelBandwidthProbe() { f.record("CancelBandwidthProbe") }
func (f *fakeApp) RemoveRule(groupID, ruleID string) error {
	f.record("delrule:" + groupID + "/" + ruleID)
	return nil
}
func (f *fakeApp) TestAddress(host string) (RuleTestResult, error) {
	return RuleTestResult{
		Host: host, GroupID: "ai", GroupName: "AI 服务",
		Action: config.ActionProxy, Outbound: "vane-ai",
		Matched: &RuleTestHit{Rule: "DOMAIN-SUFFIX,example.com,vane-ai", Source: "user"},
	}, nil
}
func (f *fakeApp) QueryDNS(_ context.Context, name, qtype string) (DNSQueryResult, error) {
	return DNSQueryResult{
		Name: name, Type: qtype, Status: 0,
		Answers: []DNSQueryRecord{{Name: name, Type: 1, TTL: 60, Data: "198.18.0.42"}},
		IsFakeIP: true,
	}, nil
}
func (f *fakeApp) Store() *config.Store      { return f.store }
func (f *fakeApp) Controller() *engine.Controller { return nil }
func (f *fakeApp) Reload() error             { f.calls = append(f.calls, "reload"); return nil }
func (f *fakeApp) BroadcastSnapshot() {
	f.calls = append(f.calls, "broadcast")
}
func (f *fakeApp) ScheduleAutoSync() {
	f.record("autosync")
}

// reloadedAndBroadcast asserts the pair of calls a change that alters the compiled
// config owes every open window.
//
// They are checked together because either one missing is invisible from the outside:
// no reload means the engine keeps running the old config, and no broadcast means the
// window keeps showing the old one. A provider that appears in storage but in neither
// of those places is the bug this guards.
func reloadedAndBroadcast(t *testing.T, app *fakeApp) {
	t.Helper()
	sawReload, sawBroadcast := false, false
	for _, call := range app.calls {
		switch call {
		case "reload":
			sawReload = true
		case "broadcast":
			sawBroadcast = true
		}
	}
	if !sawReload {
		t.Errorf("the engine was not asked to reload after a provider change: %v", app.calls)
	}
	if !sawBroadcast {
		t.Errorf("no snapshot was broadcast after a provider change: %v", app.calls)
	}
}

// newTestServer returns a server and its URL.
func newTestServer(t *testing.T) (*Server, *fakeApp, string) {
	t.Helper()
	app := newFakeApp(t)
	srv, err := NewServer(app, monitor.New(), "test-token")
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Close(ctx)
	})
	return srv, app, "http://" + srv.Addr()
}

// do performs an authorized request.
func do(t *testing.T, method, url, token string, body string) *http.Response {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func TestAuthIsRequired(t *testing.T) {
	_, _, url := newTestServer(t)

	// No token.
	resp := do(t, "GET", url+"/v1/snapshot", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: want 401, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Wrong token.
	resp = do(t, "GET", url+"/v1/snapshot", "wrong", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token: want 401, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// The right one.
	resp = do(t, "GET", url+"/v1/snapshot", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("right token: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestSnapshotIsValidJSON(t *testing.T) {
	_, _, url := newTestServer(t)
	resp := do(t, "GET", url+"/v1/snapshot", "test-token", "")
	defer resp.Body.Close()

	var got Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("snapshot is not decodable: %v", err)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	// A wrong verb must say so rather than be treated as a read.
	_, _, url := newTestServer(t)
	resp := do(t, "POST", url+"/v1/snapshot", "test-token", "{}")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("want 405, got %d", resp.StatusCode)
	}
}

func TestTakeoverAndMode(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "POST", url+"/v1/takeover", "test-token", `{"enabled":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("takeover: %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = do(t, "POST", url+"/v1/mode", "test-token", `{"mode":"global"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mode: %d", resp.StatusCode)
	}
	resp.Body.Close()

	joined := strings.Join(app.callsSnapshot(), ";")
	if !strings.Contains(joined, "takeover") || !strings.Contains(joined, "mode:global") {
		t.Fatalf("calls: %s", joined)
	}
}

func TestModeRejectsUnknown(t *testing.T) {
	app := newFakeApp(t)
	// The fake records without validating, so this checks the server's decoding
	// rather than the app's rules: a body that is not a request is refused.
	srv, _ := NewServer(app, nil, "t")
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer srv.Close(context.Background())
	url := "http://" + srv.Addr()

	resp := do(t, "POST", url+"/v1/mode", "t", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty body: want 400, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = do(t, "POST", url+"/v1/mode", "t", "{not json")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad JSON: want 400, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestLockReportsTheBoundary(t *testing.T) {
	app := newFakeApp(t)
	// The app reports that a lock cannot be kept, which is what a system-proxy run
	// must say.
	app.lockWarning = "系统代理模式下无法阻止程序绕过代理直连"
	srv, _ := NewServer(app, nil, "t")
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer srv.Close(context.Background())
	url := "http://" + srv.Addr()

	resp := do(t, "POST", url+"/v1/routes/ai/lock", "t", `{"locked":true}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("lock: %d", resp.StatusCode)
	}
	var got WarningResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.OK {
		t.Fatal("the lock was not accepted")
	}
	// The warning is the promise made visible.
	if got.Warning == "" {
		t.Fatal("a lock that cannot be kept must carry a warning")
	}
}

func TestReorder(t *testing.T) {
	_, app, url := newTestServer(t)
	resp := do(t, "POST", url+"/v1/routes/reorder", "test-token",
		`{"ids":["block","ai","streaming","dev","direct","default"]}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reorder: %d", resp.StatusCode)
	}
	if !strings.Contains(strings.Join(app.callsSnapshot(), ";"), "reorder:block,ai,streaming,dev,direct,default") {
		t.Fatalf("calls: %v", app.callsSnapshot())
	}
}

func TestRulesAddTestDelete(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "POST", url+"/v1/rules", "test-token",
		`{"groupId":"ai","text":"DOMAIN-SUFFIX,example.com"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add rule: %d", resp.StatusCode)
	}
	var rule RuleView
	if err := json.NewDecoder(resp.Body).Decode(&rule); err != nil {
		t.Fatalf("decode rule: %v", err)
	}
	resp.Body.Close()
	if rule.ID == "" {
		t.Fatal("the added rule has no id")
	}

	resp = do(t, "POST", url+"/v1/rules/test", "test-token", `{"host":"api.example.com"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("test: %d", resp.StatusCode)
	}
	var result RuleTestResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	resp.Body.Close()
	if result.GroupID != "ai" {
		t.Fatalf("result: %+v", result)
	}

	resp = do(t, "DELETE", url+"/v1/rules/ai/"+rule.ID, "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	resp.Body.Close()
	if !strings.Contains(strings.Join(app.callsSnapshot(), ";"), "delrule:ai/"+rule.ID) {
		t.Fatalf("calls: %v", app.callsSnapshot())
	}
}

func TestRuleTestRequiresAHost(t *testing.T) {
	_, _, url := newTestServer(t)
	resp := do(t, "POST", url+"/v1/rules/test", "test-token", `{"host":"  "}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestProvidersInlineAddAndDelete(t *testing.T) {
	_, _, url := newTestServer(t)

	// A real Shadowsocks link, so the provider package has something to wrap.
	body := `{"name":"pasted","kind":"inline","enabled":true,
	  "links":["ss://YWVzLTEyOC1nY206c2VjcmV0@192.0.2.1:443#HK-01"]}`
	resp := do(t, "POST", url+"/v1/providers", "test-token", body)
	if resp.StatusCode != http.StatusOK {
		var e ErrorResponse
		json.NewDecoder(resp.Body).Decode(&e)
		resp.Body.Close()
		t.Fatalf("add provider: %d %s", resp.StatusCode, e.Error)
	}
	var view ProviderView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode provider: %v", err)
	}
	resp.Body.Close()
	if view.NodeCount != 1 {
		t.Fatalf("node count: %d", view.NodeCount)
	}

	resp = do(t, "DELETE", url+"/v1/providers/"+view.ID, "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete provider: %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestSettingsRoundTrip(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "GET", url+"/v1/settings", "test-token", "")
	var got SettingsView
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	resp.Body.Close()
	if got.Local.MixedPort != config.DefaultMixedPort {
		t.Fatalf("mixed port: %d", got.Local.MixedPort)
	}

	// A patch touches only the field it names.
	resp = do(t, "PATCH", url+"/v1/settings/local", "test-token", `{"allowLan":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch: %d", resp.StatusCode)
	}
	resp.Body.Close()
	if !app.store.Local().AllowLan {
		t.Fatal("the patch did not apply")
	}
	if app.store.Local().MixedPort != config.DefaultMixedPort {
		t.Fatal("the patch changed a field it did not name")
	}
}

func TestConnectionsEmptyWhenNoEngine(t *testing.T) {
	// Without an engine the list is empty rather than an error: the UI shows an
	// empty list, not a failure.
	_, _, url := newTestServer(t)
	resp := do(t, "GET", url+"/v1/connections", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got ConnectionsView
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Items == nil {
		t.Fatal("items must be an empty array, not null")
	}
}

func TestWebSocketDeliversSnapshotThenTick(t *testing.T) {
	_, _, url := newTestServer(t)

	wsURL := "ws" + strings.TrimPrefix(url, "http") + "/v1/events?token=test-token"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	// The first frame must be a whole snapshot, so a client connecting late is not
	// left assembling state from ticks.
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	var first Event
	if err := json.Unmarshal(payload, &first); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if first.Type != EventSnapshot || first.Snapshot == nil {
		t.Fatalf("first frame is not a snapshot: %+v", first)
	}

	// And the next is a tick.
	_, payload, err = conn.ReadMessage()
	if err != nil {
		t.Fatalf("read tick: %v", err)
	}
	var second Event
	if err := json.Unmarshal(payload, &second); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if second.Type != EventTick || second.Tick == nil {
		t.Fatalf("second frame is not a tick: %+v", second)
	}
}

func TestWebSocketRejectsBadToken(t *testing.T) {
	_, _, url := newTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(url, "http") + "/v1/events?token=nope"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		conn.Close()
		t.Fatal("a bad token was accepted")
	}
	if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401, got %d", resp.StatusCode)
	}
}

func TestShutdownIsAcknowledged(t *testing.T) {
	_, app, url := newTestServer(t)
	resp := do(t, "POST", url+"/v1/shutdown", "test-token", "{}")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	// The shutdown runs in the background after the reply, so give it a moment.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(app.callsSnapshot(), ";"), "shutdown") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("shutdown was never called")
}

func TestBodyLimit(t *testing.T) {
	_, _, url := newTestServer(t)
	// A body over the cap is refused rather than read.
	big := `{"text":"` + strings.Repeat("a", maxBodyBytes+10) + `"}`
	resp := do(t, "POST", url+"/v1/rules", "test-token", big)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("want 413, got %d", resp.StatusCode)
	}
}

func TestHardenedAuthRoutingOriginsAndBounds(t *testing.T) {
	_, _, url := newTestServer(t)

	// ?token= query auth must only work for /v1/events, never normal HTTP routes.
	resp := do(t, "GET", url+"/v1/snapshot?token=test-token", "", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /v1/snapshot?token=... = %d, want 401", resp.StatusCode)
	}

	// Extra trailing path segments and empty trailing slashes must 404.
	for _, p := range []string{"/v1/routes/ai/", "/v1/routes/ai/select/extra", "/v1/providers/p1/refresh/extra"} {
		r := do(t, "GET", url+p, "test-token", "")
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", p, r.StatusCode)
		}
	}

	// Parameter bounds validation must reject out-of-range mixedPort with 400.
	r := do(t, "PATCH", url+"/v1/settings/local", "test-token", `{"mixedPort":0}`)
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("PATCH mixedPort=0 = %d, want 400", r.StatusCode)
	}

	// Origin checks must reject service names and out-of-range numeric ports.
	if IsAllowedOrigin("http://localhost:http") {
		t.Error("IsAllowedOrigin accepted service name :http")
	}
	if IsAllowedOrigin("http://localhost:99999") {
		t.Error("IsAllowedOrigin accepted out-of-range port :99999")
	}
	if !IsAllowedOrigin("http://localhost:1420") {
		t.Error("IsAllowedOrigin rejected valid dev origin")
	}
}
