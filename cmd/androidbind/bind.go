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
	"strings"
	gosync "sync"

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

	opts := app.Options{
		Profile:         profile,
		DataDir:         strings.TrimSpace(dataDir),
		AssetsDir:       strings.TrimSpace(assetsDir),
		Platform:        compiler.PlatformAndroid,
		NoSystemProxy:   true,
		SecretBox:       secretBox,
		ForceAndroidTUN: enableTUN && bridge != nil,
		ListenAddr:      "127.0.0.1",
	}
	if adapter != nil {
		opts.PlatformInterface = adapter
		opts.PlatformLogWriter = adapter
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
	return svc != nil && svc.Engine().Running()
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

	if adp != nil {
		adp.updateDefaultInterface(name, index, isExpensive, isConstrained)
	}
	if svc != nil {
		svc.Engine().ResetNetwork()
	}
}

// ResetNetwork resets active sing-box network sockets and DNS cache on network transitions.
func ResetNetwork() {
	svcMu.Lock()
	svc := activeSvc
	svcMu.Unlock()
	if svc != nil {
		svc.Engine().ResetNetwork()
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
			Enabled        bool   `json:"enabled"`
			Hostname       string `json:"hostname"`
			MagicDNSSuffix string `json:"magicDnsSuffix"`
			AuthKey        string `json:"authKey"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		if err := svc.ConfigureTailscale(ctx, req.Enabled, req.Hostname, req.MagicDNSSuffix, req.AuthKey); err != nil {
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

	case "runSync":
		var req struct {
			Action string `json:"action"`
			Force  bool   `json:"force"`
		}
		_ = json.Unmarshal(raw, &req)
		res, err := svc.RunSync(ctx, req.Action, req.Force)
		if err != nil {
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
		payload, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		bridge.OnEvent(ev.Type, string(payload))
	}
}
