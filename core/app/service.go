package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	gosync "sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	boxlog "github.com/sagernet/sing-box/log"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/redact"
	"github.com/vane-proxy/vane/core/sub"
	"github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/sysproxy"
)

const (
	cacheDBFileName          = "cache.db"
	exitCacheFileName        = "exits.json"
	defaultAutoCheckInterval = time.Minute
	defaultAutoSyncDebounce  = 2 * time.Second
)

// Options configures a dual-platform core app.Service instance.
type Options struct {
	Profile               buildinfo.Profile
	DataDir               string
	AssetsDir             string
	Platform              string // "windows" | "android" (defaults to runtime.GOOS)
	NoSystemProxy         bool   // combined with Profile.NoSystemProxy
	SecretBox             sync.SecretBox
	TailscaleAuthKeyStore TailscaleAuthKeyStore
	PlatformInterface     adapter.PlatformInterface
	PlatformLogWriter     boxlog.PlatformWriter
	SysProxyBackend       sysproxy.RegistryBackend
	UWPBackend            sysproxy.UWPBackend
	HTTPClient            *http.Client
	HostNetworkFunc       func() sysproxy.HostNetwork
	AutoRefreshTick       time.Duration
	AutoSyncDebounce      time.Duration
	ListenAddr            string
	DisableEngineStart    bool
	ForceAndroidTUN       bool
	// SplitProxyEngine runs this service as the Android restartable proxy
	// engine: it serves a private loopback mixed inbound and publishes a
	// guard plan for the resident VpnService process instead of opening TUN.
	SplitProxyEngine bool
}

// Service is the thread-safe core orchestrator shared by Windows vaned and
// Android gomobile bind.
type Service struct {
	profile       buildinfo.Profile
	dataDir       string
	assetsDir     string
	cacheDBPath   string
	platform      string
	noSystemProxy bool
	listenAddr    string
	disableEngine bool
	forceAndTUN   bool
	splitEngine   bool
	// splitEnginePort is the deterministic loopback mixed port owned by the
	// restartable Android engine process (0 outside split mode).
	splitEnginePort atomic.Uint32

	yamlFile    *config.YAMLFile
	localStore  *config.LocalStore
	cacheStore  *sub.CacheStore
	fetcher     *sub.Fetcher
	sysProxy    *sysproxy.Manager
	uwpBackend  sysproxy.UWPBackend
	syncMgr     *sync.Manager
	tsStore     TailscaleAuthKeyStore
	engineMgr   *engine.Manager
	hostNetFunc func() sysproxy.HostNetwork

	opMu     gosync.Mutex // serializes topology mutations, refreshes, sync, and rebuilds
	planMu   gosync.RWMutex
	lastPlan *compiler.CompilePlan
	lastHost sysproxy.HostNetwork

	exitMu    gosync.RWMutex
	exitCache map[string]engine.ExitInfo

	subMu       gosync.RWMutex
	nextSubID   uint64
	subscribers map[uint64]chan Event

	syncErrMu       gosync.RWMutex
	lastSyncErr     string
	autoSyncTrigger chan struct{}
	refreshBootCh   chan struct{}

	closeOnce gosync.Once
	stopCh    chan struct{}
	wg        gosync.WaitGroup
}

// NewService opens or initializes <dataDir>/vane.yaml, <dataDir>/local.json,
// subscription caches, E2EE WebDAV sync, WinINet sysproxy, compiles the initial
// plan, starts the embedded sing-box instance (unless DisableEngineStart is true),
// and launches 1Hz telemetry & periodic subscription refresh loops.
func NewService(ctx context.Context, opts Options) (*Service, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	profile := opts.Profile
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = strings.TrimSpace(profile.DataDir)
	}
	if dataDir == "" {
		return nil, errors.New("app: DataDir is required")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("app: create dataDir %s: %w", dataDir, err)
	}

	platformName := strings.ToLower(strings.TrimSpace(opts.Platform))
	if platformName == "" {
		platformName = runtime.GOOS
	}
	noSysProxy := profile.NoSystemProxy || opts.NoSystemProxy
	profile.NoSystemProxy = noSysProxy
	profile.DataDir = dataDir
	if profile.MixedPort == 0 {
		if profile.Dev {
			profile.MixedPort = buildinfo.DevMixedPort
		} else {
			profile.MixedPort = buildinfo.ProdMixedPort
		}
	}

	migrateLegacyV1IfNeeded(dataDir)

	yamlFile, err := config.OpenYAMLFile(filepath.Join(dataDir, config.YAMLFileName))
	if err != nil {
		return nil, err
	}
	localStore, err := config.NewLocalStore(dataDir, profile.MixedPort)
	if err != nil {
		return nil, err
	}
	cacheStore, err := sub.NewCacheStore(dataDir)
	if err != nil {
		return nil, err
	}
	fetcher := sub.NewFetcher(cacheStore, opts.HTTPClient)

	secretBox := opts.SecretBox
	if secretBox == nil {
		secretBox = sync.NewPlatformSecretBox()
	}
	tsStore := opts.TailscaleAuthKeyStore
	if tsStore == nil {
		tsStore = NewSecretBoxTailscaleStore(dataDir, secretBox)
	}
	if platformName == compiler.PlatformAndroid {
		storedKey, _ := tsStore.LoadAuthKey()
		enrolledState, stateMagic := InspectTailscaleState(dataDir)
		hasCred := strings.TrimSpace(storedKey) != "" || enrolledState
		curLocal := localStore.Get()
		if (hasCred && !curLocal.Tailscale.CredentialStored) ||
			(curLocal.Tailscale.MagicDNSSuffix == "" && stateMagic != "") {
			_ = localStore.Update(func(c *config.LocalConfig) error {
				if hasCred {
					c.Tailscale.CredentialStored = true
				}
				if c.Tailscale.MagicDNSSuffix == "" && stateMagic != "" {
					c.Tailscale.MagicDNSSuffix = stateMagic
				}
				return nil
			})
		}
	}

	sysProxyMgr := sysproxy.NewManager(sysproxy.Options{
		NoSystemProxy: noSysProxy,
		Backend:       opts.SysProxyBackend,
	})

	engineMgr := engine.NewManager(engine.ManagerOptions{
		DataDir:           dataDir,
		PlatformInterface: opts.PlatformInterface,
		PlatformLogWriter: opts.PlatformLogWriter,
	})

	s := &Service{
		profile:         profile,
		dataDir:         dataDir,
		assetsDir:       strings.TrimSpace(opts.AssetsDir),
		cacheDBPath:     filepath.Join(dataDir, cacheDBFileName),
		platform:        platformName,
		noSystemProxy:   noSysProxy,
		listenAddr:      strings.TrimSpace(opts.ListenAddr),
		disableEngine:   opts.DisableEngineStart,
		forceAndTUN:     opts.ForceAndroidTUN,
		splitEngine:     opts.SplitProxyEngine,
		yamlFile:        yamlFile,
		localStore:      localStore,
		cacheStore:      cacheStore,
		fetcher:         fetcher,
		sysProxy:        sysProxyMgr,
		uwpBackend:      opts.UWPBackend,
		tsStore:         tsStore,
		engineMgr:       engineMgr,
		hostNetFunc:     opts.HostNetworkFunc,
		exitCache:       loadPersistedExitCache(dataDir),
		subscribers:     make(map[uint64]chan Event),
		autoSyncTrigger: make(chan struct{}, 1),
		refreshBootCh:   make(chan struct{}, 1),
		stopCh:          make(chan struct{}),
	}
	if s.hostNetFunc == nil {
		if s.platform == compiler.PlatformWindows {
			s.hostNetFunc = sysproxy.DetectHostNetwork
		} else {
			s.hostNetFunc = func() sysproxy.HostNetwork { return sysproxy.HostNetwork{} }
		}
	}

	syncMgr, err := sync.NewManager(sync.ManagerOptions{
		DataDir:      dataDir,
		ConfigPath:   yamlFile.Path(),
		SecretBox:    secretBox,
		ProxyURLFunc: s.activeLocalProxyURL,
		HTTPClient:   opts.HTTPClient,
		ValidateFunc: func(raw []byte) error {
			_, err := config.ParseAndValidate(raw)
			return err
		},
	})
	if err != nil {
		_ = engineMgr.Close()
		return nil, err
	}
	s.syncMgr = syncMgr

	if err := s.compileAndApply(ctx); err != nil {
		_ = engineMgr.Close()
		return nil, err
	}

	refreshTick := opts.AutoRefreshTick
	if refreshTick <= 0 {
		refreshTick = defaultAutoCheckInterval
	}
	autoSyncDebounce := opts.AutoSyncDebounce
	if autoSyncDebounce <= 0 {
		autoSyncDebounce = defaultAutoSyncDebounce
	}
	s.wg.Add(3)
	go s.tickBroadcastLoop()
	go s.autoRefreshLoop(refreshTick)
	go s.autoSyncLoop(autoSyncDebounce)

	return s, nil
}

