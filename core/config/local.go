package config

import (
	"strings"
)

// LocalConfig is local.json: the settings that belong to one device. Nothing in
// this file may ever be synced, and the sync layer (Phase 2) does not know this
// type exists.
//
// The reason each field is local rather than shared:
//
//   MixedPort      a port is only meaningful on one machine
//   AllowLan       depends on the network the machine is on
//   Takeover*      whether and how a device intercepts traffic is the device's
//                  decision; a laptop's TUN setting must not turn on a phone's
//   Mode           a temporary global/direct switch is a local experiment
//   FixedNodes     node names differ between devices and providers change
//   AppRules       Windows names processes, Android names packages
//   SplitTunnel*   only the phone has an app split-tunnel list, and only on Android
//   TUNStrictDNS   a Windows-specific leak guard
//   ThemeOverride  a phone and a 27-inch monitor rarely want the same theme

// TakeoverMethod is how the device intercepts traffic.
type TakeoverMethod string

const (
	// TakeoverSystemProxy points the system's proxy setting at Vane. Programs
	// that ignore that setting go out directly.
	TakeoverSystemProxy TakeoverMethod = "system-proxy"
	// TakeoverTUN owns the network stack through a TUN device, so nothing can
	// ignore it. This is the only method under which the exit lock is fully
	// enforceable.
	TakeoverTUN TakeoverMethod = "tun"
)

// EngineMode is mihomo's own mode: rule, global or direct.
type EngineMode string

const (
	EngineModeRule   EngineMode = "rule"
	EngineModeGlobal EngineMode = "global"
	EngineModeDirect EngineMode = "direct"
)

// AppRule sends one program's traffic to one route group. The identifier is a
// process name on Windows and a package name on Android; the same rule is
// meaningless on the other platform, which is why it lives here.
type AppRule struct {
	// GroupID is the route group this app's traffic goes to.
	GroupID string `json:"groupId"`
	// Process is a process name (Windows, e.g. "chrome.exe") or a package name
	// (Android, e.g. "com.android.chrome").
	Process string `json:"process"`
	// Disabled keeps the rule saved without applying it.
	Disabled bool `json:"disabled,omitempty"`
}

// LocalConfig is local.json.
type LocalConfig struct {
	// MixedPort is the local proxy port. It is deliberately stable across
	// restarts, because other programs are configured to point at it. 17890
	// avoids the ports other clients on this machine already use (7890, 7897,
	// 7899).
	MixedPort int `json:"mixedPort"`
	// AllowLan lets other devices on the network use this proxy.
	AllowLan bool `json:"allowLan"`
	// TakeoverEnabled is whether Vane is intercepting traffic at all.
	TakeoverEnabled bool           `json:"takeoverEnabled"`
	TakeoverMethod  TakeoverMethod `json:"takeoverMethod"`
	// Mode is the engine's mode, as the user last set it.
	Mode EngineMode `json:"mode"`
	// FixedNodes pins a route group to one node without changing its policy.
	// Keyed by group id.
	FixedNodes map[string]string `json:"fixedNodes,omitempty"`
	// AppRules send a program's traffic to a group. Never synced.
	AppRules []AppRule `json:"appRules,omitempty"`
	// SplitTunnelMode decides which direction AppSplit picks a set in:
	// "exclude" (the listed packages stay outside the tunnel) or "include"
	// (only the listed packages go through it, and everything else is direct).
	//
	// It is local because it describes how this device routes, and a mode chosen
	// on a desktop is meaningless on a phone.
	SplitTunnelMode string `json:"splitTunnelMode,omitempty"`
	// ExcludedApps are packages kept outside the VPN entirely, on Android. A
	// rule can never match them, which is different from an AppRule.
	ExcludedApps []string `json:"excludedApps,omitempty"`
	// IncludedApps are the only packages routed through the VPN when
	// SplitTunnelMode is "include". The app's own package is never legal here:
	// sending Vane's traffic into Vane's own tunnel is a loop, so the tunnel
	// builder drops it even if a config file names it.
	IncludedApps []string `json:"includedApps,omitempty"`
	// TUNStrictDNS makes mihomo run TUN with strict-route, which on Windows
	// stops queries to other adapters' resolvers from leaking around the
	// tunnel.
	TUNStrictDNS bool `json:"tunStrictDns"`
	// DevNetDisabled turns off one of the built-in "keep the machine's own network
	// direct" scenarios by id: "lan" or "tailscale". It is local because a machine's
	// network is a fact about that machine.
	DevNetDisabled []string `json:"devnetDisabled,omitempty"`
	// DevNetExtra are suffixes and CIDRs the user added by hand.
	DevNetExtra []string `json:"devnetExtra,omitempty"`
	// MCPToolPolicy overrides an MCP tool's default policy, keyed by tool name. It is
	// local because whether an agent may change this machine's proxy is this machine's
	// decision: a policy synced from a desktop to a phone would grant permissions nobody
	// asked for on the phone.
	MCPToolPolicy map[string]string `json:"mcpToolPolicy,omitempty"`
	// ThemeOverride is "light", "dark" or "system".
	ThemeOverride string `json:"themeOverride,omitempty"`
	// DefaultMixedPort is what a fresh install uses.
	DefaultMixedPort int `json:"-"`
}

