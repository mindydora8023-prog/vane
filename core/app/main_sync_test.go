package app_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

func TestSyncedMainOutboundDrivesLocalStateAndSelectionWritesYAML(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	yamlText := `# top comment kept
explicit_routing: true
main_outbound: self-us
providers: []
nodes:
  - id: self-us
    name: 自建 US
    uri: ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@3.3.3.3:8388#US-Self
outbounds: []
routes: []
`
	if err := os.WriteFile(filepath.Join(dataDir, config.YAMLFileName), []byte(yamlText), 0o600); err != nil {
		t.Fatalf("write vane.yaml: %v", err)
	}
	// Simulate a device whose local.json still holds the pre-sync selection.
	local := config.DefaultLocalConfig(freeLoopbackPort(t))
	local.MainOutbound = "auto"
	local.Selected = map[string]string{"proxy": "auto"}
	local.TakeoverEnabled = false
	local.TakeoverMethod = config.TakeoverSystemProxy
	localBytes, err := json.Marshal(local)
	if err != nil {
		t.Fatalf("marshal local.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, config.LocalFileName), localBytes, 0o600); err != nil {
		t.Fatalf("write local.json: %v", err)
	}

	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = local.MixedPort
	profile.NoSystemProxy = true
	svc, err := app.NewService(ctx, app.Options{
		Profile:            profile,
		DataDir:            dataDir,
		AssetsDir:          repoAssetsDir(t),
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      true,
		SecretBox:          sync.NewMemorySecretBox(),
		ListenAddr:         "127.0.0.1",
		DisableEngineStart: true,
		AutoRefreshTick:    24 * 60 * 60 * 1e9,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	snap := svc.Snapshot()
	if snap.Config.MainOutbound != "self-us" {
		t.Fatalf("config main_outbound=%q want self-us", snap.Config.MainOutbound)
	}
	if snap.Local.MainOutbound != "self-us" {
		t.Fatalf("local mainOutbound=%q want mirrored self-us", snap.Local.MainOutbound)
	}
	if exp := svc.Explain(compiler.ExplainQuery{Domain: "example.org"}); exp.SelectedNode != "self-us" {
		t.Fatalf("Explain selected=%q want self-us", exp.SelectedNode)
	}

	// A subsequent selection on this device must persist the synced field in
	// vane.yaml so the other device receives it through WebDAV sync.
	if err := svc.SelectOutbound(ctx, "proxy", "auto"); err != nil {
		t.Fatalf("SelectOutbound: %v", err)
	}
	raw, err := svc.GetRawYAML()
	if err != nil {
		t.Fatalf("GetRawYAML: %v", err)
	}
	updated := string(raw)
	if !strings.Contains(updated, "main_outbound: auto") {
		t.Fatalf("vane.yaml missing updated main_outbound:\n%s", updated)
	}
	if !strings.Contains(updated, "# top comment kept") {
		t.Fatalf("vane.yaml lost comment:\n%s", updated)
	}
	if snap := svc.Snapshot(); snap.Local.MainOutbound != "auto" {
		t.Fatalf("local mainOutbound=%q want auto after selection", snap.Local.MainOutbound)
	}
}
