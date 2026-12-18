package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"time"
)

const (
	secretsFileName = "sync-secrets.bin"
	stateFileName   = "sync-state.json"
	defaultYAMLName = "vane.yaml"
)

var (
	// ErrNotConfigured is returned when sync operations run before Configure().
	ErrNotConfigured = errors.New("sync: WebDAV sync is not configured")
	// ErrRemoteNotFound is returned when Pull() finds no encrypted file on WebDAV.
	ErrRemoteNotFound = errors.New("sync: remote snapshot does not exist yet")
)

// SyncAction identifies what a Push, Pull, or Sync invocation performed.
type SyncAction string

const (
	ActionNone   SyncAction = "none"
	ActionPushed SyncAction = "pushed"
	ActionPulled SyncAction = "pulled"
)

// Config holds non-secret WebDAV endpoint settings persisted in sync-state.json.
type Config struct {
	BaseURL    string `json:"baseUrl"`
	RemotePath string `json:"remotePath,omitempty"`
	Username   string `json:"username"`
	DeviceName string `json:"deviceName,omitempty"`
}

// Secrets holds sensitive credentials sealed into sync-secrets.bin via SecretBox.
type Secrets struct {
	Password   string `json:"password"`
	Passphrase string `json:"passphrase"`
}

// SyncOptions controls conflict handling for Push, Pull, and Sync.
type SyncOptions struct {
	// Force resolves a divergence in favor of the requested direction:
	// Force+Pull overwrites local vane.yaml AFTER writing vane.yaml.bak;
	// Force+Push overwrites the remote WebDAV envelope with local vane.yaml.
	Force bool `json:"force,omitempty"`
}

// SyncResult reports the outcome of Push, Pull, or Sync.
type SyncResult struct {
	Action          SyncAction `json:"action"`
	LocalSHA256     string     `json:"localSha256,omitempty"`
	RemoteSHA256    string     `json:"remoteSha256,omitempty"`
	ETag            string     `json:"etag,omitempty"`
	RemoteDevice    string     `json:"remoteDevice,omitempty"`
	RemoteUpdatedAt int64      `json:"remoteUpdatedAt,omitempty"`
	BackupWritten   bool       `json:"backupWritten,omitempty"`
	BackupPath      string     `json:"backupPath,omitempty"`
}

// ConflictError is returned when both local vane.yaml and remote WebDAV have
// diverged from LastBaseSHA256 (or differ without a shared baseline) and Force is false.
type ConflictError struct {
	RemoteDevice    string `json:"remoteDevice"`
	RemoteUpdatedAt int64  `json:"remoteUpdatedAt"`
	LocalSHA256     string `json:"localSha256"`
	RemoteSHA256    string `json:"remoteSha256"`
	BaseSHA256      string `json:"baseSha256,omitempty"`
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf(
		"sync: conflict between local vane.yaml (%s) and remote snapshot from %q (%s)",
		shortSHA(e.LocalSHA256),
		e.RemoteDevice,
		shortSHA(e.RemoteSHA256),
	)
}

func shortSHA(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12]
}

// StateSnapshot summarizes current non-secret sync configuration and baseline metadata.
type StateSnapshot struct {
	Configured       bool   `json:"configured"`
	HasSecrets       bool   `json:"hasSecrets"`
	BaseURL          string `json:"baseUrl,omitempty"`
	RemotePath       string `json:"remotePath,omitempty"`
	Username         string `json:"username,omitempty"`
	DeviceName       string `json:"deviceName,omitempty"`
	LastBaseSHA256   string `json:"lastBaseSha256,omitempty"`
	LastETag         string `json:"lastEtag,omitempty"`
	LastSyncAt       int64  `json:"lastSyncAt,omitempty"`
	LastRemoteDevice string `json:"lastRemoteDevice,omitempty"`
	LocalSHA256      string `json:"localSha256,omitempty"`
	LastError        string `json:"lastError,omitempty"`
}

type persistedState struct {
	BaseURL          string `json:"baseUrl"`
	RemotePath       string `json:"remotePath"`
	Username         string `json:"username"`
	DeviceName       string `json:"deviceName"`
	LastBaseSHA256   string `json:"lastBaseSha256,omitempty"`
	LastETag         string `json:"lastEtag,omitempty"`
	LastSyncAt       int64  `json:"lastSyncAt,omitempty"`
	LastRemoteDevice string `json:"lastRemoteDevice,omitempty"`
}

