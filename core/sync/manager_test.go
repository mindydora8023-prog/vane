package sync

// The manager's three-way state machine, against a fake WebDAV server under t.TempDir().
//
// The two properties being checked are the ones a two-way copy cannot have: "both sides
// changed" is distinguishable from "one side changed", and the credentials live under
// DPAPI in a file of their own rather than in shared.json.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/platform"
)

// fakeSecretBox stands in for DPAPI on a platform that has none.
//
// The sync state machine is the thing these tests are about - push, pull, conflict,
// credential lifetime - and none of that is Windows-specific. The one Windows-only piece is
// the secret box, so on Linux CI the tests would otherwise all fail on the first Configure
// with "DPAPI is only available on Windows" and verify nothing.
//
// This is a test double, not a second production backend: platform/dpapi_other.go stays
// fail-closed, so a real non-Windows build still refuses to store a secret it cannot
// protect. The transform is reversible by design (a test needs to read its own output) and
// is deliberately not encryption; the test that checks the real thing
// (TestCredentialsAreStoredUnderDPAPI) still skips here.
type fakeSecretBox struct{}

const fakeBoxPrefix = "vane-test-box:"

func (fakeSecretBox) Protect(plain []byte) ([]byte, error) {
	out := append([]byte(fakeBoxPrefix), plain...)
	for i := len(fakeBoxPrefix); i < len(out); i++ {
		out[i] ^= 0x5a
	}
	return out, nil
}

func (fakeSecretBox) Unprotect(cipher []byte) ([]byte, error) {
	if !bytes.HasPrefix(cipher, []byte(fakeBoxPrefix)) {
		return nil, errors.New("fakeSecretBox: not sealed by this box")
	}
	out := append([]byte(nil), cipher[len(fakeBoxPrefix):]...)
	for i := range out {
		out[i] ^= 0x5a
	}
	return out, nil
}

func (fakeSecretBox) Describe() string { return "test-fake" }

// testSecretBox is the box a manager under test should use: the real one where the platform
// has it, and the double where it does not.
func testSecretBox() platform.SecretBox {
	if box := platform.DefaultSecretBox(); box.Describe() == "dpapi" {
		return box
	}
	return fakeSecretBox{}
}

