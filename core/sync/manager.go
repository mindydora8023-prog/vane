package sync

// The sync state machine: three hashes and two files.
//
//	localHash   what shared.json is now
//	baseHash    what it was the last time this device and the remote agreed
//	remoteHash  what the remote holds now
//
// Comparing all three is what makes a conflict detectable. With only two - local against
// remote - "the other device changed something" and "I changed something" look identical,
// and the only way out is to overwrite one of them. The base is the missing third value,
// and it is the whole reason this is not a two-way copy.
//
// Where the values live is the other half of the design:
//
//	sync-state.json   the URL, the username, the device name, the three hashes. No
//	                  secrets, so it can be read and shown.
//	sync-secret.bin   the WebDAV password and the snapshot passphrase, under DPAPI.
//	                  Never in shared.json, which syncs.
//
// A local undo copy of shared.json is kept before a pull replaces it, because a sync that
// replaced the user's settings with another device's and left no way back is not a feature.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/platform"
)

// File names inside the data directory.
const (
	stateFileName  = "sync-state.json"
	secretFileName = "sync-secret.bin"
	undoFileName   = "sync-undo.json"
)

// Status is the sync's last outcome, as the settings page shows it.
type Status string

const (
	// StatusNotConfigured means no server is set up.
	StatusNotConfigured Status = "not-configured"
	// StatusIdle means configured and in agreement with the remote.
	StatusIdle Status = "idle"
	// StatusSyncing means a sync is running.
	StatusSyncing Status = "syncing"
	// StatusPushed means this device wrote the remote.
	StatusPushed Status = "pushed"
	// StatusPulled means this device read the remote and applied it.
	StatusPulled Status = "pulled"
	// StatusConflict means both sides changed, and the user must choose.
	StatusConflict Status = "conflict"
	// StatusError means the last attempt failed.
	StatusError Status = "error"
)

// Conflict is an unresolved divergence, described for a person.
type Conflict struct {
	RemoteDevice string `json:"remoteDevice"`
	RemoteTime   int64  `json:"remoteTime"`
	LocalHash    string `json:"localHash"`
	RemoteHash   string `json:"remoteHash"`
}

// state is what sync-state.json holds. No secrets: the file is read by the settings page
// and, if it ever needs to be, pasted into a bug report.
type state struct {
	URL        string `json:"url"`
	RemotePath string `json:"remotePath"`
	Username   string `json:"username"`
	DeviceName string `json:"deviceName"`
	AutoSync   bool   `json:"autoSync"`
	// BaseHash is the configuration both sides last agreed on.
	BaseHash string `json:"baseHash"`
	// RemoteHash is what the remote held at the last successful exchange.
	RemoteHash string `json:"remoteHash"`
	// LastSyncAt is Unix milliseconds, 0 if never.
	LastSyncAt  int64     `json:"lastSyncAt"`
	Status      Status    `json:"status"`
	LastMessage string    `json:"lastMessage,omitempty"`
	Conflict    *Conflict `json:"conflict,omitempty"`
	HasUndo     bool      `json:"hasUndo"`
}

// secrets is what sync-secret.bin holds, under DPAPI.
type secrets struct {
	Password   string `json:"password,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// View is the sync state as the API and UI see it. Secrets are reduced to whether they
// are set: a password with no way to read it back is still a password.
type View struct {
	Configured    bool      `json:"configured"`
	Status        Status    `json:"status"`
	URL           string    `json:"url,omitempty"`
	RemotePath    string    `json:"remotePath,omitempty"`
	Username      string    `json:"username,omitempty"`
	DeviceName    string    `json:"deviceName,omitempty"`
	AutoSync      bool      `json:"autoSync"`
	HasPassword   bool      `json:"hasPassword"`
	HasPassphrase bool      `json:"hasPassphrase"`
	LastSyncAt    int64     `json:"lastSyncAt"`
	RemoteHash    string    `json:"remoteHash,omitempty"`
	BaseHash      string    `json:"baseHash,omitempty"`
	Conflict      *Conflict `json:"conflict,omitempty"`
	CanUndo       bool      `json:"canUndo"`
	Message       string    `json:"lastMessage,omitempty"`
}

// ConfigureRequest is what the settings page sends to set up sync.
//
// Empty Password and Passphrase mean "keep the one already stored", so a page that shows
// a masked field does not have to send the secret back to save an unrelated edit.
type ConfigureRequest struct {
	URL        string `json:"url"`
	RemotePath string `json:"remotePath,omitempty"`
	Username   string `json:"username"`
	Password   string `json:"password,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	AutoSync   *bool  `json:"autoSync,omitempty"`
}