// ManagerOptions configures a vane.yaml WebDAV sync Manager.
type ManagerOptions struct {
	DataDir      string
	ConfigPath   string // optional; defaults to <DataDir>/vane.yaml
	SecretBox    SecretBox
	ProxyURLFunc func() string
	HTTPClient   *http.Client
	KDFParams    *KDFParams
	Sleep        func(ctx context.Context, d time.Duration) error
	ValidateFunc func([]byte) error
}

// Manager coordinates SecretBox credential storage, 3-way SHA-256/ETag conflict
// detection, mandatory vane.yaml.bak backup protection, and E2EE WebDAV sync.
type Manager struct {
	mu           gosync.Mutex
	dataDir      string
	configPath   string
	backupPath   string
	secretsPath  string
	statePath    string
	secretBox    SecretBox
	proxyURLFunc func() string
	httpClient   *http.Client
	kdfParams    *KDFParams
	sleepFn      func(ctx context.Context, d time.Duration) error
	validateFn   func([]byte) error
}

// NewManager creates a Manager rooted at opts.DataDir.
func NewManager(opts ManagerOptions) (*Manager, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		return nil, errors.New("sync: DataDir is required")
	}
	cfgPath := strings.TrimSpace(opts.ConfigPath)
	if cfgPath == "" {
		cfgPath = filepath.Join(dataDir, defaultYAMLName)
	}
	box := opts.SecretBox
	if box == nil {
		box = NewPlatformSecretBox()
	}

	return &Manager{
		dataDir:      dataDir,
		configPath:   cfgPath,
		backupPath:   cfgPath + ".bak",
		secretsPath:  filepath.Join(dataDir, secretsFileName),
		statePath:    filepath.Join(dataDir, stateFileName),
		secretBox:    box,
		proxyURLFunc: opts.ProxyURLFunc,
		httpClient:   opts.HTTPClient,
		kdfParams:    opts.KDFParams,
		sleepFn:      opts.Sleep,
		validateFn:   opts.ValidateFunc,
	}, nil
}

// ConfigPath returns the managed vane.yaml path.
func (m *Manager) ConfigPath() string { return m.configPath }

// BackupPath returns the vane.yaml.bak safety backup path.
func (m *Manager) BackupPath() string { return m.backupPath }

// Configure validates endpoint settings, seals secrets into <dataDir>/sync-secrets.bin,
// and updates <dataDir>/sync-state.json.
func (m *Manager) Configure(cfg Config, secrets Secrets) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg.BaseURL = strings.TrimSpace(cfg.BaseURL)
	cfg.RemotePath = strings.TrimSpace(cfg.RemotePath)
	if cfg.RemotePath == "" {
		cfg.RemotePath = DefaultRemotePath
	}
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.DeviceName = strings.TrimSpace(cfg.DeviceName)
	if cfg.DeviceName == "" {
		if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
			cfg.DeviceName = strings.TrimSpace(host)
		} else {
			cfg.DeviceName = "vane-device"
		}
	}

	// Validate WebDAV URL syntax upfront before persisting anything.
	if _, err := NewWebDAVClient(WebDAVConfig{
		BaseURL:    cfg.BaseURL,
		RemotePath: cfg.RemotePath,
	}); err != nil {
		return err
	}

	// Preserve existing sealed secrets when callers submit blank Password or
	// Passphrase ("leave blank to keep existing" UX).
	if strings.TrimSpace(secrets.Passphrase) == "" || strings.TrimSpace(secrets.Password) == "" {
		if existing, lerr := m.loadSecretsLocked(); lerr == nil {
			if strings.TrimSpace(secrets.Passphrase) == "" {
				secrets.Passphrase = existing.Passphrase
			}
			if strings.TrimSpace(secrets.Password) == "" {
				secrets.Password = existing.Password
			}
		}
	}

	if strings.TrimSpace(secrets.Passphrase) == "" {
		return errors.New("sync: sync passphrase is required")
	}

	rawSecrets, err := json.Marshal(secrets)
	if err != nil {
		return fmt.Errorf("sync: encode secrets: %w", err)
	}
	sealed, err := m.secretBox.Seal(rawSecrets)
	if err != nil {
		return fmt.Errorf("sync: seal secrets: %w", err)
	}
	if err := writeFileAtomic(m.secretsPath, sealed, 0o600); err != nil {
		return fmt.Errorf("sync: write %s: %w", secretsFileName, err)
	}

	prev, _ := m.loadStateLocked()
	next := persistedState{
		BaseURL:    cfg.BaseURL,
		RemotePath: cfg.RemotePath,
		Username:   cfg.Username,
		DeviceName: cfg.DeviceName,
	}
	// Preserve sync baseline only when pointing at the exact same remote target.
	if prev.BaseURL == next.BaseURL && prev.RemotePath == next.RemotePath {
		next.LastBaseSHA256 = prev.LastBaseSHA256
		next.LastETag = prev.LastETag
		next.LastSyncAt = prev.LastSyncAt
		next.LastRemoteDevice = prev.LastRemoteDevice
	}
	return m.saveStateLocked(next)
}

