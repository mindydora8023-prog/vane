// Package sysproxy implements Windows WinINet system proxy management (with
// Session 0 HKEY_USERS\<SID> shutdown fallback), host LAN/Tailscale interface
// detection for TUN route exclusion, and UWP AppContainer loopback exemptions.
//
// Non-Windows builds compile cleanly as side-effect-free stubs where
// Supported() reports false.
package sysproxy

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// State describes the relationship between the OS system proxy and an expected
// local Vane mixed port.
type State string

const (
	// StateUnused indicates the OS system proxy is disabled (or suppressed by NoSystemProxy).
	StateUnused State = "unused"
	// StateActive indicates the OS system proxy is enabled and points to Vane's expected port.
	StateActive State = "active"
	// StateTampered indicates the OS system proxy is enabled but points to a different endpoint.
	StateTampered State = "tampered"
)

// ProxySetting represents raw WinINet Internet Settings registry fields.
type ProxySetting struct {
	Enabled  bool
	Server   string
	Override string
}

// Status reports the observed OS system proxy configuration.
type Status struct {
	Supported     bool   `json:"supported"`
	NoSystemProxy bool   `json:"noSystemProxy,omitempty"`
	State         State  `json:"state"`
	Enabled       bool   `json:"enabled"`
	Server        string `json:"server,omitempty"`
	Override      string `json:"override,omitempty"`
}

// RegistryBackend abstracts WinINet registry reads/writes and option broadcasts
// so unit tests never touch the host machine's HKCU or HKEY_USERS hives.
type RegistryBackend interface {
	Supported() bool
	ReadCurrentUser() (ProxySetting, error)
	WriteCurrentUser(setting ProxySetting) error
	ReadUserSID(userSID string) (ProxySetting, error)
	WriteUserSID(userSID string, setting ProxySetting) error
	NotifyChanged() error
}

// Options configures a system proxy Manager.
type Options struct {
	// NoSystemProxy turns Apply, Disable, ForceDisable, and DisableForSID into
	// strict no-ops that never read or write the registry (--dev safety gate).
	NoSystemProxy bool
	// Backend overrides the platform WinINet registry implementation for tests.
	Backend RegistryBackend
}

// Manager controls the current user's WinINet system proxy and provides
// Session 0 HKEY_USERS\<SID> cleanup when vaned stops without a GUI session.
type Manager struct {
	noSystemProxy bool
	backend       RegistryBackend
}

// Supported reports whether the current OS supports WinINet system proxy control.
func Supported() bool {
	return platformSupported()
}

// NewManager constructs a system proxy Manager.
func NewManager(opts Options) *Manager {
	backend := opts.Backend
	if backend == nil && !opts.NoSystemProxy {
		backend = defaultRegistryBackend()
	}
	return &Manager{
		noSystemProxy: opts.NoSystemProxy,
		backend:       backend,
	}
}

// Supported reports whether the underlying backend supports system proxy mutation.
func (m *Manager) Supported() bool {
	if m == nil {
		return false
	}
	if m.backend != nil {
		return m.backend.Supported()
	}
	return platformSupported()
}

// NoSystemProxy reports whether system proxy mutations are hard-disabled.
func (m *Manager) NoSystemProxy() bool {
	return m != nil && m.noSystemProxy
}

// Apply enables the current user's WinINet system proxy on 127.0.0.1:<port> with
// standard loopback/LAN bypass entries, extraBypass, and <local>, then broadcasts
// INTERNET_OPTION_SETTINGS_CHANGED and INTERNET_OPTION_REFRESH.
func (m *Manager) Apply(port uint16, extraBypass []string) error {
	if m == nil || m.noSystemProxy || m.backend == nil || !m.backend.Supported() {
		return nil
	}
	if port == 0 {
		return errors.New("sysproxy: port must be > 0")
	}

	setting := ProxySetting{
		Enabled:  true,
		Server:   fmt.Sprintf("127.0.0.1:%d", port),
		Override: BuildProxyOverride(extraBypass),
	}
	if err := m.backend.WriteCurrentUser(setting); err != nil {
		return err
	}
	return m.backend.NotifyChanged()
}

// Disable turns off the current user's WinINet system proxy if it is currently
// enabled and points to 127.0.0.1:<expectedPort> (or unconditionally when
// expectedPort == 0), preventing accidental disruption of third-party proxy apps.
func (m *Manager) Disable(expectedPort uint16) error {
	if m == nil || m.noSystemProxy || m.backend == nil || !m.backend.Supported() {
		return nil
	}

	cur, err := m.backend.ReadCurrentUser()
	if err != nil {
		return err
	}
	if !cur.Enabled {
		return nil
	}
	if expectedPort > 0 && !matchesLocalPort(cur.Server, expectedPort) {
		return nil
	}

	cur.Enabled = false
	if err := m.backend.WriteCurrentUser(cur); err != nil {
		return err
	}
	return m.backend.NotifyChanged()
}

