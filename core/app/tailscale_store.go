package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"

	"github.com/vane-proxy/vane/core/sync"
)

const tailscaleKeyFileName = "tailscale-authkey.bin"

// TailscaleAuthKeyStore abstracts device-local sealed storage for an Android
// embedded tsnet AuthKey (never written to local.json or vane.yaml).
type TailscaleAuthKeyStore interface {
	LoadAuthKey() (string, error)
	SaveAuthKey(authKey string) error
	ClearAuthKey() error
}

// SecretBoxTailscaleStore stores the Tailscale AuthKey encrypted on disk via
// sync.SecretBox (DPAPI on Windows / Keystore callback on Android).
type SecretBoxTailscaleStore struct {
	path string
	box  sync.SecretBox
	mu   gosync.Mutex
}

// NewSecretBoxTailscaleStore constructs a SecretBox-backed TailscaleAuthKeyStore.
func NewSecretBoxTailscaleStore(dataDir string, box sync.SecretBox) *SecretBoxTailscaleStore {
	return &SecretBoxTailscaleStore{
		path: filepath.Join(dataDir, tailscaleKeyFileName),
		box:  box,
	}
}

func (s *SecretBoxTailscaleStore) LoadAuthKey() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sealed, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if s.box == nil {
		return "", sync.ErrSecretBoxUnavailable
	}
	plain, err := s.box.Open(sealed)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(plain)), nil
}

func (s *SecretBoxTailscaleStore) SaveAuthKey(authKey string) error {
	key := strings.TrimSpace(authKey)
	if key == "" {
		return s.ClearAuthKey()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.box == nil {
		return sync.ErrSecretBoxUnavailable
	}
	sealed, err := s.box.Seal([]byte(key))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *SecretBoxTailscaleStore) ClearAuthKey() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// MemoryTailscaleAuthKeyStore is an in-memory TailscaleAuthKeyStore for tests.
type MemoryTailscaleAuthKeyStore struct {
	mu  gosync.RWMutex
	key string
}

func NewMemoryTailscaleAuthKeyStore() *MemoryTailscaleAuthKeyStore {
	return &MemoryTailscaleAuthKeyStore{}
}

func (m *MemoryTailscaleAuthKeyStore) LoadAuthKey() (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.key, nil
}

func (m *MemoryTailscaleAuthKeyStore) SaveAuthKey(authKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.key = strings.TrimSpace(authKey)
	return nil
}

func (m *MemoryTailscaleAuthKeyStore) ClearAuthKey() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.key = ""
	return nil
}