// Engine returns the underlying embedded sing-box Manager.
func (s *Service) Engine() *engine.Manager {
	return s.engineMgr
}

// SysProxy returns the underlying WinINet system proxy Manager.
func (s *Service) SysProxy() *sysproxy.Manager {
	return s.sysProxy
}

// DataDir returns the service's active data directory.
func (s *Service) DataDir() string {
	return s.dataDir
}

// MCPAllowWrite reports whether local static MCP write permission is enabled.
func (s *Service) MCPAllowWrite() bool {
	return s.localStore.Get().MCPAllowWrite
}

// Snapshot returns the full, unredacted runtime projection (for trusted local GUI).
func (s *Service) Snapshot() SnapshotView {
	cfg, err := s.yamlFile.Load()
	if err != nil || cfg == nil {
		cfg = &config.Config{}
	}
	local := s.localStore.Get()

	s.planMu.RLock()
	plan := s.lastPlan
	hostNet := s.lastHost
	s.planMu.RUnlock()

	liveGroups := s.engineMgr.GroupStates()
	latencies := s.engineMgr.Latencies()

	s.exitMu.RLock()
	exits := make(map[string]engine.ExitInfo, len(s.exitCache))
	for k, v := range s.exitCache {
		exits[k] = v
	}
	s.exitMu.RUnlock()

	providers := s.buildProviderViews(cfg.Providers)

	var (
		groups        []compiler.GroupView
		nodes         []NodeStatusView
		routes        []compiler.RouteView
		ruleTable     *RuleTableSummary
		warnings      []string
		mainOut       = "direct"
		tunEnabled    bool
		fakeIPEnabled bool
		tsMode        string
	)
	if plan != nil {
		mainOut = plan.MainOutbound
		tunEnabled = plan.TUNEnabled
		fakeIPEnabled = plan.FakeIPEnabled
		tsMode = plan.TailscaleMode
		warnings = append([]string(nil), plan.Warnings...)

		groups = make([]compiler.GroupView, len(plan.Groups))
		for i, g := range plan.Groups {
			g.Members = append([]string(nil), g.Members...)
			g.ConfiguredNodes = append([]string(nil), g.ConfiguredNodes...)
			if live, ok := liveGroups[g.ID]; ok && live != "" {
				g.Selected = live
			} else if sel, ok := local.Selected[g.ID]; ok && slices.Contains(g.Members, sel) {
				g.Selected = sel
			}
			groups[i] = g
		}

		nodes = make([]NodeStatusView, len(plan.Nodes))
		for i, n := range plan.Nodes {
			nv := NodeStatusView{
				Tag:         n.Tag,
				ID:          n.ID,
				Name:        n.Name,
				SourceID:    n.SourceID,
				SourceBadge: n.SourceBadge,
				Protocol:    n.Protocol,
				Region:      n.Region,
				LatencyMs:   latencies[n.Tag],
			}
			if ex, ok := exits[n.Tag]; ok {
				exCopy := ex
				nv.Exit = &exCopy
				if (nv.Region == "" || strings.EqualFold(nv.Region, sub.RegionOther)) && strings.TrimSpace(ex.Country) != "" {
					nv.Region = strings.ToUpper(strings.TrimSpace(ex.Country))
				}
			}
			nodes[i] = nv
		}

		if plan.FlatRules {
			enabled := 0
			for _, c := range plan.RuleTargets {
				enabled += c.Count
			}
			ruleTable = &RuleTableSummary{Total: plan.RuleCount, Enabled: enabled, Targets: append([]compiler.RuleTargetCount(nil), plan.RuleTargets...)}
		} else {
			routes = make([]compiler.RouteView, len(plan.Routes))
			for i, r := range plan.Routes {
				if len(r.Match) <= 32 {
					r.Match = append(config.MatchList(nil), r.Match...)
				} else {
					// Legacy compatibility only: large route group bodies are
					// never pushed in snapshots either.
					r.Match = nil
				}
				routes[i] = r
			}
		}
	}

	var startedPtr *time.Time
	if st := s.engineMgr.StartedAt(); !st.IsZero() {
		stCopy := st
		startedPtr = &stCopy
	}

	sysStatus, _ := s.sysProxy.Inspect(local.MixedPort)
	syncStatus, _ := s.syncMgr.Status()
	if lastErr := s.getLastSyncError(); lastErr != "" {
		syncStatus.LastError = lastErr
	}

	cfgView := *cfg
	cfgView.Rules = nil
	if len(cfgView.Routes) > 0 {
		cfgView.Routes = append([]config.RouteRuleConfig(nil), cfgView.Routes...)
		for i := range cfgView.Routes {
			if len(cfgView.Routes[i].Match) > 32 {
				cfgView.Routes[i].Match = nil
				cfgView.Routes[i].Exclude = nil
			}
		}
	}
	return SnapshotView{
		Version:       buildinfo.Version,
		Platform:      s.platform,
		Dev:           s.profile.Dev,
		NoSystemProxy: s.noSystemProxy,
		Running:       s.engineMgr.Running(),
		StartedAt:     startedPtr,
		MainOutbound:  mainOut,
		TUNEnabled:    tunEnabled,
		FakeIPEnabled: fakeIPEnabled,
		TailscaleMode: tsMode,
		Local:         local,
		Config:        cfgView,
		Providers:     providers,
		Groups:        groups,
		Nodes:         nodes,
		Routes:        routes,
		RuleTable:     ruleTable,
		Warnings:      warnings,
		Traffic:       s.engineMgr.Tracker().Snapshot(),
		SysProxy:      sysStatus,
		HostNet:       hostNet,
		Sync:          syncStatus,
	}
}

// RedactedSnapshot returns a deep-redacted SnapshotView where all provider URLs,
// WebDAV URLs, inline credentials, warnings, and errors are scrubbed via core/redact.
func (s *Service) RedactedSnapshot() SnapshotView {
	return s.Snapshot().Redacted()
}

// Tick returns the lightweight 1Hz bandwidth and connection counter snapshot.
func (s *Service) Tick() TickView {
	tr := s.engineMgr.Tracker().Snapshot()
	return TickView{
		Running:     s.engineMgr.Running(),
		Timestamp:   time.Now().Unix(),
		UpBps:       tr.UpBps,
		DownBps:     tr.DownBps,
		SessionUp:   tr.SessionUp,
		SessionDown: tr.SessionDown,
		TodayUp:     tr.TodayUp,
		TodayDown:   tr.TodayDown,
		ActiveConns: tr.ActiveConns,
	}
}

// Subscribe registers a non-blocking event stream listener for snapshot changes
// and 1Hz telemetry ticks, returning the event channel and an unsubscribe func.
func (s *Service) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 32)
	s.subMu.Lock()
	s.nextSubID++
	id := s.nextSubID
	s.subscribers[id] = ch
	s.subMu.Unlock()

	var once gosync.Once
	unsub := func() {
		once.Do(func() {
			s.subMu.Lock()
			if existing, ok := s.subscribers[id]; ok {
				delete(s.subscribers, id)
				close(existing)
			}
			s.subMu.Unlock()
		})
	}
	return ch, unsub
}

// SetTakeover toggles OS-level traffic takeover and takeover method ("system-proxy" | "tun"),
// rebuilding sing-box only when TUN topology changes and aligning WinINet system proxy.
func (s *Service) SetTakeover(ctx context.Context, enabled bool, method string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	prev := s.localStore.Get()
	nextMethod := strings.TrimSpace(method)
	if nextMethod == "" {
		nextMethod = prev.TakeoverMethod
	}
	if nextMethod != config.TakeoverSystemProxy && nextMethod != config.TakeoverTUN {
		return fmt.Errorf("app: invalid takeover method %q", method)
	}

	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = enabled
		c.TakeoverMethod = nextMethod
		return nil
	}); err != nil {
		return err
	}

	prevTUN := s.requiresTUN(prev)
	nextLocal := s.localStore.Get()
	nextTUN := s.requiresTUN(nextLocal)

	if prevTUN != nextTUN || (!s.disableEngine && !s.engineMgr.Running()) {
		if err := s.compileAndApplyLocked(ctx); err != nil {
			return err
		}
	} else {
		if err := s.alignSystemProxyLocked(nextLocal); err != nil {
			return err
		}
	}

	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// AlignSystemProxy idempotently aligns the current user's WinINet system proxy
