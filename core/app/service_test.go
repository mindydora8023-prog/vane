package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

func freeLoopbackPort(t *testing.T) uint16 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	p := uint16(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()
	return p
}

func repoAssetsDir(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "resources"))
	if err != nil {
		t.Fatalf("resolve resources: %v", err)
	}
	return abs
}

func TestServiceEndToEndRedactionCommentPreservationAndLifecycle(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	assetsDir := repoAssetsDir(t)

	// Serve a local subscription endpoint with secret token in query & Subscription-Userinfo header.
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=1024; download=2048; total=10737418240; expire=1999999999")
		_, _ = w.Write([]byte(strings.Join([]string{
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01",
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.2:8388#US-01",
		}, "\n")))
	}))
	defer subSrv.Close()

	// Pre-write a commented vane.yaml containing an inline node with secret password.
	initialYAML := `# 用户手写顶层注释（必须100%保留）
providers: []

nodes:
  - id: self-jp
    name: 日本自建
    uri: ss://YWVzLTEyOC1nY206c2VjcmV0LXBhc3N3b3Jk@2.2.2.2:8388#JP-Self

outbounds: []

# 路由区注释（必须100%保留）
routes:
  - match: ruleset:ads
    to: block
`
	if err := os.WriteFile(filepath.Join(dataDir, config.YAMLFileName), []byte(initialYAML), 0o600); err != nil {
		t.Fatalf("write initial vane.yaml: %v", err)
	}

	mixedPort := freeLoopbackPort(t)
	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = mixedPort
	profile.NoSystemProxy = true // Iron rule: never touch host WinINet!

	svc, err := app.NewService(ctx, app.Options{
		Profile:       profile,
		DataDir:       dataDir,
		AssetsDir:     assetsDir,
		Platform:      compiler.PlatformWindows,
		NoSystemProxy: true,
		SecretBox:     sync.NewMemorySecretBox(),
		ListenAddr:    "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer func() {
		if cerr := svc.Close(); cerr != nil {
			t.Errorf("svc.Close() error: %v", cerr)
		}
	}()

	eventsCh, unsub := svc.Subscribe()
	defer unsub()

	// 1. UpsertProvider with secret query token & RefreshProviders.
	secretSubURL := subSrv.URL + "/api/v1/client/subscribe?token=super-secret-sub-token-999"
	if err := svc.UpsertProvider(ctx, config.ProviderConfig{
		ID:      "main",
		Name:    "主力机场",
		Badge:   "主力",
		URL:     secretSubURL,
		Enabled: config.BoolPtr(true),
		Update:  "24h",
	}); err != nil {
		t.Fatalf("UpsertProvider failed: %v", err)
	}

	pViews, err := svc.RefreshProviders(ctx, []string{"main"})
	if err != nil {
		t.Fatalf("RefreshProviders failed: %v", err)
	}
	if len(pViews) != 1 || pViews[0].NodeCount != 2 || pViews[0].Usage.Download != 2048 {
		t.Fatalf("unexpected provider views after refresh: %+v", pViews)
	}

	// Verify event stream emitted snapshot notifications.
	select {
	case ev := <-eventsCh:
		if ev.Type == "" {
			t.Fatal("received empty event type")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event notification")
	}

	// 2. Verify RedactedSnapshot scrubs secret tokens & credentials while Snapshot keeps local view.
	redacted := svc.RedactedSnapshot()
	redactedJSON, err := json.Marshal(redacted)
	if err != nil {
		t.Fatalf("marshal redacted snapshot: %v", err)
	}
	redactedStr := string(redactedJSON)
	if strings.Contains(redactedStr, "super-secret-sub-token-999") {
		t.Fatalf("RedactedSnapshot leaked subscription query token:\n%s", redactedStr)
	}
	if strings.Contains(redactedStr, "YWVzLTEyOC1nY206c2VjcmV0LXBhc3N3b3Jk") {
		t.Fatalf("RedactedSnapshot leaked inline node base64 secret:\n%s", redactedStr)
	}

	// 3. SelectOutbound in-memory switch & Explain verification.
	if err := svc.SelectOutbound(ctx, "proxy", "main:US-01"); err != nil {
		t.Fatalf("SelectOutbound failed: %v", err)
	}
	if snap := svc.Snapshot(); snap.Local.MainOutbound != "main:US-01" {
		t.Fatalf("expected MainOutbound=main:US-01 in local.json, got %q", snap.Local.MainOutbound)
	}
	exp := svc.Explain(compiler.ExplainQuery{Domain: "news.ycombinator.com"})
	if exp.Source != "final" || exp.SelectedNode != "main:US-01" {
		t.Fatalf("expected Explain(news.ycombinator.com) -> main:US-01, got %+v", exp)
	}

	// 4. UpsertOutboundGroup, RemoveOutboundGroup (with MainOutbound -> "auto" fallback),
	// UpsertRoute & SetRouteTarget preserving 100% of user comments in vane.yaml!
	if err := svc.UpsertOutboundGroup(ctx, config.OutboundGroupConfig{
		ID:    "ai",
		Name:  "AI 服务",
		Type:  config.OutboundTypeAuto,
		Mode:  config.OutboundModeInclude,
		Nodes: []string{"main:US-01"},
	}); err != nil {
		t.Fatalf("UpsertOutboundGroup failed: %v", err)
	}
	if err := svc.SelectOutbound(ctx, "proxy", "ai"); err != nil {
		t.Fatalf("SelectOutbound(ai) failed: %v", err)
	}
	if snap := svc.Snapshot(); snap.Local.MainOutbound != "ai" {
		t.Fatalf("expected MainOutbound=ai, got %q", snap.Local.MainOutbound)
	}
	if err := svc.RemoveOutboundGroup(ctx, "ai"); err != nil {
		t.Fatalf("RemoveOutboundGroup(ai) failed: %v", err)
	}
	if snap := svc.Snapshot(); snap.Local.MainOutbound != "auto" {
		t.Fatalf("expected MainOutbound fallback to auto after deleting active group, got %q", snap.Local.MainOutbound)
	}

	if err := svc.UpsertRoute(ctx, config.MatchList{"domain:claude.ai"}, "auto"); err != nil {
		t.Fatalf("UpsertRoute failed: %v", err)
	}
	if err := svc.SetRouteTarget(ctx, 1, "self-jp"); err != nil {
		t.Fatalf("SetRouteTarget failed: %v", err)
	}
	rawYAML, err := svc.GetRawYAML()
	if err != nil {
		t.Fatalf("GetRawYAML: %v", err)
	}
	if !strings.Contains(string(rawYAML), "# 用户手写顶层注释（必须100%保留）") ||
		!strings.Contains(string(rawYAML), "# 路由区注释（必须100%保留）") {
		t.Fatalf("user YAML comments were lost after AST mutations:\n%s", string(rawYAML))
	}
	if expClaude := svc.Explain(compiler.ExplainQuery{Domain: "claude.ai"}); expClaude.EffectiveTarget != "self-jp" {
		t.Fatalf("expected claude.ai -> self-jp, got %+v", expClaude)
	}

	// 5. FlushDNSCache & SetMode & SetMCPAllowWrite.
	if err := svc.FlushDNSCache(ctx); err != nil {
		t.Fatalf("FlushDNSCache failed: %v", err)
	}
	if err := svc.SetMode(ctx, config.ModeGlobal); err != nil {
		t.Fatalf("SetMode(global) failed: %v", err)
	}
	if expGlobal := svc.Explain(compiler.ExplainQuery{Domain: "www.baidu.com"}); expGlobal.Source != "mode:global" {
		t.Fatalf("expected mode:global in Global mode, got %+v", expGlobal)
	}
	if err := svc.SetMCPAllowWrite(true); err != nil || !svc.MCPAllowWrite() {
		t.Fatalf("SetMCPAllowWrite failed: %v", err)
	}

	// 6. MigrateV1 dry-run (apply=false) verification.
	v1Dir := t.TempDir()
	v1JSON := `{"schemaVersion":1,"providers":[{"id":"old","name":"OldSub","kind":"subscription","url":"https://old.example.com/sub","enabled":true}]}`
	if err := os.WriteFile(filepath.Join(v1Dir, "shared.json"), []byte(v1JSON), 0o600); err != nil {
		t.Fatalf("write v1 shared.json: %v", err)
	}
	rep, preview, err := svc.MigrateV1(ctx, v1Dir, false)
	if err != nil {
		t.Fatalf("MigrateV1 dry-run failed: %v", err)
	}
	if rep.ProvidersMigrated != 1 || len(preview) == 0 {
		t.Fatalf("unexpected MigrateV1 report: %+v", rep)
	}

	// 7. MigrateV1 apply=true atomic .bak error check: if .bak rename fails (e.g.
	// obstructed by a non-empty directory), MigrateV1 MUST abort before overwriting vane.yaml.
	yamlPath := filepath.Join(dataDir, config.YAMLFileName)
	bakPath := yamlPath + ".bak"
	beforeMigrateBytes, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatalf("read vane.yaml before MigrateV1 failure check: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(bakPath, "obstruct"), 0o700); err != nil {
		t.Fatalf("create obstructing .bak dir: %v", err)
	}
	if _, _, err := svc.MigrateV1(ctx, v1Dir, true); err == nil {
		t.Fatal("expected MigrateV1(apply=true) to abort when atomic .bak rename fails")
	}
	afterBlockedBytes, err := os.ReadFile(yamlPath)
	if err != nil || !bytes.Equal(afterBlockedBytes, beforeMigrateBytes) {
		t.Fatal("vane.yaml was overwritten despite failed .bak backup")
	}
	if _, err := os.Stat(bakPath + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary .bak.tmp to be cleaned up on failure, got err=%v", err)
	}
	if err := os.RemoveAll(bakPath); err != nil {
		t.Fatalf("remove obstructing .bak dir: %v", err)
	}

	// Once .bak path is writable, MigrateV1(apply=true) atomically commits .bak and applies migrated YAML.
	if _, appliedYAML, err := svc.MigrateV1(ctx, v1Dir, true); err != nil {
		t.Fatalf("MigrateV1(apply=true) failed: %v", err)
	} else {
		gotBak, berr := os.ReadFile(bakPath)
		if berr != nil || !bytes.Equal(gotBak, beforeMigrateBytes) {
			t.Fatalf("expected atomic vane.yaml.bak to preserve previous bytes, err=%v", berr)
		}
		gotYAML, yerr := os.ReadFile(yamlPath)
		if yerr != nil || !bytes.Equal(gotYAML, appliedYAML) {
			t.Fatalf("expected vane.yaml to hold migrated YAML, err=%v", yerr)
		}
	}
}

func TestServiceBootAutoUpgradesLegacySchemaProviderCache(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	// Subscription endpoint serves a Clash YAML with AnyTLS udp:false + proxy-server-nameserver.
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`
dns:
  proxy-server-nameserver:
    - https://198.51.100.88:8446/dns-query/secret-boot-token
proxies:
  - name: "🇭🇰 香港 01"
    type: anytls
    server: hk01.edge.example.com
    port: 27002
    password: pw1
    udp: true
    sni: hk01.edge.example.com
  - name: "🇹🇼 台湾 01"
    type: anytls
    server: tw01.edge.example.com
    port: 27005
    password: pw2
    udp: false
    sni: tw01.edge.example.com
`))
	}))
	defer subSrv.Close()

	// Pre-populate a legacy SchemaVersion=0 cache on disk with only 1 node (simulating pre-fix cache).
	cacheDir := filepath.Join(dataDir, "cache", "providers")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyCache := `{
  "providerId": "yaoyao",
  "nodes": [
    {
      "id": "yaoyao:🇭🇰 香港 01",
      "name": "🇭🇰 香港 01",
      "sourceId": "yaoyao",
      "sourceBadge": "瑶瑶",
      "protocol": "anytls",
      "region": "HK",
      "outbound": {"type":"anytls","tag":"yaoyao:🇭🇰 香港 01","server":"hk01.edge.example.com","server_port":27002,"password":"pw1","tls":{"enabled":true,"server_name":"hk01.edge.example.com"}}
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(cacheDir, "yaoyao.json"), []byte(legacyCache), 0o600); err != nil {
		t.Fatal(err)
	}

	yamlContent := "providers:\n  - id: yaoyao\n    name: 瑶瑶领先\n    url: " + subSrv.URL + "/sub\n    enabled: true\n"
	if err := os.WriteFile(filepath.Join(dataDir, config.YAMLFileName), []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}

	mixedPort := freeLoopbackPort(t)
	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = mixedPort
	profile.NoSystemProxy = true

	svc, err := app.NewService(ctx, app.Options{
		Profile:            profile,
		DataDir:            dataDir,
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      true,
		SecretBox:          sync.NewMemorySecretBox(),
		ListenAddr:         "127.0.0.1",
		DisableEngineStart: true,
	})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer func() { _ = svc.Close() }()

	// Wait briefly for autoRefreshLoop's one-shot boot schema upgrade to complete.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := svc.Snapshot()
		if len(snap.Nodes) == 2 {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("expected legacy SchemaVersion=0 cache to auto-upgrade to 2 nodes on boot, got %d", len(svc.Snapshot().Nodes))
}

func TestServicePersistedExitCachePromotesUnknownNodeRegion(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	cacheDir := filepath.Join(dataDir, "cache", "providers")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	provCache := `{
  "schemaVersion": 2,
  "providerId": "gcp",
  "nodes": [
    {
      "id": "gcp:GCP-Reality",
      "name": "GCP-Reality",
      "sourceId": "gcp",
      "sourceBadge": "GCP",
      "protocol": "vless",
      "region": "OTHER",
      "outbound": {"type":"socks","tag":"gcp:GCP-Reality","server":"198.51.100.10","server_port":1080,"version":"5"}
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(cacheDir, "gcp.json"), []byte(provCache), 0o600); err != nil {
		t.Fatal(err)
	}
	exitsJSON := `{
  "gcp:GCP-Reality": {
    "nodeTag": "gcp:GCP-Reality",
    "ip": "35.201.100.8",
    "country": "tw",
    "colo": "TPE",
    "checkedAt": 1790000000
  }
}`
	if err := os.WriteFile(filepath.Join(dataDir, "cache", "exits.json"), []byte(exitsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	yamlContent := "providers:\n  - id: gcp\n    name: GCP\n    url: https://sub.example.com/gcp\n    enabled: true\n"
	if err := os.WriteFile(filepath.Join(dataDir, config.YAMLFileName), []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}

	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = freeLoopbackPort(t)
	profile.NoSystemProxy = true

	svc, err := app.NewService(ctx, app.Options{
		Profile:            profile,
		DataDir:            dataDir,
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      true,
		SecretBox:          sync.NewMemorySecretBox(),
		ListenAddr:         "127.0.0.1",
		DisableEngineStart: true,
	})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer func() { _ = svc.Close() }()

	snap := svc.Snapshot()
	if len(snap.Nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(snap.Nodes))
	}
	if snap.Nodes[0].Region != "TW" || snap.Nodes[0].Exit == nil || snap.Nodes[0].Exit.Country != "TW" {
		t.Fatalf("expected persisted exit cache to promote GCP-Reality region to TW, got %+v (exit=%+v)", snap.Nodes[0], snap.Nodes[0].Exit)
	}

	// Removing the provider prunes its exit cache entries on disk too.
	if err := svc.RemoveProvider(ctx, "gcp"); err != nil {
		t.Fatalf("RemoveProvider(gcp): %v", err)
	}
	afterExitsRaw, _ := os.ReadFile(filepath.Join(dataDir, "cache", "exits.json"))
	if strings.Contains(string(afterExitsRaw), "gcp:GCP-Reality") {
		t.Fatalf("expected RemoveProvider to prune gcp exit cache entries, got: %s", string(afterExitsRaw))
	}
}

func TestServiceDebouncedAutoSyncAndNonFatalError(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	var (
		davMu     gosync.Mutex
		davFiles  = make(map[string][]byte)
		putCalls  atomic.Int32
		failPuts  atomic.Bool
	)
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "alice" || p != "secret-webdav-pass" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		davMu.Lock()
		defer davMu.Unlock()

		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet, http.MethodHead:
			data, exists := davFiles[r.URL.Path]
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				_, _ = w.Write(data)
			}
		case http.MethodPut:
			if failPuts.Load() {
				http.Error(w, "upstream storage quota exceeded token=SECRET_DAV_ERR", http.StatusInternalServerError)
				return
			}
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(r.Body)
			davFiles[r.URL.Path] = buf.Bytes()
			putCalls.Add(1)
			w.Header().Set("ETag", `"v2"`)
			w.WriteHeader(http.StatusCreated)
		case "MOVE":
			src := davFiles[r.URL.Path]
			delete(davFiles, r.URL.Path)
			destPath := "/vane" + sync.DefaultRemotePath
			if u, uerr := url.Parse(r.Header.Get("Destination")); uerr == nil && u.Path != "" {
				destPath = u.Path
			}
			davFiles[destPath] = src
			w.Header().Set("ETag", `"v2"`)
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			delete(davFiles, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davSrv.Close()

	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = freeLoopbackPort(t)
	profile.NoSystemProxy = true

	svc, err := app.NewService(ctx, app.Options{
		Profile:            profile,
		DataDir:            dataDir,
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      true,
		SecretBox:          sync.NewMemorySecretBox(),
		AutoSyncDebounce:   150 * time.Millisecond,
		DisableEngineStart: true,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	if err := svc.ConfigureSync(sync.Config{
		BaseURL:    davSrv.URL + "/vane",
		Username:   "alice",
		DeviceName: "Win11-AutoSync",
	}, sync.Secrets{
		Password:   "secret-webdav-pass",
		Passphrase: "autosync-passphrase",
	}, true); err != nil {
		t.Fatalf("ConfigureSync: %v", err)
	}

	// Rapid burst of 3 YAML mutations within one debounce window must coalesce into 1 WebDAV PUT.
	if err := svc.UpsertRoute(ctx, config.MatchList{"domain:claude.ai"}, "proxy"); err != nil {
		t.Fatalf("UpsertRoute 1: %v", err)
	}
	if err := svc.SetRouteTarget(ctx, 1, "direct"); err != nil {
		t.Fatalf("SetRouteTarget: %v", err)
	}
	if err := svc.UpsertRoute(ctx, config.MatchList{"suffix:openai.com"}, "proxy"); err != nil {
		t.Fatalf("UpsertRoute 2: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if putCalls.Load() >= 1 && svc.Snapshot().Sync.LastSyncAt > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if got := putCalls.Load(); got != 1 {
		t.Fatalf("expected 3 rapid YAML edits to coalesce into 1 debounced PUT, got %d", got)
	}

	// Re-ConfigureSync with blank Password & Passphrase (keeping AutoSync=true) must keep secrets working.
	if err := svc.ConfigureSync(sync.Config{
		BaseURL:    davSrv.URL + "/vane",
		Username:   "alice",
		DeviceName: "Win11-AutoSync-2",
	}, sync.Secrets{}, true); err != nil {
		t.Fatalf("ConfigureSync blank secrets: %v", err)
	}

	// Simulate WebDAV server outage: local YAML mutation must still succeed, and non-fatal redacted LastError must be recorded.
	failPuts.Store(true)
	if err := svc.SetRouteTarget(ctx, 1, "proxy"); err != nil {
		t.Fatalf("local SetRouteTarget must not fail when WebDAV is down: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if svc.Snapshot().Sync.LastError != "" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	redSnap := svc.RedactedSnapshot()
	if redSnap.Sync.LastError == "" {
		t.Fatal("expected non-fatal background AutoSync error to be recorded in Snapshot().Sync.LastError")
	}
	if strings.Contains(redSnap.Sync.LastError, "SECRET_DAV_ERR") {
		t.Fatalf("Sync.LastError leaked unredacted token: %q", redSnap.Sync.LastError)
	}
}

func TestServiceFirstBootV1AutoMigrationBlankFromDirAndAutoRefresh(t *testing.T) {
	ctx := context.Background()

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Join([]string{
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01",
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.2:8388#US-01",
		}, "\n")))
	}))
	defer subSrv.Close()

	// Case A: First boot with only <dataDir>/shared.json (no vane.yaml) auto-migrates
	// shared.json -> vane.yaml (mapping "proxy" action -> "proxy") and fetches uncached providers on boot!
	bootDir := t.TempDir()
	v1BootJSON := `{
		"schemaVersion": 1,
		"providers": [
			{"id": "main", "name": "主力", "kind": "subscription", "url": "` + subSrv.URL + `/sub", "enabled": true, "updateHours": 24}
		],
		"routeGroups": [
			{"id": "ai", "action": "proxy", "rules": [{"type": "DOMAIN", "value": "claude.ai"}]}
		]
	}`
	if err := os.WriteFile(filepath.Join(bootDir, "shared.json"), []byte(v1BootJSON), 0o600); err != nil {
		t.Fatalf("write shared.json: %v", err)
	}

	profA := buildinfo.ResolveProfile(true, bootDir)
	profA.DataDir = bootDir
	profA.MixedPort = freeLoopbackPort(t)
	profA.NoSystemProxy = true

	svcA, err := app.NewService(ctx, app.Options{
		Profile:            profA,
		DataDir:            bootDir,
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      true,
		SecretBox:          sync.NewMemorySecretBox(),
		DisableEngineStart: true,
	})
	if err != nil {
		t.Fatalf("NewService first-boot migration: %v", err)
	}
	defer func() { _ = svcA.Close() }()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(svcA.Snapshot().Nodes) == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	snapA := svcA.Snapshot()
	if len(snapA.Providers) != 1 || len(snapA.Nodes) != 2 {
		t.Fatalf("expected auto-migrated provider + 2 auto-fetched nodes on boot, got providers=%d nodes=%d", len(snapA.Providers), len(snapA.Nodes))
	}
	foundClaudeProxy := false
	for _, r := range snapA.Routes {
		if len(r.Match) == 1 && r.Match[0] == "domain:claude.ai" && r.ConfiguredTarget == "proxy" {
			foundClaudeProxy = true
		}
	}
	if !foundClaudeProxy {
		t.Fatalf("expected migrated claude.ai route target to be 'proxy', got routes=%+v", snapA.Routes)
	}

	// Case B: MigrateV1 with blank fromDir ("") defaults to s.DataDir() and triggers post-migrate provider refresh.
	migDir := t.TempDir()
	profB := buildinfo.ResolveProfile(true, migDir)
	profB.DataDir = migDir
	profB.MixedPort = freeLoopbackPort(t)
	profB.NoSystemProxy = true

	svcB, err := app.NewService(ctx, app.Options{
		Profile:            profB,
		DataDir:            migDir,
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      true,
		SecretBox:          sync.NewMemorySecretBox(),
		DisableEngineStart: true,
	})
	if err != nil {
		t.Fatalf("NewService B: %v", err)
	}
	defer func() { _ = svcB.Close() }()

	if err := os.WriteFile(filepath.Join(migDir, "shared.json"), []byte(v1BootJSON), 0o600); err != nil {
		t.Fatalf("write migDir shared.json: %v", err)
	}
	rep, _, err := svcB.MigrateV1(ctx, "", true)
	if err != nil {
		t.Fatalf("MigrateV1(fromDir=\"\", apply=true) failed: %v", err)
	}
	if rep.ProvidersMigrated != 1 {
		t.Fatalf("unexpected MigrateV1 report: %+v", rep)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(svcB.Snapshot().Nodes) == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if gotNodes := len(svcB.Snapshot().Nodes); gotNodes != 2 {
		t.Fatalf("expected post-MigrateV1 async refresh to populate 2 nodes, got %d", gotNodes)
	}
}
