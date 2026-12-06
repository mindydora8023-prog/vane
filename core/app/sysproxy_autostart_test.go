package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/monitor"
	"github.com/vane-proxy/vane/core/platform"
)

func TestStartReenablesSystemProxyWhenTakeoverPersisted(t *testing.T) {
	a, _, backend, _ := testApp(t)
	port := a.mixedPort()

	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = true
		c.TakeoverMethod = config.TakeoverSystemProxy
		return nil
	}); err != nil {
		t.Fatalf("UpdateLocal: %v", err)
	}

	// Simulate an ungraceful reboot: the pre-Vane state had no proxy, while the
	// registry still pointed at Vane's mixed port.
	beforeBody, err := json.Marshal(platform.SysProxyState{Enabled: false})
	if err != nil {
		t.Fatalf("marshal before state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(a.opts.DataDir, "sysproxy-before.json"), beforeBody, 0o600); err != nil {
		t.Fatalf("write sysproxy-before.json: %v", err)
	}
	backend.state = platform.SysProxyState{
		Enabled: true,
		Server:  fmt.Sprintf("127.0.0.1:%d", port),
		Bypass:  "localhost;127.*;<local>",
	}

	startApp(t, a)

	if got := backend.writeCount(); got != 2 {
		t.Fatalf("writeCount = %d, want 2 (RestoreOnStart then Enable)", got)
	}
	cur := backend.current()
	wantServer := fmt.Sprintf("127.0.0.1:%d", port)
	if !cur.Enabled || cur.Server != wantServer {
		t.Fatalf("system proxy = %+v, want Enabled=true Server=%s", cur, wantServer)
	}

	snap := a.Snapshot()
	if snap.Health != monitor.HealthOK {
		t.Errorf("health = %q, want %q", snap.Health, monitor.HealthOK)
	}
	var sysStatus platform.EntryStatus
	for _, entry := range snap.Entries {
		if entry.Kind == "system-proxy" {
			sysStatus = entry.Status
			break
		}
	}
	if sysStatus != platform.EntryActive {
		t.Errorf("system-proxy entry status = %q, want %q", sysStatus, platform.EntryActive)
	}
}

func TestStartDoesNotEnableSystemProxyWhenTakeoverDisabled(t *testing.T) {
	a, _, backend, _ := testApp(t)
	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = false
		c.TakeoverMethod = config.TakeoverSystemProxy
		return nil
	}); err != nil {
		t.Fatalf("UpdateLocal: %v", err)
	}

	startApp(t, a)

	if got := backend.writeCount(); got != 0 {
		t.Fatalf("writeCount = %d, want 0", got)
	}
	if got := backend.current().Server; got != baselineProxy().Server {
		t.Fatalf("server = %q, want %q", got, baselineProxy().Server)
	}
	for _, entry := range a.Snapshot().Entries {
		if entry.Kind == "system-proxy" && entry.Status != platform.EntryUnused {
			t.Errorf("system-proxy status = %q, want %q", entry.Status, platform.EntryUnused)
		}
	}
}

func TestStartDoesNotEnableSystemProxyUnderNoSystemProxy(t *testing.T) {
	assets := filepath.Join("..", "..", "resources")
	if _, err := os.Stat(filepath.Join(assets, "geo", "geoip.metadb")); err != nil {
		t.Skip("rule data not downloaded; run scripts/fetch-core.ps1")
	}

	a, err := New(Options{
		DataDir:       t.TempDir(),
		AssetsDir:     assets,
		NoSystemProxy: true,
		Version:       "test",
		Driver:        newRecordingDriver(t),
		Log:           discardLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = a.Shutdown(context.Background()) })

	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = true
		c.TakeoverMethod = config.TakeoverSystemProxy
		return nil
	}); err != nil {
		t.Fatalf("UpdateLocal: %v", err)
	}

	startApp(t, a)

	snap := a.Snapshot()
	if snap.Takeover.ProxyBackend != "noop" {
		t.Errorf("proxyBackend = %q, want noop", snap.Takeover.ProxyBackend)
	}
	for _, entry := range snap.Entries {
		if entry.Kind == "system-proxy" && entry.Status != platform.EntryUnused {
			t.Errorf("system-proxy status = %q, want %q", entry.Status, platform.EntryUnused)
		}
	}
}