// with local.json (used on Windows GUI tray startup and after state transitions).
func (s *Service) AlignSystemProxy() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.alignSystemProxyLocked(s.localStore.Get())
}

// SetMode switches routing mode ("rule" | "global" | "direct") and rebuilds sing-box.
func (s *Service) SetMode(ctx context.Context, mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case config.ModeRule, config.ModeGlobal, config.ModeDirect:
	default:
		return fmt.Errorf("app: invalid routing mode %q (expected rule, global, or direct)", mode)
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.Mode = mode
		return nil
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// SelectOutbound switches groupID (default "proxy") to targetID directly in memory
// on the running Selector without restarting sing-box, and persists to local.json.
func (s *Service) SelectOutbound(_ context.Context, groupID, targetID string) error {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		groupID = "proxy"
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return errors.New("app: target outbound ID is required")
	}
	isProxySelection := strings.EqualFold(groupID, "proxy")

	s.opMu.Lock()
	defer s.opMu.Unlock()

	if isProxySelection && strings.EqualFold(targetID, "direct") {
		cfg, err := s.yamlFile.Load()
		if err != nil {
			return err
		}
		if cfg.ProxyFailClosedEnabled() {
			return errors.New("app: proxy_fail_closed forbids selecting direct as the main outbound; use mode direct to leave proxy routing deliberately")
		}
	}

	if s.engineMgr.Running() {
		if err := s.engineMgr.SelectOutbound(groupID, targetID); err != nil {
			return err
		}
	} else {
		if err := s.validateSelectionAgainstPlan(groupID, targetID); err != nil {
			return err
		}
	}

	if isProxySelection {
		if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
			return config.SetMainOutbound(raw, targetID)
		}); err != nil {
			return err
		}
	}

	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		if c.Selected == nil {
			c.Selected = make(map[string]string)
		}
		c.Selected[groupID] = targetID
		if isProxySelection {
			c.MainOutbound = targetID
		}
		return nil
	}); err != nil {
		return err
	}

	// Keep lastPlan's Selections map in sync for Explain() and subsequent flushes.
	s.planMu.Lock()
	if s.lastPlan != nil {
		if s.lastPlan.Selections == nil {
			s.lastPlan.Selections = make(map[string]string)
		}
		s.lastPlan.Selections[groupID] = targetID
		for i := range s.lastPlan.Groups {
			if strings.EqualFold(s.lastPlan.Groups[i].ID, groupID) {
				s.lastPlan.Groups[i].Selected = targetID
			}
		}
	}
	s.planMu.Unlock()

	if isProxySelection {
		s.scheduleAutoSync()
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// RefreshProviders fetches and caches remote subscription nodes for ids (or all
// enabled providers when ids is empty), preserving last-known-good caches on
// single-source failure, and rebuilds sing-box.
func (s *Service) RefreshProviders(ctx context.Context, ids []string) ([]ProviderView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	cfg, err := s.yamlFile.Load()
	if err != nil {
		return nil, err
	}

	var targets []config.ProviderConfig
	if len(ids) == 0 {
		for _, p := range cfg.Providers {
			if p.IsEnabled() {
				targets = append(targets, p)
			}
		}
	} else {
		want := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			if t := strings.ToLower(strings.TrimSpace(id)); t != "" {
				want[t] = struct{}{}
			}
		}
		for _, p := range cfg.Providers {
			if _, ok := want[strings.ToLower(p.ID)]; ok {
				targets = append(targets, p)
			}
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("%w: providers %v", config.ErrNotFound, ids)
		}
	}

	proxyURL := s.activeLocalProxyURL()
	var refreshErrs []error
	for _, p := range targets {
		if _, ferr := s.fetcher.RefreshProvider(ctx, p, proxyURL); ferr != nil {
			refreshErrs = append(refreshErrs, ferr)
		}
	}

	if err := s.compileAndApplyLocked(ctx); err != nil {
		return s.buildProviderViews(cfg.Providers), errors.Join(append(refreshErrs, err)...)
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return s.buildProviderViews(cfg.Providers), errors.Join(refreshErrs...)
}

// SetProviderEnabled toggles providers[id].enabled in vane.yaml (preserving all
// comments) and rebuilds sing-box.
func (s *Service) SetProviderEnabled(ctx context.Context, id string, enabled bool) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.SetProviderEnabled(raw, id, enabled)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// UpsertProvider inserts or updates a subscription provider in vane.yaml
// (preserving comments) and rebuilds sing-box.
func (s *Service) UpsertProvider(ctx context.Context, p config.ProviderConfig) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.UpsertProvider(raw, p)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// RemoveProvider deletes providers[id] from vane.yaml, deletes its local cache
// file, and rebuilds sing-box.
func (s *Service) RemoveProvider(ctx context.Context, id string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.RemoveProvider(raw, id)
	}); err != nil {
		return err
	}
	_ = s.cacheStore.Remove(id)
	s.pruneProviderExitCache(id)
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// UpsertOutboundGroup inserts or updates a custom outbound group in vane.yaml
// (preserving 100% of comments), serially rebuilds sing-box, and broadcasts Snapshot.
func (s *Service) UpsertOutboundGroup(ctx context.Context, g config.OutboundGroupConfig) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.UpsertOutboundGroup(raw, g)
	}); err != nil {
		return err
	}
	if targetID := strings.TrimSpace(g.ID); targetID != "" && strings.EqualFold(strings.TrimSpace(g.Type), config.OutboundTypeSelect) && len(g.Nodes) == 1 {
		_ = s.localStore.Update(func(c *config.LocalConfig) error {
			for k := range c.Selected {
				if strings.EqualFold(k, targetID) {
					delete(c.Selected, k)
				}
			}
			return nil
		})
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// RemoveOutboundGroup deletes outbounds[id] from vane.yaml (preserving comments),
// falls back MainOutbound to "auto" if the removed group was the active main
// outbound, serially rebuilds sing-box, and broadcasts Snapshot.
func (s *Service) RemoveOutboundGroup(ctx context.Context, id string) error {
	targetID := strings.TrimSpace(id)
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.RemoveOutboundGroup(raw, targetID)
	}); err != nil {
		return err
	}

	curLocal := s.localStore.Get()
	needLocalReset := strings.EqualFold(curLocal.MainOutbound, targetID) ||
		strings.EqualFold(curLocal.Selected["proxy"], targetID)
	if !needLocalReset {
		for k := range curLocal.Selected {
			if strings.EqualFold(k, targetID) {
				needLocalReset = true
				break
			}
		}
	}
	if needLocalReset {
		if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
			cfg, err := config.ParseAndValidate(raw)
			if err != nil {
				return nil, err
			}
			if strings.EqualFold(strings.TrimSpace(cfg.MainOutbound), targetID) {
				return config.SetMainOutbound(raw, config.DefaultMainOutbound)
			}
			return raw, nil
		}); err != nil {
			return err
		}
		_ = s.localStore.Update(func(c *config.LocalConfig) error {
			if strings.EqualFold(c.MainOutbound, targetID) {
				c.MainOutbound = config.DefaultMainOutbound
			}
			if c.Selected != nil {
				if strings.EqualFold(c.Selected["proxy"], targetID) {
					c.Selected["proxy"] = config.DefaultMainOutbound
				}
				for k := range c.Selected {
					if strings.EqualFold(k, targetID) {
						delete(c.Selected, k)
					}
				}
			}
			return nil
		})
	}

	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// SetRouteTarget updates routes[index].to in vane.yaml (preserving comments)