// Status returns non-secret sync metadata and current local vane.yaml SHA-256.
func (m *Manager) Status() (StateSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	st, err := m.loadStateLocked()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return StateSnapshot{}, err
	}
	_, secErr := os.Stat(m.secretsPath)
	hasSecrets := secErr == nil

	var localSHA string
	if localBytes, ok, err := readOptionalFile(m.configPath); err == nil && ok {
		localSHA = SHA256Hex(localBytes)
	}

	return StateSnapshot{
		Configured:       st.BaseURL != "" && hasSecrets,
		HasSecrets:       hasSecrets,
		BaseURL:          st.BaseURL,
		RemotePath:       st.RemotePath,
		Username:         st.Username,
		DeviceName:       st.DeviceName,
		LastBaseSHA256:   st.LastBaseSHA256,
		LastETag:         st.LastETag,
		LastSyncAt:       st.LastSyncAt,
		LastRemoteDevice: st.LastRemoteDevice,
		LocalSHA256:      localSHA,
	}, nil
}

// Configured reports whether both a non-empty WebDAV BaseURL and sealed secrets
// are present on disk.
func (m *Manager) Configured() bool {
	st, err := m.Status()
	return err == nil && st.Configured
}

// TestConnection verifies WebDAV reachability, MKCOL permissions, and stored credentials.
func (m *Manager) TestConnection(ctx context.Context) error {
	m.mu.Lock()
	client, _, _, err := m.prepareClientLocked()
	m.mu.Unlock()
	if err != nil {
		return err
	}
	return client.TestConnection(ctx)
}

