package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sysproxy"
	"github.com/vane-proxy/vane/desktop/internal/ipcclient"
)

type mockSysProxyRegistry struct {
	mu       sync.Mutex
	current  sysproxy.ProxySetting
	notifies int
}

func (m *mockSysProxyRegistry) Supported() bool { return true }

func (m *mockSysProxyRegistry) ReadCurrentUser() (sysproxy.ProxySetting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current, nil
}

func (m *mockSysProxyRegistry) WriteCurrentUser(s sysproxy.ProxySetting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.current = s
	return nil
}

func (m *mockSysProxyRegistry) ReadUserSID(_ string) (sysproxy.ProxySetting, error) {
	return m.ReadCurrentUser()
}

func (m *mockSysProxyRegistry) WriteUserSID(_ string, s sysproxy.ProxySetting) error {
	return m.WriteCurrentUser(s)
}

func (m *mockSysProxyRegistry) NotifyChanged() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notifies++
	return nil
}

func TestParseDesktopFlags(t *testing.T) {
	f, prof, err := ParseDesktopFlags([]string{"--dev", "--minimized"})
	if err != nil {
		t.Fatalf("ParseDesktopFlags: %v", err)
	}
	if !f.Dev || !f.Minimized || prof.PipeName != buildinfo.DevPipeName || prof.MixedPort != buildinfo.DevMixedPort {
		t.Fatalf("unexpected dev flags/profile: %+v / %+v", f, prof)
	}

	customDir := filepath.Join(t.TempDir(), "custom-data")
	f2, prof2, err := ParseDesktopFlags([]string{"--pipe", `\\.\pipe\custom-vane`, "--data-dir", customDir, "--no-system-proxy"})
	if err != nil {
		t.Fatalf("ParseDesktopFlags custom flags: %v", err)
	}
	if f2.Dev || prof2.PipeName != `\\.\pipe\custom-vane` || prof2.DataDir != filepath.Clean(customDir) || !f2.NoSystemProxy || !prof2.NoSystemProxy {
		t.Fatalf("unexpected custom flags/profile: %+v / %+v", f2, prof2)
	}
}

func TestNonBlockingBootstrapWhenDaemonOffline(t *testing.T) {
	flags, prof, _ := ParseDesktopFlags([]string{"--dev", "--pipe", `\\.\pipe\vane-nonexistent-offline`})
	app := NewDesktopApp(DesktopAppOptions{
		Flags:       flags,
		Profile:     prof,
		DisableTray: true,
	})

	start := time.Now()
	boot := app.GetBootstrapState()
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("GetBootstrapState blocked for %v; expected instant zero-loading return", elapsed)
	}
	if boot.Connected || boot.Version != buildinfo.Version {
		t.Fatalf("unexpected offline bootstrap state: %+v", boot)
	}
}