// and rebuilds sing-box.
func (s *Service) SetRouteTarget(ctx context.Context, index int, to string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		cfg, err := config.ParseAndValidate(raw)
		if err != nil {
			return nil, err
		}
		if cfg.Routing != nil {
			return nil, fmt.Errorf("app: rules in block/direct groups have a fixed exit; proxy is the default and cannot own rules")
		}
		return config.SetRouteTarget(raw, index, to)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// UpsertRoute inserts or updates an exception route in vane.yaml (preserving
// comments) and rebuilds sing-box.
func (s *Service) UpsertRoute(ctx context.Context, match config.MatchList, to string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	match, err := compiler.MaterializeMatchList(s.assetsDir, match)
	if err != nil {
		return err
	}
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		cfg, err := config.ParseAndValidate(raw)
		if err != nil {
			return nil, err
		}
		if cfg.Routing != nil {
			group := strings.ToLower(strings.TrimSpace(to))
			if group != "block" && group != "direct" {
				return nil, fmt.Errorf("app: grouped routing accepts only exit group block or direct; proxy is the default exit")
			}
			return config.AddGroupRule(raw, group, config.GroupRuleConfig{Match: match})
		}
		return config.UpsertRoute(raw, match, to)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// UpdateRouteRules updates routes[index].match and routes[index].exclude in
// vane.yaml (preserving comments, removing exclude: when empty) and rebuilds sing-box.
func (s *Service) UpdateRouteRules(ctx context.Context, index int, match, exclude config.MatchList) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	expandedMatch, err := compiler.MaterializeMatchList(s.assetsDir, match)
	if err != nil {
		return err
	}
	match = expandedMatch
	if len(exclude) > 0 {
		expandedExclude, xerr := compiler.MaterializeMatchList(s.assetsDir, exclude)
		if xerr != nil {
			return xerr
		}
		exclude = expandedExclude
	}
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		cfg, err := config.ParseAndValidate(raw)
		if err != nil {
			return nil, err
		}
		if cfg.Routing != nil {
			return config.ReplaceGroupRule(raw, index, config.GroupRuleConfig{Match: match, Exclude: exclude})
		}
		return config.UpdateRouteRules(raw, index, match, exclude)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// AddRouteRule appends individual rules to routes[index].match. A ruleset
// reference is accepted only as explicit import input and is immediately
// replaced by its point-in-time snapshot; no reference is persisted.
func (s *Service) AddRouteRule(ctx context.Context, index int, token string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	expanded, err := compiler.MaterializeMatchList(s.assetsDir, config.MatchList{token})
	if err != nil {
		return err
	}
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.AppendRouteRules(raw, index, expanded)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// RemoveRouteRule deletes one individual rule from routes[index].match. The
// row's origin is irrelevant: imported snapshot rules and manually added rules
// are removed by the same operation.
func (s *Service) RemoveRouteRule(ctx context.Context, index int, token string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if kind, _, err := config.ParseMatchToken(token); err != nil {
		return err
	} else if kind == config.MatchRuleset {
		return fmt.Errorf("app: ruleset references are not persisted rules and cannot be removed")
	}
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.RemoveRouteRule(raw, index, token)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// InspectRoute returns the white-box unpacked rules, sources, user overrides,
// and live search/probe verdict for routes[index].
func (s *Service) InspectRoute(index int, query string, limit int) (compiler.RouteInspectView, error) {
	s.planMu.RLock()
	plan := s.lastPlan
	s.planMu.RUnlock()

	if plan == nil {
		cfg, err := s.yamlFile.Load()
		if err != nil {
			return compiler.RouteInspectView{}, err
		}
		plan, err = compiler.Compile(context.Background(), s.buildCompileInput(cfg, s.localStore.Get(), s.hostNetFunc()))
		if err != nil {
			return compiler.RouteInspectView{}, err
		}
	}
	return compiler.InspectRoute(plan, index, query, limit)
}

// RouteRules returns one bounded page of the individual rules stored in
// routes[index]. Every row is user-owned and editable regardless of whether it
// originally came from an imported rule-set snapshot or was typed later.
func (s *Service) RouteRules(index int, query string, offset, limit int) (RouteRulesPage, error) {
	cfg, err := s.yamlFile.Load()
	if err != nil {
		return RouteRulesPage{}, err
	}
	if cfg.Routing != nil {
		return RouteRulesPage{}, fmt.Errorf("app: route %d not found in flat routes", index)
	}
	if index < 0 || index >= len(cfg.Routes) {
		return RouteRulesPage{}, fmt.Errorf("%w: route index %d", config.ErrNotFound, index)
	}
	if limit <= 0 {
		limit = 80
	} else if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	r := cfg.Routes[index]
	q := strings.ToLower(strings.TrimSpace(query))
	page := RouteRulesPage{Index: index, Target: r.To, Total: len(r.Match), Query: strings.TrimSpace(query), Limit: limit}
	if compiler.ContainsRulesetReference(r.Match) {
		return RouteRulesPage{}, fmt.Errorf("app: route %d still contains unmaterialized ruleset references", index)
	}
	start := offset
	seenMatched := 0
	rules := make([]string, 0, limit)
	for i, tok := range r.Match {
		if q != "" && !strings.Contains(strings.ToLower(tok), q) {
			continue
		}
		if seenMatched >= start && len(rules) < limit {
			rules = append(rules, tok)
		}
		seenMatched++
		if seenMatched >= start+limit {
			page.Truncated = true
			_ = i
		}
	}
	// There may be more matches beyond the point where the page filled.
	if !page.Truncated {
		page.Truncated = start+len(rules) < seenMatched
	}
	if seenMatched < start {
		start = seenMatched
	}
	page.Offset = start
	page.Matched = seenMatched
	page.Rules = rules
	return page, nil
}

// RuleTable returns one bounded page of the single ordered rule table. Rows
// carry their own target; target is an optional filter, not a group.
func (s *Service) RuleTable(query, target string, offset, limit int) (RuleTablePage, error) {
	cfg, err := s.yamlFile.Load()
	if err != nil {
		return RuleTablePage{}, err
	}
	if len(cfg.Routes) > 0 || cfg.Routing != nil {
		return RuleTablePage{}, fmt.Errorf("app: policy still uses legacy rule groups; migrate to the ordered rules table first")
	}
	if limit <= 0 {
		limit = 80
	} else if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	q := strings.ToLower(strings.TrimSpace(query))
	tf := strings.ToLower(strings.TrimSpace(target))
	page := RuleTablePage{Total: len(cfg.Rules), Query: strings.TrimSpace(query), Target: strings.TrimSpace(target), Limit: limit}
	rows := make([]RuleRow, 0, limit)
	matched := 0
	for i, r := range cfg.Rules {
		if tf != "" && strings.ToLower(r.To) != tf {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Value), q) {
			continue
		}
		if matched >= offset && len(rows) < limit {
			rows = append(rows, RuleRow{Index: i, Value: r.Value, To: r.To, Disabled: r.Disabled})
		}
		matched++
	}
	page.Matched = matched
	page.Offset = offset
	if page.Offset > matched {
		page.Offset = matched
	}
	page.Rules = rows
	page.Truncated = page.Offset+len(rows) < matched
	return page, nil
}

func (s *Service) finishRuleEditLocked(ctx context.Context) error {
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// AddRule appends one or more rows to the single ordered table. A ruleset
// reference is accepted only as explicit import input and expands immediately
// into individual rows that all carry to. Existing values are not duplicated.
func (s *Service) AddRule(ctx context.Context, value, to string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	to = strings.TrimSpace(to)
	if to == "" {
		return fmt.Errorf("app: rule target cannot be empty")
	}
	expanded, err := compiler.MaterializeMatchList(s.assetsDir, config.MatchList{value})
	if err != nil {
		return err
	}
	cfg, err := s.yamlFile.Load()
	if err != nil {
		return err
	}
	if len(cfg.Routes) > 0 || cfg.Routing != nil {
		return fmt.Errorf("app: legacy grouped policy must be migrated before adding ordered rules")
	}
	seen := make(map[string]struct{}, len(cfg.Rules))
	for _, r := range cfg.Rules {
		seen[strings.ToLower(r.Value)] = struct{}{}
	}
	rows := make([]config.IndividualRuleConfig, 0, len(expanded))
	for _, tok := range expanded {
		key := strings.ToLower(tok)
		if strings.HasPrefix(key, config.MatchRegex+":") {
			key = tok
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		rows = append(rows, config.IndividualRuleConfig{Value: tok, To: to})
	}
	if len(rows) == 0 {
		return nil
	}
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.AppendRules(raw, rows)
	}); err != nil {
		return err
	}
	return s.finishRuleEditLocked(ctx)
}

// RemoveRule deletes one row by global zero-based index.
func (s *Service) RemoveRule(ctx context.Context, index int, expectedValue string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.RemoveRuleAt(raw, index, expectedValue)
	}); err != nil {
		return err
	}
	return s.finishRuleEditLocked(ctx)
}

// SetRuleTarget edits only the target column of one user rule row.
func (s *Service) SetRuleTarget(ctx context.Context, index int, to string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.SetRuleTarget(raw, index, to)
	}); err != nil {
		return err
	}
	return s.finishRuleEditLocked(ctx)
}

// MoveRule moves a row one step earlier (-1) or later (+1), changing priority.
func (s *Service) MoveRule(ctx context.Context, index, delta int) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		return config.MoveRule(raw, index, delta)
	}); err != nil {
		return err
	}
	return s.finishRuleEditLocked(ctx)
}

