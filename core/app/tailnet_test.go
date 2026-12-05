package app

// The built-in Tailscale client's state, and the one thing it must never hand out.
//
// The credential tests are written against the bytes Vane would publish - the snapshot,
// the log line, the engine error - rather than against the struct fields, because the
// failure mode is not "a field exists" but "a field is filled in somewhere and reaches a
// screen". A sealed file whose contents equal the key is a bug no type can see either, so
// that is checked on disk.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

// testAuthKey is shaped like a real pre-auth key, because the store checks the prefix:
// a key that does not start with "tskey-" is a paste error, and accepting it would fail
// later at the control plane with a message about the tailnet.
const testAuthKey = "tskey-auth-kPROBE5C0000000000000000"

// tailnetApp is an Android app with the store already set up.
func tailnetApp(t *testing.T) *App {
	t.Helper()
	a := androidApp(t)
	t.Cleanup(func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_ = a.Shutdown(ctx)
	})
	return a
}

// configureTailnet turns the switch on and stores a key.
//
// The engine failures are ignored on purpose: this package's tests run without rule
// assets and with a driver that never starts, so the reload that follows a settings
// change always fails here. What these tests are about is the state the change leaves
// behind - and a failure that names the tailnet store itself is not that, so it is still
// fatal.
func configureTailnet(t *testing.T, a *App, key string) {
	t.Helper()
	_, err := a.SetTailnetPrefs(true, "xiao18-fold", "tail000000.ts.net")
	ignoreEngineFailure(t, err)
	_, err = a.SetTailnetKey(key)
	ignoreEngineFailure(t, err)
}

// ignoreEngineFailure fails the test for a tailnet-store error and ignores the rest.
func ignoreEngineFailure(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if strings.HasPrefix(err.Error(), "tailnet:") {
		t.Fatalf("the tailnet store refused: %v", err)
	}
}

func TestTailnetIsRefusedOffAndroid(t *testing.T) {
	// A Windows core must not have the client at all. This is the boundary that protects
	// the desktop's official Tailscale installation.
	dir := t.TempDir()
	a, err := New(Options{
		DataDir: dir, NoSystemProxy: true, Version: "test",
		SecretBox: testSecretBox{}, Driver: &stubDriver{}, Log: discardLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := a.TailnetSummary(); got.Supported || got.Enabled {
		t.Errorf("a desktop reports a supported tailnet: %+v", got)
	}
	if _, err := a.SetTailnetPrefs(true, "xiao18-fold", "tail000000.ts.net"); !errors.Is(err, errTailnetNotAndroid) {
		t.Errorf("SetTailnetPrefs on Windows = %v, want the not-Android refusal", err)
	}
	if _, err := a.SetTailnetKey(testAuthKey); !errors.Is(err, errTailnetNotAndroid) {
		t.Errorf("SetTailnetKey on Windows = %v, want the not-Android refusal", err)
	}
	// And the compiler is never given an egress, whatever is stored.
	if egress := a.tailnetEgress(); egress != nil {
		t.Errorf("a desktop produced a tailnet egress: %+v", egress)
	}
}

func TestTailnetKeyIsSealedOnDiskAndNeverInTheSnapshot(t *testing.T) {
	a := tailnetApp(t)
	configureTailnet(t, a, testAuthKey)

	body, err := os.ReadFile(a.tailnet.KeyPath())
	if err != nil {
		t.Fatalf("read the sealed key: %v", err)
	}
	if strings.Contains(string(body), testAuthKey) {
		t.Error("the auth key is stored in the clear")
	}
	info, err := os.Stat(a.tailnet.KeyPath())
	if err != nil {
		t.Fatalf("stat the sealed key: %v", err)
	}
	// Windows reports every file as rw-rw-rw- regardless of what was asked for; the
	// protection there is the ACL under the app's own directory, which is what the
	// Android build gets from its sandbox. The mode is checked where it means something.
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("the sealed key is mode %o, want 600", mode)
		}
	}

	// local.json carries the fact, never the key.
	local, err := os.ReadFile(a.store.Dir() + string(os.PathSeparator) + config.LocalFileName)
	if err != nil {
		t.Fatalf("read local.json: %v", err)
	}
	if strings.Contains(string(local), testAuthKey) {
		t.Error("local.json carries the auth key, which is the one file sync could one day read")
	}
	if !strings.Contains(string(local), `"credentialStored": true`) {
		t.Errorf("local.json does not record that a key is stored:\n%s", local)
	}

	snapshot, err := json.Marshal(a.Snapshot())
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if strings.Contains(string(snapshot), testAuthKey) {
		t.Error("the snapshot publishes the auth key")
	}
	if !strings.Contains(string(snapshot), `"credentialStored":true`) {
		t.Errorf("the snapshot does not report the stored credential:\n%s", snapshot)
	}

	// The status view is the other outward path.
	view, err := json.Marshal(a.TailnetStatus(context.Background()))
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	if strings.Contains(string(view), testAuthKey) {
		t.Error("the status view publishes the auth key")
	}
}

