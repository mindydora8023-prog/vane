// Package androidbind exposes gomobile-compatible primitive entrypoints for the
// Vane 2.0 Android :vpn process.
//
// Strict gomobile bind boundary constraint: EVERY exported symbol, parameter,
// return value, and callback method in this package uses exclusively primitive
// types (string, int32, int64, bool, []byte, error) or the flat PlatformBridge
// interface. Go slices, maps, and structs NEVER cross the exported boundary;
// structured snapshots and RPC payloads cross strictly as UTF-8 JSON strings.
package androidbind

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdos "os"
	"path/filepath"
	"strings"
	gosync "sync"
	"sync/atomic"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

// PlatformBridge defines the flat primitive callbacks implemented by Kotlin in
// the Android :vpn process (VaneVpnService + Android Keystore + ConnectivityManager).
type PlatformBridge interface {
	ProtectSocket(fd int32) error
	OpenTun(optionsJSON string) (int32, error)
	FindConnectionOwner(ipProtocol int32, sourceAddress string, sourcePort int32, destAddress string, destPort int32) (int32, error)
	PackageNameByUID(uid int32) (string, error)
	SealSecret(plain []byte) ([]byte, error)
	OpenSecret(sealed []byte) ([]byte, error)
	OnEvent(eventType string, payloadJSON string)
	WriteLog(message string)
}

var (
	svcMu          gosync.Mutex
	activeSvc      *app.Service
	activeAdapter  *androidPlatformAdapter
	activeEventSub func()
	forwardTicks   atomic.Bool
)

// Version returns the embedded Vane 2.0 core version string.
func Version() string {
	return buildinfo.Version
}

// HasEmbeddedTailscale reports whether this build includes the sing-box Tailscale endpoint.
func HasEmbeddedTailscale() bool {
	return compiler.TailscaleEndpointTag != "" && hasTailscaleTag()
}

// StartService starts the singleton Vane 2.0 core service in the Android :vpn
// process using production defaults and Android Keystore callbacks from bridge.
func StartService(dataDir, assetsDir string, bridge PlatformBridge) error {
	return StartServiceWithOptions(dataDir, assetsDir, false, 0, bridge != nil, bridge)
}

// StartStandbyService boots the singleton core service in standby configuration
// mode (ForceAndroidTUN armed, takeoverEnabled reset to false on disk before boot)
// so MainActivity can inspect and edit subscriptions, YAML, sync, and nodes
// via AIDL before VpnService.prepare / tunnel establishment.
func StartStandbyService(
	dataDir string,
	assetsDir string,
	dev bool,
	mixedPort int32,
	bridge PlatformBridge,
) error {
	cleanDir := strings.TrimSpace(dataDir)
	if cleanDir != "" {
		defPort := buildinfo.ProdMixedPort
		if dev {
			defPort = buildinfo.DevMixedPort
		}
		if mixedPort > 0 && mixedPort <= 65535 {
			defPort = uint16(mixedPort)
		}
		if store, err := config.NewLocalStore(cleanDir, defPort); err == nil {
			_ = store.Update(func(c *config.LocalConfig) error {
				c.TakeoverEnabled = false
				c.TakeoverMethod = config.TakeoverTUN
				return nil
			})
		}
	}
	return startServiceWithOptions(cleanDir, assetsDir, dev, mixedPort, bridge != nil, bridge, false)
}

// StartEngineStandbyService boots the Android restartable proxy-engine process.
// Unlike the legacy :vpn standby path it preserves the persisted takeover state,
// so an engine process restarted while the resident guard still owns TUN
// immediately republishes a guard plan and resumes serving proxy flows.
func StartEngineStandbyService(
	dataDir string,
	assetsDir string,
	dev bool,
	mixedPort int32,
	bridge PlatformBridge,
) error {
	return startServiceWithOptions(strings.TrimSpace(dataDir), assetsDir, dev, mixedPort, bridge != nil, bridge, true)
}

// SetTickForwarding controls whether 1Hz "tick" events cross the JNI/Binder
// bridge. Non-tick state events ("snapshot", "warnings", "error") always cross.
// Enabling this only while >=1 UI listener is registered prevents idle wakeups.
func SetTickForwarding(enabled bool) {
	forwardTicks.Store(enabled)
}

