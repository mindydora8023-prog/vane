// Package tailnet owns the Android app's built-in Tailscale enrolment.
//
// Two things have to survive every restart together, and they are the two things this
// package keeps:
//
//	The auth key, sealed. It is the credential that enrols this phone as a node, so it is
//	encrypted with the Android Keystore before it touches the filesystem, written with an
//	owner-only mode, and never returned to a caller that would print it. The plaintext
//	exists in this process only long enough to be handed to the engine.
//
//	The tsnet state directory. It holds the node's private key and its profile, which is
//	what makes the next start the *same* node rather than a new one. It must therefore be
//	under the app's persistent files directory and must not be recreated on every start:
//	a state directory that moves produces a tailnet with one dead node per launch.
//
// Neither is in shared.json and neither is in local.json. Sync never sees either file.
package tailnet

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vane-proxy/vane/core/platform"
)

// File and directory names inside the data directory.
const (
	// KeyFileName is the sealed auth key.
	KeyFileName = "tailscale-authkey.bin"
	// StateDirName is tsnet's own directory: node key, profile, prefs.
	StateDirName = "tailscale"
)

// KeyPrefix is what a Tailscale auth key starts with.
//
// Checked because the field is a text box: a pasted node key, a half-copied string or a
// password would otherwise be sealed and then fail on the control plane with a message
// about the tailnet rather than about the paste.
const KeyPrefix = "tskey-"

// maxKeyLength is a sanity bound, not a tailscale limit.
const maxKeyLength = 2048

// ErrNoKey means no auth key is stored on this device.
var ErrNoKey = errors.New("tailnet: no auth key is stored")

// ErrNotAndroid means this device has no built-in tailnet to enrol.
var ErrNotAndroid = errors.New("tailnet: the built-in Tailscale client is Android only")

// Store is the sealed auth key and the state directory, in one data directory.
type Store struct {
	dataDir string
	box     platform.SecretBox

	mu sync.Mutex
}

// NewStore returns a store over dataDir. box may be nil only in a test that never stores
// a key; a nil box refuses to seal rather than writing plaintext.
func NewStore(dataDir string, box platform.SecretBox) *Store {
	return &Store{dataDir: dataDir, box: box}
}

// KeyPath is where the sealed key lives.
func (s *Store) KeyPath() string { return filepath.Join(s.dataDir, KeyFileName) }

// StateDir is tsnet's directory. It is absolute on purpose: mihomo resolves a relative
// state-dir against its own home directory, and the app's data directory is not that.
func (s *Store) StateDir() string { return filepath.Join(s.dataDir, StateDirName) }

// HasKey reports whether a sealed key is present. It does not unseal anything: the
// Keystore round trip is far too expensive for a snapshot.
func (s *Store) HasKey() bool {
	info, err := os.Stat(s.KeyPath())
	return err == nil && info.Size() > 0
}

// Normalize checks and trims an auth key the user pasted.
//
// The key is returned trimmed and otherwise untouched: it is a bearer credential, and
// rewriting any part of it would produce a key that looks valid and is not.
func Normalize(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", errors.New("tailnet: the auth key is empty")
	}
	if len(key) > maxKeyLength {
		return "", fmt.Errorf("tailnet: the auth key is longer than %d characters", maxKeyLength)
	}
	if !strings.HasPrefix(key, KeyPrefix) {
		return "", fmt.Errorf("tailnet: a Tailscale auth key starts with %q", KeyPrefix)
	}
	for _, r := range key {
		if r <= ' ' || r == 0x7f {
			return "", errors.New("tailnet: the auth key contains a space or control character")
		}
	}
	return key, nil
}