func TestFirstFrameAndMutationWinINetSysProxyAlignment(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe + sysproxy alignment test")
	}

	pipeName := fmt.Sprintf(`\\.\pipe\vane-desktop-sysproxy-%d`, time.Now().UnixNano())
	ln, err := ipcclient.ListenLocalTestPipe(pipeName)
	if err != nil {
		t.Fatalf("ListenLocalTestPipe: %v", err)
	}
	defer ln.Close()

	var stateMu sync.Mutex
	daemonSnap := ipcclient.SnapshotView{
		Version:       buildinfo.Version,
		Platform:      "windows",
		Dev:           false,
		NoSystemProxy: false,
		Running:       true,
		MainOutbound:  "proxy",
		Local: config.LocalConfig{
			MixedPort:       17895,
			TakeoverEnabled: true,
			TakeoverMethod:  config.TakeoverSystemProxy,
			Mode:            config.ModeRule,
			MainOutbound:    "auto",
			Theme:           config.ThemeDark,
		},
		Groups: []ipcclient.GroupView{
			{ID: "proxy", Name: "主出口", Type: "selector", Selected: "ai", Members: []string{"auto", "ai", "main:HK-01"}},
			{ID: "auto", Name: "自动选择", Type: "urltest", Members: []string{"main:HK-01", "main:US-01"}},
			{ID: "ai", Name: "🇺🇸 AI 服务", Type: "urltest", Mode: "include", Members: []string{"main:US-01"}, ConfiguredNodes: []string{"main:US-01"}},
			{ID: "empty-grp", Name: "空分组", Type: "urltest", Members: nil},
		},
		Nodes: []ipcclient.NodeStatusView{
			{Tag: "main:HK-01", ID: "HK-01", Name: "🇭🇰 香港 IEPL 01", Region: "HK"},
			{Tag: "main:US-01", ID: "US-01", Name: "🇺🇸 美国 GIA 01", Region: "US"},
		},
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := bufio.NewScanner(c)
				writeLine := func(v any) {
					b, _ := json.Marshal(v)
					_, _ = c.Write(append(b, '\n'))
				}
				for sc.Scan() {
					var req ipcclient.Request
					if json.Unmarshal(sc.Bytes(), &req) != nil {
						return
					}
					switch req.Method {
					case ipcclient.MethodSubscribe:
						stateMu.Lock()
						s := daemonSnap
						stateMu.Unlock()
						writeLine(ipcclient.StreamEvent{
							Type:      ipcclient.EventSnapshot,
							Timestamp: time.Now().Unix(),
							Snapshot:  &s,
						})
						time.Sleep(500 * time.Millisecond)
						return
					case ipcclient.MethodTakeoverSet:
						var p struct {
							Enabled bool   `json:"enabled"`
							Method  string `json:"method"`
						}
						_ = json.Unmarshal(req.Params, &p)
						stateMu.Lock()
						daemonSnap.Local.TakeoverEnabled = p.Enabled
						if p.Method != "" {
							daemonSnap.Local.TakeoverMethod = p.Method
						}
						s := daemonSnap
						stateMu.Unlock()
						raw, _ := json.Marshal(s)
						writeLine(ipcclient.Response{ID: req.ID, OK: true, Result: raw})
					case ipcclient.MethodLocalSetPortLan:
						var p struct {
							MixedPort uint16 `json:"mixedPort"`
							AllowLan  bool   `json:"allowLan"`
						}
						_ = json.Unmarshal(req.Params, &p)
						stateMu.Lock()
						daemonSnap.Local.MixedPort = p.MixedPort
						daemonSnap.Local.AllowLan = p.AllowLan
						s := daemonSnap
						stateMu.Unlock()
						raw, _ := json.Marshal(s)
						writeLine(ipcclient.Response{ID: req.ID, OK: true, Result: raw})
					case ipcclient.MethodUWPStatus:
						raw, _ := json.Marshal(sysproxy.UWPStatus{Supported: true, Total: 12, Exempted: 10})
						writeLine(ipcclient.Response{ID: req.ID, OK: true, Result: raw})
					}
				}
			}(conn)
		}
	}()

	mockReg := &mockSysProxyRegistry{}
	prof := buildinfo.DefaultProfile(false)
	prof.PipeName = pipeName
	prof.DataDir = t.TempDir()

	snapReceived := make(chan struct{}, 4)
	app := NewDesktopApp(DesktopAppOptions{
		Flags:           DesktopFlags{Dev: false, PipeName: pipeName},
		Profile:         prof,
		SysProxyBackend: mockReg,
		DisableTray:     true,
		EmitEvent: func(name string, _ any) {
			if name == "vane:snapshot" {
				select {
				case snapReceived <- struct{}{}:
				default:
				}
			}
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.StartStream(ctx)

	select {
	case <-snapReceived:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial subscribe snapshot")
	}

	// 1. Verify first-frame user-session WinINet proxy alignment ran automatically!
	cur, _ := mockReg.ReadCurrentUser()
	if !cur.Enabled || cur.Server != "127.0.0.1:17895" {
		t.Fatalf("expected initial WinINet alignment to 127.0.0.1:17895, got %+v", cur)
	}

	// 2. Verify port change immediately broadcasts new port to user-session WinINet!
	if _, err := app.SetLocalPortAndLan(17896, false); err != nil {
		t.Fatalf("SetLocalPortAndLan: %v", err)
	}
	cur, _ = mockReg.ReadCurrentUser()
	if !cur.Enabled || cur.Server != "127.0.0.1:17896" {
		t.Fatalf("expected WinINet port update to 127.0.0.1:17896, got %+v", cur)
	}

	// 3. Verify switching takeover method to TUN immediately disables WinINet system proxy!
	if _, err := app.SetTakeover(true, config.TakeoverTUN); err != nil {
		t.Fatalf("SetTakeover(TUN): %v", err)
	}
	cur, _ = mockReg.ReadCurrentUser()
	if cur.Enabled {
		t.Fatalf("expected WinINet disabled when switching to TUN, got %+v", cur)
	}

	// 4. Verify TrayState derivation uses "自动选择", filters empty groups, and strips leading flag emojis!
	ts := DeriveTrayState(daemonSnap)
	if ts.MainSelected != "ai" || len(ts.MainTargets) != 2 {
		t.Fatalf("unexpected derived TrayState: %+v", ts)
	}
	if ts.MainTargets[0].ID != "auto" || ts.MainTargets[0].Label != "自动选择" {
		t.Fatalf("expected auto target '自动选择', got %+v", ts.MainTargets[0])
	}
	if ts.MainTargets[1].ID != "ai" || ts.MainTargets[1].Label != "AI 服务" {
		t.Fatalf("expected stripped group label 'AI 服务', got %+v", ts.MainTargets[1])
	}

	// Verify pinned single-node in proxy also strips leading flag emojis!
	pinnedSnap := daemonSnap
	pinnedSnap.Groups = append([]ipcclient.GroupView(nil), daemonSnap.Groups...)
	pinnedSnap.Groups[0].Selected = "main:HK-01"
	pinnedTS := DeriveTrayState(pinnedSnap)
	if pinnedTS.MainSelected != "main:HK-01" || len(pinnedTS.MainTargets) != 3 {
		t.Fatalf("unexpected pinned TrayState: %+v", pinnedTS)
	}
	if pinnedTS.MainTargets[2].Label != "香港 IEPL 01" {
		t.Fatalf("expected stripped pinned node label '香港 IEPL 01', got %q", pinnedTS.MainTargets[2].Label)
	}
}

func TestNoSystemProxyFlagPreventsWinINetMutation(t *testing.T) {
	mockReg := &mockSysProxyRegistry{}
	prof := buildinfo.DefaultProfile(false)
	prof.NoSystemProxy = true
	app := NewDesktopApp(DesktopAppOptions{
		Flags:           DesktopFlags{Dev: false, NoSystemProxy: true, PipeName: `\\.\pipe\vane-nosysproxy-test`},
		Profile:         prof,
		SysProxyBackend: mockReg,
		DisableTray:     true,
	})
	app.applySnapshot(ipcclient.SnapshotView{
		NoSystemProxy: false,
		Running:       true,
		Local: config.LocalConfig{
			MixedPort:       17890,
			TakeoverEnabled: true,
			TakeoverMethod:  config.TakeoverSystemProxy,
		},
	}, true)

	cur, _ := mockReg.ReadCurrentUser()
	if cur.Enabled || cur.Server != "" {
		t.Fatalf("expected --no-system-proxy flag to block HKCU WinINet writes, got %+v", cur)
	}
}

func TestDesktopAppWailsParityContracts(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe parity contract test")
	}

	pipeName := fmt.Sprintf(`\\.\pipe\vane-desktop-contracts-%d`, time.Now().UnixNano())
	ln, err := ipcclient.ListenLocalTestPipe(pipeName)
	if err != nil {
		t.Fatalf("ListenLocalTestPipe: %v", err)
	}
	defer ln.Close()

	var (
		mu              sync.Mutex
		upsertedGroups  []config.OutboundGroupConfig
		removedGroupID  string
		upsertedProvs   []config.ProviderConfig
		refreshedProvs  [][]string
		inspectLimits   []int
		updatedMatch    []string
		updatedExclude  []string
		daemonSnap      = ipcclient.SnapshotView{
			Version:  buildinfo.Version,
			Platform: "windows",
			Running:  true,
			Groups: []ipcclient.GroupView{
				{ID: "proxy", Name: "主出口", Type: "selector", Selected: "auto", Members: []string{"auto"}},
				{ID: "auto", Name: "自动选择", Type: "urltest", Members: []string{"existing:node-1"}},
			},
			Providers: []ipcclient.ProviderView{
				{ID: "existing", Name: "Existing", URL: "https://old.example.com/sub", Enabled: true, NodeCount: 3},
			},
			Routes: []ipcclient.RouteView{
				{Index: 0, Match: config.MatchList{"ruleset:openai"}, ConfiguredTarget: "proxy", EffectiveTarget: "proxy", Action: "route"},
			},
		}
	)

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := bufio.NewScanner(c)
				writeResp := func(id string, res any) {
					raw, _ := json.Marshal(res)
					b, _ := json.Marshal(ipcclient.Response{ID: id, OK: true, Result: raw})
					_, _ = c.Write(append(b, '\n'))
				}
				for sc.Scan() {
					var req ipcclient.Request
					if json.Unmarshal(sc.Bytes(), &req) != nil {
						return
					}
					switch req.Method {
					case ipcclient.MethodSnapshot:
						mu.Lock()
						s := daemonSnap
						mu.Unlock()
						writeResp(req.ID, s)
					case ipcclient.MethodOutboundUpsert:
						var g config.OutboundGroupConfig
						_ = json.Unmarshal(req.Params, &g)
						mu.Lock()
						upsertedGroups = append(upsertedGroups, g)
						daemonSnap.Groups = append(daemonSnap.Groups, ipcclient.GroupView{
							ID:              g.ID,
							Name:            g.Name,
							Type:            "urltest",
							Mode:            g.Mode,
							Members:         g.Nodes,
							ConfiguredNodes: g.Nodes,
						})
						s := daemonSnap
						mu.Unlock()
						writeResp(req.ID, s)
					case ipcclient.MethodOutboundRemove:
						var p struct {
							ID string `json:"id"`
						}
						_ = json.Unmarshal(req.Params, &p)
						mu.Lock()
						removedGroupID = p.ID
						s := daemonSnap
						mu.Unlock()
						writeResp(req.ID, s)
					case ipcclient.MethodRouteInspect:
						var p struct {
							Index int    `json:"index"`
							Query string `json:"query"`
							Limit int    `json:"limit"`
						}
						_ = json.Unmarshal(req.Params, &p)
						mu.Lock()
						inspectLimits = append(inspectLimits, p.Limit)
						mu.Unlock()
						writeResp(req.ID, ipcclient.RouteInspectView{
							Index:         p.Index,
							Match:         []string{"ruleset:openai"},
							BaseRulesets:  []string{"openai"},
							ExcludedRules: updatedExclude,
							BuiltinTotal:  12,
							FilteredTotal: 1,
							Query:         p.Query,
							Probe: &ipcclient.RouteProbeVerdict{
								Status:       "matched",
								MatchedToken: "suffix:openai.com",
							},
						})
					case ipcclient.MethodRouteUpdateRules:
						var p struct {
							Index   int      `json:"index"`
							Match   []string `json:"match"`
							Exclude []string `json:"exclude"`
						}
						_ = json.Unmarshal(req.Params, &p)
						mu.Lock()
						updatedMatch = p.Match
						updatedExclude = p.Exclude
						daemonSnap.Routes[0].Match = p.Match
						daemonSnap.Routes[0].Exclude = p.Exclude
						s := daemonSnap
						mu.Unlock()
						writeResp(req.ID, s)
					case ipcclient.MethodProviderUpsert:
						var p struct {
							Provider config.ProviderConfig `json:"provider"`
						}
						_ = json.Unmarshal(req.Params, &p)
						mu.Lock()
						upsertedProvs = append(upsertedProvs, p.Provider)
						daemonSnap.Providers = append(daemonSnap.Providers, ipcclient.ProviderView{
							ID:        p.Provider.ID,
							Name:      p.Provider.Name,
							URL:       p.Provider.URL,
							Enabled:   p.Provider.IsEnabled(),
							NodeCount: 0,
						})
						s := daemonSnap
						mu.Unlock()
						writeResp(req.ID, s)
					case ipcclient.MethodProviderRefresh:
						var p struct {
							IDs []string `json:"ids"`
						}
						_ = json.Unmarshal(req.Params, &p)
						mu.Lock()
						refreshedProvs = append(refreshedProvs, p.IDs)
						for i := range daemonSnap.Providers {
							for _, id := range p.IDs {
								if daemonSnap.Providers[i].ID == id {
									daemonSnap.Providers[i].NodeCount = 8
								}
							}
						}
						views := append([]ipcclient.ProviderView(nil), daemonSnap.Providers...)
						mu.Unlock()
						writeResp(req.ID, views)
					}
				}
			}(conn)
		}
	}()

	prodDir := filepath.Join(t.TempDir(), "VaneProd")
	var copiedText string
	app := NewDesktopApp(DesktopAppOptions{
		Flags:       DesktopFlags{Dev: false, PipeName: pipeName},
		Profile:     buildinfo.Profile{Dev: false, PipeName: pipeName, DataDir: prodDir, MixedPort: 17890, ServiceName: buildinfo.ProdServiceName},
		DisableTray: true,
		ServiceStatusFunc: func() WindowsServiceStatus {
			return WindowsServiceStatus{
				ServiceName:     buildinfo.ProdServiceName,
				Installed:       false,
				Running:         false,
				LegacyV1Running: true,
				InstallCommand:  `vaned.exe install --data-dir "` + prodDir + `" --user-sid "S-1-5-21-1000-1001"`,
			}
		},
		ClipboardSetFunc: func(text string) error {
			copiedText = text
			return nil
		},
	})

	// Seed initial snapshot so collision-free slug derivation sees existing IDs.
	if _, err := app.ReconnectDaemon(); err != nil {
		t.Fatalf("ReconnectDaemon: %v", err)
	}

	// 1. BootstrapState includes Service status & CopyServiceInstallCommand copies install command.
	boot := app.GetBootstrapState()
	if boot.Service.ServiceName != buildinfo.ProdServiceName || !boot.Service.LegacyV1Running {
		t.Fatalf("unexpected BootstrapState.Service: %+v", boot.Service)
	}
	cmdStr, err := app.CopyServiceInstallCommand()
	if err != nil || cmdStr == "" || copiedText != cmdStr {
		t.Fatalf("CopyServiceInstallCommand failed: cmd=%q copied=%q err=%v", cmdStr, copiedText, err)
	}

	// 2. UpsertOutboundGroup auto-derives collision-free slug IDs (ASCII, duplicate, reserved, pure-CJK).
	if _, err := app.UpsertOutboundGroup(config.OutboundGroupConfig{
		Name:  "AI 服务",
		Type:  config.OutboundTypeAuto,
		Mode:  config.OutboundModeInclude,
		Nodes: []string{"existing:node-1"},
	}); err != nil {
		t.Fatalf("UpsertOutboundGroup(AI 服务): %v", err)
	}
	if _, err := app.UpsertOutboundGroup(config.OutboundGroupConfig{
		Name:  "AI 备用",
		Type:  config.OutboundTypeSelect,
		Nodes: []string{"existing:node-1"},
	}); err != nil {
		t.Fatalf("UpsertOutboundGroup(AI 备用): %v", err)
	}
	if _, err := app.UpsertOutboundGroup(config.OutboundGroupConfig{
		Name:  "Auto",
		Type:  config.OutboundTypeAuto,
		Nodes: []string{"existing:node-1"},
	}); err != nil {
		t.Fatalf("UpsertOutboundGroup(Auto): %v", err)
	}
	if _, err := app.UpsertOutboundGroup(config.OutboundGroupConfig{
		Name:  "流媒体组",
		Type:  config.OutboundTypeSelect,
		Nodes: []string{"existing:node-1"},
	}); err != nil {
		t.Fatalf("UpsertOutboundGroup(流媒体组): %v", err)
	}

	mu.Lock()
	gotGroups := append([]config.OutboundGroupConfig(nil), upsertedGroups...)
	mu.Unlock()
	if len(gotGroups) != 4 {
		t.Fatalf("expected 4 upserted groups, got %d", len(gotGroups))
	}
	if gotGroups[0].ID != "ai" || gotGroups[1].ID != "ai-2" || gotGroups[2].ID != "grp-auto" || !strings.HasPrefix(gotGroups[3].ID, "grp-") {
		t.Fatalf("unexpected auto-derived group IDs: %q, %q, %q, %q", gotGroups[0].ID, gotGroups[1].ID, gotGroups[2].ID, gotGroups[3].ID)
	}

	if _, err := app.RemoveOutboundGroup("ai-2"); err != nil {
		t.Fatalf("RemoveOutboundGroup: %v", err)
	}
	mu.Lock()
	gotRemoved := removedGroupID
	mu.Unlock()
	if gotRemoved != "ai-2" {
		t.Fatalf("expected removed group 'ai-2', got %q", gotRemoved)
	}

	// 3. InspectRoute defaults limit=200 when <= 0; UpdateRouteRules updates match & exclude.
	inspected, err := app.InspectRoute(0, "api.openai.com", 0)
	if err != nil {
		t.Fatalf("InspectRoute: %v", err)
	}
	if inspected.Probe == nil || inspected.Probe.Status != "matched" {
		t.Fatalf("unexpected InspectRoute result: %+v", inspected)
	}
	mu.Lock()
	gotLimits := append([]int(nil), inspectLimits...)
	mu.Unlock()
	if len(gotLimits) != 1 || gotLimits[0] != 200 {
		t.Fatalf("expected InspectRoute default limit 200, got %v", gotLimits)
	}

	updatedSnap, err := app.UpdateRouteRules(0, []string{"ruleset:openai", "suffix:chatgpt.com"}, []string{"domain:platform.openai.com"})
	if err != nil {
		t.Fatalf("UpdateRouteRules: %v", err)
	}
	if len(updatedSnap.Routes) == 0 || len(updatedSnap.Routes[0].Exclude) != 1 || len(updatedMatch) != 2 {
		t.Fatalf("unexpected UpdateRouteRules snapshot: %+v", updatedSnap.Routes)
	}

	// 4. UpsertProvider auto-derives ID & Name from URL hostname and triggers RefreshProviders in one step!
	provSnap, err := app.UpsertProvider(ProviderInput{
		URL:     "https://sub.fast-cloud.com/api/v1/client/subscribe?token=secret123",
		Enabled: true,
		Update:  "24h",
	})
	if err != nil {
		t.Fatalf("UpsertProvider: %v", err)
	}
	mu.Lock()
	gotProvs := append([]config.ProviderConfig(nil), upsertedProvs...)
	gotRefreshes := append([][]string(nil), refreshedProvs...)
	mu.Unlock()
	if len(gotProvs) != 1 || gotProvs[0].ID != "fast-cloud" || gotProvs[0].Name != "sub.fast-cloud.com" {
		t.Fatalf("unexpected auto-derived provider: %+v", gotProvs)
	}
	if len(gotRefreshes) != 1 || len(gotRefreshes[0]) != 1 || gotRefreshes[0][0] != "fast-cloud" {
		t.Fatalf("expected immediate RefreshProviders([fast-cloud]), got %v", gotRefreshes)
	}
	foundPopulated := false
	for _, p := range provSnap.Providers {
		if p.ID == "fast-cloud" && p.NodeCount == 8 {
			foundPopulated = true
		}
	}
	if !foundPopulated {
		t.Fatalf("expected UpsertProvider returned snapshot to reflect refreshed NodeCount=8: %+v", provSnap.Providers)
	}

	// 5. Frameless Windows 11 window control methods are safe when wailsCtx is nil.
	app.WindowMinimise()
	app.WindowToggleMaximise()
	if app.WindowIsMaximised() {
		t.Fatal("expected WindowIsMaximised=false when wailsCtx is nil")
	}
	app.WindowClose()
}