// Manager owns the sync for one data directory.
type Manager struct {
	dataDir string
	store   *config.Store
	box     platform.SecretBox

	mu sync.Mutex
	// flow serialises syncs. Two at once would race on the three hashes and on
	// shared.json, and the loser would publish a stale snapshot.
	flow sync.Mutex

	state   state
	secrets secrets
	// loadErr is why the state could not be read, if it could not.
	loadErr error
	// proxyAddr reports a local fallback proxy when one is usable, or "".
	//
	// It is a function rather than a value because the answer changes: the engine can
	// be stopped, start again, or lose its nodes between one sync and the next.
	proxyAddr func() string
}

// SetProxyAddrFunc supplies the fallback proxy callback. Passing nil turns fallback off.
func (m *Manager) SetProxyAddrFunc(fn func() string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.proxyAddr = fn
}

// resolveProxyAddr reads the fallback proxy address.
//
// The callback is invoked with m.mu released. It reaches back into the app for the
// engine's state, and the app's snapshot path already takes m.mu through View();
// holding it here would invert that order and deadlock.
func (m *Manager) resolveProxyAddr() string {
	m.mu.Lock()
	fn := m.proxyAddr
	m.mu.Unlock()
	if fn == nil {
		return ""
	}
	return strings.TrimSpace(fn())
}

// NewManager opens the sync state for a data directory.
//
// A state file that cannot be parsed is not fatal: sync is an add-on, and refusing to
// start the core because its sync file is corrupt would take the proxy down with it. The
// error is kept and reported by View.
func NewManager(dataDir string, store *config.Store, box platform.SecretBox) *Manager {
	if box == nil {
		box = platform.DefaultSecretBox()
	}
	m := &Manager{dataDir: dataDir, store: store, box: box}
	m.state = state{Status: StatusNotConfigured}
	m.load()
	return m
}

// load reads both files.
func (m *Manager) load() {
	body, err := os.ReadFile(filepath.Join(m.dataDir, stateFileName))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			m.loadErr = fmt.Errorf("sync: read %s: %w", stateFileName, err)
		}
		return
	}
	if err := json.Unmarshal(body, &m.state); err != nil {
		m.loadErr = fmt.Errorf("sync: %s is not valid JSON: %w", stateFileName, err)
		return
	}

	cipher, err := os.ReadFile(filepath.Join(m.dataDir, secretFileName))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			m.loadErr = fmt.Errorf("sync: read %s: %w", secretFileName, err)
		}
		return
	}
	plain, err := m.box.Unprotect(cipher)
	if err != nil {
		// A secret from another account or another machine. Sync cannot work without it,
		// so it is reported rather than silently dropped: the user needs to retype it.
		m.loadErr = fmt.Errorf("sync: the stored credentials cannot be read here: %w", err)
		return
	}
	if err := json.Unmarshal(plain, &m.secrets); err != nil {
		m.loadErr = fmt.Errorf("sync: the stored credentials are not valid JSON: %w", err)
	}
}

// saveState writes the state atomically.
func (m *Manager) saveState() error {
	return writeJSONAtomic(filepath.Join(m.dataDir, stateFileName), m.state)
}

// saveSecrets writes the secrets under DPAPI, with an owner-only mode.
func (m *Manager) saveSecrets() error {
	if m.secrets.Password == "" && m.secrets.Passphrase == "" {
		// Nothing to keep. Removing the file is better than writing a blob that
		// protects nothing.
		path := filepath.Join(m.dataDir, secretFileName)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("sync: remove %s: %w", secretFileName, err)
		}
		return nil
	}
	plain, err := json.Marshal(m.secrets)
	if err != nil {
		return fmt.Errorf("sync: encode the credentials: %w", err)
	}
	cipher, err := m.box.Protect(plain)
	if err != nil {
		return fmt.Errorf("sync: protect the credentials: %w", err)
	}
	path := filepath.Join(m.dataDir, secretFileName)
	if err := writeBytesAtomic(path, cipher, 0o600); err != nil {
		return fmt.Errorf("sync: write %s: %w", secretFileName, err)
	}
	return nil
}

// writeBytesAtomic writes data to path via a temp sibling file and rename.
func writeBytesAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)

	if err := temp.Chmod(perm); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// writeJSONAtomic writes v to path through a temp sibling and a rename.