// Push encrypts and uploads local vane.yaml to WebDAV. When Force is false and
// the remote snapshot has changed since LastBaseSHA256, Push returns *ConflictError.
func (m *Manager) Push(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	client, st, secrets, err := m.prepareClientLocked()
	if err != nil {
		return SyncResult{}, err
	}

	localBytes, localExists, err := readOptionalFile(m.configPath)
	if err != nil {
		return SyncResult{}, err
	}
	if !localExists {
		return SyncResult{}, fmt.Errorf("sync: local config %s does not exist: %w", m.configPath, os.ErrNotExist)
	}
	localSHA := SHA256Hex(localBytes)

	remoteObj, err := client.Get(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	if remoteObj.Exists {
		remotePayload, err := OpenEnvelope(remoteObj.Data, secrets.Passphrase)
		if err != nil {
			if !opts.Force || !errors.Is(err, ErrWrongPassphrase) {
				return SyncResult{}, err
			}
		} else {
			if remotePayload.PlainSHA256 == localSHA {
				now := time.Now().Unix()
				st.LastBaseSHA256 = localSHA
				if remoteObj.ETag != "" {
					st.LastETag = remoteObj.ETag
				}
				st.LastSyncAt = now
				st.LastRemoteDevice = remotePayload.DeviceName
				if err := m.saveStateLocked(st); err != nil {
					return SyncResult{}, err
				}
				return SyncResult{
					Action:          ActionNone,
					LocalSHA256:     localSHA,
					RemoteSHA256:    remotePayload.PlainSHA256,
					ETag:            remoteObj.ETag,
					RemoteDevice:    remotePayload.DeviceName,
					RemoteUpdatedAt: remotePayload.UpdatedAt,
				}, nil
			}

			remoteChanged := st.LastBaseSHA256 == "" || remotePayload.PlainSHA256 != st.LastBaseSHA256
			if !opts.Force && remoteChanged {
				return SyncResult{}, &ConflictError{
					RemoteDevice:    remotePayload.DeviceName,
					RemoteUpdatedAt: remotePayload.UpdatedAt,
					LocalSHA256:     localSHA,
					RemoteSHA256:    remotePayload.PlainSHA256,
					BaseSHA256:      st.LastBaseSHA256,
				}
			}
		}
	}

	return m.uploadLocked(ctx, client, st, secrets.Passphrase, localBytes, localSHA)
}

// Pull downloads and decrypts the remote snapshot into local vane.yaml.
//
// Conflict & backup rules:
//   - If both local and remote changed since LastBaseSHA256 (or local has unsynced
//     divergent content) and opts.Force is false, Pull leaves local files untouched
//     and returns *ConflictError.
//   - Whenever Pull overwrites an existing local vane.yaml whose bytes differ from
//     the remote payload (whether a normal remote fast-forward or Force: true),
//     it FIRST atomically writes the current local bytes to vane.yaml.bak.
func (m *Manager) Pull(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	client, st, secrets, err := m.prepareClientLocked()
	if err != nil {
		return SyncResult{}, err
	}

	remoteObj, err := client.Get(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	if !remoteObj.Exists {
		return SyncResult{}, ErrRemoteNotFound
	}

	remotePayload, err := OpenEnvelope(remoteObj.Data, secrets.Passphrase)
	if err != nil {
		return SyncResult{}, err
	}

	localBytes, localExists, err := readOptionalFile(m.configPath)
	if err != nil {
		return SyncResult{}, err
	}
	var localSHA string
	if localExists {
		localSHA = SHA256Hex(localBytes)
	}

	if localExists && bytes.Equal(localBytes, remotePayload.YAML) {
		st.LastBaseSHA256 = remotePayload.PlainSHA256
		if remoteObj.ETag != "" {
			st.LastETag = remoteObj.ETag
		}
		st.LastSyncAt = time.Now().Unix()
		st.LastRemoteDevice = remotePayload.DeviceName
		if err := m.saveStateLocked(st); err != nil {
			return SyncResult{}, err
		}
		return SyncResult{
			Action:          ActionNone,
			LocalSHA256:     localSHA,
			RemoteSHA256:    remotePayload.PlainSHA256,
			ETag:            remoteObj.ETag,
			RemoteDevice:    remotePayload.DeviceName,
			RemoteUpdatedAt: remotePayload.UpdatedAt,
		}, nil
	}

	if localExists && !opts.Force {
		localDirty := st.LastBaseSHA256 == "" || localSHA != st.LastBaseSHA256
		if localDirty {
			return SyncResult{}, &ConflictError{
				RemoteDevice:    remotePayload.DeviceName,
				RemoteUpdatedAt: remotePayload.UpdatedAt,
				LocalSHA256:     localSHA,
				RemoteSHA256:    remotePayload.PlainSHA256,
				BaseSHA256:      st.LastBaseSHA256,
			}
		}
	}

	return m.applyRemoteLocked(st, remoteObj.ETag, remotePayload, localBytes, localExists)
}

// Sync performs 3-way bidirectional synchronization between local vane.yaml and WebDAV:
//   - Only local changed (or remote absent) -> Push
//   - Only remote changed (or local absent) -> Pull (writing vane.yaml.bak if local existed)
//   - Both changed (or unlinked divergence) with Force=false -> *ConflictError
//   - Force=true -> resolves in favor of Pull? Wait: for explicit direction on Force,
//     callers invoke Push(Force: true) or Pull(Force: true); if Sync(Force: true) is
//     called when local exists and remote exists, it backs up local to vane.yaml.bak
//     and applies remote.
func (m *Manager) Sync(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	client, st, secrets, err := m.prepareClientLocked()
	if err != nil {
		return SyncResult{}, err
	}

	localBytes, localExists, err := readOptionalFile(m.configPath)
	if err != nil {
		return SyncResult{}, err
	}
	var localSHA string
	if localExists {
		localSHA = SHA256Hex(localBytes)
	}

	remoteObj, err := client.Get(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	if !remoteObj.Exists {
		if !localExists {
			return SyncResult{}, ErrRemoteNotFound
		}
		return m.uploadLocked(ctx, client, st, secrets.Passphrase, localBytes, localSHA)
	}

	// Fast ETag + baseline check: if server ETag matches LastETag and local SHA matches
	// LastBaseSHA256, verify envelope once or short-circuit? Opening the compact local
	// response guarantees passphrase & integrity validity without extra network I/O.
	remotePayload, err := OpenEnvelope(remoteObj.Data, secrets.Passphrase)
	if err != nil {
		return SyncResult{}, err
	}

	if !localExists {
		return m.applyRemoteLocked(st, remoteObj.ETag, remotePayload, nil, false)
	}

	if bytes.Equal(localBytes, remotePayload.YAML) {
		st.LastBaseSHA256 = remotePayload.PlainSHA256
		if remoteObj.ETag != "" {
			st.LastETag = remoteObj.ETag
		}
		st.LastSyncAt = time.Now().Unix()
		st.LastRemoteDevice = remotePayload.DeviceName
		if err := m.saveStateLocked(st); err != nil {
			return SyncResult{}, err
		}
		return SyncResult{
			Action:          ActionNone,
			LocalSHA256:     localSHA,
			RemoteSHA256:    remotePayload.PlainSHA256,
			ETag:            remoteObj.ETag,
			RemoteDevice:    remotePayload.DeviceName,
			RemoteUpdatedAt: remotePayload.UpdatedAt,
		}, nil
	}

	// Local and remote both exist and differ. Compare against LastBaseSHA256 & LastETag.
	if st.LastBaseSHA256 != "" {
		localChanged := localSHA != st.LastBaseSHA256
		etagUnchanged := st.LastETag != "" && remoteObj.ETag != "" && st.LastETag == remoteObj.ETag
		remoteChanged := !etagUnchanged && remotePayload.PlainSHA256 != st.LastBaseSHA256
		if remotePayload.PlainSHA256 != st.LastBaseSHA256 {
			remoteChanged = true
		}

		switch {
		case localChanged && !remoteChanged:
			return m.uploadLocked(ctx, client, st, secrets.Passphrase, localBytes, localSHA)
		case !localChanged && remoteChanged:
			return m.applyRemoteLocked(st, remoteObj.ETag, remotePayload, localBytes, true)
		}
	}

	// Both sides diverged (or first sync with pre-existing differing local & remote files).
	if !opts.Force {
		return SyncResult{}, &ConflictError{
			RemoteDevice:    remotePayload.DeviceName,
			RemoteUpdatedAt: remotePayload.UpdatedAt,
			LocalSHA256:     localSHA,
			RemoteSHA256:    remotePayload.PlainSHA256,
			BaseSHA256:      st.LastBaseSHA256,
		}
	}
	return m.applyRemoteLocked(st, remoteObj.ETag, remotePayload, localBytes, true)
}

func (m *Manager) uploadLocked(
	ctx context.Context,
	client *WebDAVClient,
	st persistedState,
	passphrase string,
	localBytes []byte,
	localSHA string,
) (SyncResult, error) {
	now := time.Now().Unix()
	payload := Payload{
		YAML:        localBytes,
		DeviceName:  st.DeviceName,
		UpdatedAt:   now,
		PlainSHA256: localSHA,
	}
	sealedEnv, err := SealEnvelope(payload, passphrase, m.kdfParams)
	if err != nil {
		return SyncResult{}, err
	}
	etag, err := client.PutAtomic(ctx, sealedEnv)
	if err != nil {
		return SyncResult{}, err
	}

	st.LastBaseSHA256 = localSHA
	st.LastETag = etag
	st.LastSyncAt = now
	st.LastRemoteDevice = st.DeviceName
	if err := m.saveStateLocked(st); err != nil {
		return SyncResult{}, err
	}

	return SyncResult{
		Action:          ActionPushed,
		LocalSHA256:     localSHA,
		RemoteSHA256:    localSHA,
		ETag:            etag,
		RemoteDevice:    st.DeviceName,
		RemoteUpdatedAt: now,
	}, nil
}

// applyRemoteLocked enforces the vane.yaml.bak iron rule: whenever localExists
// and localBytes differ from remotePayload.YAML, localBytes is atomically written
// to vane.yaml.bak BEFORE vane.yaml is replaced.
func (m *Manager) applyRemoteLocked(
	st persistedState,
	remoteETag string,
	remotePayload Payload,
	localBytes []byte,
	localExists bool,
) (SyncResult, error) {
	if m.validateFn != nil {
		if err := m.validateFn(remotePayload.YAML); err != nil {
			return SyncResult{}, fmt.Errorf("sync: invalid remote vane.yaml: %w", err)
		}
	}

	backupWritten := false
	if localExists && !bytes.Equal(localBytes, remotePayload.YAML) {
		if err := writeFileAtomic(m.backupPath, localBytes, 0o600); err != nil {
			return SyncResult{}, fmt.Errorf("sync: write safety backup %s: %w", m.backupPath, err)
		}
		backupWritten = true
	}

	if err := writeFileAtomic(m.configPath, remotePayload.YAML, 0o600); err != nil {
		return SyncResult{}, fmt.Errorf("sync: write %s: %w", m.configPath, err)
	}

	st.LastBaseSHA256 = remotePayload.PlainSHA256
	if remoteETag != "" {
		st.LastETag = remoteETag
	}
	st.LastSyncAt = time.Now().Unix()
	st.LastRemoteDevice = remotePayload.DeviceName
	if err := m.saveStateLocked(st); err != nil {
		return SyncResult{}, err
	}

	res := SyncResult{
		Action:          ActionPulled,
		LocalSHA256:     remotePayload.PlainSHA256,
		RemoteSHA256:    remotePayload.PlainSHA256,
		ETag:            remoteETag,
		RemoteDevice:    remotePayload.DeviceName,
		RemoteUpdatedAt: remotePayload.UpdatedAt,
		BackupWritten:   backupWritten,
	}
	if backupWritten {
		res.BackupPath = m.backupPath
	}
	return res, nil
}

func (m *Manager) prepareClientLocked() (*WebDAVClient, persistedState, Secrets, error) {
	st, err := m.loadStateLocked()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, persistedState{}, Secrets{}, ErrNotConfigured
		}
		return nil, persistedState{}, Secrets{}, err
	}
	if strings.TrimSpace(st.BaseURL) == "" {
		return nil, persistedState{}, Secrets{}, ErrNotConfigured
	}

	secrets, err := m.loadSecretsLocked()
	if err != nil {
		return nil, persistedState{}, Secrets{}, err
	}

	client, err := NewWebDAVClient(WebDAVConfig{
		BaseURL:      st.BaseURL,
		RemotePath:   st.RemotePath,
		Username:     st.Username,
		Password:     secrets.Password,
		ProxyURLFunc: m.proxyURLFunc,
		HTTPClient:   m.httpClient,
		Sleep:        m.sleepFn,
	})
	if err != nil {
		return nil, persistedState{}, Secrets{}, err
	}
	return client, st, secrets, nil
}

func (m *Manager) loadStateLocked() (persistedState, error) {
	var st persistedState
	raw, err := os.ReadFile(m.statePath)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, fmt.Errorf("sync: parse %s: %w", stateFileName, err)
	}
	if st.RemotePath == "" {
		st.RemotePath = DefaultRemotePath
	}
	return st, nil
}