// IsTunnelActive reports whether the core service is running with Android TUN active.
func IsTunnelActive() bool {
	svcMu.Lock()
	svc := activeSvc
	svcMu.Unlock()
	if svc != nil {
		return svc.Engine().Running() && svc.Snapshot().TUNEnabled
	}
	return isGuardRunning()
}

// StartServiceWithOptions starts the singleton Vane 2.0 core service with
// explicit dev-profile, local mixed port, and VpnService TUN flags.
func StartServiceWithOptions(
	dataDir string,
	assetsDir string,
	dev bool,
	mixedPort int32,
	enableTUN bool,
	bridge PlatformBridge,
) error {
	return startServiceWithOptions(dataDir, assetsDir, dev, mixedPort, enableTUN, bridge, false)
}

func startServiceWithOptions(
	dataDir string,
	assetsDir string,
	dev bool,
	mixedPort int32,
	enableTUN bool,
	bridge PlatformBridge,
	splitProxyEngine bool,
) error {
	svcMu.Lock()
	defer svcMu.Unlock()

	if activeSvc != nil {
		if activeEventSub != nil {
			activeEventSub()
			activeEventSub = nil
		}
		_ = activeSvc.Close()
		activeSvc = nil
		activeAdapter = nil
	}

	profile := buildinfo.ResolveProfile(dev, "")
	profile.DataDir = strings.TrimSpace(dataDir)
	profile.NoSystemProxy = true
	if mixedPort > 0 && mixedPort <= 65535 {
		profile.MixedPort = uint16(mixedPort)
	}

	var (
		secretBox sync.SecretBox
		adapter   *androidPlatformAdapter
	)
	if bridge != nil {
		secretBox = sync.NewCallbackSecretBox(bridge.SealSecret, bridge.OpenSecret)
		adapter = newAndroidPlatformAdapter(bridge)
	} else {
		secretBox = sync.NewMemorySecretBox()
	}

	cleanDataDir := strings.TrimSpace(dataDir)
	migrateLegacyV1IfNeeded(cleanDataDir)
	migrateLegacyV1TailscaleIfNeeded(cleanDataDir, secretBox, bridge != nil, profile.MixedPort)

	opts := app.Options{
		Profile:          profile,
		DataDir:          cleanDataDir,
		AssetsDir:        strings.TrimSpace(assetsDir),
		Platform:         compiler.PlatformAndroid,
		NoSystemProxy:    true,
		SecretBox:        secretBox,
		ForceAndroidTUN:  enableTUN && bridge != nil,
		ListenAddr:       "127.0.0.1",
		SplitProxyEngine: splitProxyEngine,
	}
	if adapter != nil {
		// Note: sing-box v1.14.9 forces needClashAPI=true whenever box.Options.PlatformLogWriter
		// is non-nil (failing without -tags with_clash_api). Pass PlatformInterface only.
		opts.PlatformInterface = adapter
	}

	svc, err := app.NewService(context.Background(), opts)
	if err != nil {
		return err
	}

	activeSvc = svc
	activeAdapter = adapter

	if bridge != nil {
		ch, unsub := svc.Subscribe()
		activeEventSub = unsub
		go forwardEventsToBridge(ch, bridge)
	}
	return nil
}

