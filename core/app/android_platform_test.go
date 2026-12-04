package app

// The Android platform's answers.
//
// Same struct, same API, but the device half of the world is different: there is no
// WinINet, no elevated service, no UWP and no MCP, and interception happens only through a
// VPN the user granted once. These tests pin that, because the failure the user actually
// hit was a Windows value surviving onto the phone: a stopped VPN reported
// takeover.method = "system-proxy", which describes a mechanism Android does not have.

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/platform"
)

// testSecretBox stands in for the Android Keystore so a Windows test run can exercise the
// sync path without a Keystore. Reversible on purpose - the test has to read its own
// output - and it names itself, which is what the settings page shows.
type testSecretBox struct{}

func (testSecretBox) Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("test: empty")
	}
	out := make([]byte, len(plain))
	for i := range plain {
		out[i] = plain[i] ^ 0x5a
	}
	return out, nil
}

func (testSecretBox) Unprotect(cipher []byte) ([]byte, error) { return testSecretBox{}.Protect(cipher) }

func (testSecretBox) Describe() string { return "android-keystore" }

var _ platform.SecretBox = testSecretBox{}

// stubDriver is an engine driver that never starts, so these tests stay about the
// configuration and the snapshot rather than about mihomo.
type stubDriver struct{}

func (stubDriver) Start(context.Context, engine.RunConfig) (engine.RunningInfo, error) {
	return engine.RunningInfo{}, errors.New("stub: no engine")
}

func (stubDriver) Reload(context.Context, []byte) error { return nil }

func (stubDriver) Stop(context.Context) error { return nil }

func (stubDriver) Status(context.Context) (engine.DriverStatus, error) {
	return engine.DriverStatus{}, nil
}

// discardLogger keeps the test output clean; the app logs reasons a test already knows.
func discardLogger() *log.Logger { return log.New(io.Discard, "", 0) }

