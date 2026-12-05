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

// TailscalePrefs is the Android app's built-in Tailscale client.
//
// It is local by construction, and the reason is the same one that makes every other
// field here local: this is a *second* device on the user's tailnet, enrolled with its
// own node identity. A laptop that shares a config must not thereby enrol the phone,
// and a phone that is switched to a tailnet must not switch the desktop's official
// Tailscale client anywhere. local.json is the only file the sync layer does not read,
// so these three values never leave the device.
//
// The auth key is deliberately absent: it is a credential, so it lives sealed by the
// Android Keystore beside the state directory and never enters this file. What is here
// is the fact that one was stored, which is not a secret and is what the settings page
// shows.
type TailscalePrefs struct {
	// Enabled turns the built-in client on. Off means the config has no tailscale
	// outbound at all, which is the state every other platform stays in.
	Enabled bool `json:"enabled"`
	// Hostname is the node name this phone registers as, e.g. "xiao18-fold". It is
	// stable across restarts so the tailnet keeps one node rather than a new one per
	// launch.
	Hostname string `json:"hostname,omitempty"`
	// Suffix is the tailnet's MagicDNS suffix, e.g. "tail000000.ts.net". It is what
	// the status probe looks the node's own name up under.
	Suffix string `json:"suffix,omitempty"`
	// CredentialStored records that a sealed auth key exists. False is a real state:
	// the user turned the client on but has not enrolled yet.
	CredentialStored bool `json:"credentialStored,omitempty"`
}

// DefaultTailscaleHostname is the node name a fresh install registers as.
//
// It is not the device's os.Hostname: on Android that is "localhost", and every phone
// in the tailnet would then be the same node name.
const DefaultTailscaleHostname = "vane-phone"

// maxTailscaleHostname is the DNS label limit, which is also tailscale's.
const maxTailscaleHostname = 63

// Armed reports whether the built-in client is on and configured enough to compile.
func (p TailscalePrefs) Armed() bool { return p.Enabled && p.Hostname != "" }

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
	// Tailscale is the Android app's own tailnet client. It is never synced, and no
	// other platform reads it.
	Tailscale TailscalePrefs `json:"tailscale,omitempty"`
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
	c.Tailscale.Normalise()
	return nil
}

// Normalise fixes the two strings a person types, in place.
//
// It repairs rather than refuses for the same reason the port defaults: a settings page
// that will not save because a hostname has a capital letter is worse than one that saves
// "xiao18-fold" and shows it back. A suffix that is not a domain is dropped instead of
// repaired, because a wrong search domain silently sends every MagicDNS lookup to a
// resolver that has never heard of it.
func (p *TailscalePrefs) Normalise() {
	p.Hostname = NormaliseHostname(p.Hostname)
	p.Suffix = NormaliseSuffix(p.Suffix)
}

// NormaliseHostname turns what a person typed into a valid tailscale node name.
//
// Tailscale requires a DNS label: lowercase letters, digits and hyphens, not starting or
// ending with a hyphen, at most 63 characters. Everything outside that is replaced with a
// hyphen rather than rejected, and an empty result becomes the default name.
func NormaliseHostname(raw string) string {
	var b strings.Builder
	lastHyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastHyphen = false
		case r == '.' || r == '_' || r == ' ' || r == '-':
			if b.Len() > 0 && !lastHyphen {
				b.WriteByte('-')
				lastHyphen = true
			}
		}
		if b.Len() >= maxTailscaleHostname {
			break
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		return DefaultTailscaleHostname
	}
	return name
}

// NormaliseSuffix turns a pasted tailnet suffix into a bare domain.
//
// People paste "https://tail000000.ts.net/" or ".tail000000.ts.net" from the admin
// console. The contract the compiler relies on is a lowercase domain with no dots at
// either end, and anything that is not that shape is dropped: an empty suffix only costs
// the status probe, while a malformed one would be written into a DNS policy that then
// matches nothing.
func NormaliseSuffix(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.Index(value, "://"); i >= 0 {
		value = value[i+3:]
	}
	if i := strings.IndexAny(value, "/\\?#"); i >= 0 {
		value = value[:i]
	}
	value = strings.Trim(value, ".")
	if value == "" || !strings.Contains(value, ".") {
		return ""
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' {
			continue
		}
		return ""
	}
	if strings.Contains(value, "..") {
		return ""
	}
	return value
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