// RemoveRoute deletes routes[index] from vane.yaml (preserving comments) and
// rebuilds sing-box.
func (s *Service) RemoveRoute(ctx context.Context, index int) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.Mutate(func(raw []byte) ([]byte, error) {
		cfg, err := config.ParseAndValidate(raw)
		if err != nil {
			return nil, err
		}
		if cfg.Routing != nil {
			return config.RemoveGroupRule(raw, index)
		}
		return config.RemoveRoute(raw, index)
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// GetRawYAML reads raw unredacted vane.yaml bytes for the trusted local GUI/CLI
// editor. MUST NEVER be exposed as an MCP tool.
func (s *Service) GetRawYAML() ([]byte, error) {
	return s.yamlFile.LoadRaw()
}

// ValidateYAML validates raw vane.yaml syntax, schema constraints, and dry-run
// sing-box v1.14.9 compilation without mutating disk or restarting the engine.
func (s *Service) ValidateYAML(raw []byte) error {
	cfg, err := config.ParseAndValidate(raw)
	if err != nil {
		return err
	}
	_, err = compiler.Compile(context.Background(), s.buildCompileInput(cfg, s.localStore.Get(), s.hostNetFunc()))
	return err
}

// materializeRawYAML replaces any legacy ruleset references in flat routes
// with their individual rule snapshots. Already materialized policies pass
// through byte-for-byte unchanged, so this is cheap and idempotent.
func (s *Service) materializeRawYAML(raw []byte, requireAssets bool) ([]byte, error) {
	cfg, err := config.ParseAndValidate(raw)
	if err != nil {
		return nil, err
	}
	if cfg.Routing != nil || len(cfg.Routes) == 0 {
		return raw, nil
	}
	if !requireAssets && !rulesAssetsAvailable(s.assetsDir) {
		// Minimal test profiles or a damaged install without the import catalog
		// can still boot a legacy config in compatibility mode.
		return raw, nil
	}
	out := raw
	for i, r := range cfg.Routes {
		match, exclude := r.Match, r.Exclude
		changed := false
		if compiler.ContainsRulesetReference(match) {
			expanded, merr := compiler.MaterializeMatchList(s.assetsDir, match)
			if merr != nil {
				return nil, fmt.Errorf("app: materialize routes[%d].match: %w", i, merr)
			}
			match = expanded
			changed = true
		}
		if compiler.ContainsRulesetReference(exclude) {
			expanded, xerr := compiler.MaterializeMatchList(s.assetsDir, exclude)
			if xerr != nil {
				return nil, fmt.Errorf("app: materialize routes[%d].exclude: %w", i, xerr)
			}
			exclude = expanded
			changed = true
		}
		if !changed {
			continue
		}
		next, uerr := config.UpdateRouteRules(out, i, match, exclude)
		if uerr != nil {
			return nil, uerr
		}
		out = next
	}
	return out, nil
}

func rulesAssetsAvailable(assetsDir string) bool {
	dir := strings.TrimSpace(assetsDir)
	if dir == "" {
		return false
	}
	for _, candidate := range []string{filepath.Join(dir, "rules"), dir} {
		if entries, err := os.ReadDir(candidate); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".srs") {
					return true
				}
			}
		}
	}
	return false
}