// androidApp builds an Android-configured app in a fresh data directory.
func androidApp(t *testing.T) *App {
	t.Helper()
	a, err := New(Options{
		DataDir:       t.TempDir(),
		AssetsDir:     "",
		NoSystemProxy: true,
		Version:       "test",
		Platform:      "android",
		SecretBox:     testSecretBox{},
		Driver:        &stubDriver{},
		Log:           discardLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

// TestAndroidCapabilitiesAreTheDevicesOwn checks the block a UI keys its navigation on.
func TestAndroidCapabilitiesAreTheDevicesOwn(t *testing.T) {
	snap := androidApp(t).Snapshot()

	caps := snap.Capabilities
	if caps.Platform != "android" {
		t.Errorf("platform = %q, want android", caps.Platform)
	}
	for name, got := range map[string]bool{
		"systemProxy":    caps.SystemProxy,
		"windowsService": caps.WindowsService,
		"uwpLoopback":    caps.UWPLoopback,
		"mcp":            caps.MCP,
	} {
		if got {
			t.Errorf("%s is true on Android; the page would offer a switch that does nothing", name)
		}
	}
	if !caps.AppSplitTunnel {
		t.Error("appSplitTunnel is false on Android, which is the platform that has it")
	}
	if !caps.VpnConsent {
		t.Error("vpnConsent is false on Android, which needs consent to start a VPN")
	}
}

// TestAndroidTakeoverIsAlwaysTheVPN is the regression test for the reported bug.
//
// With the VPN stopped, the snapshot must still say "tun": that is the only mechanism the
// device has, and "system-proxy" is a Windows word that made the stopped state look like
// a broken desktop install.
func TestAndroidTakeoverIsAlwaysTheVPN(t *testing.T) {
	a := androidApp(t)

	snap := a.Snapshot()
	if snap.Takeover.Enabled {
		t.Fatal("takeover is on before the VPN was started")
	}
	if snap.Takeover.Method != config.TakeoverTUN {
		t.Errorf("stopped takeover.method = %q, want %q", snap.Takeover.Method, config.TakeoverTUN)
	}
	if snap.Takeover.ProxyBackend != "vpn" {
		t.Errorf("proxyBackend = %q, want vpn", snap.Takeover.ProxyBackend)
	}

	// And no system-proxy row exists to render: there is nothing on this platform for it
	// to measure, so a row would be a measured lie.
	for _, entry := range snap.Entries {
		if entry.Kind == "system-proxy" {
			t.Errorf("Android snapshot carries a system-proxy entry: %+v", entry)
		}
	}

	var sawTun bool
	for _, entry := range snap.Entries {
		if entry.Kind == "tun" {
			sawTun = true
			if entry.Status != "unused" {
				t.Errorf("the stopped VPN's row claims status %q", entry.Status)
			}
		}
	}
	if !sawTun {
		t.Error("Android snapshot has no tun entry")
	}
}

// TestAndroidTakeoverCoercesASettingsWrite checks the other direction: a client that
// writes "system-proxy" through the shared contract cannot leave that value stored.
func TestAndroidTakeoverCoercesASettingsWrite(t *testing.T) {
	a := androidApp(t)
	if err := a.SetTakeover(true, config.TakeoverSystemProxy); err != nil {
		t.Fatalf("SetTakeover: %v", err)
	}
	if got := a.Store().Local().TakeoverMethod; got != config.TakeoverTUN {
		t.Errorf("stored method = %q, want %q", got, config.TakeoverTUN)
	}
	if got := a.Snapshot().Takeover.Method; got != config.TakeoverTUN {
		t.Errorf("snapshot method = %q, want %q", got, config.TakeoverTUN)
	}
}

// TestAndroidRepairsAStoredWindowsMethod covers the upgrade path: a local.json written by
// a Windows run is already on the device when the new build starts.
func TestAndroidRepairsAStoredWindowsMethod(t *testing.T) {
	dir := t.TempDir()

	// A store that already exists, with the Windows value in it.
	opts := Options{DataDir: dir, NoSystemProxy: true, Version: "test", Log: discardLogger()}
	first, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := first.Store().Local().TakeoverMethod; got != config.TakeoverSystemProxy {
		t.Fatalf("the fresh store should start as Windows, got %q", got)
	}

	// The same directory, opened as Android: construction repairs it.
	second, err := New(Options{
		DataDir: dir, NoSystemProxy: true, Version: "test",
		Log: discardLogger(), Platform: "android", Driver: &stubDriver{},
	})
	if err != nil {
		t.Fatalf("New as Android: %v", err)
	}
	if got := second.Store().Local().TakeoverMethod; got != config.TakeoverTUN {
		t.Errorf("repaired method = %q, want %q", got, config.TakeoverTUN)
	}
}

// TestSyncBackendIsTheInjectedBox checks that the settings page reports the mechanism the
// core actually used, not a platform default it did not use.
func TestSyncBackendIsTheInjectedBox(t *testing.T) {
	a := androidApp(t)
	if got := a.SyncConfigView().Backend; got != "android-keystore" {
		t.Errorf("sync backend = %q, want android-keystore", got)
	}
}

// TestWindowsCapabilitiesKeepTheDesktopSwitches stops the repair above from breaking the
// machine the other UI runs on.
func TestWindowsCapabilitiesKeepTheDesktopSwitches(t *testing.T) {
	a, err := New(Options{
		DataDir: t.TempDir(), NoSystemProxy: true, Version: "test",
		Log: discardLogger(), Driver: &stubDriver{},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	caps := a.Snapshot().Capabilities
	if caps.Platform != "windows" || !caps.SystemProxy || !caps.WindowsService || !caps.UWPLoopback || !caps.MCP {
		t.Errorf("Windows capabilities = %+v", caps)
	}
	if caps.AppSplitTunnel || caps.VpnConsent {
		t.Errorf("Windows claims an Android capability: %+v", caps)
	}
	if got := a.Store().Local().TakeoverMethod; got != config.TakeoverSystemProxy {
		t.Errorf("Windows method = %q, want system-proxy", got)
	}
}