func TestTailnetEngineErrorIsScrubbed(t *testing.T) {
	a := tailnetApp(t)
	configureTailnet(t, a, testAuthKey)

	// An engine that echoed the config back would put the key in the snapshot, the log
	// buffer and the MCP bridge at once. This is the guarantee that it cannot.
	a.setEngineErr(errors.New("parse failed near auth-key: " + testAuthKey))
	if a.engineErr == "" {
		t.Fatal("the engine error was not recorded")
	}
	if strings.Contains(a.engineErr, testAuthKey) {
		t.Errorf("the engine error carries the key: %s", a.engineErr)
	}
	snapshot, err := json.Marshal(a.Snapshot())
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if strings.Contains(string(snapshot), testAuthKey) {
		t.Error("the snapshot carries the key through the engine error")
	}
}

func TestTailnetEgressUsesThePersistentStateDirectory(t *testing.T) {
	a := tailnetApp(t)
	configureTailnet(t, a, testAuthKey)

	egress := a.tailnetEgress()
	if egress == nil {
		t.Fatal("no egress with the switch on and a key stored")
	}
	// The state directory must not move: it holds the node's private key, and a
	// directory that changes per start produces one dead node per start.
	want := a.opts.DataDir + string(os.PathSeparator) + "tailscale"
	if egress.StateDir != want {
		t.Errorf("state dir = %q, want %q", egress.StateDir, want)
	}
	if egress.Hostname != "xiao18-fold" {
		t.Errorf("hostname = %q", egress.Hostname)
	}
	if egress.AuthKey != testAuthKey {
		t.Error("the egress does not carry the stored key, so the client cannot enrol")
	}
}

func TestTailnetClearKeepsTheIdentityAndResetDropsIt(t *testing.T) {
	a := tailnetApp(t)
	configureTailnet(t, a, testAuthKey)

	stateDir := a.tailnet.StateDir()
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatalf("create the state dir: %v", err)
	}
	if err := os.WriteFile(stateDir+string(os.PathSeparator)+"tailscaled.state", []byte("{}"), 0o600); err != nil {
		t.Fatalf("write a state file: %v", err)
	}

	// Clearing the credential is not forgetting the node: the next key enrols the same
	// device.
	_, _ = a.ClearTailnetKey()
	if a.tailnet.HasKey() {
		t.Error("the key survived ClearTailnetKey")
	}
	if _, err := os.Stat(stateDir); err != nil {
		t.Errorf("ClearTailnetKey removed the node identity: %v", err)
	}

	// Reset is the "start over" action.
	_, _ = a.ResetTailnetIdentity()
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Errorf("ResetTailnetIdentity left the state directory: %v", err)
	}
}

func TestTailnetSwitchOnWithoutAKeyCompilesNothing(t *testing.T) {
	a := tailnetApp(t)
	_, err := a.SetTailnetPrefs(true, "xiao18-fold", "tail000000.ts.net")
	ignoreEngineFailure(t, err)
	if egress := a.tailnetEgress(); egress != nil {
		t.Errorf("an unenrolled tailnet produced an egress: %+v", egress)
	}
	// And the state says why, so the page can prompt rather than look broken.
	summary := a.TailnetSummary()
	if !summary.Enabled || summary.CredentialStored || summary.Active {
		t.Errorf("summary = %+v, want enabled, unenrolled and inactive", summary)
	}
	if view := a.TailnetStatus(context.Background()); view.Status != TailnetStatusNoKey {
		t.Errorf("status = %q, want %q", view.Status, TailnetStatusNoKey)
	}
}

// TestTailnetUnreadableCredentialIsReportedAsItself is the "restored another phone's
// backup" case: a sealed blob this device's key cannot open.
//
// The message has to name the credential, because the alternative is a DNS error from the
// status probe - which sends the user to the tailnet looking for a problem that is in a
// text box on their own phone.
func TestTailnetUnreadableCredentialIsReportedAsItself(t *testing.T) {
	a := tailnetApp(t)
	if err := os.WriteFile(a.tailnet.KeyPath(), []byte{0x00, 0x01, 0x02, 0x03}, 0o600); err != nil {
		t.Fatalf("write an unopenable blob: %v", err)
	}
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.Tailscale = config.TailscalePrefs{
			Enabled: true, Hostname: "xiao18-fold",
			Suffix: "tail000000.ts.net", CredentialStored: true,
		}
		return nil
	}); err != nil {
		t.Fatalf("UpdateLocal: %v", err)
	}

	if egress := a.tailnetEgress(); egress != nil {
		t.Errorf("an unopenable credential produced an egress: %+v", egress)
	}
	view := a.TailnetStatus(context.Background())
	if view.Status != TailnetStatusError {
		t.Errorf("status = %q, want %q", view.Status, TailnetStatusError)
	}
	if !strings.Contains(view.Error, "凭据") {
		t.Errorf("the reason does not mention the credential: %q", view.Error)
	}
}

func TestTailnetRejectsSomethingThatIsNotAKey(t *testing.T) {	a := tailnetApp(t)
	for _, bad := range []string{"", "   ", "hunter2", "tskey-auth-with space"} {
		if _, err := a.SetTailnetKey(bad); err == nil {
			t.Errorf("SetTailnetKey(%q) was accepted", bad)
		}
	}
	if a.tailnet.HasKey() {
		t.Error("a rejected key was stored anyway")
	}
}