// SetKey seals and stores the auth key.
//
// The write is sealed first and then written through a temp file and a rename, so a crash
// leaves either the old key or none - never a truncated blob the Keystore would refuse to
// open for reasons the user cannot see.
func (s *Store) SetKey(raw string) error {
	key, err := Normalize(raw)
	if err != nil {
		return err
	}
	if s.box == nil {
		return errors.New("tailnet: this build has no secret storage")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cipher, err := s.box.Protect([]byte(key))
	if err != nil {
		return fmt.Errorf("tailnet: seal the auth key: %w", err)
	}
	if len(cipher) == 0 {
		return errors.New("tailnet: the secret storage returned no ciphertext")
	}
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return fmt.Errorf("tailnet: create the data directory: %w", err)
	}

	temp, err := os.CreateTemp(s.dataDir, "."+KeyFileName+".*")
	if err != nil {
		return fmt.Errorf("tailnet: temp file for the auth key: %w", err)
	}
	name := temp.Name()
	defer os.Remove(name)

	if _, err := temp.Write(cipher); err != nil {
		temp.Close()
		return fmt.Errorf("tailnet: write the auth key: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("tailnet: sync the auth key: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("tailnet: close the auth key: %w", err)
	}
	// CreateTemp makes the file 0600 already; the rename keeps that mode.
	if err := os.Chmod(name, 0o600); err != nil {
		return fmt.Errorf("tailnet: restrict the auth key: %w", err)
	}
	if err := os.Rename(name, s.KeyPath()); err != nil {
		return fmt.Errorf("tailnet: replace the auth key: %w", err)
	}
	return nil
}

// Key returns the plaintext auth key.
//
// Callers must not log it, return it through an API, or keep it past the compile that
// needs it. ErrNoKey means this device has not enrolled; any other error means the sealed
// blob cannot be opened here, which is what a restored backup from another phone looks
// like.
func (s *Store) Key() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keyLocked()
}

func (s *Store) keyLocked() (string, error) {
	cipher, err := os.ReadFile(s.KeyPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNoKey
		}
		return "", fmt.Errorf("tailnet: read the auth key: %w", err)
	}
	if len(cipher) == 0 {
		return "", ErrNoKey
	}
	if s.box == nil {
		return "", errors.New("tailnet: this build has no secret storage")
	}
	plain, err := s.box.Unprotect(cipher)
	if err != nil {
		return "", fmt.Errorf("tailnet: open the auth key: %w", err)
	}
	key, err := Normalize(string(plain))
	if err != nil {
		// The stored blob is not a key this build can use. Reporting it as a missing key
		// would tell the user to enrol again, which is in fact what has to happen.
		return "", ErrNoKey
	}
	return key, nil
}

// ClearKey removes the sealed key and leaves the node identity alone.
//
// The distinction matters: with the state directory intact, entering a new key re-enrols
// the *same* node. Only ResetIdentity makes a new one.
func (s *Store) ClearKey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.KeyPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("tailnet: remove the auth key: %w", err)
	}
	return nil
}

// ResetIdentity removes the key and the state directory.
//
// This is the "start over" action. The node this phone registered as stays in the
// tailnet's machine list - nothing local can remove it - so the caller should tell the
// user to delete it there, which is what the settings page's confirmation says.
func (s *Store) ResetIdentity() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.KeyPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("tailnet: remove the auth key: %w", err)
	}
	if err := os.RemoveAll(s.StateDir()); err != nil {
		return fmt.Errorf("tailnet: remove the state directory: %w", err)
	}
	return nil
}

// Enrolment is what a compile needs, and what a status read reports.
type Enrolment struct {
	// Hostname is the node name, already normalised.
	Hostname string
	// Suffix is the tailnet's MagicDNS suffix, "" when unknown.
	Suffix string
	// AuthKey is the plaintext key. It must never leave this struct's caller.
	AuthKey string
	// StateDir is tsnet's persistent directory.
	StateDir string
}

// Enrolment returns the credentials for a compile, or ErrNoKey.
func (s *Store) Enrolment(hostname, suffix string) (Enrolment, error) {
	key, err := s.Key()
	if err != nil {
		return Enrolment{}, err
	}
	return Enrolment{
		Hostname: hostname,
		Suffix:   suffix,
		AuthKey:  key,
		StateDir: s.StateDir(),
	}, nil
}

// Summary is the non-secret description of the store, for the snapshot and the log.
//
// It describes what is stored, never what the stored key is: an operator reading a log
// line should learn that this phone is enrolled, not how to enrol as it.
type Summary struct {
	KeyStored bool   `json:"keyStored"`
	StateDir  string `json:"stateDir"`
}

// Summary describes the store without opening the key.
func (s *Store) Summary() Summary {
	return Summary{KeyStored: s.HasKey(), StateDir: s.StateDir()}
}