// managerFor builds a store and manager under one temporary directory.
func managerFor(t *testing.T) (*Manager, *config.Store, *fakeDAV, *httptest.Server) {
	t.Helper()
	dataDir := t.TempDir()
	store, err := config.OpenStore(dataDir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	dav := newFakeDAV()
	server := httptest.NewServer(dav)
	t.Cleanup(server.Close)

	manager := NewManager(dataDir, store, testSecretBox())
	return manager, store, dav, server
}

// configure points a manager at the fake server.
func configure(t *testing.T, manager *Manager, server *httptest.Server) {
	t.Helper()
	if err := manager.Configure(ConfigureRequest{
		URL:        server.URL,
		RemotePath: "/vane/shared.vane.enc",
		Username:   "user",
		Password:   "password",
		Passphrase: "correct horse battery staple",
		DeviceName: "desktop",
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
}

// remoteSnapshot reads what the fake server holds, decrypted.
func remoteSnapshot(t *testing.T, dav *fakeDAV, passphrase string) (SnapshotPayload, bool) {
	t.Helper()
	body, ok := dav.file("/vane/shared.vane.enc")
	if !ok {
		return SnapshotPayload{}, false
	}
	payload, err := Open(body, passphrase)
	if err != nil {
		t.Fatalf("Open the remote snapshot: %v", err)
	}
	return payload, true
}

func TestSyncPushesWhenTheRemoteIsEmpty(t *testing.T) {
	manager, store, dav, server := managerFor(t)
	configure(t, manager, server)

	// A local change, so the pushed configuration is not the default one.
	if err := store.UpdateShared(func(c *config.SharedConfig) error {
		c.General.SpeedTestConcurrency = 7
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	pulled, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if pulled {
		t.Error("a push should not report that shared.json was replaced")
	}

	payload, ok := remoteSnapshot(t, dav, "correct horse battery staple")
	if !ok {
		t.Fatal("nothing was uploaded")
	}
	if payload.Shared.General.SpeedTestConcurrency != 7 {
		t.Errorf("the uploaded configuration is not this device's: %+v", payload.Shared.General)
	}
	if payload.DeviceName != "desktop" {
		t.Errorf("device = %q, want desktop", payload.DeviceName)
	}

	view := manager.View()
	if view.Status != StatusPushed {
		t.Errorf("status = %q, want pushed", view.Status)
	}
	if view.BaseHash == "" || view.BaseHash != view.RemoteHash {
		t.Errorf("the base and remote hashes should agree after a push: %+v", view)
	}
}

func TestSyncPullsWhenOnlyTheRemoteChanged(t *testing.T) {
	manager, store, dav, server := managerFor(t)
	configure(t, manager, server)

	// Establish a base both sides agree on.
	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	// Another device writes a configuration with a different preference.
	other := config.DefaultShared()
	other.General.SpeedTestConcurrency = 3
	other.RouteGroups[0].Name = "来自另一台机器"
	body, err := Seal(SnapshotPayload{
		DeviceName: "laptop",
		Shared:     other,
	}, "correct horse battery staple", DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	dav.setFile("/vane/shared.vane.enc", body)

	pulled, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if !pulled {
		t.Fatal("a pull should report that shared.json was replaced")
	}

	// The local configuration is the remote one now, and the undo copy is what a user
	// would go back to.
	if got := store.Shared().General.SpeedTestConcurrency; got != 3 {
		t.Errorf("speed test concurrency = %d, want 3", got)
	}
	if got := store.Shared().RouteGroups[0].Name; got != "来自另一台机器" {
		t.Errorf("route name = %q, want the remote one", got)
	}
	if !manager.View().CanUndo {
		t.Error("a pull should leave an undo available")
	}

	// And undo restores the configuration that was here.
	if err := manager.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if got := store.Shared().General.SpeedTestConcurrency; got == 3 {
		t.Error("undo did not restore the previous configuration")
	}
	if manager.View().CanUndo {
		t.Error("the undo copy should be consumed")
	}
}

func TestSyncPushesWhenOnlyTheLocalChanged(t *testing.T) {
	manager, store, dav, server := managerFor(t)
	configure(t, manager, server)

	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	if err := store.UpdateShared(func(c *config.SharedConfig) error {
		c.General.LogLevel = "debug"
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	pulled, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if pulled {
		t.Error("a push should not report a replacement")
	}

	payload, ok := remoteSnapshot(t, dav, "correct horse battery staple")
	if !ok {
		t.Fatal("nothing was uploaded")
	}
	if payload.Shared.General.LogLevel != "debug" {
		t.Errorf("the remote does not hold the local change: %+v", payload.Shared.General)
	}
}

func TestSyncReportsAConflictWhenBothSidesChanged(t *testing.T) {
	manager, store, dav, server := managerFor(t)
	configure(t, manager, server)

	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	// The remote moves on.
	other := config.DefaultShared()
	other.General.SpeedTestConcurrency = 2
	other.RouteGroups[0].Name = "远端"
	body, err := Seal(SnapshotPayload{
		DeviceName: "laptop",
		Shared:     other,
	}, "correct horse battery staple", DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	dav.setFile("/vane/shared.vane.enc", body)

	// And so does this device.
	if err := store.UpdateShared(func(c *config.SharedConfig) error {
		c.General.SpeedTestConcurrency = 9
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	pulled, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if pulled {
		t.Error("a conflict must not silently replace shared.json")
	}

	view := manager.View()
	if view.Status != StatusConflict {
		t.Fatalf("status = %q, want conflict", view.Status)
	}
	if view.Conflict == nil {
		t.Fatal("no conflict was described")
	}
	if view.Conflict.RemoteDevice != "laptop" {
		t.Errorf("remote device = %q, want laptop", view.Conflict.RemoteDevice)
	}
	// Neither side was overwritten: the local configuration is still this device's.
	if got := store.Shared().General.SpeedTestConcurrency; got != 9 {
		t.Errorf("the local configuration was replaced during a conflict: %d", got)
	}

	// Resolving "local" pushes this device's version and clears the conflict.
	pulled, err = manager.Resolve(context.Background(), "local")
	if err != nil {
		t.Fatalf("Resolve local: %v", err)
	}
	if pulled {
		t.Error("resolving local should push, not pull")
	}
	if manager.View().Conflict != nil {
		t.Error("the conflict was not cleared")
	}
	payload, ok := remoteSnapshot(t, dav, "correct horse battery staple")
	if !ok {
		t.Fatal("nothing was uploaded")
	}
	if payload.Shared.General.SpeedTestConcurrency != 9 {
		t.Errorf("the remote does not hold the local choice: %+v", payload.Shared.General)
	}
}

func TestResolveRemoteReplacesTheLocalConfiguration(t *testing.T) {
	manager, store, dav, server := managerFor(t)
	configure(t, manager, server)

	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	other := config.DefaultShared()
	other.General.SpeedTestConcurrency = 5
	other.RouteGroups[0].Name = "远端胜出"
	body, err := Seal(SnapshotPayload{
		DeviceName: "laptop",
		Shared:     other,
	}, "correct horse battery staple", DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	dav.setFile("/vane/shared.vane.enc", body)

	if err := store.UpdateShared(func(c *config.SharedConfig) error {
		c.General.LogLevel = "warn"
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if manager.View().Status != StatusConflict {
		t.Fatalf("status = %q, want conflict", manager.View().Status)
	}

	pulled, err := manager.Resolve(context.Background(), "remote")
	if err != nil {
		t.Fatalf("Resolve remote: %v", err)
	}
	if !pulled {
		t.Error("resolving remote should report a replacement")
	}
	if got := store.Shared().General.SpeedTestConcurrency; got != 5 {
		t.Errorf("the remote configuration was not applied: %d", got)
	}
	if got := store.Shared().RouteGroups[0].Name; got != "远端胜出" {
		t.Errorf("route name = %q, want the remote one", got)
	}
}

func TestResolveRefusesAnUnknownChoice(t *testing.T) {
	manager, _, dav, server := managerFor(t)
	configure(t, manager, server)

	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	other := config.DefaultShared()
	other.General.SpeedTestConcurrency = 2
	body, err := Seal(SnapshotPayload{DeviceName: "laptop", Shared: other}, "correct horse battery staple", DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	dav.setFile("/vane/shared.vane.enc", body)
	// A local change too, so there is a conflict to resolve.
	if err := manager.store.UpdateShared(func(c *config.SharedConfig) error {
		c.General.LogLevel = "debug"
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}
	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if _, err := manager.Resolve(context.Background(), "merge"); err == nil {
		t.Fatal("an unknown choice should be refused rather than guessed")
	}
}

func TestSyncRefusesAWrongPassphraseWithoutApplying(t *testing.T) {
	manager, store, dav, server := managerFor(t)
	configure(t, manager, server)

	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	before := store.Shared()

	// The remote is re-sealed with a different passphrase, which is what a user typing
	// the wrong one produces.
	other := config.DefaultShared()
	other.General.LogLevel = "error"
	body, err := Seal(SnapshotPayload{DeviceName: "laptop", Shared: other}, "a different passphrase", DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	dav.setFile("/vane/shared.vane.enc", body)

	if _, err := manager.Sync(context.Background()); err == nil {
		t.Fatal("the wrong passphrase should have failed")
	}

	// Nothing was applied: a failed decryption must not leave shared.json half-replaced.
	if store.Shared().General.LogLevel == "error" {
		t.Error("a failed sync applied the remote configuration")
	}
	_ = before
	if view := manager.View(); view.Status != StatusError {
		t.Errorf("status = %q, want error", view.Status)
	}
}

func TestCredentialsNeverReachSharedJSON(t *testing.T) {
	manager, store, _, server := managerFor(t)
	configure(t, manager, server)

	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	// shared.json syncs. A password in it would sync too, which is the reason this file
	// split exists.
	body, err := os.ReadFile(filepath.Join(store.Dir(), config.SharedFileName))
	if err != nil {
		t.Fatalf("read shared.json: %v", err)
	}
	for _, secret := range []string{"password", "correct horse battery staple", "dav.example.com", server.URL} {
		if strings.Contains(string(body), secret) {
			t.Errorf("shared.json contains %q, which would sync", secret)
		}
	}
	// Neither does the state file: it holds the URL and the hashes, never a secret.
	stateBody, err := os.ReadFile(filepath.Join(store.Dir(), stateFileName))
	if err != nil {
		t.Fatalf("read sync-state.json: %v", err)
	}
	for _, secret := range []string{"password", "correct horse battery staple"} {
		if strings.Contains(string(stateBody), secret) {
			t.Errorf("sync-state.json contains %q", secret)
		}
	}
}

func TestCredentialsAreStoredUnderDPAPI(t *testing.T) {
	manager, store, _, server := managerFor(t)
	if platform.DefaultSecretBox().Describe() != "dpapi" {
		t.Skip("DPAPI is not available here")
	}
	configure(t, manager, server)

	cipher, err := os.ReadFile(filepath.Join(store.Dir(), secretFileName))
	if err != nil {
		t.Fatalf("read %s: %v", secretFileName, err)
	}
	// DPAPI's output is not JSON and does not contain the plaintext. A file that did
	// would be a password sitting in a folder the user can read.
	if json.Valid(cipher) {
		t.Error("the secret file is JSON, which means it is not encrypted")
	}
	if strings.Contains(string(cipher), "correct horse") {
		t.Error("the secret file contains the passphrase in the clear")
	}

	// And it round-trips through a fresh manager, which is what a restart does.
	reopened := NewManager(store.Dir(), store, platform.DefaultSecretBox())
	if err := reopened.LoadError(); err != nil {
		t.Fatalf("reopening the state: %v", err)
	}
	view := reopened.View()
	if !view.Configured || !view.HasPassword || !view.HasPassphrase {
		t.Errorf("the credentials did not survive a restart: %+v", view)
	}
}

func TestConfigureKeepsAStoredSecretWhenTheFieldIsEmpty(t *testing.T) {
	manager, _, _, server := managerFor(t)
	configure(t, manager, server)

	// Saving an unrelated edit must not require typing the password again.
	if err := manager.Configure(ConfigureRequest{
		URL:        server.URL,
		RemotePath: "/vane/shared.vane.enc",
		Username:   "renamed-user",
		DeviceName: "desktop",
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	view := manager.View()
	if !view.HasPassword || !view.HasPassphrase {
		t.Errorf("the stored secrets were dropped: %+v", view)
	}
	if view.Username != "renamed-user" {
		t.Errorf("username = %q", view.Username)
	}
}

func TestConfigureRequiresAPassphrase(t *testing.T) {
	dataDir := t.TempDir()
	store, err := config.OpenStore(dataDir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(dataDir, store, platform.DefaultSecretBox())

	// No passphrase: the snapshot would be encrypted with a key anyone could derive.
	if err := manager.Configure(ConfigureRequest{URL: "https://dav.example.com"}); err == nil {
		t.Fatal("a configuration with no passphrase should be refused")
	}
}

func TestClearConfigForgetsEverything(t *testing.T) {
	manager, store, _, server := managerFor(t)
	configure(t, manager, server)
	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if err := manager.ClearConfig(); err != nil {
		t.Fatalf("ClearConfig: %v", err)
	}

	view := manager.View()
	if view.Configured || view.HasPassword || view.HasPassphrase {
		t.Errorf("the configuration was not cleared: %+v", view)
	}
	if view.Status != StatusNotConfigured {
		t.Errorf("status = %q, want not-configured", view.Status)
	}
	// The secret file is gone, not merely emptied.
	if _, err := os.Stat(filepath.Join(store.Dir(), secretFileName)); !os.IsNotExist(err) {
		t.Errorf("the secret file was not removed: %v", err)
	}
	// And a sync now explains itself.
	if _, err := manager.Sync(context.Background()); err == nil {
		t.Error("a sync with no configuration should fail")
	}
}

func TestViewMasksSecrets(t *testing.T) {
	manager, _, _, server := managerFor(t)
	configure(t, manager, server)

	body, err := json.Marshal(manager.View())
	if err != nil {
		t.Fatalf("encode view: %v", err)
	}
	for _, secret := range []string{"password", "correct horse battery staple"} {
		if strings.Contains(string(body), secret) {
			t.Errorf("the view contains %q", secret)
		}
	}
	// The presence of each secret is reported, because the page shows whether one is set.
	for _, field := range []string{"hasPassword", "hasPassphrase"} {
		if !strings.Contains(string(body), field) {
			t.Errorf("the view does not report %s", field)
		}
	}
}

// TestManagerTestWorksBeforeSave pins the first sync of a fresh device: the setup form's
// \"test\" button has to work before anything is stored, because that is the moment a user
// finds out whether the URL and password are right.
func TestManagerTestWorksBeforeSave(t *testing.T) {
	manager, _, _, server := managerFor(t)

	err := manager.Test(context.Background(), &ConfigureRequest{
		URL:        server.URL,
		RemotePath: "/vane/shared.vane.enc",
		Username:   "user",
		Password:   "password",
	})
	if err != nil {
		t.Fatalf("Test before Configure: %v", err)
	}

	// And testing with nothing at all still explains itself rather than crashing.
	if err := manager.Test(context.Background(), nil); err == nil {
		t.Error("an unconfigured test should explain that no server is configured")
	}
}
