package app_test

import (
	"context"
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

func newFailClosedService(t *testing.T, yamlText string) *app.Service {
	t.Helper()
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, config.YAMLFileName), []byte(yamlText), 0o600); err != nil {
		t.Fatalf("write vane.yaml: %v", err)
	}
	port := freeLoopbackPort(t)
	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = port
	profile.NoSystemProxy = true
	svc, err := app.NewService(context.Background(), app.Options{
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
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

const failClosedNodeYAML = `explicit_routing: true
providers: []
nodes:
  - id: self-us
    name: US Self
    uri: ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@3.3.3.3:8388#US-Self
outbounds: []
routes:
  - match: domain:proxy.example.com
    to: proxy
`

func TestSelectOutboundRejectsDirectMainUnderProxyFailClosed(t *testing.T) {
	ctx := context.Background()
	svc := newFailClosedService(t, failClosedNodeYAML)
	snap := svc.Snapshot()
	if !snap.Config.ProxyFailClosedEnabled() {
		t.Fatal("expected proxy_fail_closed default true")
	}
	err := svc.SelectOutbound(ctx, "proxy", "direct")
	if err == nil {
		t.Fatal("SelectOutbound(proxy, direct) must fail under proxy_fail_closed")
	}
	if !strings.Contains(err.Error(), "proxy_fail_closed") {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := svc.Snapshot(); strings.EqualFold(got.Local.MainOutbound, "direct") {
		t.Fatalf("rejected selection mutated local main outbound to direct: %+v", got.Local)
	} else if strings.EqualFold(got.Config.MainOutbound, "direct") {
		t.Fatalf("rejected selection persisted main_outbound direct: %+v", got.Config)
	}
	raw, err := svc.GetRawYAML()
	if err != nil {
		t.Fatalf("GetRawYAML: %v", err)
	}
	if strings.Contains(string(raw), "main_outbound:") {
		t.Fatalf("rejected selection wrote main_outbound:\n%s", raw)
	}
}

func TestSelectOutboundAllowsDirectMainWithExplicitLegacyOptOut(t *testing.T) {
	ctx := context.Background()
	yamlText := "proxy_fail_closed: false\n" + failClosedNodeYAML
	svc := newFailClosedService(t, yamlText)
	if svc.Snapshot().Config.ProxyFailClosedEnabled() {
		t.Fatal("expected explicit proxy_fail_closed=false")
	}
	if err := svc.SelectOutbound(ctx, "proxy", "direct"); err != nil {
		t.Fatalf("legacy opt-out SelectOutbound(proxy, direct) failed: %v", err)
	}
	if got := svc.Snapshot(); !strings.EqualFold(got.Local.MainOutbound, "direct") {
		t.Fatalf("local main outbound=%q, want direct under legacy opt-out", got.Local.MainOutbound)
	}
	raw, err := svc.GetRawYAML()
	if err != nil {
		t.Fatalf("GetRawYAML: %v", err)
	}
	if !strings.Contains(string(raw), "main_outbound: direct") {
		t.Fatalf("legacy opt-out did not persist main_outbound direct:\n%s", raw)
	}
}

func TestSyncedDirectMainIsIgnoredUnderProxyFailClosed(t *testing.T) {
	yamlText := strings.Replace(failClosedNodeYAML, "explicit_routing: true\n", "explicit_routing: true\nmain_outbound: direct\n", 1)
	svc := newFailClosedService(t, yamlText)
	snap := svc.Snapshot()
	if snap.MainOutbound != "proxy" {
		t.Fatalf("snapshot mainOutbound=%q, want proxy", snap.MainOutbound)
	}
	for _, g := range snap.Groups {
		if g.ID != "proxy" {
			continue
		}
		if strings.EqualFold(g.Selected, "direct") {
			t.Fatalf("synced main_outbound=direct leaked into proxy selection: %+v", g)
		}
		for _, m := range g.Members {
			if strings.EqualFold(m, "direct") {
				t.Fatalf("proxy members include direct: %v", g.Members)
			}
		}
		if !strings.EqualFold(g.Selected, "auto") {
			t.Fatalf("proxy selection=%q, want safe auto fallback", g.Selected)
		}
		return
	}
	t.Fatal("proxy group missing")
}
