package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"runtime"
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

	f2, prof2, err := ParseDesktopFlags([]string{"--pipe", `\\.\pipe\custom-vane`})
	if err != nil {
		t.Fatalf("ParseDesktopFlags custom pipe: %v", err)
	}
	if f2.Dev || prof2.PipeName != `\\.\pipe\custom-vane` {
		t.Fatalf("unexpected custom pipe flags/profile: %+v / %+v", f2, prof2)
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
			{ID: "proxy", Name: "主出口", Type: "selector", Selected: "hk-auto"},
			{ID: "auto", Name: "自动优选", Type: "urltest"},
			{ID: "hk-auto", Name: "香港自动", Type: "urltest"},
			{ID: "us-auto", Name: "美国自动", Type: "urltest"},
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

	// 4. Verify TrayState derivation reflects live regional groups & checkmarks!
	ts := DeriveTrayState(daemonSnap)
	if ts.MainSelected != "hk-auto" || len(ts.MainTargets) < 3 {
		t.Fatalf("unexpected derived TrayState: %+v", ts)
	}
}