// ForceDisable unconditionally sets ProxyEnable = 0 for the current user and
// broadcasts WinINet refresh notifications, unless NoSystemProxy is enabled.
func (m *Manager) ForceDisable() error {
	return m.Disable(0)
}

// ExtraBypassForHostNet computes additional WinINet bypass entries when host
// Tailscale is active so *.ts.net, 100.*, and MagicDNS domains bypass 127.0.0.1.
func ExtraBypassForHostNet(hostNet HostNetwork) []string {
	if !hostNet.TailscaleActive {
		return nil
	}
	extra := []string{"*.ts.net", "100.*"}
	if suffix := strings.Trim(strings.TrimSpace(hostNet.MagicDNSSuffix), "."); suffix != "" {
		extra = append(extra, "*."+suffix)
	}
	return extra
}

// AlignUserSession idempotently aligns the current interactive desktop user's
// HKCU WinINet system proxy and broadcasts InternetSetOptionW notifications.
// When NoSystemProxy is true or Supported() is false, it is a strict no-op.
func (m *Manager) AlignUserSession(takeoverEnabled bool, takeoverMethod string, mixedPort uint16, hostNet HostNetwork) error {
	if m == nil || m.noSystemProxy || !m.Supported() {
		return nil
	}
	if takeoverEnabled && strings.EqualFold(strings.TrimSpace(takeoverMethod), "system-proxy") {
		return m.Apply(mixedPort, ExtraBypassForHostNet(hostNet))
	}
	return m.Disable(mixedPort)
}

// NewUserSIDRegistryBackend wraps base (or the platform default backend when
// base is nil) so ReadCurrentUser and WriteCurrentUser operate directly against
// HKEY_USERS\<userSID> instead of Session 0 LocalSystem's (S-1-5-18) HKCU.
// Unloaded user hives (os.ErrNotExist before interactive logon) are treated as
// graceful no-ops, and NotifyChanged errors in Session 0 are ignored.
func NewUserSIDRegistryBackend(userSID string, base RegistryBackend) (RegistryBackend, error) {
	userSID = strings.TrimSpace(userSID)
	if !validUserSIDPattern.MatchString(userSID) {
		return nil, fmt.Errorf("sysproxy: invalid Windows user SID %q", userSID)
	}
	if strings.EqualFold(userSID, "S-1-5-18") {
		return nil, errors.New("sysproxy: LocalSystem SID S-1-5-18 cannot be used as target user SID")
	}
	if base == nil {
		base = defaultRegistryBackend()
	}
	return &userSIDRegistryBackend{
		userSID: userSID,
		base:    base,
	}, nil
}

type userSIDRegistryBackend struct {
	userSID string
	base    RegistryBackend
}

func (b *userSIDRegistryBackend) Supported() bool {
	return b.base != nil && b.base.Supported()
}

func (b *userSIDRegistryBackend) ReadCurrentUser() (ProxySetting, error) {
	if !b.Supported() {
		return ProxySetting{}, nil
	}
	cur, err := b.base.ReadUserSID(b.userSID)
	if errors.Is(err, os.ErrNotExist) {
		return ProxySetting{}, nil
	}
	return cur, err
}

