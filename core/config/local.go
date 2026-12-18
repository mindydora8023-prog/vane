package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vane-proxy/vane/core/buildinfo"
)

const (
	TakeoverSystemProxy = "system-proxy"
	TakeoverTUN         = "tun"

	ModeRule   = "rule"
	ModeGlobal = "global"
	ModeDirect = "direct"

	SplitTunnelExclude = "exclude"
	SplitTunnelInclude = "include"

	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"

	DefaultMainOutbound      = "auto"
	DefaultTailscaleHostname = "vane-phone"
)

// LocalConfig holds device-private runtime state persisted to <dataDir>/local.json.
// None of these fields ever enter vane.yaml or WebDAV sync bundles.
type LocalConfig struct {
	MixedPort       uint16            `json:"mixedPort"`
	AllowLan        bool              `json:"allowLan"`
	TakeoverEnabled bool              `json:"takeoverEnabled"`
	TakeoverMethod  string            `json:"takeoverMethod"` // "system-proxy" | "tun"
	Mode            string            `json:"mode"`           // "rule" | "global" | "direct"
	MainOutbound    string            `json:"mainOutbound"`   // default "auto"
	Selected        map[string]string `json:"selected,omitempty"`
	SplitTunnelMode string            `json:"splitTunnelMode"` // "exclude" | "include"
	SplitTunnelApps []string          `json:"splitTunnelApps,omitempty"`
	Tailscale       TailscaleLocal    `json:"tailscale"`
	WebDAV          WebDAVLocal       `json:"webdav"`
	MCPAllowWrite   bool              `json:"mcpAllowWrite"`
	Theme           string            `json:"theme"` // "system" | "light" | "dark"
}

// TailscaleLocal stores Android embedded tsnet local preferences.
// The sealed AuthKey itself lives in Android Keystore, never in local.json.
type TailscaleLocal struct {
	Enabled          bool   `json:"enabled"`
	Hostname         string `json:"hostname"`
	MagicDNSSuffix   string `json:"magicDnsSuffix,omitempty"`
	CredentialStored bool   `json:"credentialStored"`
	// FlClash-style embedded Tailscale options. Existing configs keep the
	// historical AcceptRoutes behavior until explicitly saved otherwise.
	Ephemeral              bool   `json:"ephemeral,omitempty"`
	AcceptRoutes           *bool  `json:"acceptRoutes,omitempty"`
	ExitNode               string `json:"exitNode,omitempty"`
	ExitNodeAllowLANAccess bool   `json:"exitNodeAllowLANAccess,omitempty"`
	ControlURL             string `json:"controlUrl,omitempty"`
	Upstream               string `json:"upstream,omitempty"`
}

// WebDAVLocal stores device-local WebDAV endpoint and sync baseline metadata.
type WebDAVLocal struct {
	URL            string `json:"url,omitempty"`
	Username       string `json:"username,omitempty"`
	AutoSync       bool   `json:"autoSync"`
	LastETag       string `json:"lastETag,omitempty"`
	LastBaseSHA256 string `json:"lastBaseSha256,omitempty"`
}

// DefaultLocalConfig returns a normalized initial LocalConfig for defaultPort.
func DefaultLocalConfig(defaultPort uint16) LocalConfig {
	cfg := LocalConfig{
		MixedPort:       defaultPort,
		TakeoverMethod:  TakeoverSystemProxy,
		Mode:            ModeRule,
		MainOutbound:    DefaultMainOutbound,
		Selected:        map[string]string{},
		SplitTunnelMode: SplitTunnelExclude,
		Tailscale: TailscaleLocal{
			Hostname: DefaultTailscaleHostname,
		},
		Theme: ThemeSystem,
	}
	cfg.Normalize(defaultPort)
	return cfg
}

