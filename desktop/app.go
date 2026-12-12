package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/redact"
	coresync "github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/sysproxy"
	"github.com/vane-proxy/vane/desktop/internal/ipcclient"
	"github.com/vane-proxy/vane/desktop/internal/win32shell"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const windowTitle = "Vane"

// DaemonStatePayload reports Named Pipe connectivity without blocking UI rendering.
type DaemonStatePayload struct {
	Connected bool   `json:"connected"`
	PipeName  string `json:"pipeName"`
	Dev       bool   `json:"dev"`
	Error     string `json:"error,omitempty"`
}

// BootstrapState is returned immediately (< 1ms) on WebView2 mount so the shell
// renders all three pages with zero loading screen even if vaned is offline.
type BootstrapState struct {
	Version        string                  `json:"version"`
	Dev            bool                    `json:"dev"`
	PipeName       string                  `json:"pipeName"`
	Connected      bool                    `json:"connected"`
	DaemonError    string                  `json:"daemonError,omitempty"`
	ThemePref      string                  `json:"themePref"`
	EffectiveTheme string                  `json:"effectiveTheme"`
	AutoStart      bool                    `json:"autoStart"`
	Snapshot       *ipcclient.SnapshotView `json:"snapshot,omitempty"`
	UWP            sysproxy.UWPStatus      `json:"uwp"`
}