func writeJSONAtomic(path string, v any) error {
	body, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("sync: encode %s: %w", filepath.Base(path), err)
	}
	body = append(body, '\n')

	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("sync: temp file for %s: %w", filepath.Base(path), err)
	}
	name := temp.Name()
	defer os.Remove(name)

	if _, err := temp.Write(body); err != nil {
		temp.Close()
		return fmt.Errorf("sync: write %s: %w", filepath.Base(path), err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync: sync %s: %w", filepath.Base(path), err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("sync: close %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("sync: replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

// View is the current state, safe to show.
func (m *Manager) View() View {
	m.mu.Lock()
	defer m.mu.Unlock()

	view := View{
		Configured:    m.state.URL != "",
		Status:        m.state.Status,
		URL:           m.state.URL,
		RemotePath:    m.state.RemotePath,
		Username:      m.state.Username,
		DeviceName:    m.state.DeviceName,
		AutoSync:      m.state.AutoSync,
		HasPassword:   m.secrets.Password != "",
		HasPassphrase: m.secrets.Passphrase != "",
		LastSyncAt:    m.state.LastSyncAt,
		RemoteHash:    m.state.RemoteHash,
		BaseHash:      m.state.BaseHash,
		Conflict:      m.state.Conflict,
		CanUndo:       m.state.HasUndo,
		Message:       m.state.LastMessage,
	}
	if !view.Configured {
		view.Status = StatusNotConfigured
	}
	return view
}

// LoadError reports why the state could not be read, or nil.
func (m *Manager) LoadError() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadErr
}

// Configure stores the server and the credentials.
func (m *Manager) Configure(req ConfigureRequest) error {
	url := strings.TrimSpace(req.URL)
	if url == "" {
		return errors.New("sync: a WebDAV URL is required")
	}
	if _, err := NewClient(WebDAVConfig{BaseURL: url}); err != nil {
		return err
	}
	remotePath := strings.TrimSpace(req.RemotePath)
	if remotePath == "" {
		remotePath = DefaultRemotePath
	}
	device := strings.TrimSpace(req.DeviceName)
	if device == "" {
		device = defaultDeviceName()
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	prevState := m.state
	prevSecrets := m.secrets

	// An empty secret field keeps the stored one. The alternative - a page that must
	// send the password back to save the device name - would put the secret in every
	// request for no reason.
	if req.Password != "" {
		m.secrets.Password = req.Password
	}
	if req.Passphrase != "" {
		m.secrets.Passphrase = req.Passphrase
	}
	if m.secrets.Passphrase == "" {
		m.secrets = prevSecrets
		return errors.New("sync: a passphrase is required; it is what encrypts the snapshot")
	}

	// A changed URL is a different remote, and the hashes describe the old one.
	if !strings.EqualFold(m.state.URL, url) || m.state.RemotePath != remotePath {
		m.state.BaseHash = ""
		m.state.RemoteHash = ""
		m.state.Conflict = nil
		m.state.HasUndo = false
	}

	m.state.URL = url
	m.state.RemotePath = remotePath
	m.state.Username = strings.TrimSpace(req.Username)
	m.state.DeviceName = device
	if req.AutoSync != nil {
		m.state.AutoSync = *req.AutoSync
	}
	m.state.Status = StatusIdle
	m.state.LastMessage = ""

	if err := m.saveSecrets(); err != nil {
		m.state = prevState
		m.secrets = prevSecrets
		return err
	}
	if err := m.saveState(); err != nil {
		m.state = prevState
		m.secrets = prevSecrets
		return err
	}
	return nil
}

// ClearConfig forgets the server and the credentials.
func (m *Manager) ClearConfig() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	prevState := m.state
	prevSecrets := m.secrets
	m.state = state{Status: StatusNotConfigured}
	m.secrets = secrets{}
	if err := m.saveSecrets(); err != nil {
		m.state = prevState
		m.secrets = prevSecrets
		return err
	}
	if err := m.saveState(); err != nil {
		m.state = prevState
		m.secrets = prevSecrets
		return err
	}
	// The undo copy belongs to the configuration that was just forgotten.
	if err := os.Remove(filepath.Join(m.dataDir, undoFileName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("sync: remove %s: %w", undoFileName, err)
	}
	return nil
}

// client builds a client from the stored state, or explains why it cannot.
func (m *Manager) client(proxyAddr string) (*Client, error) {
	if m.state.URL == "" {
		return nil, errors.New("sync: no WebDAV server is configured")
	}
	return NewClient(WebDAVConfig{
		BaseURL:    m.state.URL,
		RemotePath: m.state.RemotePath,
		Username:   m.state.Username,
		Password:   m.secrets.Password,
		ProxyAddr:  proxyAddr,
	})
}

// Test checks the server, the credentials and the collection without changing anything.
//
// A request with a URL tests the values on the page, before they are saved - which is what
// a "test" button next to unsaved fields means. Building that client does not require a
// stored configuration, so an unconfigured device can test its first server.
func (m *Manager) Test(ctx context.Context, req *ConfigureRequest) error {
	proxyAddr := m.resolveProxyAddr()

	m.mu.Lock()
	var (
		client *Client
		err    error
	)
	if req != nil && strings.TrimSpace(req.URL) != "" {
		password := req.Password
		if password == "" {
			// An empty field means "keep the stored one", so a page that shows a
			// masked secret can test without resending it.
			password = m.secrets.Password
		}
		client, err = NewClient(WebDAVConfig{
			BaseURL:    req.URL,
			RemotePath: req.RemotePath,
			Username:   req.Username,
			Password:   password,
			ProxyAddr:  proxyAddr,
		})
	} else {
		client, err = m.client(proxyAddr)
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}

	if err := client.TestConnection(ctx); err != nil {
		m.fail(err)
		return err
	}
	m.mu.Lock()
	m.state.LastMessage = "连接正常"
	m.mu.Unlock()
	return m.saveState()
}

// fail records an error and reports it.
func (m *Manager) fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.Status = StatusError
	m.state.LastMessage = err.Error()
	_ = m.saveState()
}

// Sync exchanges the snapshot with the remote.
//
// The returned bool is whether shared.json was replaced, which the caller needs to know
// because a replaced configuration has to be recompiled and pushed to the UI.
func (m *Manager) Sync(ctx context.Context) (bool, error) {
	m.flow.Lock()
	defer m.flow.Unlock()

	proxyAddr := m.resolveProxyAddr()

	m.mu.Lock()
	client, err := m.client(proxyAddr)
	if err != nil {
		m.mu.Unlock()
		return false, err
	}
	passphrase := m.secrets.Passphrase
	base := m.state.BaseHash
	device := m.state.DeviceName
	m.state.Status = StatusSyncing
	m.state.LastMessage = ""
	m.mu.Unlock()

	local, err := m.store.Shared().CanonicalHash()
	if err != nil {
		m.fail(err)
		return false, err
	}

	remoteBytes, found, err := client.Get(ctx)
	if err != nil {
		m.fail(err)
		return false, err
	}

	// Nothing on the remote: this is the first sync, and this device is the origin.
	if !found {
		pulled, err := m.push(ctx, client, local, passphrase, device)
		return pulled, err
	}

	payload, err := Open(remoteBytes, passphrase)
	if err != nil {
		m.fail(err)
		return false, err
	}
	remote := payload.ContentHash

	switch {
	case local == remote:
		// Both sides agree. Recording it as the base is what makes the next change
		// distinguishable from a conflict.
		m.mu.Lock()
		m.state.BaseHash = remote
		m.state.RemoteHash = remote
		m.state.Status = StatusIdle
		m.state.LastSyncAt = time.Now().UnixMilli()
		m.state.Conflict = nil
		m.state.LastMessage = "已同步"
		m.mu.Unlock()
		return false, m.saveState()

	case base == "":
		// No common ancestor: two devices that each configured sync against a server
		// holding the other's settings. Overwriting either is a guess, so it is asked.
		m.setConflict(payload, local, remote)
		return false, nil

	case local == base:
		// Only the remote changed: pull it.
		return m.pull(ctx, payload, remote)

	case remote == base:
		// Only this device changed: push it.
		return m.push(ctx, client, local, passphrase, device)

	default:
		// Both changed. A conflict, and the user chooses.
		m.setConflict(payload, local, remote)
		return false, nil
	}
}

// setConflict records a divergence.
func (m *Manager) setConflict(payload SnapshotPayload, local, remote string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.Status = StatusConflict
	m.state.Conflict = &Conflict{
		RemoteDevice: payload.DeviceName,
		RemoteTime:   payload.UpdatedAt,
		LocalHash:    local,
		RemoteHash:   remote,
	}
	m.state.LastMessage = "本机与远端都已修改，需要选择保留哪一份"
	_ = m.saveState()
}

// push writes this device's configuration to the remote.
func (m *Manager) push(ctx context.Context, client *Client, local, passphrase, device string) (bool, error) {
	shared := m.store.Shared()
	body, err := Seal(SnapshotPayload{
		SchemaVersion: shared.SchemaVersion,
		DeviceName:    device,
		UpdatedAt:     time.Now().UnixMilli(),
		Shared:        shared,
	}, passphrase, DefaultKDFParams())
	if err != nil {
		m.fail(err)
		return false, err
	}
	if err := client.PutAtomic(ctx, body); err != nil {
		m.fail(err)
		return false, err
	}

	m.mu.Lock()
	m.state.BaseHash = local
	m.state.RemoteHash = local
	m.state.Status = StatusPushed
	m.state.LastSyncAt = time.Now().UnixMilli()
	m.state.Conflict = nil
	m.state.LastMessage = "已上传本机设置"
	m.mu.Unlock()
	return false, m.saveState()
}

// pull applies the remote configuration to shared.json.
func (m *Manager) pull(ctx context.Context, payload SnapshotPayload, remote string) (bool, error) {
	// The undo copy is written before the replacement, so a pull that turns out to be
	// unwanted has somewhere to go back to. It is not atomic with the write: there is no
	// way to make two files change together, and a stale undo file is harmless.
	if err := m.saveUndo(); err != nil {
		m.fail(err)
		return false, err
	}

	incoming := payload.Shared
	if err := m.store.ReplaceShared(incoming); err != nil {
		m.fail(err)
		return false, err
	}

	m.mu.Lock()
	m.state.BaseHash = remote
	m.state.RemoteHash = remote
	m.state.Status = StatusPulled
	m.state.LastSyncAt = time.Now().UnixMilli()
	m.state.Conflict = nil
	m.state.HasUndo = true
	m.state.LastMessage = "已应用远端设置"
	m.mu.Unlock()
	return true, m.saveState()
}

// Resolve settles a conflict by keeping one side.
//
// "local" pushes this device's configuration, overwriting the remote. "remote" pulls the
// remote, replacing this device's. The two are the only choices, and both are the user's:
// guessing would silently discard work.
func (m *Manager) Resolve(ctx context.Context, choice string) (bool, error) {
	m.flow.Lock()
	defer m.flow.Unlock()

	proxyAddr := m.resolveProxyAddr()

	m.mu.Lock()
	conflict := m.state.Conflict
	client, clientErr := m.client(proxyAddr)
	device := m.state.DeviceName
	passphrase := m.secrets.Passphrase
	m.mu.Unlock()

	if conflict == nil {
		return false, errors.New("sync: there is no conflict to resolve")
	}
	if clientErr != nil {
		return false, clientErr
	}

	local, err := m.store.Shared().CanonicalHash()
	if err != nil {
		m.fail(err)
		return false, err
	}

	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "local":
		// The base becomes the remote's current content: this device's version is now
		// what both sides agree on, whatever the remote held before.
		m.mu.Lock()
		m.state.BaseHash = ""
		m.mu.Unlock()
		return m.push(ctx, client, local, passphrase, device)

	case "remote":
		remoteBytes, found, err := client.Get(ctx)
		if err != nil {
			m.fail(err)
			return false, err
		}
		if !found {
			return false, errors.New("sync: the remote snapshot is gone; choose \"local\" to upload this device's settings")
		}
		payload, err := Open(remoteBytes, passphrase)
		if err != nil {
			m.fail(err)
			return false, err
		}
		return m.pull(ctx, payload, payload.ContentHash)

	default:
		return false, fmt.Errorf("sync: choose \"local\" or \"remote\", not %q", choice)
	}
}

// Undo restores the configuration a pull replaced.
func (m *Manager) Undo() error {
	m.flow.Lock()
	defer m.flow.Unlock()

	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.state.HasUndo {
		return errors.New("sync: there is no previous configuration to restore")
	}
	body, err := os.ReadFile(filepath.Join(m.dataDir, undoFileName))
	if err != nil {
		return fmt.Errorf("sync: read %s: %w", undoFileName, err)
	}
	var previous config.SharedConfig
	if err := json.Unmarshal(body, &previous); err != nil {
		return fmt.Errorf("sync: %s is not valid JSON: %w", undoFileName, err)
	}
	if err := m.store.ReplaceShared(previous); err != nil {
		return err
	}

	// The restored configuration is this device's own, so it is not in agreement with
	// the remote any more. Leaving the base alone would make the next sync look like a
	// clean pull and undo the undo.
	prevState := m.state
	m.state.BaseHash = ""
	m.state.RemoteHash = ""
	m.state.HasUndo = false
	m.state.Status = StatusIdle
	m.state.LastMessage = "已撤销上次同步"
	if err := m.saveState(); err != nil {
		m.state = prevState
		return err
	}
	return os.Remove(filepath.Join(m.dataDir, undoFileName))
}

// saveUndo copies the current shared.json aside.
func (m *Manager) saveUndo() error {
	shared := m.store.Shared()
	return writeJSONAtomic(filepath.Join(m.dataDir, undoFileName), shared)
}

// defaultDeviceName names this machine in a conflict dialog.
func defaultDeviceName() string {
	if name, err := os.Hostname(); err == nil && strings.TrimSpace(name) != "" {
		return name
	}
	return "Windows"
}