// migrateLegacyV1IfNeeded performs a one-shot migration from a legacy v0.x
// shared.json (in <dataDir>/shared.json or <filesDir>/shared.json) into
// <dataDir>/vane.yaml when upgrading in place and vane.yaml does not exist yet.
func migrateLegacyV1IfNeeded(cleanDataDir string) {
	if cleanDataDir == "" {
		return
	}
	yamlPath := filepath.Join(cleanDataDir, config.YAMLFileName)
	if info, err := stdos.Stat(yamlPath); err == nil && !info.IsDir() && info.Size() > 0 {
		return
	}
	filesDir := filepath.Dir(cleanDataDir)
	candidates := []string{
		filepath.Join(cleanDataDir, "shared.json"),
		filepath.Join(filesDir, "data", "shared.json"),
		filepath.Join(filesDir, "shared.json"),
	}
	for _, legacyPath := range candidates {
		info, err := stdos.Stat(legacyPath)
		if err != nil || info.IsDir() || info.Size() == 0 {
			continue
		}
		migratedBytes, _, merr := config.MigrateV1File(legacyPath)
		if merr != nil || len(migratedBytes) == 0 {
			continue
		}
		if err := stdos.MkdirAll(cleanDataDir, 0o700); err != nil {
			return
		}
		tmpPath := yamlPath + ".v1mig.tmp"
		if err := stdos.WriteFile(tmpPath, migratedBytes, 0o600); err == nil {
			_ = stdos.Rename(tmpPath, yamlPath)
		}
		return
	}
}

const v1TailscaleMigratedMarker = ".v1-tailscale-migrated"

// migrateLegacyV1TailscaleIfNeeded performs a one-shot migration of legacy v0.x
// Android embedded Tailscale artifacts (in <filesDir>/data/ or <filesDir>/) into
// <dataDir> (<filesDir>/core/) when upgrading in place:
//   - copies <legacyDir>/tailscale/* (persisted tailscaled.state node identity)
//   - unseals <legacyDir>/tailscale-authkey.bin (via Keystore v1 alias fallback)
//     and re-seals it under Vane 2.0's SecretBox
//   - migrates <legacyDir>/local.json tailscale.{enabled,hostname,suffix}
//
// A marker file ensures subsequent user toggles or resetTailscale actions are
// never overwritten on future restarts.
func migrateLegacyV1TailscaleIfNeeded(cleanDataDir string, secretBox sync.SecretBox, hasRealSecretBox bool, defaultPort uint16) {
	if cleanDataDir == "" {
		return
	}
	markerPath := filepath.Join(cleanDataDir, v1TailscaleMigratedMarker)
	if _, err := stdos.Stat(markerPath); err == nil {
		return
	}

	filesDir := filepath.Dir(cleanDataDir)
	rawCandidates := []string{
		filepath.Join(filesDir, "data"),
		filesDir,
	}
	var legacyDir string
	for _, cand := range rawCandidates {
		if cand == "" || filepath.Clean(cand) == filepath.Clean(cleanDataDir) {
			continue
		}
		if hasLegacyV1TailscaleArtifacts(cand) {
			legacyDir = cand
			break
		}
	}
	if legacyDir == "" {
		return
	}

	if err := stdos.MkdirAll(cleanDataDir, 0o700); err != nil {
		return
	}

	// 1. Migrate persisted tsnet state directory (<legacyDir>/tailscale -> <cleanDataDir>/tailscale).
	if !app.HasTailscaleState(cleanDataDir) && app.HasTailscaleState(legacyDir) {
		_ = copyFlatOrNestedDir(filepath.Join(legacyDir, "tailscale"), filepath.Join(cleanDataDir, "tailscale"))
	}

	// 2. Migrate & re-seal Keystore-protected tailscale-authkey.bin if present.
	tsStore := app.NewSecretBoxTailscaleStore(cleanDataDir, secretBox)
	hadLegacyKeyFile := false
	if existingKey, _ := tsStore.LoadAuthKey(); strings.TrimSpace(existingKey) == "" {
		if legacySealed, err := stdos.ReadFile(filepath.Join(legacyDir, "tailscale-authkey.bin")); err == nil && len(legacySealed) > 0 {
			hadLegacyKeyFile = true
			if secretBox != nil {
				if plain, oerr := secretBox.Open(legacySealed); oerr == nil {
					if cleanKey := strings.TrimSpace(string(plain)); cleanKey != "" {
						_ = tsStore.SaveAuthKey(cleanKey)
					}
				}
			}
		}
	}

	// 3. Migrate legacy local.json tailscale preferences (enabled, hostname, suffix).
	var legacyCfg struct {
		Tailscale *struct {
			Enabled        bool   `json:"enabled"`
			Hostname       string `json:"hostname"`
			Suffix         string `json:"suffix"`
			MagicDNSSuffix string `json:"magicDnsSuffix"`
		} `json:"tailscale"`
	}
	if rawLocal, err := stdos.ReadFile(filepath.Join(legacyDir, config.LocalFileName)); err == nil && len(rawLocal) > 0 {
		_ = json.Unmarshal(rawLocal, &legacyCfg)
	}

	storedKey, _ := tsStore.LoadAuthKey()
	enrolledState, stateMagic := app.InspectTailscaleState(cleanDataDir)
	hasCred := strings.TrimSpace(storedKey) != "" || enrolledState

	if localStore, err := config.NewLocalStore(cleanDataDir, defaultPort); err == nil {
		cur := localStore.Get()
		if !cur.Tailscale.Enabled && !cur.Tailscale.CredentialStored {
			_ = localStore.Update(func(c *config.LocalConfig) error {
				if legacyCfg.Tailscale != nil {
					if h := strings.TrimSpace(legacyCfg.Tailscale.Hostname); h != "" {
						c.Tailscale.Hostname = h
					}
					suf := strings.TrimSpace(legacyCfg.Tailscale.MagicDNSSuffix)
					if suf == "" {
						suf = strings.TrimSpace(legacyCfg.Tailscale.Suffix)
					}
					if suf != "" {
						c.Tailscale.MagicDNSSuffix = suf
					}
					if hasCred && legacyCfg.Tailscale.Enabled && hasTailscaleTag() {
						c.Tailscale.Enabled = true
					}
				}
				if c.Tailscale.MagicDNSSuffix == "" && stateMagic != "" {
					c.Tailscale.MagicDNSSuffix = stateMagic
				}
				c.Tailscale.CredentialStored = hasCred
				return nil
			})
		}
	}

	if hasRealSecretBox || !hadLegacyKeyFile || strings.TrimSpace(storedKey) != "" {
		_ = stdos.WriteFile(markerPath, []byte("1\n"), 0o600)
	}
}