// SaveRawYAML validates raw vane.yaml, atomically persists it to disk, and
// rebuilds sing-box.
func (s *Service) SaveRawYAML(ctx context.Context, raw []byte) error {
	normalized, err := s.materializeRawYAML(raw, true)
	if err != nil {
		return err
	}
	raw = normalized
	if err := s.ValidateYAML(raw); err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.yamlFile.SaveRaw(raw); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.scheduleAutoSync()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// SetLocalPortAndLan updates mixedPort and allowLan in local.json, rebuilds
// sing-box, and realigns WinINet system proxy.
func (s *Service) SetLocalPortAndLan(ctx context.Context, mixedPort uint16, allowLan bool) error {
	if mixedPort == 0 {
		return errors.New("app: mixedPort must be > 0")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	prev := s.localStore.Get()
	if prev.MixedPort != mixedPort {
		_ = s.sysProxy.Disable(prev.MixedPort)
	}
	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.MixedPort = mixedPort
		c.AllowLan = allowLan
		return nil
	}); err != nil {
		return err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		return err
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// SetSplitTunnel updates Android per-app VPN split tunnel preferences in local.json
// and rebuilds sing-box if Android TUN is active.
func (s *Service) SetSplitTunnel(ctx context.Context, mode string, apps []string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.SplitTunnelMode = mode
		c.SplitTunnelApps = append([]string(nil), apps...)
		return nil
	}); err != nil {
		return err
	}
	if s.platform == compiler.PlatformAndroid && s.requiresTUN(s.localStore.Get()) {
		if err := s.compileAndApplyLocked(ctx); err != nil {
			return err
		}
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// ConfigureTailscale updates Android embedded Tailscale preferences in local.json
// and seals any non-empty authKey into TailscaleAuthKeyStore (pass authKey == ""
// to preserve an already-stored key, or clearKey == true via ClearTailscaleKey).
func (s *Service) ConfigureTailscale(ctx context.Context, enabled bool, hostname, magicDNSSuffix, authKey string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if strings.TrimSpace(authKey) != "" {
		if err := s.tsStore.SaveAuthKey(authKey); err != nil {
			return err
		}
	}
	storedKey, _ := s.tsStore.LoadAuthKey()
	hasCred := strings.TrimSpace(storedKey) != "" || HasTailscaleState(s.dataDir)

	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.Tailscale.Enabled = enabled
		if strings.TrimSpace(hostname) != "" {
			c.Tailscale.Hostname = hostname
		}
		c.Tailscale.MagicDNSSuffix = magicDNSSuffix
		c.Tailscale.CredentialStored = hasCred
		return nil
	}); err != nil {
		return err
	}
	if s.platform == compiler.PlatformAndroid {
		if err := s.compileAndApplyLocked(ctx); err != nil {
			return err
		}
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// ConfigureTailscaleOptions stores the FlClash-style embedded endpoint options
// that do not contain secrets. Keystore authKey handling stays in
// ConfigureTailscale.
func (s *Service) ConfigureTailscaleOptions(ctx context.Context, ephemeral, acceptRoutes bool, exitNode string, allowLAN bool, controlURL, upstream string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.Tailscale.Ephemeral = ephemeral
		v := acceptRoutes
		c.Tailscale.AcceptRoutes = &v
		c.Tailscale.ExitNode = strings.TrimSpace(exitNode)
		c.Tailscale.ExitNodeAllowLANAccess = allowLAN
		c.Tailscale.ControlURL = strings.TrimSpace(controlURL)
		c.Tailscale.Upstream = strings.TrimSpace(upstream)
		return nil
	}); err != nil {
		return err
	}
	if s.platform == compiler.PlatformAndroid {
		if err := s.compileAndApplyLocked(ctx); err != nil {
			return err
		}
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// ProbeLatency triggers a concurrent latency probe (ms) for target (group tag,
// node tag, or "" for all proxy nodes) and emits coalesced incremental (~5Hz) +
// guaranteed final snapshot updates so UI threads are never flooded by 50+ rapid
// full-snapshot recomposition bursts during scroll.
func (s *Service) ProbeLatency(ctx context.Context, target string) (map[string]uint16, error) {
	const progressMinInterval = int64(180 * time.Millisecond)
	var lastEmitUnixNano atomic.Int64

	res, err := s.engineMgr.ProbeLatencyWithProgress(ctx, target, "", func(_ string, _ uint16, _ error) {
		nowNano := time.Now().UnixNano()
		prev := lastEmitUnixNano.Load()
		if nowNano-prev >= progressMinInterval && lastEmitUnixNano.CompareAndSwap(prev, nowNano) {
			s.emitEvent(Event{Type: EventSnapshot, Timestamp: nowNano / int64(time.Second)})
		}
	})
	if err == nil {
		s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	}
	return res, err
}

// ProbeExit triggers a manual on-demand Cloudflare trace exit IP/country check
// for nodeID without modifying any outbound selection.
func (s *Service) ProbeExit(ctx context.Context, nodeID string) (engine.ExitInfo, error) {
	info, err := s.engineMgr.ProbeExit(ctx, nodeID)
	if err != nil {
		return engine.ExitInfo{}, err
	}
	s.exitMu.Lock()
	s.exitCache[info.NodeTag] = info
	snapshot := cloneExitCacheMap(s.exitCache)
	s.exitMu.Unlock()

	_ = savePersistedExitCache(s.dataDir, snapshot)
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return info, nil
}

func (s *Service) pruneProviderExitCache(providerID string) {
	prefix := strings.ToLower(strings.TrimSpace(providerID)) + ":"
	if prefix == ":" {
		return
	}
	s.exitMu.Lock()
	changed := false
	for tag := range s.exitCache {
		if strings.HasPrefix(strings.ToLower(tag), prefix) {
			delete(s.exitCache, tag)
			changed = true
		}
	}
	var snapshot map[string]engine.ExitInfo
	if changed {
		snapshot = cloneExitCacheMap(s.exitCache)
	}
	s.exitMu.Unlock()
	if changed {
		_ = savePersistedExitCache(s.dataDir, snapshot)
	}
}

func cloneExitCacheMap(src map[string]engine.ExitInfo) map[string]engine.ExitInfo {
	out := make(map[string]engine.ExitInfo, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func exitCacheFilePath(dataDir string) string {
	return filepath.Join(dataDir, "cache", exitCacheFileName)
}

func loadPersistedExitCache(dataDir string) map[string]engine.ExitInfo {
	out := make(map[string]engine.ExitInfo)
	if strings.TrimSpace(dataDir) == "" {
		return out
	}
	raw, err := os.ReadFile(exitCacheFilePath(dataDir))
	if err != nil || len(raw) == 0 {
		return out
	}
	var decoded map[string]engine.ExitInfo
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return out
	}
	for k, v := range decoded {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(v.IP) == "" {
			continue
		}
		v.Country = strings.ToUpper(strings.TrimSpace(v.Country))
		out[k] = v
	}
	return out
}

func savePersistedExitCache(dataDir string, entries map[string]engine.ExitInfo) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	targetPath := exitCacheFilePath(dataDir)
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	tmp, err := os.CreateTemp(dir, ".exits.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, targetPath)
}

// QueryDNS executes a live A/AAAA lookup through the active sing-box DNSRouter.
func (s *Service) QueryDNS(ctx context.Context, domain string) (engine.DNSQueryResult, error) {
	return s.engineMgr.QueryDNS(ctx, domain)
}

// FlushDNSCache closes sing-box under the lifecycle mutex, deletes cache.db
// (clearing persisted Fake-IP and DNS records), restarts sing-box, and restores
// all outbound selections.
func (s *Service) FlushDNSCache(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	cfg, err := s.yamlFile.Load()
	if err != nil {
		return err
	}
	local := s.localStore.Get()
	hostNet := s.hostNetFunc()
	plan, err := compiler.Compile(ctx, s.buildCompileInput(cfg, local, hostNet))
	if err != nil {
		return err
	}

	s.planMu.Lock()
	s.lastPlan = plan
	s.lastHost = hostNet
	s.planMu.Unlock()

	if !s.disableEngine {
		isWinTUN := s.platform == compiler.PlatformWindows && plan.TUNEnabled
		if err := s.engineMgr.FlushCacheDB(ctx, s.cacheDBPath, plan.Options, plan.Selections, isWinTUN); err != nil {
			return err
		}
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// Explain simulates routing against the active compiled plan and live group selections.
func (s *Service) Explain(query compiler.ExplainQuery) compiler.ExplainResult {
	s.planMu.RLock()
	plan := s.lastPlan
	s.planMu.RUnlock()
	return compiler.ExplainWithSelections(plan, query, s.engineMgr.GroupStates())
}

// Connections returns active connections and up to 200 recently closed connections.
func (s *Service) Connections() engine.ConnectionsView {
	return s.engineMgr.Tracker().Connections()
}

// CloseConnection terminates an active connection by ID.
func (s *Service) CloseConnection(id string) bool {
	return s.engineMgr.Tracker().CloseConnection(id)
}

// CloseAllConnections terminates all active tracked connections.
func (s *Service) CloseAllConnections() int {
	return s.engineMgr.Tracker().CloseAllConnections()
}

// ConfigureSync seals WebDAV credentials into SecretBox and updates sync settings.
func (s *Service) ConfigureSync(cfg sync.Config, secrets sync.Secrets, autoSync bool) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.syncMgr.Configure(cfg, secrets); err != nil {
		return errors.New(redact.RedactText(err.Error()))
	}
	s.setLastSyncError("")
	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.WebDAV.URL = cfg.BaseURL
		c.WebDAV.Username = cfg.Username
		c.WebDAV.AutoSync = autoSync
		return nil
	}); err != nil {
		return err
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// TestSyncConnection tests WebDAV connectivity and credentials.
func (s *Service) TestSyncConnection(ctx context.Context) error {
	if err := s.syncMgr.TestConnection(ctx); err != nil {
		return errors.New(redact.RedactText(err.Error()))
	}
	return nil
}

// RunSync executes "sync" (default 3-way), "push", or "pull" against WebDAV.
// When a remote vane.yaml is pulled, it is validated and immediately applied.
func (s *Service) RunSync(ctx context.Context, action string, force bool) (sync.SyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	opts := sync.SyncOptions{Force: force}
	var (
		res sync.SyncResult
		err error
	)
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "sync":
		res, err = s.syncMgr.Sync(ctx, opts)
	case "push":
		res, err = s.syncMgr.Push(ctx, opts)
	case "pull":
		res, err = s.syncMgr.Pull(ctx, opts)
	default:
		return sync.SyncResult{}, fmt.Errorf("app: unsupported sync action %q (expected sync, push, or pull)", action)
	}
	if err != nil {
		redMsg := redact.RedactText(err.Error())
		s.setLastSyncError(redMsg)
		var conflictErr *sync.ConflictError
		if errors.As(err, &conflictErr) {
			return res, conflictErr
		}
		return res, errors.New(redMsg)
	}
	s.setLastSyncError("")

	if st, serr := s.syncMgr.Status(); serr == nil {
		_ = s.localStore.Update(func(c *config.LocalConfig) error {
			c.WebDAV.LastETag = st.LastETag
			c.WebDAV.LastBaseSHA256 = st.LastBaseSHA256
			return nil
		})
	}

	if res.Action == sync.ActionPulled {
		if err := s.compileAndApplyLocked(ctx); err != nil {
			return res, err
		}
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return res, nil
}

// MigrateV1 converts a v1 shared.json (from <fromDir>/shared.json or a direct
// file path) into commented v2 vane.yaml bytes. When apply is true, it backs up
// any existing vane.yaml to vane.yaml.bak, writes the migrated file, and rebuilds.
func (s *Service) MigrateV1(ctx context.Context, fromDir string, apply bool) (config.MigrateReport, []byte, error) {
	target := strings.TrimSpace(fromDir)
	if target == "" {
		target = strings.TrimSpace(s.dataDir)
	}
	if target == "" {
		return config.MigrateReport{}, nil, errors.New("app: fromDir is required")
	}
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		target = filepath.Join(target, "shared.json")
	}
	migratedYAML, report, err := config.MigrateV1File(target)
	if err != nil {
		return config.MigrateReport{}, nil, err
	}
	if !apply {
		return report, migratedYAML, nil
	}

	normalized, err := s.materializeRawYAML(migratedYAML, false)
	if err != nil {
		return report, nil, err
	}
	migratedYAML = normalized
	if err := s.ValidateYAML(migratedYAML); err != nil {
		return report, nil, err
	}

	s.opMu.Lock()
	if prev, lerr := s.yamlFile.LoadRaw(); lerr == nil && len(prev) > 0 && !bytes.Equal(prev, migratedYAML) {
		if err := writeBackupAtomic(s.yamlFile.Path()+".bak", prev); err != nil {
			s.opMu.Unlock()
			return report, nil, err
		}
	}
	if err := s.yamlFile.SaveRaw(migratedYAML); err != nil {
		s.opMu.Unlock()
		return report, nil, err
	}
	if err := s.compileAndApplyLocked(ctx); err != nil {
		s.opMu.Unlock()
		return report, migratedYAML, err
	}
	s.opMu.Unlock()

	s.scheduleAutoSync()
	s.triggerBootOrMigrateProviderRefresh()
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return report, migratedYAML, nil
}

func writeBackupAtomic(bakPath string, data []byte) error {
	tmpPath := bakPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("app: write backup %s: %w", bakPath, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("app: write backup %s: %w", bakPath, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("app: sync backup %s: %w", bakPath, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("app: close backup %s: %w", bakPath, err)
	}
	if err := os.Rename(tmpPath, bakPath); err != nil {
		return fmt.Errorf("app: commit backup %s: %w", bakPath, err)
	}
	cleanup = false
	return nil
}

// UWPLoopbackStatus inspects Windows UWP AppContainer loopback exemptions.
func (s *Service) UWPLoopbackStatus() sysproxy.UWPStatus {
	if s.uwpBackend != nil {
		return sysproxy.UWPLoopbackStatusWith(s.uwpBackend)
	}
	return sysproxy.UWPLoopbackStatus()
}

// ExemptAllUWP exempts all non-exempted Windows UWP AppContainers.
func (s *Service) ExemptAllUWP() (int, error) {
	if s.uwpBackend != nil {
		return sysproxy.ExemptAllUWPWith(s.uwpBackend)
	}
	return sysproxy.ExemptAllUWP()
}

// SetMCPAllowWrite updates the static local MCP write-permission toggle in local.json.
func (s *Service) SetMCPAllowWrite(allow bool) error {
	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.MCPAllowWrite = allow
		return nil
	}); err != nil {
		return err
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// SetTheme updates the UI theme preference ("system" | "light" | "dark") in local.json.
func (s *Service) SetTheme(theme string) error {
	if err := s.localStore.Update(func(c *config.LocalConfig) error {
		c.Theme = theme
		return nil
	}); err != nil {
		return err
	}
	s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
	return nil
}

// Close stops background loops, clears WinINet system proxy if managed, and
// shuts down the embedded sing-box Manager and Tracker cleanly.
func (s *Service) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		close(s.stopCh)
		s.wg.Wait()

		local := s.localStore.Get()
		_ = s.sysProxy.Disable(local.MixedPort)

		s.subMu.Lock()
		for id, ch := range s.subscribers {
			delete(s.subscribers, id)
			close(ch)
		}
		s.subMu.Unlock()

		closeErr = s.engineMgr.Close()
	})
	return closeErr
}

// --- Internal orchestration helpers ---

func (s *Service) compileAndApply(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.compileAndApplyLocked(ctx)
}

func (s *Service) compileAndApplyLocked(ctx context.Context) error {
	raw, err := s.yamlFile.LoadRaw()
	if err != nil {
		return err
	}
	if normalized, nerr := s.materializeRawYAML(raw, false); nerr != nil {
		return nerr
	} else if !bytes.Equal(raw, normalized) {
		if err := s.yamlFile.SaveRaw(normalized); err != nil {
			return err
		}
	}
	cfg, err := s.yamlFile.Load()
	if err != nil {
		return err
	}
	local := s.localStore.Get()
	hostNet := s.hostNetFunc()

	plan, err := compiler.Compile(ctx, s.buildCompileInput(cfg, local, hostNet))
	if err != nil {
		return err
	}

	// A synced vane.yaml main_outbound selects the effective proxy member at
	// compile time. Mirror that canonical selection into device-local state so
	// UI/snapshot readers and future compiles agree after a sync pull or start.
	if strings.TrimSpace(cfg.MainOutbound) != "" {
		if selected, ok := plan.Selections["proxy"]; ok && selected != "" && !strings.EqualFold(local.MainOutbound, selected) {
			if err := s.localStore.Update(func(c *config.LocalConfig) error {
				c.MainOutbound = selected
				if c.Selected == nil {
					c.Selected = map[string]string{}
				}
				c.Selected["proxy"] = selected
				return nil
			}); err != nil {
				return err
			}
			local.MainOutbound = selected
			if local.Selected == nil {
				local.Selected = map[string]string{}
			}
			local.Selected["proxy"] = selected
		}
	}

	s.planMu.Lock()
	s.lastPlan = plan
	s.lastHost = hostNet
	s.planMu.Unlock()

	if !s.disableEngine {
		isWinTUN := s.platform == compiler.PlatformWindows && plan.TUNEnabled
		runOpts := plan.Options
		var guardRaw []byte
		if s.splitEngine && s.platform == compiler.PlatformAndroid {
			enginePort, perr := pickSplitEnginePort(local.MixedPort)
			if perr != nil {
				return perr
			}
			s.splitEnginePort.Store(uint32(enginePort))
			var engineRaw []byte
			guardRaw, engineRaw, perr = compiler.BuildAndroidSplitConfigs(plan.RawJSON, enginePort)
			if perr != nil {
				return perr
			}
			parsedEngine, perr := engine.UnmarshalOptions(ctx, engineRaw)
			if perr != nil {
				return fmt.Errorf("app: validate split proxy engine options: %w", perr)
			}
			runOpts = parsedEngine
		}
		if err := s.engineMgr.Rebuild(ctx, runOpts, plan.Selections, isWinTUN); err != nil {
			return err
		}
		if guardRaw != nil {
			guardPath := filepath.Join(s.dataDir, compiler.GuardPlanFileName)
			if err := writeFileAtomic(guardPath, guardRaw, 0o600); err != nil {
				return fmt.Errorf("app: publish guard plan: %w", err)
			}
		}
	}
	if err := s.alignSystemProxyLocked(local); err != nil {
		return err
	}
	return nil
}

func pickSplitEnginePort(appMixedPort uint16) (uint16, error) {
	// Deterministic across engine process restarts so the resident guard's
	// existing SOCKS outbound keeps pointing at the restarted engine without
	// having to rebuild/reopen TUN. The engine binds loopback only.
	if appMixedPort == 0 || appMixedPort >= 65535 {
		return 17892, nil
	}
	port := appMixedPort + 1
	if port == 0 {
		port = 17892
	}
	return port, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Service) buildCompileInput(cfg *config.Config, local config.LocalConfig, hostNet sysproxy.HostNetwork) compiler.CompileInput {
	caches := make(map[string]*sub.ProviderCache, len(cfg.Providers))
	for _, p := range cfg.Providers {
		if c, err := s.cacheStore.Load(p.ID); err == nil && c != nil {
			caches[p.ID] = c
		}
	}

	var tsInput compiler.AndroidTailscaleInput
	if s.platform == compiler.PlatformAndroid && local.Tailscale.Enabled {
		authKey, _ := s.tsStore.LoadAuthKey()
		cleanKey := strings.TrimSpace(authKey)
		enrolledState, stateMagic := InspectTailscaleState(s.dataDir)
		// Start tsnet even without a key or saved identity so it can enter
		// interactive browser login (AuthURL arrives via SendNotification).
		{
			magic := local.Tailscale.MagicDNSSuffix
			if strings.TrimSpace(magic) == "" {
				magic = stateMagic
			}
			tsInput = compiler.AndroidTailscaleInput{
				Armed:                  true,
				HasState:               enrolledState,
				AuthKey:                cleanKey,
				StateDirectory:         filepath.Join(s.dataDir, "tailscale"),
				TaildropDirectory:      filepath.Join(s.dataDir, "taildrop"),
				Hostname:               local.Tailscale.Hostname,
				MagicDNSSuffix:         magic,
				Ephemeral:              local.Tailscale.Ephemeral,
				AcceptRoutes:           local.Tailscale.AcceptRoutes != nil && *local.Tailscale.AcceptRoutes,
				ExitNode:               strings.TrimSpace(local.Tailscale.ExitNode),
				ExitNodeAllowLANAccess: local.Tailscale.ExitNodeAllowLANAccess,
				ControlURL:             strings.TrimSpace(local.Tailscale.ControlURL),
				Upstream:               strings.TrimSpace(local.Tailscale.Upstream),
			}
		}
	}

	return compiler.CompileInput{
		Config:           cfg,
		Local:            local,
		Providers:        caches,
		Platform:         s.platform,
		AssetsDir:        s.assetsDir,
		CacheDBPath:      s.cacheDBPath,
		HostNet:          hostNet,
		AndroidTUN:       s.platform == compiler.PlatformAndroid && s.requiresTUN(local),
		AndroidTailscale: tsInput,
		ListenAddr:       s.listenAddr,
	}
}

func (s *Service) requiresTUN(local config.LocalConfig) bool {
	if s.platform == compiler.PlatformWindows {
		return local.TakeoverEnabled && local.TakeoverMethod == config.TakeoverTUN
	}
	if s.platform == compiler.PlatformAndroid {
		return local.TakeoverEnabled && s.forceAndTUN
	}
	return false
}

func (s *Service) alignSystemProxyLocked(local config.LocalConfig) error {
	if s.platform != compiler.PlatformWindows {
		return nil
	}
	s.planMu.RLock()
	hostNet := s.lastHost
	s.planMu.RUnlock()
	return s.sysProxy.AlignUserSession(local.TakeoverEnabled, local.TakeoverMethod, local.MixedPort, hostNet)
}

func (s *Service) buildProviderViews(providers []config.ProviderConfig) []ProviderView {
	out := make([]ProviderView, 0, len(providers))
	for _, p := range providers {
		pv := ProviderView{
			ID:      p.ID,
			Name:    p.Name,
			Badge:   p.EffectiveBadge(),
			URL:     p.URL,
			Enabled: p.IsEnabled(),
			Update:  p.Update,
		}
		if pv.Name == "" {
			pv.Name = p.ID
		}
		if cache, err := s.cacheStore.Load(p.ID); err == nil && cache != nil {
			pv.NodeCount = len(cache.Nodes)
			pv.SkippedCount = len(cache.Skipped)
			pv.UpdatedAt = cache.UpdatedAt
			pv.LastAttemptAt = cache.LastAttemptAt
			pv.LastError = cache.LastError
			pv.Usage = cache.Usage
		} else if st, ok := s.cacheStore.Status(p.ID); ok {
			pv.LastAttemptAt = st.LastAttemptAt
			pv.LastError = st.LastError
		}
		out = append(out, pv)
	}
	return out
}

func (s *Service) validateSelectionAgainstPlan(groupID, targetID string) error {
	s.planMu.RLock()
	plan := s.lastPlan
	s.planMu.RUnlock()
	if plan == nil {
		return engine.ErrNotRunning
	}
	for _, g := range plan.Groups {
		if strings.EqualFold(g.ID, groupID) {
			if g.Type != "selector" {
				return fmt.Errorf("app: group %q is %s, not selector", g.ID, g.Type)
			}
			for _, m := range g.Members {
				if m == targetID {
					return nil
				}
			}
			return fmt.Errorf("app: target %q is not a member of group %q", targetID, g.ID)
		}
	}
	return fmt.Errorf("app: outbound group %q not found", groupID)
}

func (s *Service) activeLocalProxyURL() string {
	if !s.engineMgr.Running() {
		return ""
	}
	port := s.localStore.Get().MixedPort
	if s.splitEngine {
		if enginePort := uint16(s.splitEnginePort.Load()); enginePort != 0 {
			port = enginePort
		}
	}
	if port == 0 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

func (s *Service) emitEvent(ev Event) {
	s.subMu.RLock()
	defer s.subMu.RUnlock()

	for _, ch := range s.subscribers {
		select {
		case ch <- ev:
		default:
			// Never block core mutations on a slow subscriber.
		}
	}
}

func (s *Service) tickBroadcastLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			tick := s.Tick()
			s.emitEvent(Event{
				Type:      EventTick,
				Timestamp: tick.Timestamp,
				Tick:      &tick,
			})
		}
	}
}

