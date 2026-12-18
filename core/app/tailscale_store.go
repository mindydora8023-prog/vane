package app

import (
	"encoding/json"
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
	// Legacy user-scoped DPAPI blobs are upgraded in place once a user process
	// can decrypt them, so the LocalSystem service can read the key as well.
	if err := sync.MigrateLegacySealedFile(s.box, s.path); err != nil {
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

// HasTailscaleState reports whether <dataDir>/tailscale/tailscaled.state contains
// an already-enrolled tsnet node profile.
func HasTailscaleState(dataDir string) bool {
	enrolled, _ := InspectTailscaleState(dataDir)
	return enrolled
}

// InspectTailscaleState inspects <dataDir>/tailscale/tailscaled.state without
// logging or exposing private keys, reporting whether an enrolled node profile
// exists and any persisted MagicDNS tailnet suffix (e.g. "tailxxxx.ts.net").
func InspectTailscaleState(dataDir string) (enrolled bool, magicDNSSuffix string) {
	cleanDir := strings.TrimSpace(dataDir)
	if cleanDir == "" {
		return false, ""
	}
	raw, err := os.ReadFile(filepath.Join(cleanDir, "tailscale", "tailscaled.state"))
	if err != nil || len(raw) == 0 {
		return false, ""
	}
	var storeMap map[string][]byte
	if err := json.Unmarshal(raw, &storeMap); err != nil || len(storeMap) == 0 {
		return false, ""
	}
	curKey := strings.TrimSpace(string(storeMap["_current-profile"]))
	if curKey == "" {
		return false, ""
	}
	profBytes := storeMap[curKey]
	if len(profBytes) == 0 {
		return false, ""
	}
	var prefs struct {
		Config *struct {
			PrivateNodeKey string `json:"PrivateNodeKey"`
			NodeID         string `json:"NodeID"`
			UserProfile    struct {
				ID        int64  `json:"ID"`
				LoginName string `json:"LoginName"`
			} `json:"UserProfile"`
		} `json:"Config"`
	}
	if err := json.Unmarshal(profBytes, &prefs); err != nil || prefs.Config == nil {
		return false, ""
	}
	hasIdentity := strings.TrimSpace(prefs.Config.NodeID) != "" ||
		prefs.Config.UserProfile.ID != 0 ||
		strings.TrimSpace(prefs.Config.UserProfile.LoginName) != ""
	if !hasIdentity || strings.TrimSpace(prefs.Config.PrivateNodeKey) == "" {
		return false, ""
	}

	if profilesRaw := storeMap["_profiles"]; len(profilesRaw) > 0 {
		var profiles map[string]struct {
			Key            string `json:"Key"`
			NetworkProfile struct {
				MagicDNSName string `json:"MagicDNSName"`
			} `json:"NetworkProfile"`
		}
		if json.Unmarshal(profilesRaw, &profiles) == nil {
			for _, p := range profiles {
				if p.Key == curKey {
					magicDNSSuffix = strings.Trim(strings.TrimSpace(p.NetworkProfile.MagicDNSName), ".")
					break
				}
			}
			if magicDNSSuffix == "" {
				for _, p := range profiles {
					if m := strings.Trim(strings.TrimSpace(p.NetworkProfile.MagicDNSName), "."); m != "" {
						magicDNSSuffix = m
						break
					}
				}
			}
		}
	}
	return true, magicDNSSuffix
}