func hasLegacyV1TailscaleArtifacts(dir string) bool {
	if app.HasTailscaleState(dir) {
		return true
	}
	if info, err := stdos.Stat(filepath.Join(dir, "tailscale-authkey.bin")); err == nil && !info.IsDir() && info.Size() > 0 {
		return true
	}
	raw, err := stdos.ReadFile(filepath.Join(dir, config.LocalFileName))
	if err != nil || len(raw) == 0 {
		return false
	}
	var doc struct {
		Tailscale *struct {
			Enabled  bool   `json:"enabled"`
			Hostname string `json:"hostname"`
			Suffix   string `json:"suffix"`
		} `json:"tailscale"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Tailscale == nil {
		return false
	}
	return doc.Tailscale.Enabled || strings.TrimSpace(doc.Tailscale.Suffix) != ""
}

func copyFlatOrNestedDir(srcDir, dstDir string) error {
	entries, err := stdos.ReadDir(srcDir)
	if err != nil {
		return err
	}
	if err := stdos.MkdirAll(dstDir, 0o700); err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(srcDir, entry.Name())
		dstPath := filepath.Join(dstDir, entry.Name())
		if entry.IsDir() {
			if err := copyFlatOrNestedDir(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		data, rerr := stdos.ReadFile(srcPath)
		if rerr != nil {
			return rerr
		}
		tmpPath := dstPath + ".mig.tmp"
		if werr := stdos.WriteFile(tmpPath, data, 0o600); werr != nil {
			return werr
		}
		if nerr := stdos.Rename(tmpPath, dstPath); nerr != nil {
			_ = stdos.Remove(tmpPath)
			return nerr
		}
	}
	return nil
}

// StopService stops the running core service and releases all resources.
func StopService() error {
	svcMu.Lock()
	svc := activeSvc
	unsub := activeEventSub
	activeSvc = nil
	activeAdapter = nil
	activeEventSub = nil
	svcMu.Unlock()

	if unsub != nil {
		unsub()
	}
	if svc == nil {
		return nil
	}
	return svc.Close()
}

// IsRunning reports whether the singleton core service and embedded sing-box are running.
func IsRunning() bool {
	svcMu.Lock()
	svc := activeSvc
	svcMu.Unlock()
	if svc != nil {
		return svc.Engine().Running()
	}
	return isGuardRunning()
}

// SnapshotJSON returns the current SnapshotView (or RedactedSnapshot when redacted is true)
// encoded as a UTF-8 JSON string.
func SnapshotJSON(redacted bool) (string, error) {
	svc, err := currentService()
	if err != nil {
		return "", err
	}
	var snap app.SnapshotView
	if redacted {
		snap = svc.RedactedSnapshot()
	} else {
		snap = svc.Snapshot()
	}
	return marshalString(snap)
}

// TickJSON returns the lightweight 1Hz TickView encoded as a UTF-8 JSON string.
func TickJSON() (string, error) {
	svc, err := currentService()
	if err != nil {
		return "", err
	}
	return marshalString(svc.Tick())
}

// UpdateDefaultInterface notifies sing-box of an Android default network change.
func UpdateDefaultInterface(name string, index int32, isExpensive bool, isConstrained bool) {
	svcMu.Lock()
	adp := activeAdapter
	svc := activeSvc
	svcMu.Unlock()
	guardMu.Lock()
	gadp := activeGuardAdapter
	gmgr := activeGuard
	guardMu.Unlock()
	if adp == nil {
		adp = gadp
	}

	changed := true
	if adp != nil {
		changed = adp.updateDefaultInterface(name, index, isExpensive, isConstrained)
	}
	if changed && svc != nil {
		svc.Engine().ResetNetwork()
	}
	if changed && gmgr != nil {
		gmgr.ResetNetwork()
	}
}

// ResetNetwork resets active sing-box network sockets and DNS cache on network transitions.
func ResetNetwork() {
	svcMu.Lock()
	svc := activeSvc
	svcMu.Unlock()

	guardMu.Lock()
	gmgr := activeGuard
	guardMu.Unlock()
	if svc != nil {
		svc.Engine().ResetNetwork()
	}
	if gmgr != nil {
		gmgr.ResetNetwork()
	}
}

// InvokeJSON dispatches a structured core RPC method using JSON request/response
// strings so zero non-primitive types ever cross the gomobile bind boundary.
func InvokeJSON(method, payloadJSON string) (string, error) {
	svc, err := currentService()
	if err != nil {
		return "", err
	}
	ctx := context.Background()
	raw := []byte(strings.TrimSpace(payloadJSON))
	if len(raw) == 0 {
		raw = []byte("{}")
	}

	switch strings.TrimSpace(method) {
	case "snapshot":
		return marshalString(svc.Snapshot())

	case "redactedSnapshot":
		return marshalString(svc.RedactedSnapshot())

	case "tick":
		return marshalString(svc.Tick())

	case "setTakeover":
		var req struct {
			Enabled bool   `json:"enabled"`
			Method  string `json:"method"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetTakeover(ctx, req.Enabled, req.Method); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "setMode":
		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetMode(ctx, req.Mode); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "selectOutbound":
		var req struct {
			GroupID  string `json:"groupId"`
			TargetID string `json:"targetId"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SelectOutbound(ctx, req.GroupID, req.TargetID); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "outbound.upsert":
		var req config.OutboundGroupConfig
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.UpsertOutboundGroup(ctx, req); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "outbound.remove":
		var req struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.RemoveOutboundGroup(ctx, req.ID); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "refreshProviders":
		var req struct {
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		views, rerr := svc.RefreshProviders(ctx, req.IDs)
		out, _ := marshalString(views)
		return out, rerr

	case "setProviderEnabled":
		var req struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetProviderEnabled(ctx, req.ID, req.Enabled); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "upsertProvider":
		var req config.ProviderConfig
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.UpsertProvider(ctx, req); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "removeProvider":
		var req struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.RemoveProvider(ctx, req.ID); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "setRouteTarget":
		var req struct {
			Index int    `json:"index"`
			To    string `json:"to"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetRouteTarget(ctx, req.Index, req.To); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "upsertRoute":
		var req struct {
			Match config.MatchList `json:"match"`
			To    string           `json:"to"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.UpsertRoute(ctx, req.Match, req.To); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "updateRouteRules":
		var req struct {
			Index   int      `json:"index"`
			Match   []string `json:"match"`
			Exclude []string `json:"exclude"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.UpdateRouteRules(ctx, req.Index, config.MatchList(req.Match), config.MatchList(req.Exclude)); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "addRouteRule":
		var req struct {
			Index int    `json:"index"`
			Token string `json:"token"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.AddRouteRule(ctx, req.Index, req.Token); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "removeRouteRule":
		var req struct {
			Index int    `json:"index"`
			Token string `json:"token"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.RemoveRouteRule(ctx, req.Index, req.Token); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "routeRules":
		var req struct {
			Index  int    `json:"index"`
			Query  string `json:"query"`
			Offset int    `json:"offset"`
			Limit  int    `json:"limit"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		page, err := svc.RouteRules(req.Index, req.Query, req.Offset, req.Limit)
		if err != nil {
			return "", err
		}
		return marshalString(page)

	case "ruleList":
		var req struct {
			Query  string `json:"query"`
			Target string `json:"target"`
			Offset int    `json:"offset"`
			Limit  int    `json:"limit"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		page, err := svc.RuleTable(req.Query, req.Target, req.Offset, req.Limit)
		if err != nil {
			return "", err
		}
		return marshalString(page)

	case "ruleAdd":
		var req struct {
			Value string `json:"value"`
			To    string `json:"to"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.AddRule(ctx, req.Value, req.To); err != nil {
			return "", err
		}
		return marshalString(svc.Snapshot())

	case "ruleRemove":
		var req struct {
			Index int    `json:"index"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.RemoveRule(ctx, req.Index, req.Value); err != nil {
			return "", err
		}
		return marshalString(svc.Snapshot())

	case "ruleSetTarget":
		var req struct {
			Index int    `json:"index"`
			To    string `json:"to"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetRuleTarget(ctx, req.Index, req.To); err != nil {
			return "", err
		}
		return marshalString(svc.Snapshot())

	case "ruleMove":
		var req struct {
			Index int `json:"index"`
			Delta int `json:"delta"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.MoveRule(ctx, req.Index, req.Delta); err != nil {
			return "", err
		}
		return marshalString(svc.Snapshot())

	case "inspectRoute":
		var req struct {
			Index int    `json:"index"`
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		view, err := svc.InspectRoute(req.Index, req.Query, req.Limit)
		if err != nil {
			return "", err
		}
		return marshalString(view)

	case "removeRoute":
		var req struct {
			Index int `json:"index"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.RemoveRoute(ctx, req.Index); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "getRawYAML":
		y, err := svc.GetRawYAML()
		if err != nil {
			return "", err
		}
		return marshalString(map[string]string{"yaml": string(y)})

	case "validateYAML":
		var req struct {
			YAML string `json:"yaml"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.ValidateYAML([]byte(req.YAML)); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "saveRawYAML":
		var req struct {
			YAML string `json:"yaml"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SaveRawYAML(ctx, []byte(req.YAML)); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "setSplitTunnel":
		var req struct {
			Mode string   `json:"mode"`
			Apps []string `json:"apps"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetSplitTunnel(ctx, req.Mode, req.Apps); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "configureTailscale":
		var req struct {
			Enabled                bool   `json:"enabled"`
			Hostname               string `json:"hostname"`
			MagicDNSSuffix         string `json:"magicDnsSuffix"`
			AuthKey                string `json:"authKey"`
			Ephemeral              bool   `json:"ephemeral"`
			AcceptRoutes           bool   `json:"acceptRoutes"`
			ExitNode               string `json:"exitNode"`
			ExitNodeAllowLANAccess bool   `json:"exitNodeAllowLanAccess"`
			ControlURL             string `json:"controlUrl"`
			Upstream               string `json:"upstream"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.ConfigureTailscale(ctx, req.Enabled, req.Hostname, req.MagicDNSSuffix, req.AuthKey); err != nil {
			return "", err
		}
		if err := svc.ConfigureTailscaleOptions(ctx, req.Ephemeral, req.AcceptRoutes, req.ExitNode, req.ExitNodeAllowLANAccess, req.ControlURL, req.Upstream); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "resetTailscale":
		snap := svc.Snapshot()
		if err := svc.ConfigureTailscale(ctx, false, snap.Local.Tailscale.Hostname, snap.Local.Tailscale.MagicDNSSuffix, ""); err != nil {
			return "", err
		}
		if dir := strings.TrimSpace(svc.DataDir()); dir != "" {
			_ = stdos.Remove(filepath.Join(dir, "tailscale-authkey.bin"))
			_ = stdos.RemoveAll(filepath.Join(dir, "tailscale"))
		}
		if err := svc.ConfigureTailscale(ctx, false, snap.Local.Tailscale.Hostname, snap.Local.Tailscale.MagicDNSSuffix, ""); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "rebuildTunnel":
		mode := svc.Snapshot().Local.Mode
		if strings.TrimSpace(mode) == "" {
			mode = config.ModeRule
		}
		if err := svc.SetMode(ctx, mode); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "setLocalPortAndLan":
		var req struct {
			MixedPort uint16 `json:"mixedPort"`
			AllowLan  bool   `json:"allowLan"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetLocalPortAndLan(ctx, req.MixedPort, req.AllowLan); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "probeLatency":
		var req struct {
			Target string `json:"target"`
		}
		_ = json.Unmarshal(raw, &req)
		res, err := svc.ProbeLatency(ctx, req.Target)
		if err != nil {
			return "", err
		}
		return marshalString(res)

	case "probeExit":
		var req struct {
			NodeID string `json:"nodeId"`
		}
		_ = json.Unmarshal(raw, &req)
		res, err := svc.ProbeExit(ctx, req.NodeID)
		if err != nil {
			return "", err
		}
		return marshalString(res)

	case "queryDNS":
		var req struct {
			Domain string `json:"domain"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		res, err := svc.QueryDNS(ctx, req.Domain)
		if err != nil {
			return "", err
		}
		return marshalString(res)

	case "flushDNSCache":
		if err := svc.FlushDNSCache(ctx); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "explain":
		var req compiler.ExplainQuery
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		return marshalString(svc.Explain(req))

	case "connections":
		return marshalString(svc.Connections())

	case "closeConnection":
		var req struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		return marshalString(map[string]bool{"closed": svc.CloseConnection(req.ID)})

	case "closeAllConnections":
		return marshalString(map[string]int{"closed": svc.CloseAllConnections()})

	case "configureSync":
		var req struct {
			Config   sync.Config  `json:"config"`
			Secrets  sync.Secrets `json:"secrets"`
			AutoSync bool         `json:"autoSync"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.ConfigureSync(req.Config, req.Secrets, req.AutoSync); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "testSyncConnection":
		if err := svc.TestSyncConnection(ctx); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	case "runSync":
		var req struct {
			Action string `json:"action"`
			Force  bool   `json:"force"`
		}
		_ = json.Unmarshal(raw, &req)
		res, err := svc.RunSync(ctx, req.Action, req.Force)
		if err != nil {
			var conflictErr *sync.ConflictError
			if errors.As(err, &conflictErr) {
				detail, _ := json.Marshal(conflictErr)
				return "", fmt.Errorf("CONFLICT:%s", string(detail))
			}
			return "", err
		}
		return marshalString(res)

	case "setTheme":
		var req struct {
			Theme string `json:"theme"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.SetTheme(req.Theme); err != nil {
			return "", err
		}
		return `{"ok":true}`, nil

	default:
		return "", fmt.Errorf("androidbind: unknown method %q", method)
	}
}

func currentService() (*app.Service, error) {
	svcMu.Lock()
	svc := activeSvc
	svcMu.Unlock()
	if svc == nil {
		return nil, errors.New("androidbind: service is not started")
	}
	return svc, nil
}

func marshalString(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func forwardEventsToBridge(ch <-chan app.Event, bridge PlatformBridge) {
	for ev := range ch {
		if ev.Type == app.EventTick && !forwardTicks.Load() {
			continue
		}
		payload, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		bridge.OnEvent(ev.Type, string(payload))
	}
}