type mockChildDaemon struct {
	done     chan struct{}
	stopOnce sync.Once
	mu       sync.Mutex
	stopped  bool
	onStop   func()
}

func newMockChildDaemon(onStop func()) *mockChildDaemon {
	return &mockChildDaemon{
		done:   make(chan struct{}),
		onStop: onStop,
	}
}

func (m *mockChildDaemon) Done() <-chan struct{} {
	return m.done
}

func (m *mockChildDaemon) Stop(_ time.Duration) error {
	m.stopOnce.Do(func() {
		m.mu.Lock()
		m.stopped = true
		m.mu.Unlock()
		if m.onStop != nil {
			m.onStop()
		}
		close(m.done)
	})
	return nil
}

func (m *mockChildDaemon) IsStopped() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopped
}

type recordingDaemonLauncher struct {
	mu      sync.Mutex
	specs   []DaemonLaunchSpec
	started chan DaemonLaunchSpec
	startFn func(spec DaemonLaunchSpec) (ChildDaemonProcess, error)
}

func (l *recordingDaemonLauncher) Start(spec DaemonLaunchSpec) (ChildDaemonProcess, error) {
	l.mu.Lock()
	l.specs = append(l.specs, spec)
	l.mu.Unlock()
	if l.started != nil {
		select {
		case l.started <- spec:
		default:
		}
	}
	if l.startFn != nil {
		return l.startFn(spec)
	}
	return newMockChildDaemon(nil), nil
}