// ProviderInput carries structured subscription creation/update fields from the UI.
type ProviderInput struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Badge   string `json:"badge"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
	Update  string `json:"update"`
}

// SyncConfigInput carries WebDAV endpoint and E2EE secret fields from the UI.
type SyncConfigInput struct {
	BaseURL    string `json:"baseUrl"`
	RemotePath string `json:"remotePath"`
	Username   string `json:"username"`
	DeviceName string `json:"deviceName"`
	Password   string `json:"password"`
	Passphrase string `json:"passphrase"`
	AutoSync   bool   `json:"autoSync"`
}

// YAMLCheckResult is returned to the built-in vane.yaml code editor for instant feedback.
type YAMLCheckResult struct {
	Valid bool   `json:"valid"`
	Error string `json:"error,omitempty"`
}

// DesktopAppOptions configures dependencies for DesktopApp (allowing pure in-memory tests).
type DesktopAppOptions struct {
	Flags           DesktopFlags
	Profile         buildinfo.Profile
	Client          *ipcclient.Client
	SysProxyBackend sysproxy.RegistryBackend
	AutoStart       *win32shell.AutoStartManager
	DisableTray     bool
	EmitEvent       func(eventName string, data any)
}

// DesktopApp owns the Named Pipe subscription stream, user-session WinINet
// alignment, Win11 DWM Mica theme synchronization, and native Win32 system tray.
type DesktopApp struct {
	flags     DesktopFlags
	profile   buildinfo.Profile
	client    *ipcclient.Client
	autoStart *win32shell.AutoStartManager
	sysBackend sysproxy.RegistryBackend
	disableTray bool
	emitOverride func(eventName string, data any)

	mu            sync.RWMutex
	wailsCtx      context.Context
	streamCancel  context.CancelFunc
	reconnectWake chan struct{}
	mainHWND      uintptr
	tray          *win32shell.Tray

	connected   bool
	daemonErr   string
	systemLight bool
	themePref   string
	latestSnap  *ipcclient.SnapshotView
	uwpStatus   sysproxy.UWPStatus
}

// NewDesktopApp creates a non-blocking DesktopApp instance.
func NewDesktopApp(opts DesktopAppOptions) *DesktopApp {
	client := opts.Client
	if client == nil {
		client = ipcclient.NewClient(opts.Profile.PipeName)
		client.SetDialTimeout(1200 * time.Millisecond)
	}
	autoMgr := opts.AutoStart
	if autoMgr == nil {
		var extra []string
		if opts.Flags.Dev {
			extra = append(extra, "--dev")
		}
		autoMgr = win32shell.NewAutoStartManager(win32shell.AutoStartOptions{
			Dev:       opts.Flags.Dev,
			DataDir:   opts.Profile.DataDir,
			ExtraArgs: extra,
		})
	}
	sysLight := win32shell.ReadSystemLightTheme()
	return &DesktopApp{
		flags:         opts.Flags,
		profile:       opts.Profile,
		client:        client,
		autoStart:     autoMgr,
		sysBackend:    opts.SysProxyBackend,
		disableTray:   opts.DisableTray,
		emitOverride:  opts.EmitEvent,
		reconnectWake: make(chan struct{}, 1),
		systemLight:   sysLight,
		themePref:     config.ThemeSystem,
	}
}

func (a *DesktopApp) startup(ctx context.Context) {
	a.mu.Lock()
	a.wailsCtx = ctx
	a.mu.Unlock()

	// Locate main HWND asynchronously so window creation is never blocked, then
	// enforce Win11 Mica (DWMSBT_MAINWINDOW) + DWMWA_USE_IMMERSIVE_DARK_MODE.
	go a.attachMainWindowMica()

	if !a.disableTray {
		tray, err := win32shell.NewTray(a.buildTrayState(), win32shell.TrayCallbacks{
			OnToggleWindow: a.ToggleWindowVisibility,
			OnOpenWindow:   a.ShowWindow,
			OnToggleTakeover: func(enabled bool) {
				_, _ = a.SetTakeover(enabled, "")
			},
			OnSetMethod: func(method string) {
				_, _ = a.SetTakeover(true, method)
			},
			OnSetMode: func(mode string) {
				_, _ = a.SetMode(mode)
			},
			OnSelectMainOutbound: func(targetID string) {
				_, _ = a.SelectOutbound("proxy", targetID)
			},
			OnCopyTerminalCmd: func(shell string) {
				_, _ = a.CopyTerminalProxyCommand(shell)
			},
			OnSystemThemeChanged: a.handleSystemThemeChange,
			OnQuit:               a.QuitApp,
		})
		if err == nil {
			a.mu.Lock()
			a.tray = tray
			a.mu.Unlock()
		}
	}

	a.StartStream(ctx)
}

// StartStream launches the background Named Pipe Subscribe() loop.
func (a *DesktopApp) StartStream(parent context.Context) {
	if parent == nil {
		parent = context.Background()
	}
	streamCtx, cancel := context.WithCancel(parent)
	a.mu.Lock()
	if a.streamCancel != nil {
		a.streamCancel()
	}
	a.streamCancel = cancel
	a.mu.Unlock()

	go a.streamLoop(streamCtx)
}

func (a *DesktopApp) shutdown(_ context.Context) {
	a.mu.Lock()
	cancel := a.streamCancel
	a.streamCancel = nil
	tray := a.tray
	a.tray = nil
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if tray != nil {
		tray.Close()
	}
}

func (a *DesktopApp) attachMainWindowMica() {
	for i := 0; i < 40; i++ {
		hwnd := win32shell.FindProcessMainWindow(windowTitle)
		if hwnd != 0 {
			a.mu.Lock()
			a.mainHWND = hwnd
			dark := win32shell.ResolveEffectiveTheme(a.themePref, a.systemLight) == "dark"
			a.mu.Unlock()
			win32shell.ApplyWindowMicaAndTheme(hwnd, dark)
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (a *DesktopApp) resolveMainHWND() uintptr {
	a.mu.RLock()
	hwnd := a.mainHWND
	a.mu.RUnlock()
	if win32shell.IsValidWindow(hwnd) {
		return hwnd
	}
	found := win32shell.FindProcessMainWindow(windowTitle)
	if found != 0 {
		a.mu.Lock()
		a.mainHWND = found
		a.mu.Unlock()
	}
	return found
}

// ShowWindow restores and brings the 880x620 main window to the foreground.
func (a *DesktopApp) ShowWindow() {
	if hwnd := a.resolveMainHWND(); hwnd != 0 {
		win32shell.ShowMainWindow(hwnd)
		return
	}
	a.mu.RLock()
	ctx := a.wailsCtx
	a.mu.RUnlock()
	if ctx != nil {
		runtime.WindowShow(ctx)
		runtime.WindowUnminimise(ctx)
	}
}

// ToggleWindowVisibility toggles the 880x620 main window on tray left-click.
func (a *DesktopApp) ToggleWindowVisibility() {
	if hwnd := a.resolveMainHWND(); hwnd != 0 {
		win32shell.ToggleMainWindow(hwnd)
		return
	}
	a.ShowWindow()
}

// QuitApp removes the Win32 tray icon and exits the GUI process cleanly.
func (a *DesktopApp) QuitApp() {
	a.mu.Lock()
	tray := a.tray
	a.tray = nil
	ctx := a.wailsCtx
	cancel := a.streamCancel
	a.streamCancel = nil
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if tray != nil {
		tray.Close()
	}
	if ctx != nil {
		runtime.Quit(ctx)
	}
}

func (a *DesktopApp) emit(event string, payload any) {
	if a.emitOverride != nil {
		a.emitOverride(event, payload)
		return
	}
	a.mu.RLock()
	ctx := a.wailsCtx
	a.mu.RUnlock()
	if ctx != nil {
		runtime.EventsEmit(ctx, event, payload)
	}
}

func (a *DesktopApp) handleSystemThemeChange(systemLight bool) {
	a.mu.Lock()
	a.systemLight = systemLight
	pref := a.themePref
	a.mu.Unlock()

	effective := win32shell.ResolveEffectiveTheme(pref, systemLight)
	if hwnd := a.resolveMainHWND(); hwnd != 0 {
		win32shell.ApplyWindowMicaAndTheme(hwnd, effective == "dark")
	} else {
		win32shell.ApplyWin32MenuTheme(effective == "dark")
	}
	a.emit("vane:theme", map[string]string{
		"themePref":      pref,
		"effectiveTheme": effective,
	})
}

func (a *DesktopApp) applySnapshot(snap ipcclient.SnapshotView, alignUserProxy bool) {
	snap.DecorateRedacted()

	if alignUserProxy {
		a.alignUserSessionSysProxy(snap)
	}

	a.mu.Lock()
	snapCopy := snap
	a.latestSnap = &snapCopy
	a.connected = true
	a.daemonErr = ""
	if snap.Local.Theme != "" {
		a.themePref = snap.Local.Theme
	}
	pref := a.themePref
	sysLight := a.systemLight
	tray := a.tray
	a.mu.Unlock()

	effective := win32shell.ResolveEffectiveTheme(pref, sysLight)
	if hwnd := a.resolveMainHWND(); hwnd != 0 {
		win32shell.ApplyWindowMicaAndTheme(hwnd, effective == "dark")
	} else {
		win32shell.ApplyWin32MenuTheme(effective == "dark")
	}

	if tray != nil {
		tray.UpdateState(a.buildTrayState())
	}

	a.emit("vane:daemon", DaemonStatePayload{
		Connected: true,
		PipeName:  a.client.PipeName(),
		Dev:       a.flags.Dev || snap.Dev,
	})
	a.emit("vane:theme", map[string]string{
		"themePref":      pref,
		"effectiveTheme": effective,
	})
	a.emit("vane:snapshot", snapCopy)
}

func (a *DesktopApp) alignUserSessionSysProxy(snap ipcclient.SnapshotView) {
	// Never mutate host HKCU WinINet when either --dev or snapshot.NoSystemProxy is true.
	if a.flags.Dev || snap.NoSystemProxy {
		return
	}
	mgr := sysproxy.NewManager(sysproxy.Options{
		NoSystemProxy: snap.NoSystemProxy,
		Backend:       a.sysBackend,
	})
	_ = mgr.AlignUserSession(
		snap.Local.TakeoverEnabled,
		snap.Local.TakeoverMethod,
		snap.Local.MixedPort,
		snap.HostNet,
	)
}

func (a *DesktopApp) streamLoop(ctx context.Context) {
	backoff := 600 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}

		events, err := a.client.Subscribe(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			cleanErr := redact.RedactText(err.Error())
			a.mu.Lock()
			a.connected = false
			a.daemonErr = cleanErr
			tray := a.tray
			a.mu.Unlock()

			if tray != nil {
				tray.UpdateState(a.buildTrayState())
			}
			a.emit("vane:daemon", DaemonStatePayload{
				Connected: false,
				PipeName:  a.client.PipeName(),
				Dev:       a.flags.Dev,
				Error:     cleanErr,
			})

			select {
			case <-ctx.Done():
				return
			case <-a.reconnectWake:
				backoff = 400 * time.Millisecond
				continue
			case <-time.After(backoff):
				if backoff < 2400*time.Millisecond {
					backoff += 600 * time.Millisecond
				}
				continue
			}
		}

		backoff = 600 * time.Millisecond
		firstFrame := true

		// Refresh UWP loopback status asynchronously once connected.
		go func() {
			rCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			if st, uerr := a.client.UWPLoopbackStatus(rCtx); uerr == nil {
				a.mu.Lock()
				a.uwpStatus = st
				a.mu.Unlock()
				a.emit("vane:uwp", st)
			}
		}()

		for ev := range events {
			switch ev.Type {
			case ipcclient.EventSnapshot:
				if ev.Snapshot != nil {
					// Align interactive user-session WinINet proxy on initial snapshot frame!
					a.applySnapshot(*ev.Snapshot, firstFrame)
					firstFrame = false
				}
			case ipcclient.EventTick:
				if ev.Tick != nil {
					// Strictly isolated 1Hz tick event subscribed only by leaf speed readout.
					a.emit("vane:tick", *ev.Tick)
				}
			case ipcclient.EventWarnings, ipcclient.EventError:
				msg := redact.RedactText(ev.Message)
				if msg != "" {
					a.emit("vane:notice", map[string]string{
						"type":    ev.Type,
						"message": msg,
					})
				}
			}
		}

		if ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		a.connected = false
		a.daemonErr = "与本地核心服务的连接已断开"
		tray := a.tray
		a.mu.Unlock()
		if tray != nil {
			tray.UpdateState(a.buildTrayState())
		}
		a.emit("vane:daemon", DaemonStatePayload{
			Connected: false,
			PipeName:  a.client.PipeName(),
			Dev:       a.flags.Dev,
			Error:     "与本地核心服务的连接已断开",
		})
	}
}

func (a *DesktopApp) buildTrayState() win32shell.TrayState {
	a.mu.RLock()
	connected := a.connected
	snap := a.latestSnap
	port := a.profile.MixedPort
	a.mu.RUnlock()

	if !connected || snap == nil {
		return win32shell.TrayState{
			Connected:   false,
			MixedPort:   port,
			MainTargets: []win32shell.MainTargetOption{{ID: "auto", Label: "自动优选"}},
		}
	}
	return DeriveTrayState(*snap)
}

// DeriveTrayState builds the native Win32 tray menu model from a SnapshotView.
func DeriveTrayState(snap ipcclient.SnapshotView) win32shell.TrayState {
	targets := []win32shell.MainTargetOption{
		{ID: "auto", Label: "自动优选"},
	}
	seen := map[string]struct{}{
		"auto":  {},
		"proxy": {},
	}
	var mainSelected string

	for _, g := range snap.Groups {
		if g.ID == "proxy" {
			mainSelected = g.Selected
			continue
		}
		if _, dup := seen[g.ID]; dup {
			continue
		}
		seen[g.ID] = struct{}{}
		label := strings.TrimSpace(g.Name)
		if label == "" {
			label = g.ID
		}
		targets = append(targets, win32shell.MainTargetOption{
			ID:    g.ID,
			Label: label,
		})
	}
	if mainSelected == "" {
		mainSelected = snap.Local.Selected["proxy"]
	}
	if mainSelected == "" {
		mainSelected = snap.Local.MainOutbound
	}
	if mainSelected == "" {
		mainSelected = "auto"
	}

	// If proxy is currently pinned to a specific single node, include it so checkmark shows cleanly.
	if _, ok := seen[mainSelected]; !ok {
		nodeLabel := mainSelected
		for _, n := range snap.Nodes {
			if n.Tag == mainSelected || n.ID == mainSelected {
				nodeLabel = n.Name
				break
			}
		}
		targets = append(targets, win32shell.MainTargetOption{
			ID:    mainSelected,
			Label: nodeLabel,
		})
	}

	port := snap.Local.MixedPort
	if port == 0 {
		port = buildinfo.ProdMixedPort
	}
	return win32shell.TrayState{
		Connected:       true,
		Running:         snap.Running,
		TakeoverEnabled: snap.Local.TakeoverEnabled,
		TakeoverMethod:  snap.Local.TakeoverMethod,
		Mode:            snap.Local.Mode,
		MixedPort:       port,
		MainSelected:    mainSelected,
		MainTargets:     targets,
	}
}

// --- Wails Bound RPC Methods (called by Frontend TypeScript) ---

// GetBootstrapState returns immediately (< 1ms) with cached/initial state so
// the UI mounts without any blocking startup splash screen.
func (a *DesktopApp) GetBootstrapState() BootstrapState {
	autoEnabled, _ := a.autoStart.IsEnabled()

	a.mu.RLock()
	defer a.mu.RUnlock()

	var snapCopy *ipcclient.SnapshotView
	if a.latestSnap != nil {
		s := *a.latestSnap
		snapCopy = &s
	}

	return BootstrapState{
		Version:        buildinfo.Version,
		Dev:            a.flags.Dev,
		PipeName:       a.client.PipeName(),
		Connected:      a.connected,
		DaemonError:    a.daemonErr,
		ThemePref:      a.themePref,
		EffectiveTheme: win32shell.ResolveEffectiveTheme(a.themePref, a.systemLight),
		AutoStart:      autoEnabled,
		Snapshot:       snapCopy,
		UWP:            a.uwpStatus,
	}
}

// ReconnectDaemon wakes the background Named Pipe subscription loop immediately
// and attempts an instant snapshot probe.
func (a *DesktopApp) ReconnectDaemon() (BootstrapState, error) {
	select {
	case a.reconnectWake <- struct{}{}:
	default:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if snap, err := a.client.Snapshot(ctx); err == nil {
		a.applySnapshot(snap, true)
	}
	return a.GetBootstrapState(), nil
}

// SetTakeover toggles master proxy takeover or switches between system-proxy and TUN,
// synchronously aligning interactive user-session WinINet settings.
func (a *DesktopApp) SetTakeover(enabled bool, method string) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snap, err := a.client.SetTakeover(ctx, enabled, method)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, true)
	return snap, nil
}

// SetMode switches routing mode between "rule", "global", and "direct".
func (a *DesktopApp) SetMode(mode string) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snap, err := a.client.SetMode(ctx, mode)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// SelectOutbound switches an outbound selector group in memory (0ms rebuild).
func (a *DesktopApp) SelectOutbound(groupID, targetID string) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	snap, err := a.client.SelectOutbound(ctx, groupID, targetID)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// ProbeLatency triggers concurrent URLTest latency measurement for target (group or node tag).
func (a *DesktopApp) ProbeLatency(target string) (map[string]uint16, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	lats, err := a.client.ProbeLatency(ctx, target)
	if err != nil {
		return nil, err
	}
	if snap, serr := a.client.Snapshot(ctx); serr == nil {
		a.applySnapshot(snap, false)
	}
	return lats, nil
}

// ProbeExit executes an on-demand Cloudflare trace exit IP/country/colo probe for nodeID.
func (a *DesktopApp) ProbeExit(nodeID string) (ipcclient.ExitInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	info, err := a.client.ProbeExit(ctx, nodeID)
	if err != nil {
		return ipcclient.ExitInfo{}, err
	}
	if snap, serr := a.client.Snapshot(ctx); serr == nil {
		a.applySnapshot(snap, false)
	}
	return info, nil
}

// SetRouteTarget updates routes[index].to in vane.yaml while preserving comments.
func (a *DesktopApp) SetRouteTarget(index int, to string) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	snap, err := a.client.SetRouteTarget(ctx, index, to)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// UpsertRoute adds or updates a routing exception rule in vane.yaml while preserving comments.
func (a *DesktopApp) UpsertRoute(match []string, to string) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	snap, err := a.client.UpsertRoute(ctx, config.MatchList(match), to)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// RemoveRoute deletes routes[index] from vane.yaml while preserving comments.
func (a *DesktopApp) RemoveRoute(index int) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	snap, err := a.client.RemoveRoute(ctx, index)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// GetConnections fetches active and recent closed connections for the Connections tab.
func (a *DesktopApp) GetConnections() (ipcclient.ConnectionsView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return a.client.Connections(ctx)
}

// CloseConnection terminates one active connection by ID.
func (a *DesktopApp) CloseConnection(id string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return a.client.CloseConnection(ctx, id)
}

// CloseAllConnections terminates all currently active connections.
func (a *DesktopApp) CloseAllConnections() (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	return a.client.CloseAllConnections(ctx)
}

// SetProviderEnabled toggles providers[].enabled in vane.yaml while preserving comments.
func (a *DesktopApp) SetProviderEnabled(id string, enabled bool) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snap, err := a.client.SetProviderEnabled(ctx, id, enabled)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// UpsertProvider adds or updates a subscription provider in vane.yaml while preserving comments.
func (a *DesktopApp) UpsertProvider(in ProviderInput) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	en := in.Enabled
	snap, err := a.client.UpsertProvider(ctx, config.ProviderConfig{
		ID:      strings.TrimSpace(in.ID),
		Name:    strings.TrimSpace(in.Name),
		Badge:   strings.TrimSpace(in.Badge),
		URL:     strings.TrimSpace(in.URL),
		Enabled: &en,
		Update:  strings.TrimSpace(in.Update),
	})
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// RemoveProvider deletes a subscription provider from vane.yaml while preserving comments.
func (a *DesktopApp) RemoveProvider(id string) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snap, err := a.client.RemoveProvider(ctx, id)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// RefreshProviders refreshes one or all enabled subscription providers.
func (a *DesktopApp) RefreshProviders(ids []string) ([]ipcclient.ProviderView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	views, err := a.client.RefreshProviders(ctx, ids)
	if snap, serr := a.client.Snapshot(ctx); serr == nil {
		a.applySnapshot(snap, false)
	}
	return views, err
}

// CopyProviderURL copies a provider's subscription URL to clipboard without exposing
// raw query tokens in visible DOM text.
func (a *DesktopApp) CopyProviderURL(providerID string) error {
	a.mu.RLock()
	snap := a.latestSnap
	a.mu.RUnlock()
	if snap == nil {
		return fmt.Errorf("核心尚未连接")
	}
	for _, p := range snap.Providers {
		if p.ID == providerID {
			return win32shell.SetClipboardText(p.URL)
		}
	}
	return fmt.Errorf("未找到订阅源 %q", providerID)
}

// CopyTerminalProxyCommand formats and copies PowerShell, CMD, or Bash proxy env commands.
func (a *DesktopApp) CopyTerminalProxyCommand(shell string) (string, error) {
	a.mu.RLock()
	port := a.profile.MixedPort
	if a.latestSnap != nil && a.latestSnap.Local.MixedPort > 0 {
		port = a.latestSnap.Local.MixedPort
	}
	a.mu.RUnlock()

	cmd, err := win32shell.BuildTerminalProxyCommand(shell, port)
	if err != nil {
		return "", err
	}
	if err := win32shell.SetClipboardText(cmd); err != nil {
		return cmd, err
	}
	return cmd, nil
}

// ConfigureSync saves WebDAV endpoint settings and seals credentials in SecretBox.
func (a *DesktopApp) ConfigureSync(in SyncConfigInput) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snap, err := a.client.ConfigureSync(ctx, coresync.Config{
		BaseURL:    strings.TrimSpace(in.BaseURL),
		RemotePath: strings.TrimSpace(in.RemotePath),
		Username:   strings.TrimSpace(in.Username),
		DeviceName: strings.TrimSpace(in.DeviceName),
	}, coresync.Secrets{
		Password:   in.Password,
		Passphrase: in.Passphrase,
	}, in.AutoSync)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// TestSyncConnection tests WebDAV connectivity and credentials.
func (a *DesktopApp) TestSyncConnection() error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return a.client.TestSyncConnection(ctx)
}

// RunSync executes "sync", "push", or "pull" (with optional force resolution for conflicts).
func (a *DesktopApp) RunSync(action string, force bool) (ipcclient.SyncOutcome, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	outcome, err := a.client.RunSync(ctx, action, force)
	if err != nil {
		return ipcclient.SyncOutcome{}, err
	}
	if outcome.Result != nil {
		if snap, serr := a.client.Snapshot(ctx); serr == nil {
			a.applySnapshot(snap, false)
		}
	}
	return outcome, nil
}

// SetLocalPortAndLan updates mixedPort and allowLan, then immediately refreshes
// user-session WinINet proxy settings so browsers point to the new port.
func (a *DesktopApp) SetLocalPortAndLan(mixedPort uint16, allowLan bool) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snap, err := a.client.SetLocalPortAndLan(ctx, mixedPort, allowLan)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, true)
	return snap, nil
}

// SetMCPAllowWrite updates the static MCP write-permission switch in local.json.
func (a *DesktopApp) SetMCPAllowWrite(allow bool) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	snap, err := a.client.SetMCPAllowWrite(ctx, allow)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// SetTheme updates local.json theme ("system" | "light" | "dark") and immediately
// synchronizes DWMWA_USE_IMMERSIVE_DARK_MODE + Win11 Mica backdrop.
func (a *DesktopApp) SetTheme(theme string) (string, error) {
	theme = strings.ToLower(strings.TrimSpace(theme))
	switch theme {
	case config.ThemeSystem, config.ThemeLight, config.ThemeDark:
	default:
		theme = config.ThemeSystem
	}

	a.mu.Lock()
	a.themePref = theme
	sysLight := a.systemLight
	connected := a.connected
	a.mu.Unlock()

	effective := win32shell.ResolveEffectiveTheme(theme, sysLight)
	if hwnd := a.resolveMainHWND(); hwnd != 0 {
		win32shell.ApplyWindowMicaAndTheme(hwnd, effective == "dark")
	} else {
		win32shell.ApplyWin32MenuTheme(effective == "dark")
	}
	a.emit("vane:theme", map[string]string{
		"themePref":      theme,
		"effectiveTheme": effective,
	})

	if connected {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if snap, err := a.client.SetTheme(ctx, theme); err == nil {
			a.applySnapshot(snap, false)
		}
	}
	return effective, nil
}

// SetAutoStart enables or disables login silent startup (--minimized).
func (a *DesktopApp) SetAutoStart(enabled bool) (bool, error) {
	if err := a.autoStart.SetEnabled(enabled); err != nil {
		return false, err
	}
	return a.autoStart.IsEnabled()
}

// FlushDNSCache wipes sing-box Fake-IP / DNS cache.db and hot-rebuilds the instance.
func (a *DesktopApp) FlushDNSCache() (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	snap, err := a.client.FlushDNSCache(ctx)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}

// GetUWPStatus queries installed and exempted UWP AppContainer counts.
func (a *DesktopApp) GetUWPStatus() (sysproxy.UWPStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	st, err := a.client.UWPLoopbackStatus(ctx)
	if err == nil {
		a.mu.Lock()
		a.uwpStatus = st
		a.mu.Unlock()
	}
	return st, err
}

// ExemptAllUWP exempts all installed UWP AppContainers for loopback proxy access.
func (a *DesktopApp) ExemptAllUWP() (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	count, err := a.client.ExemptAllUWP(ctx)
	if err != nil {
		return 0, err
	}
	if st, serr := a.client.UWPLoopbackStatus(ctx); serr == nil {
		a.mu.Lock()
		a.uwpStatus = st
		a.mu.Unlock()
		a.emit("vane:uwp", st)
	}
	return count, nil
}

// MigrateV1 previews (apply=false) or atomically applies (apply=true, writing .bak)
// one-shot v1 shared.json migration.
func (a *DesktopApp) MigrateV1(fromDir string, apply bool) (ipcclient.MigrateV1Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	res, err := a.client.MigrateV1(ctx, strings.TrimSpace(fromDir), apply)
	if err != nil {
		return ipcclient.MigrateV1Result{}, err
	}
	if apply {
		if snap, serr := a.client.Snapshot(ctx); serr == nil {
			a.applySnapshot(snap, false)
		}
	}
	return res, nil
}

// GetRawYAML reads raw vane.yaml bytes (with all user comments intact) for the built-in editor.
func (a *DesktopApp) GetRawYAML() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return a.client.GetRawYAML(ctx)
}

// ValidateYAML validates raw vane.yaml syntax and constraints (convertible cleanly on both connected & offline).
func (a *DesktopApp) ValidateYAML(raw string) YAMLCheckResult {
	// Fast in-process validation via core/config.ParseAndValidate first, then daemon check if connected.
	if _, err := config.ParseAndValidate([]byte(raw)); err != nil {
		return YAMLCheckResult{Valid: false, Error: err.Error()}
	}
	a.mu.RLock()
	connected := a.connected
	a.mu.RUnlock()
	if connected {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := a.client.ValidateYAML(ctx, raw); err != nil {
			return YAMLCheckResult{Valid: false, Error: err.Error()}
		}
	}
	return YAMLCheckResult{Valid: true}
}

// SaveRawYAML validates and atomically persists raw vane.yaml via vaned, preserving user comments.
func (a *DesktopApp) SaveRawYAML(raw string) (ipcclient.SnapshotView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	snap, err := a.client.SaveRawYAML(ctx, raw)
	if err != nil {
		return ipcclient.SnapshotView{}, err
	}
	a.applySnapshot(snap, false)
	return snap, nil
}