func (b *userSIDRegistryBackend) WriteCurrentUser(setting ProxySetting) error {
	if !b.Supported() {
		return nil
	}
	err := b.base.WriteUserSID(b.userSID, setting)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (b *userSIDRegistryBackend) ReadUserSID(userSID string) (ProxySetting, error) {
	if !b.Supported() {
		return ProxySetting{}, nil
	}
	return b.base.ReadUserSID(userSID)
}

func (b *userSIDRegistryBackend) WriteUserSID(userSID string, setting ProxySetting) error {
	if !b.Supported() {
		return nil
	}
	return b.base.WriteUserSID(userSID, setting)
}

func (b *userSIDRegistryBackend) NotifyChanged() error {
	if b.Supported() {
		_ = b.base.NotifyChanged()
	}
	return nil
}

var validUserSIDPattern = regexp.MustCompile(`^S-1-[0-9]+(-[0-9]+)+$`)

// DisableForSID resets HKEY_USERS\<userSID>\Software\Microsoft\Windows\CurrentVersion\Internet Settings
// ProxyEnable = 0 when vaned stops or recovers in Session 0 (LocalSystem) without
// an interactive GUI. If expectedPort > 0 and ProxyServer points to another tool's
// port, it leaves the setting untouched. If the user's registry hive is not
// currently mounted (os.ErrNotExist), DisableForSID returns nil.
func (m *Manager) DisableForSID(userSID string, expectedPort uint16) error {
	if m == nil || m.noSystemProxy || m.backend == nil || !m.backend.Supported() {
		return nil
	}

	userSID = strings.TrimSpace(userSID)
	if !validUserSIDPattern.MatchString(userSID) {
		return fmt.Errorf("sysproxy: invalid Windows user SID %q", userSID)
	}

	cur, err := m.backend.ReadUserSID(userSID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !cur.Enabled {
		return nil
	}
	if expectedPort > 0 && !matchesLocalPort(cur.Server, expectedPort) {
		return nil
	}

	cur.Enabled = false
	if err := m.backend.WriteUserSID(userSID, cur); err != nil {
		return err
	}
	// Best-effort notification: in Session 0 WinINet notifications do not cross
	// into unloaded interactive sessions, so errors here must not fail cleanup.
	_ = m.backend.NotifyChanged()
	return nil
}

// Inspect reads the current user's WinINet system proxy and classifies it
// against expectedPort. When NoSystemProxy is true, Inspect returns StateUnused
// without reading the host registry.
func (m *Manager) Inspect(expectedPort uint16) (Status, error) {
	if m == nil {
		return Status{Supported: false, State: StateUnused}, nil
	}
	if m.noSystemProxy {
		return Status{
			Supported:     m.Supported(),
			NoSystemProxy: true,
			State:         StateUnused,
		}, nil
	}
	if m.backend == nil || !m.backend.Supported() {
		return Status{Supported: false, State: StateUnused}, nil
	}

	cur, err := m.backend.ReadCurrentUser()
	if err != nil {
		return Status{Supported: true, State: StateUnused}, err
	}

	status := Status{
		Supported: true,
		State:     StateUnused,
		Enabled:   cur.Enabled,
		Server:    cur.Server,
		Override:  cur.Override,
	}
	if !cur.Enabled {
		return status, nil
	}
	if expectedPort == 0 {
		if strings.TrimSpace(cur.Server) != "" {
			status.State = StateActive
		} else {
			status.State = StateTampered
		}
		return status, nil
	}
	if matchesLocalPort(cur.Server, expectedPort) {
		status.State = StateActive
	} else {
		status.State = StateTampered
	}
	return status, nil
}

var defaultBypassTokens = []string{
	"localhost",
	"127.*",
	"10.*",
	"172.16.*",
	"172.17.*",
	"172.18.*",
	"172.19.*",
	"172.20.*",
	"172.21.*",
	"172.22.*",
	"172.23.*",
	"172.24.*",
	"172.25.*",
	"172.26.*",
	"172.27.*",
	"172.28.*",
	"172.29.*",
	"172.30.*",
	"172.31.*",
	"192.168.*",
	"169.254.*",
	"[::1]",
	"*.local",
}

// BuildProxyOverride assembles a deduplicated WinINet ProxyOverride string
// containing standard loopback/LAN patterns, extraBypass entries, and <local>.
func BuildProxyOverride(extraBypass []string) string {
	seen := make(map[string]struct{}, len(defaultBypassTokens)+len(extraBypass)+1)
	out := make([]string, 0, len(defaultBypassTokens)+len(extraBypass)+1)

	add := func(raw string) {
		for _, part := range strings.Split(raw, ";") {
			token := strings.TrimSpace(part)
			if token == "" || strings.EqualFold(token, "<local>") {
				continue
			}
			key := strings.ToLower(token)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, token)
		}
	}

	for _, token := range defaultBypassTokens {
		add(token)
	}
	for _, token := range extraBypass {
		add(token)
	}
	out = append(out, "<local>")
	return strings.Join(out, ";")
}

// matchesLocalPort checks whether a WinINet ProxyServer string exclusively
// targets 127.0.0.1:<port> (supporting both bare "127.0.0.1:17890" and
// per-scheme "http=127.0.0.1:17890;https=127.0.0.1:17890" forms).
func matchesLocalPort(server string, port uint16) bool {
	server = strings.TrimSpace(server)
	if server == "" || port == 0 {
		return false
	}
	want := fmt.Sprintf("127.0.0.1:%d", port)
	parts := strings.Split(server, ";")
	matchedAny := false
	for _, part := range parts {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		if eq := strings.IndexByte(entry, '='); eq >= 0 {
			entry = strings.TrimSpace(entry[eq+1:])
		}
		for _, prefix := range []string{"http://", "https://", "socks://", "socks5://"} {
			if len(entry) >= len(prefix) && strings.EqualFold(entry[:len(prefix)], prefix) {
				entry = entry[len(prefix):]
				break
			}
		}
		entry = strings.TrimRight(entry, "/")
		if entry != want {
			return false
		}
		matchedAny = true
	}
	return matchedAny
}