func (l *recordingDaemonLauncher) Count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.specs)
}

func TestAutoLaunchUserDaemonWhenServiceUninstalledAndQuitCleanup(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe + user-mode vaned lifecycle test")
	}

	pipeName := fmt.Sprintf(`\\.\pipe\vane-desktop-autolaunch-%d`, time.Now().UnixNano())
	tempRoot := t.TempDir()
	binDir := filepath.Join(tempRoot, "Programs", "Vane")
	resDir := filepath.Join(binDir, "resources")
	dataDir := filepath.Join(tempRoot, "Data", "Vane")
	fakeVaned := filepath.Join(binDir, "vaned.exe")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatalf("MkdirAll resources: %v", err)
	}

	var (
		lnMu  sync.Mutex
		ln    net.Listener
		child *mockChildDaemon
	)
	defer func() {
		lnMu.Lock()
		if ln != nil {
			_ = ln.Close()
		}
		lnMu.Unlock()
	}()

	launcher := &recordingDaemonLauncher{
		started: make(chan DaemonLaunchSpec, 2),
		startFn: func(_ DaemonLaunchSpec) (ChildDaemonProcess, error) {
			pipeLn, err := ipcclient.ListenLocalTestPipe(pipeName)
			if err != nil {
				return nil, err
			}
			lnMu.Lock()
			ln = pipeLn
			lnMu.Unlock()

			go func() {
				for {
					conn, err := pipeLn.Accept()
					if err != nil {
						return
					}
					go func(c net.Conn) {
						defer c.Close()
						sc := bufio.NewScanner(c)
						for sc.Scan() {
							var req ipcclient.Request
							if json.Unmarshal(sc.Bytes(), &req) != nil {
								return
							}
							switch req.Method {
							case ipcclient.MethodSubscribe:
								snap := ipcclient.SnapshotView{
									Version:       buildinfo.Version,
									Platform:      "windows",
									Dev:           false,
									NoSystemProxy: false,
									Running:       true,
									MainOutbound:  "proxy",
									Local: config.LocalConfig{
										MixedPort:       17890,
										TakeoverEnabled: true,
										TakeoverMethod:  config.TakeoverSystemProxy,
										Mode:            config.ModeRule,
									},
								}
								b, _ := json.Marshal(ipcclient.StreamEvent{
									Type:      ipcclient.EventSnapshot,
									Timestamp: time.Now().Unix(),
									Snapshot:  &snap,
								})
								_, _ = c.Write(append(b, '\n'))
								time.Sleep(2 * time.Second)
								return
							case ipcclient.MethodUWPStatus:
								raw, _ := json.Marshal(sysproxy.UWPStatus{Supported: true})
								b, _ := json.Marshal(ipcclient.Response{ID: req.ID, OK: true, Result: raw})
								_, _ = c.Write(append(b, '\n'))
							}
						}
					}(conn)
				}
			}()

			child = newMockChildDaemon(func() {
				lnMu.Lock()
				if ln != nil {
					_ = ln.Close()
					ln = nil
				}
				lnMu.Unlock()
			})
			return child, nil
		},
	}

	mockReg := &mockSysProxyRegistry{}
	snapCh := make(chan struct{}, 4)
	app := NewDesktopApp(DesktopAppOptions{
		Flags:           DesktopFlags{Dev: false, PipeName: pipeName},
		Profile:         buildinfo.Profile{Dev: false, PipeName: pipeName, DataDir: dataDir, MixedPort: 17890, ServiceName: buildinfo.ProdServiceName},
		SysProxyBackend: mockReg,
		DisableTray:     true,
		DaemonLauncher:  launcher,
		VanedPathFunc:   func() string { return fakeVaned },
		ServiceStatusFunc: func() WindowsServiceStatus {
			return WindowsServiceStatus{
				ServiceName: buildinfo.ProdServiceName,
				Installed:   false,
				Running:     false,
			}
		},
		EmitEvent: func(eventName string, _ any) {
			if eventName == "vane:snapshot" {
				select {
				case snapCh <- struct{}{}:
				default:
				}
			}
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.StartStream(ctx)

	var launchedSpec DaemonLaunchSpec
	select {
	case launchedSpec = <-launcher.started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for auto-launch of user-mode vaned")
	}

	if launchedSpec.ExePath != fakeVaned {
		t.Fatalf("ExePath = %q, want %q", launchedSpec.ExePath, fakeVaned)
	}
	wantArgs := strings.Join([]string{
		"run",
		"--data-dir", filepath.Clean(dataDir),
		"--assets-dir", filepath.Clean(resDir),
		"--pipe", pipeName,
	}, "|")
	if gotArgs := strings.Join(launchedSpec.Args, "|"); gotArgs != wantArgs {
		t.Fatalf("Args = %q, want %q", gotArgs, wantArgs)
	}

	select {
	case <-snapCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for stream connection after user-mode vaned auto-launch")
	}
	if launcher.Count() != 1 {
		t.Fatalf("expected exactly 1 daemon launch, got %d", launcher.Count())
	}

	// Verify WinINet system proxy was enabled on initial snapshot.
	cur, _ := mockReg.ReadCurrentUser()
	if !cur.Enabled || cur.Server != "127.0.0.1:17890" {
		t.Fatalf("expected WinINet enabled at 127.0.0.1:17890, got %+v", cur)
	}

	// Hiding window via WindowClose (top-right X) must NOT stop child vaned or clear WinINet.
	app.WindowClose()
	if child == nil || child.IsStopped() {
		t.Fatal("WindowClose (hide to tray) must not terminate child vaned")
	}
	cur, _ = mockReg.ReadCurrentUser()
	if !cur.Enabled {
		t.Fatal("WindowClose (hide to tray) must not disable WinINet system proxy")
	}

	// Tray QuitApp must reset WinINet proxy and terminate self-launched child vaned cleanly.
	app.QuitApp()
	if !child.IsStopped() {
		t.Fatal("expected QuitApp to terminate self-launched child vaned")
	}
	cur, _ = mockReg.ReadCurrentUser()
	if cur.Enabled {
		t.Fatalf("expected QuitApp to disable user-session WinINet proxy before killing child vaned, got %+v", cur)
	}

	// Subsequent Wails OnShutdown callback must be idempotent.
	app.shutdown(context.Background())
}

func TestAutoLaunchSkippedWhenWindowsServiceRunning(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe test")
	}

	pipeName := fmt.Sprintf(`\\.\pipe\vane-desktop-svcinstalled-%d`, time.Now().UnixNano())
	launcher := &recordingDaemonLauncher{}
	mockReg := &mockSysProxyRegistry{
		current: sysproxy.ProxySetting{Enabled: true, Server: "127.0.0.1:17890"},
	}
	daemonEvent := make(chan struct{}, 2)

	app := NewDesktopApp(DesktopAppOptions{
		Flags:           DesktopFlags{Dev: false, PipeName: pipeName},
		Profile:         buildinfo.Profile{Dev: false, PipeName: pipeName, DataDir: t.TempDir(), MixedPort: 17890, ServiceName: buildinfo.ProdServiceName},
		SysProxyBackend: mockReg,
		DisableTray:     true,
		DaemonLauncher:  launcher,
		ServiceStatusFunc: func() WindowsServiceStatus {
			return WindowsServiceStatus{
				ServiceName: buildinfo.ProdServiceName,
				Installed:   true,
				Running:     true,
			}
		},
		EmitEvent: func(name string, _ any) {
			if name == "vane:daemon" {
				select {
				case daemonEvent <- struct{}{}:
				default:
				}
			}
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.StartStream(ctx)

	select {
	case <-daemonEvent:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for offline daemon event")
	}

	if launcher.Count() != 0 {
		t.Fatalf("must not spawn user-mode vaned when VaneServiceV2 is running; count=%d", launcher.Count())
	}

	// Quitting GUI when VaneServiceV2 owns the daemon (childDaemon == nil) must leave WinINet untouched.
	app.QuitApp()
	cur, _ := mockReg.ReadCurrentUser()
	if !cur.Enabled {
		t.Fatal("QuitApp must not disable WinINet when no self-launched child vaned exists")
	}
}

func TestAutoLaunchUserDaemonWhenInstalledServiceStopped(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Named Pipe test")
	}

	pipeName := fmt.Sprintf(`\\.\pipe\vane-desktop-svcstopped-%d`, time.Now().UnixNano())
	launcher := &recordingDaemonLauncher{}
	app := NewDesktopApp(DesktopAppOptions{
		Flags:          DesktopFlags{Dev: false, PipeName: pipeName},
		Profile:        buildinfo.Profile{Dev: false, PipeName: pipeName, DataDir: t.TempDir(), MixedPort: 17890, ServiceName: buildinfo.ProdServiceName},
		DisableTray:    true,
		DaemonLauncher: launcher,
		ServiceStatusFunc: func() WindowsServiceStatus {
			return WindowsServiceStatus{
				ServiceName: buildinfo.ProdServiceName,
				Installed:   true,
				Running:     false,
			}
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.StartStream(ctx)

	deadline := time.Now().Add(3 * time.Second)
	for launcher.Count() == 0 && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if launcher.Count() != 1 {
		t.Fatalf("installed but stopped VaneServiceV2 must fall back to one user-mode vaned launch; count=%d", launcher.Count())
	}
	app.QuitApp()
}

func TestHelperDaemonSubprocess(t *testing.T) {
	if os.Getenv("GO_WANT_VANE_HELPER_SLEEP") == "1" {
		time.Sleep(30 * time.Second)
	}
}

func TestExecDaemonLauncherHiddenProcessStopAndReap(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	// 1. Long-running child terminated cleanly via Stop().
	t.Setenv("GO_WANT_VANE_HELPER_SLEEP", "1")
	proc, err := (execChildDaemonLauncher{}).Start(DaemonLaunchSpec{
		ExePath: testExe,
		Args:    []string{"-test.run=^TestHelperDaemonSubprocess$"},
	})
	if err != nil {
		t.Fatalf("execChildDaemonLauncher.Start: %v", err)
	}
	if err := proc.Stop(3 * time.Second); err != nil {
		t.Fatalf("proc.Stop: %v", err)
	}
	select {
	case <-proc.Done():
	default:
		t.Fatal("expected proc.Done() to be closed after Stop()")
	}

	// 2. Short-lived child reaped automatically by background Wait() goroutine.
	t.Setenv("GO_WANT_VANE_HELPER_SLEEP", "0")
	proc2, err := (execChildDaemonLauncher{}).Start(DaemonLaunchSpec{
		ExePath: testExe,
		Args:    []string{"-test.run=^TestHelperDaemonSubprocess$"},
	})
	if err != nil {
		t.Fatalf("execChildDaemonLauncher.Start(short): %v", err)
	}
	select {
	case <-proc2.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for natural child exit reap")
	}
}