// Normalize repairs out-of-range ports, empty required strings, and invalid
// enum values back to safe defaults in-place.
func (c *LocalConfig) Normalize(defaultPort uint16) {
	if defaultPort == 0 {
		defaultPort = buildinfo.ProdMixedPort
	}
	if c.MixedPort == 0 {
		c.MixedPort = defaultPort
	}
	switch c.TakeoverMethod {
	case TakeoverSystemProxy, TakeoverTUN:
	default:
		c.TakeoverMethod = TakeoverSystemProxy
	}
	switch c.Mode {
	case ModeRule, ModeGlobal, ModeDirect:
	default:
		c.Mode = ModeRule
	}
	c.MainOutbound = strings.TrimSpace(c.MainOutbound)
	if c.MainOutbound == "" {
		c.MainOutbound = DefaultMainOutbound
	}
	if c.Selected == nil {
		c.Selected = map[string]string{}
	} else {
		cleaned := make(map[string]string, len(c.Selected))
		for k, v := range c.Selected {
			tk, tv := strings.TrimSpace(k), strings.TrimSpace(v)
			if tk != "" && tv != "" {
				cleaned[tk] = tv
			}
		}
		c.Selected = cleaned
	}
	switch c.SplitTunnelMode {
	case SplitTunnelExclude, SplitTunnelInclude:
	default:
		c.SplitTunnelMode = SplitTunnelExclude
	}
	if len(c.SplitTunnelApps) > 0 {
		seen := make(map[string]struct{}, len(c.SplitTunnelApps))
		dedup := make([]string, 0, len(c.SplitTunnelApps))
		for _, app := range c.SplitTunnelApps {
			t := strings.TrimSpace(app)
			if t == "" {
				continue
			}
			if _, ok := seen[t]; !ok {
				seen[t] = struct{}{}
				dedup = append(dedup, t)
			}
		}
		c.SplitTunnelApps = dedup
	} else {
		c.SplitTunnelApps = nil
	}

	c.Tailscale.Hostname = strings.TrimSpace(c.Tailscale.Hostname)
	if c.Tailscale.Hostname == "" {
		c.Tailscale.Hostname = DefaultTailscaleHostname
	}
	c.Tailscale.MagicDNSSuffix = strings.Trim(strings.TrimSpace(c.Tailscale.MagicDNSSuffix), ".")
	c.WebDAV.URL = strings.TrimSpace(c.WebDAV.URL)
	c.WebDAV.Username = strings.TrimSpace(c.WebDAV.Username)

	switch c.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		c.Theme = ThemeSystem
	}
}

func (c LocalConfig) clone() LocalConfig {
	out := c
	if c.Selected != nil {
		out.Selected = make(map[string]string, len(c.Selected))
		for k, v := range c.Selected {
			out.Selected[k] = v
		}
	} else {
		out.Selected = map[string]string{}
	}
	if len(c.SplitTunnelApps) > 0 {
		out.SplitTunnelApps = append([]string(nil), c.SplitTunnelApps...)
	}
	return out
}

// LocalStore manages thread-safe in-memory access and atomic persistence for local.json.
type LocalStore struct {
	path        string
	defaultPort uint16

	mu    sync.RWMutex
	state LocalConfig
}

// NewLocalStore loads <dataDir>/local.json if present (automatically repairing
// invalid enums and persisting the normalized form) or creates a fresh default
// local.json when absent.
func NewLocalStore(dataDir string, defaultPort uint16) (*LocalStore, error) {
	if defaultPort == 0 {
		defaultPort = buildinfo.ProdMixedPort
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("config: create data dir: %w", err)
	}
	path := filepath.Join(dataDir, LocalFileName)
	cfg := DefaultLocalConfig(defaultPort)

	raw, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("config: read local.json: %w", err)
		}
		if err := writeLocalJSON(path, cfg); err != nil {
			return nil, err
		}
		return &LocalStore{
			path:        path,
			defaultPort: defaultPort,
			state:       cfg,
		}, nil
	}

	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("config: parse local.json: %w", err)
	}
	cfg.Normalize(defaultPort)
	if err := writeLocalJSON(path, cfg); err != nil {
		return nil, err
	}
	return &LocalStore{
		path:        path,
		defaultPort: defaultPort,
		state:       cfg,
	}, nil
}

// Path returns the absolute path to local.json.
func (s *LocalStore) Path() string { return s.path }

// Get returns a deep copy of the current LocalConfig snapshot.
func (s *LocalStore) Get() LocalConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.clone()
}

// Update mutates a copy of LocalConfig under a write lock, normalizes enums,
// and atomically persists local.json before updating in-memory state.
func (s *LocalStore) Update(fn func(*LocalConfig) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.state.clone()
	if err := fn(&next); err != nil {
		return err
	}
	next.Normalize(s.defaultPort)
	if err := writeLocalJSON(s.path, next); err != nil {
		return err
	}
	s.state = next
	return nil
}

func writeLocalJSON(path string, cfg LocalConfig) error {
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode local.json: %w", err)
	}
	body = append(body, '\n')
	return writeBytesAtomic(path, body)
}
