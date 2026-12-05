package tailnet

// The store's own tests: what it refuses, and what it must not write.
//
// The sealing itself is the Keystore's job and is tested through the box's real
// implementation on each platform. What is tested here is the part that is this package's
// responsibility: that the plaintext never reaches the file, that a bad key is refused
// before it is stored, and that clearing a key and forgetting a node are different
// operations.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/platform"
)

// flipBox is a reversible stand-in for the Keystore: a test has to read its own output.
type flipBox struct{}

func (flipBox) Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("flip: empty")
	}
	out := make([]byte, len(plain))
	for i := range plain {
		out[i] = plain[i] ^ 0x5a
	}
	return out, nil
}

func (b flipBox) Unprotect(cipher []byte) ([]byte, error) { return b.Protect(cipher) }

func (b flipBox) Describe() string { return "test" }

var _ platform.SecretBox = flipBox{}

const testKey = "tskey-auth-kUNITTEST00000000000000"

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(t.TempDir(), flipBox{})
}

func TestSetKeyStoresCiphertext(t *testing.T) {
	s := newTestStore(t)
	if s.HasKey() {
		t.Fatal("a fresh store reports a key")
	}
	if err := s.SetKey("  " + testKey + "\n"); err != nil {
		t.Fatalf("SetKey: %v", err)
	}
	if !s.HasKey() {
		t.Fatal("the key was not stored")
	}

	raw, err := os.ReadFile(s.KeyPath())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Contains(string(raw), testKey) {
		t.Error("the key is stored in the clear")
	}

	got, err := s.Key()
	if err != nil {
		t.Fatalf("Key: %v", err)
	}
	if got != testKey {
		t.Errorf("Key() = %q, want the trimmed key", got)
	}
}

func TestSetKeyRefusesWhatIsNotAKey(t *testing.T) {
	s := newTestStore(t)
	for _, bad := range []string{"", "   ", "hunter2", "tskey-auth-has space", strings.Repeat("a", maxKeyLength+1)} {
		if err := s.SetKey(bad); err == nil {
			t.Errorf("SetKey(%q) was accepted", bad)
		}
	}
	if s.HasKey() {
		t.Error("a refused key left something on disk")
	}
}

func TestKeyReportsMissing(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Key(); !errors.Is(err, ErrNoKey) {
		t.Errorf("Key() on an empty store = %v, want ErrNoKey", err)
	}
}

func TestClearKeyKeepsIdentityAndResetDropsIt(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetKey(testKey); err != nil {
		t.Fatalf("SetKey: %v", err)
	}
	if err := os.MkdirAll(s.StateDir(), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	state := s.StateDir() + string(os.PathSeparator) + "tailscaled.state"
	if err := os.WriteFile(state, []byte("node-key"), 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}

	if err := s.ClearKey(); err != nil {
		t.Fatalf("ClearKey: %v", err)
	}
	if s.HasKey() {
		t.Error("the key survived ClearKey")
	}
	if _, err := os.Stat(state); err != nil {
		t.Errorf("ClearKey removed the node identity: %v", err)
	}

	if err := s.SetKey(testKey); err != nil {
		t.Fatalf("SetKey again: %v", err)
	}
	if err := s.ResetIdentity(); err != nil {
		t.Fatalf("ResetIdentity: %v", err)
	}
	if s.HasKey() {
		t.Error("the key survived ResetIdentity")
	}
	if _, err := os.Stat(s.StateDir()); !os.IsNotExist(err) {
		t.Errorf("ResetIdentity left the state directory: %v", err)
	}
}

func TestStateDirIsPersistentAndAbsolute(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir, flipBox{})
	if !strings.HasPrefix(s.StateDir(), dir) {
		t.Errorf("the state directory %q is not inside the data directory %q", s.StateDir(), dir)
	}
	// It must not move between starts: the node's private key lives there, and a
	// directory that changes makes every start a new device.
	again := NewStore(dir, flipBox{})
	if again.StateDir() != s.StateDir() {
		t.Errorf("the state directory moved between two stores: %q then %q", s.StateDir(), again.StateDir())
	}
}

func TestEnrolmentNeedsAKey(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Enrolment("vane-phone", "tailabc.ts.net"); !errors.Is(err, ErrNoKey) {
		t.Errorf("Enrolment without a key = %v, want ErrNoKey", err)
	}
	if err := s.SetKey(testKey); err != nil {
		t.Fatalf("SetKey: %v", err)
	}
	enrolment, err := s.Enrolment("vane-phone", "tailabc.ts.net")
	if err != nil {
		t.Fatalf("Enrolment: %v", err)
	}
	if enrolment.AuthKey != testKey || enrolment.Hostname != "vane-phone" || enrolment.Suffix != "tailabc.ts.net" {
		t.Errorf("enrolment = %+v", enrolment)
	}
	if enrolment.StateDir != s.StateDir() {
		t.Errorf("enrolment state dir = %q, want %q", enrolment.StateDir, s.StateDir())
	}
}