func (s *Service) autoRefreshLoop(interval time.Duration) {
	defer s.wg.Done()

	// Automatically fetch enabled providers that have no on-disk cache yet
	// (e.g. first-boot shared.json -> vane.yaml migration) or whose cache predates
	// sub.CurrentCacheSchemaVersion.
	s.refreshMissingOrLegacyProviders()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-s.refreshBootCh:
			s.refreshMissingOrLegacyProviders()
		case <-ticker.C:
			s.checkScheduledProviderRefreshes()
		}
	}
}

func (s *Service) triggerBootOrMigrateProviderRefresh() {
	select {
	case <-s.stopCh:
		return
	default:
	}
	select {
	case s.refreshBootCh <- struct{}{}:
	default:
	}
}

func (s *Service) setLastSyncError(msg string) {
	s.syncErrMu.Lock()
	s.lastSyncErr = msg
	s.syncErrMu.Unlock()
}

func (s *Service) getLastSyncError() string {
	s.syncErrMu.RLock()
	defer s.syncErrMu.RUnlock()
	return s.lastSyncErr
}

func (s *Service) scheduleAutoSync() {
	if s.syncMgr == nil || !s.localStore.Get().WebDAV.AutoSync || !s.syncMgr.Configured() {
		return
	}
	select {
	case <-s.stopCh:
		return
	default:
	}
	select {
	case s.autoSyncTrigger <- struct{}{}:
	default:
	}
}