// DefaultMixedPort is the port a fresh install listens on. It avoids 7890,
// 7897 and 7899 on purpose: those are what other clients on this machine use,
// and taking one would fail to bind or, worse, hijack their traffic.
const DefaultMixedPort = 17890

// Split tunnel modes. Exclude is the default because "everything through the
// tunnel except these" is the direction a user can reason about from an empty list.
const (
	SplitTunnelExclude = "exclude"
	SplitTunnelInclude = "include"
)

// NewLocal returns the local configuration a fresh install starts from.
func NewLocal() LocalConfig {
	return LocalConfig{
		MixedPort:       DefaultMixedPort,
		AllowLan:        false,
		TakeoverEnabled: false,
		TakeoverMethod:  TakeoverSystemProxy,
		SplitTunnelMode: SplitTunnelExclude,
		Mode:            EngineModeRule,
		TUNStrictDNS:    true,
		ThemeOverride:   "system",
	}
}

// Validate fixes what can be fixed and reports what cannot. A bad port falls
// back to the default rather than refusing to start: a proxy that will not run
// is worse than one on an unexpected port.
func (c *LocalConfig) Validate() error {
	if c.MixedPort <= 0 || c.MixedPort > 65535 {
		c.MixedPort = DefaultMixedPort
	}
	if c.TakeoverMethod != TakeoverSystemProxy && c.TakeoverMethod != TakeoverTUN {
		c.TakeoverMethod = TakeoverSystemProxy
	}
	if c.SplitTunnelMode != SplitTunnelInclude {
		c.SplitTunnelMode = SplitTunnelExclude
	}
	switch c.Mode {
	case EngineModeRule, EngineModeGlobal, EngineModeDirect:
	default:
		c.Mode = EngineModeRule
	}
	switch c.ThemeOverride {
	case "light", "dark", "system":
	default:
		c.ThemeOverride = "system"
	}
	for i := range c.AppRules {
		if c.AppRules[i].Process == "" {
			c.AppRules[i].Disabled = true
		}
	}
	return nil
}

// AppSplitPackages returns the package list the tunnel builder should apply for
// the current split-tunnel mode.
//
// The app's own package is removed here rather than in the tunnel builder, so every
// caller - including the Android service that reads local.json directly, before any
// core is up - gets the same answer. Routing Vane's own traffic back into Vane's
// tunnel is a loop the engine cannot detect: the tunnel's sockets would be created
// inside the interface they need to escape.
func (c LocalConfig) AppSplitPackages(selfPackage string) []string {
	source := c.ExcludedApps
	if c.SplitTunnelMode == SplitTunnelInclude {
		source = c.IncludedApps
	}
	out := make([]string, 0, len(source))
	for _, name := range source {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || (selfPackage != "" && strings.EqualFold(trimmed, selfPackage)) {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

// AppSplitInclude reports whether the list is an allow list.
func (c LocalConfig) AppSplitInclude() bool { return c.SplitTunnelMode == SplitTunnelInclude }

// LockEffective reports whether an exit lock can actually be honoured here.
//
// This is the boundary the UI must not overstate. Under a plain system proxy a
// program that ignores the proxy setting still connects directly, so a lock
// cannot keep a route's traffic from leaking. Only owning the network stack, in
// TUN or the Android VPN, makes the promise true.
func (c LocalConfig) LockEffective() bool {
	return c.TakeoverEnabled && c.TakeoverMethod == TakeoverTUN
}

// LockWarning explains a lock that cannot be honoured, or "" when it can.
func (c LocalConfig) LockWarning() string {
	if c.LockEffective() {
		return ""
	}
	if !c.TakeoverEnabled {
		return "出口锁定需要接管生效；当前未接管，锁定不会拦截任何流量。"
	}
	return "系统代理模式下无法阻止程序绕过代理直连；出口锁定只有在 TUN 或 Android VPN 模式下才完整生效。"
}