func (m *Manager) saveStateLocked(st persistedState) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("sync: encode %s: %w", stateFileName, err)
	}
	return writeFileAtomic(m.statePath, append(raw, '\n'), 0o600)
}

func (m *Manager) loadSecretsLocked() (Secrets, error) {
	var sec Secrets
	sealed, err := os.ReadFile(m.secretsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return sec, ErrNotConfigured
		}
		return sec, err
	}
	plain, err := m.secretBox.Open(sealed)
	if err != nil {
		return sec, fmt.Errorf("sync: unseal %s: %w", secretsFileName, err)
	}
	if err := json.Unmarshal(plain, &sec); err != nil {
		return sec, fmt.Errorf("sync: decode %s: %w", secretsFileName, err)
	}
	if strings.TrimSpace(sec.Passphrase) == "" {
		return sec, ErrNotConfigured
	}
	// Transparently upgrade legacy user-scoped DPAPI blobs after a successful
	// decrypt in a user process so the LocalSystem service can open them too.
	if reporter, ok := m.secretBox.(LegacyScopeReporter); ok && reporter.UsesLegacyScope(sealed) {
		upgraded, serr := m.secretBox.Seal(plain)
		if serr != nil {
			return sec, fmt.Errorf("sync: reseal %s: %w", secretsFileName, serr)
		}
		if werr := writeFileAtomic(m.secretsPath, upgraded, 0o600); werr != nil {
			return sec, fmt.Errorf("sync: write migrated %s: %w", secretsFileName, werr)
		}
	}
	return sec, nil
}

func readOptionalFile(p string) ([]byte, bool, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

func writeFileAtomic(dest string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-vane-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	_ = tmp.Chmod(perm)
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	cleanup = false
	return nil
}