func (s *Service) autoSyncLoop(debounce time.Duration) {
	defer s.wg.Done()

	var (
		timer   *time.Timer
		timerCh <-chan time.Time
	)
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timerCh = nil
		}
	}
	defer stopTimer()

	for {
		select {
		case <-s.stopCh:
			return
		case <-s.autoSyncTrigger:
			if timer == nil {
				timer = time.NewTimer(debounce)
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(debounce)
			}
			timerCh = timer.C
		case <-timerCh:
			timerCh = nil
			if !s.localStore.Get().WebDAV.AutoSync || !s.syncMgr.Configured() {
				continue
			}
			ctx, cancel := s.newStopAwareTimeoutContext(30 * time.Second)
			_, err := s.RunSync(ctx, "push", false)
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) {
				s.emitEvent(Event{
					Type:      EventWarnings,
					Timestamp: time.Now().Unix(),
					Message:   redact.RedactText(err.Error()),
				})
				s.emitEvent(Event{Type: EventSnapshot, Timestamp: time.Now().Unix()})
			}
		}
	}
}

// migrateLegacyV1IfNeeded performs a one-shot migration from <dataDir>/shared.json
// to <dataDir>/vane.yaml before OpenYAMLFile creates DefaultYAML(), when upgrading
// a v0.x data directory in place.
func migrateLegacyV1IfNeeded(dataDir string) {
	cleanDir := strings.TrimSpace(dataDir)
	if cleanDir == "" {
		return
	}
	yamlPath := filepath.Join(cleanDir, config.YAMLFileName)
	if info, err := os.Stat(yamlPath); err == nil && !info.IsDir() && info.Size() > 0 {
		return
	}
	legacyPath := filepath.Join(cleanDir, "shared.json")
	info, err := os.Stat(legacyPath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return
	}
	migratedBytes, _, merr := config.MigrateV1File(legacyPath)
	if merr != nil || len(migratedBytes) == 0 {
		return
	}
	if _, verr := config.ParseAndValidate(migratedBytes); verr != nil {
		return
	}
	if err := os.MkdirAll(cleanDir, 0o700); err != nil {
		return
	}
	tmpPath := yamlPath + ".v1mig.tmp"
	if err := os.WriteFile(tmpPath, migratedBytes, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, yamlPath); err != nil {
		_ = os.Remove(tmpPath)
	}
}

func (s *Service) newStopAwareTimeoutContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	done := make(chan struct{})
	go func() {
		select {
		case <-s.stopCh:
			cancel()
		case <-done:
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		close(done)
		cancel()
	}
}

func (s *Service) refreshMissingOrLegacyProviders() {
	cfg, err := s.yamlFile.Load()
	if err != nil || cfg == nil {
		return
	}
	var refreshIDs []string
	for _, p := range cfg.Providers {
		if !p.IsEnabled() || strings.TrimSpace(p.URL) == "" {
			continue
		}
		cache, cerr := s.cacheStore.Load(p.ID)
		if cerr != nil || cache == nil || cache.SchemaVersion < sub.CurrentCacheSchemaVersion {
			refreshIDs = append(refreshIDs, p.ID)
		}
	}
	if len(refreshIDs) == 0 {
		return
	}
	ctx, cancel := s.newStopAwareTimeoutContext(45 * time.Second)
	defer cancel()
	_, _ = s.RefreshProviders(ctx, refreshIDs)
}

func (s *Service) checkScheduledProviderRefreshes() {
	cfg, err := s.yamlFile.Load()
	if err != nil || cfg == nil {
		return
	}
	now := time.Now().UTC()
	var dueIDs []string
	for _, p := range cfg.Providers {
		if !p.IsEnabled() || strings.TrimSpace(p.Update) == "" {
			continue
		}
		dur, derr := config.ParseUpdateDuration(p.Update)
		if derr != nil || dur <= 0 {
			continue
		}
		var lastAttempt time.Time
		if cache, cerr := s.cacheStore.Load(p.ID); cerr == nil && cache != nil {
			lastAttempt = cache.LastAttemptAt
			if lastAttempt.IsZero() {
				lastAttempt = cache.UpdatedAt
			}
		}
		if st, ok := s.cacheStore.Status(p.ID); ok && st.LastAttemptAt.After(lastAttempt) {
			lastAttempt = st.LastAttemptAt
		}
		if lastAttempt.IsZero() || now.Sub(lastAttempt) >= dur {
			dueIDs = append(dueIDs, p.ID)
		}
	}
	if len(dueIDs) == 0 {
		return
	}
	ctx, cancel := s.newStopAwareTimeoutContext(45 * time.Second)
	defer cancel()
	_, _ = s.RefreshProviders(ctx, dueIDs)
}
