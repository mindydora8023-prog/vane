package app_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

func TestSplitProxyEnginePublishesGuardPlanAndRunsWithoutTUN(t *testing.T) {
	dataDir := t.TempDir()
	yamlText := `explicit_routing: true
providers: []
nodes:
  - id: self-us
    name: US Self
    uri: ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@3.3.3.3:8388#US-Self
outbounds: []
routes:
  - match: domain:direct.example.com
    to: direct
  - match: domain:proxy.example.com
    to: proxy
`
	if err := os.WriteFile(filepath.Join(dataDir, config.YAMLFileName), []byte(yamlText), 0o600); err != nil {
		t.Fatalf("write vane.yaml: %v", err)
	}
	mixedPort := freeLoopbackPort(t)
	local := config.DefaultLocalConfig(mixedPort)
	local.TakeoverEnabled = true
	local.TakeoverMethod = config.TakeoverTUN
	local.Mode = config.ModeRule
	localBytes, err := json.Marshal(local)
	if err != nil {
		t.Fatalf("marshal local.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, config.LocalFileName), localBytes, 0o600); err != nil {
		t.Fatalf("write local.json: %v", err)
	}

	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = mixedPort
	profile.NoSystemProxy = true
	svc, err := app.NewService(context.Background(), app.Options{
		Profile:            profile,
		DataDir:            dataDir,
		AssetsDir:          repoAssetsDir(t),
		Platform:           compiler.PlatformAndroid,
		NoSystemProxy:      true,
		SecretBox:          sync.NewMemorySecretBox(),
		ListenAddr:         "127.0.0.1",
		ForceAndroidTUN:    true,
		SplitProxyEngine:   true,
		DisableEngineStart: false,
		AutoRefreshTick:    24 * 60 * 60 * 1e9,
	})
	if err != nil {
		t.Fatalf("NewService split engine: %v", err)
	}
	defer func() { _ = svc.Close() }()
	if !svc.Engine().Running() {
		t.Fatal("split proxy engine did not start")
	}
	guardRaw, err := os.ReadFile(filepath.Join(dataDir, compiler.GuardPlanFileName))
	if err != nil {
		t.Fatalf("read published guard plan: %v", err)
	}
	var guardDoc struct {
		Inbounds  []map[string]any `json:"inbounds"`
		Outbounds []map[string]any `json:"outbounds"`
		Route     struct {
			Final string `json:"final"`
		} `json:"route"`
	}
	if err := json.Unmarshal(guardRaw, &guardDoc); err != nil {
		t.Fatalf("decode guard plan: %v", err)
	}
	var guardTun, guardMixed bool
	var enginePort float64
	for _, in := range guardDoc.Inbounds {
		if in["type"] == "tun" {
			guardTun = true
		}
		if in["type"] == "mixed" && in["listen_port"] == float64(mixedPort) {
			guardMixed = true
		}
	}
	for _, ob := range guardDoc.Outbounds {
		if ob["tag"] == "proxy" && ob["type"] == "socks" {
			enginePort, _ = ob["server_port"].(float64)
		}
	}
	if !guardTun || !guardMixed {
		t.Fatalf("guard plan missing tun/app-mixed inbounds: %v", guardDoc.Inbounds)
	}
	if enginePort == 0 || uint16(enginePort) == mixedPort {
		t.Fatalf("guard socks engine port=%v, want non-zero and distinct from app mixed port %d", enginePort, mixedPort)
	}
	if guardDoc.Route.Final != "proxy" {
		t.Fatalf("guard route.final=%q, want proxy", guardDoc.Route.Final)
	}
}
