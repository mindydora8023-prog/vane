package routes

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/devnet"
	"github.com/vane-proxy/vane/core/ruleset"
)

// Outbound names Vane writes for a route group. A proxied group gets a selector
// the user can point anywhere, plus the automatic group the selector falls back
// to. The prefix keeps Vane's names clear of a provider's nodes and of an
// imported config's own groups.
const outboundPrefix = "vane-"

// OutboundSelector is the outbound name a route group's rules send to.
func OutboundSelector(groupID string) string { return outboundPrefix + groupID }

// OutboundAuto is the automatic (url-test) group under a selector.
func OutboundAuto(groupID string) string { return outboundPrefix + groupID + "-auto" }

// OutboundFallback is the ordered-failover group under a selector.
func OutboundFallback(groupID string) string { return outboundPrefix + groupID + "-fallback" }

// ProviderNameFor is the name a provider or rule provider is known by in the
// config: the file's stem, so it matches the staged file's name.
func ProviderNameFor(file string) string { return strings.TrimSuffix(file, filepath.Ext(file)) }

// RuleSetProviderName is the name a Vane rule set is known by.
func RuleSetProviderName(id string) string { return "rs-" + id }

// androidNameservers is the resolver list for an Android TUN.
//
// "system" is not a host: it is mihomo's name for the resolvers the platform reported,
// pushed in through UpdateSystemDNS each time the phone changes network. The two literals
// beside it are the fallback for the window before the first network callback, and for a
// network that reports no resolvers at all - which is common on a captive-portal wifi.
var androidNameservers = []string{"system", "223.5.5.5", "119.29.29.29"}

// domesticDoH are the encrypted domestic resolvers Vane resolves through.
//
// Both are reachable from inside the country, so a query never depends on the tunnel
// that is being built. The proxy servers' own names go through the same two for the
// same reason: resolving them cannot need the proxy it is resolving for.
var domesticDoH = []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"}

// domesticBootstrap are the plain-IP resolvers that resolve the DoH hosts themselves.
//
// A DoH endpoint's own name is the one query that cannot be answered over DoH, so this
// list is the floor: pure IPs, no names, nothing to resolve recursively.
var domesticBootstrap = []string{"223.5.5.5", "119.29.29.29"}

// dohHosts pins the DoH endpoint names to their operators' own addresses.
//
// Without this the bootstrap resolver would have to answer for the DoH host, which is
// the recursion this config exists to avoid: a bootstrap that needs a name lookup is a
// bootstrap that can fail on the network the proxy is meant to fix.
var dohHosts = map[string][]string{
	"dns.alidns.com": {"223.5.5.5", "223.6.6.6"},
	"doh.pub":        {"1.12.12.12", "120.53.53.53"},
}

// tailscaleMagicDNS is the address of Tailscale's local resolver.
//
// 100.100.100.100 is MagicDNS itself, answered by the client on this machine. A *.ts.net
// name sent to a domestic DoH would come back NXDOMAIN: only the tailnet knows its own
// names, so those queries have to bypass every rule and go straight there.
const tailscaleMagicDNS = "100.100.100.100"

// tailscaleSuffix is the MagicDNS zone every tailnet uses.
//
// The bare zone rather than an actual suffix: a tailnet's suffix is per-user, and a
// policy keyed on "+.ts.net" covers every one of them without a live read.
const tailscaleSuffix = "+.ts.net"

// The built-in tailnet's names and addresses, as mihomo spells them.
const (
	// TailscaleOutbound is the proxy name the tailnet egress is compiled under.
	TailscaleOutbound = "vane-tailnet"
	// TailscaleZone is the domain every tailnet lives under. A rule on the bare zone
	// covers a node name, a Funnel name and a shared node without knowing which
	// suffix this user's tailnet has.
	TailscaleZone = "ts.net"
	// TailscaleCGNAT is the range Tailscale assigns node addresses from. It is also
	// the carrier-grade NAT range, which is why the LAN rules would otherwise claim
	// it.
	TailscaleCGNAT = "100.64.0.0/10"
	// TailscaleULA is the IPv6 range tailnet addresses come from.
	TailscaleULA = "fd7a:115c:a1e0::/48"
)

// TailscaleEgress is the Android app's own tailnet, as the compiler needs it.
//
// It exists only when the phone runs its own Tailscale client inside the engine. The
// desktop's official client is a different thing entirely and takes a different path:
// there, MagicDNS answers on 100.100.100.100 and the traffic goes DIRECT, which is what
// devnet and the DNS policy for a running tailnet already describe.
type TailscaleEgress struct {
	// Name is the proxy name in the compiled config. TailscaleOutbound unless a test
	// wants another.
	Name string
	// Hostname is the node name this phone registers as.
	Hostname string
	// Suffix is the tailnet's MagicDNS suffix, e.g. "tail000000.ts.net". Empty is
	// allowed: the zone rule still matches, only the status probe loses its name.
	Suffix string
	// AuthKey is the pre-auth key. It reaches the engine through this struct and
	// nowhere else: it is not logged, not returned by the API and not written to
	// shared.json.
	AuthKey string
	// StateDir is tsnet's persistent directory, absolute.
	StateDir string
}

// ProxyName returns the name the egress is compiled under, with the default filled in.
func (e *TailscaleEgress) ProxyName() string {
	if e == nil {
		return ""
	}
	if e.Name == "" {
		return TailscaleOutbound
	}
	return e.Name
}

// subscriptionExcludeFilter matches the information lines a subscription ships beside
// its nodes: remaining traffic, plan expiry, the provider's own website.
//
// It is deliberately narrow. Every pattern is a phrase an operator prints in a banner;
// nothing here matches a node's name pattern, because excluding a real node would be a
// silent loss of capacity. Only a subscription carries these lines - a pasted node or a
// local file is the user's own text, so the filter is never applied to those.
const subscriptionExcludeFilter = `剩[余餘]流量|流量剩[余餘]|已用流量|[总總]流量|套餐到期|到期[时時][间間]|[过過]期[时時][间間]|有效期|下次重置|重置剩[余餘]|流量重置|官[网網]|官方[网網]站|最新[网網]址|[备備]用[网網]址|[发發][布佈][页頁]|(?i:traffic|expire|remaining)\s*[:：]`

// autoTolerance is how much worse the current node may measure before a url-test group
// switches away from it, in milliseconds.
//
// Zero means "any improvement wins", which on a real network means the group flips
// between two nodes every test interval and every connection in flight rides a new one.
// 50ms is above measurement noise and below anything a user would feel.
const autoTolerance = 50

// CompileInput is everything needed to build a runtime config.
type CompileInput struct {
	// Shared is the synced configuration: providers, groups, rules, rule sets.
	Shared config.SharedConfig
	// Local is this device's configuration: port, mode, per-app rules.
	Local config.LocalConfig
	// AssetsDir holds the shipped rule data: geosite-*.mrs, geoip-*.mrs and
	// geoip.metadb.
	AssetsDir string
	// AssetsOverrideDir holds rule data refreshed online. A file there wins over the
	// bundled copy in AssetsDir; a missing one falls back to it.
	AssetsOverrideDir string
	// RuleSetsDir holds the rule sets Vane fetched itself. They are copied into
	// the work directory so the engine reads only files it owns.
	RuleSetsDir string
	// ProvidersDir holds the downloaded provider files: one YAML or base64 link
	// list per provider, named by ProviderSpec.FileName. They are copied into the
	// work directory because mihomo resolves a provider's path relative to its own
	// directory.
	ProvidersDir string
	// WorkDir is the engine's directory. Rule and provider files are staged into
	// it, so mihomo's path check accepts them and a missing asset is noticed
	// here rather than at engine start.
	WorkDir string
	// ControllerAddr and ControllerSecret are Vane's, not the config's.
	ControllerAddr   string
	ControllerSecret string
	// PinnedNode maps a route group id to the node the user picked by hand.
	PinnedNode map[string]string
	// ProviderNodes maps a provider id to the node names it currently holds, so
	// a fallback group can order them. It may be empty before the engine runs.
	ProviderNodes map[string][]string
	// DevNet is the machine's own network: the LAN and any overlay, as direct
	// rules and TUN exclusions. It is empty when the machine has none, which is a
	// normal state rather than an error.
	DevNet devnet.Overlay
	// TUNFileDescriptor is an already-open TUN descriptor owned by the caller, as on
	// Android where the VpnService does not give the engine a device name.
	//
	// It is not a preference and it is not a fallback: when it is set, the compiler
	// writes a TUN block the engine can only run on a device whose descriptor it was
	// handed, with auto-route and strict-route off because Android owns the routing
	// table and would reject both. Zero keeps the Windows path unchanged.
	TUNFileDescriptor int
	// Platform names the platform this config is for: "windows" or "android".
	//
	// It matters because the two have opposite power budgets. A desktop may probe a
	// connection every 15 seconds to keep a NAT from forgetting it; a phone doing that
	// wakes the radio on a schedule for no reason the battery can afford. Empty means
	// desktop, which is what every caller but the Android bridge wants.
	Platform string
	// Tailscale is the phone's own tailnet, when it runs one inside the engine.
	//
	// Nil on every platform that does not, and always nil on a desktop: the desktop
	// talks to the official client, whose MagicDNS arrives on 100.100.100.100 through
	// the machine's own routing rather than through an outbound here.
	Tailscale *TailscaleEgress
	// ProbePorts holds dedicated loopback HTTP listener ports for isolated per-node
	// exit verification without interfering with user traffic.
	ProbePorts []int
}

// GroupPlan is what the compiler did for one route group, for the UI to show.
type GroupPlan struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Action    config.Action `json:"action"`
	Outbound  string        `json:"outbound"`
	RuleCount int           `json:"ruleCount"`
	// Locked is what the user asked for; LockEffective is what can be kept.
	Locked        bool `json:"locked"`
	LockEffective bool `json:"lockEffective"`
}

// CompileResult is the compiled config and what to tell the user about it.
type CompileResult struct {
	ConfigYAML   []byte
	RuleCount    int
	StagedAssets []string
	// Warnings are things the user should see: a missing asset, a service that
	// does not exist, an imported config that could not be read.
	Warnings []string
	// Groups is what happened to each route group, in priority order.
	Groups []GroupPlan
	// LockEffective is true when every lock in force can actually be kept.
	LockEffective bool
	// LockWarning explains a lock that cannot be honoured, or "".
	LockWarning string
	// ImportedRouting names the provider whose routing is in use, or "".
	ImportedRouting string
}

// --- YAML shapes -----------------------------------------------------------

type outbound struct {
	Name                string   `yaml:"name"`
	Type                string   `yaml:"type"`
	Proxies             []string `yaml:"proxies,omitempty"`
	Use                 []string `yaml:"use,omitempty"`
	URL                 string   `yaml:"url,omitempty"`
	Interval            int      `yaml:"interval,omitempty"`
	Lazy                *bool    `yaml:"lazy,omitempty"`
	Filter              string   `yaml:"filter,omitempty"`
	// ExcludeFilter is the group-level 排除 list: nodes it matches are dropped.
	ExcludeFilter       string   `yaml:"exclude-filter,omitempty"`
	IncludeAll          bool     `yaml:"include-all,omitempty"`
	IncludeAllProxies   bool     `yaml:"include-all-proxies,omitempty"`
	IncludeAllProviders bool     `yaml:"include-all-providers,omitempty"`
	Strategy            string   `yaml:"strategy,omitempty"`
	DisableUDP          bool     `yaml:"disable-udp,omitempty"`
	ExpectedStatus      string   `yaml:"expected-status,omitempty"`
	// EmptyFallback keeps a group of zero nodes from being an error. DIRECT is
	// honest when nothing is locked; REJECT when the user asked for a lock.
	EmptyFallback string `yaml:"empty-fallback,omitempty"`
	// Tolerance is how much worse the current node may measure before a url-test group
	// switches away from it, in milliseconds. It is written on url-test groups only:
	// a selector does not measure anything, and a fallback group's order is the user's.
	Tolerance int `yaml:"tolerance,omitempty"`
}

type dnsConfig struct {
	Enable        bool     `yaml:"enable"`
	IPv6          bool     `yaml:"ipv6"`
	EnhancedMode  string   `yaml:"enhanced-mode"`
	FakeIPRange   string   `yaml:"fake-ip-range,omitempty"`
	DefaultServer []string `yaml:"default-nameserver,omitempty"`
	Nameserver    []string `yaml:"nameserver,omitempty"`
	// UseHosts and UseSystemHosts let the hosts table below answer the DoH endpoints'
	// own names, which is what keeps bootstrap from becoming a recursive lookup.
	UseHosts       bool `yaml:"use-hosts,omitempty"`
	UseSystemHosts bool `yaml:"use-system-hosts,omitempty"`
	// NameServerPolicy sends a name straight to a chosen resolver regardless of rules.
	// MagicDNS needs it: a tailnet's names are answered only by the tailnet's own
	// resolver, and a domestic DoH would answer NXDOMAIN for all of them.
	NameServerPolicy map[string][]string `yaml:"nameserver-policy,omitempty"`
	// FakeIPFilter keeps local names out of the fake-IP pool. A printer's name that
	// resolved to 198.18.x.x would be unreachable, and it is the most common way a
	// proxy breaks a home network.
	FakeIPFilter []string `yaml:"fake-ip-filter,omitempty"`
	// RespectRules makes a query follow the rules, so a name that a rule sends DIRECT
	// is resolved by the system's own resolver rather than through a remote one.
	RespectRules bool `yaml:"respect-rules,omitempty"`
	// ProxyServerNameserver resolves the proxy servers' own names. mihomo refuses
	// respect-rules without it: a rule-based query must not need the tunnel that is
	// not up yet to find the node that would bring it up.
	ProxyServerNameserver []string `yaml:"proxy-server-nameserver,omitempty"`
}

// snifferProtocolConfig is the port list one protocol is sniffed on.
type snifferProtocolConfig struct {
	Ports []string `yaml:"ports,omitempty"`
}

// snifferConfig recovers the real hostname of a connection that arrived as an address.
//
// Without it a rule that matches on a domain never fires for a client that resolved the
// name itself, which is the normal case behind a system proxy: the browser looks up the
// name, then asks the proxy for the address.
type snifferConfig struct {
	Enable          bool `yaml:"enable"`
	ForceDnsMapping bool `yaml:"force-dns-mapping"`
	ParsePureIP     bool `yaml:"parse-pure-ip"`
	// OverrideDest stays off. Rewriting the destination to the sniffed name would send a
	// request to whatever a middlebox put in the SNI, and it is what makes sniffing
	// break a connection that was working.
	OverrideDest   bool                             `yaml:"override-destination"`
	SkipDomain     []string                         `yaml:"skip-domain,omitempty"`
	SkipDstAddress []string                         `yaml:"skip-dst-address,omitempty"`
	Sniff          map[string]snifferProtocolConfig `yaml:"sniff,omitempty"`
}

type tunConfig struct {
	Enable              bool     `yaml:"enable"`
	Stack               string   `yaml:"stack"`
	AutoRoute           bool     `yaml:"auto-route"`
	AutoDetectInterface bool     `yaml:"auto-detect-interface"`
	StrictRoute         bool     `yaml:"strict-route,omitempty"`
	DNSHijack           []string `yaml:"dns-hijack,omitempty"`
	// FileDescriptor is an already-open TUN device, used on Android where the
	// VpnService owns the interface and the engine only reads and writes it.
	FileDescriptor int      `yaml:"file-descriptor,omitempty"`
	MTU            uint32   `yaml:"mtu,omitempty"`
	Inet4Address   []string `yaml:"inet4-address,omitempty"`
	Inet6Address   []string `yaml:"inet6-address,omitempty"`
	// RouteExcludeAddress keeps the TUN device away from the machine's own network.
	// Without it, the LAN and a tailnet are routed into the tunnel: the printer stops
	// answering and the SSH session through the tailnet drops.
	RouteExcludeAddress []string `yaml:"route-exclude-address,omitempty"`
}

type profile struct {
	StoreSelected bool `yaml:"store-selected"`
	StoreFakeIP   bool `yaml:"store-fake-ip"`
}

type runtimeConfig struct {
	MixedPort int    `yaml:"mixed-port"`
	AllowLan  bool   `yaml:"allow-lan"`
	Mode      string `yaml:"mode"`
	LogLevel  string `yaml:"log-level"`
	IPv6      bool   `yaml:"ipv6"`
	// Offline by construction: rule providers are files and the country database
	// beside the app is the one used, so nothing fetches at startup.
	GeodataMode     bool   `yaml:"geodata-mode"`
	GeoAutoUpdate   bool   `yaml:"geo-auto-update"`
	FindProcessMode string `yaml:"find-process-mode"`
	UnifiedDelay    bool   `yaml:"unified-delay"`
	TCPConcurrent   bool   `yaml:"tcp-concurrent"`
	// Keep-alive is written explicitly for both platforms rather than left to mihomo's
	// default. A desktop wants a probe inside a NAT's idle window; a phone wants the
	// radio asleep, so the interval is disabled there instead of being tuned.
	KeepAliveIdle     int  `yaml:"keep-alive-idle,omitempty"`
	KeepAliveInterval int  `yaml:"keep-alive-interval,omitempty"`
	DisableKeepAlive  bool `yaml:"disable-keep-alive"`
	// Hosts answers for the DoH endpoints' own names, so bootstrap never recurses.
	Hosts           map[string][]string `yaml:"hosts,omitempty"`
	Sniffer         *snifferConfig      `yaml:"sniffer,omitempty"`
	ExternalControl string              `yaml:"external-controller"`
	Secret          string              `yaml:"secret"`
	Profile         profile             `yaml:"profile"`
	DNS             dnsConfig           `yaml:"dns"`
	TUN             *tunConfig          `yaml:"tun,omitempty"`

	Proxies     []map[string]any `yaml:"proxies,omitempty"`
	ProxyGroups []outbound       `yaml:"proxy-groups"`
	Rules       []string         `yaml:"rules"`
	Listeners   []map[string]any `yaml:"listeners,omitempty"`
	// Provider blocks are maps rather than typed structs because Vane's own
	// entries and an imported config's entries share them: an imported config may
	// use fields Vane does not model, and rewriting it into Vane's types would
	// silently drop them.
	RuleProviders  map[string]any   `yaml:"rule-providers,omitempty"`
	ProxyProviders map[string]any   `yaml:"proxy-providers,omitempty"`
	SubRules       []map[string]any `yaml:"sub-rules,omitempty"`
}

// --- Compile ---------------------------------------------------------------

// Compile builds the runtime configuration.
func Compile(in CompileInput) (*CompileResult, error) {
	shared := in.Shared
	if err := shared.Validate(); err != nil {
		return nil, err
	}
	local := in.Local
	if err := local.Validate(); err != nil {
		return nil, err
	}
	if in.WorkDir == "" {
		return nil, fmt.Errorf("routes: no work directory")
	}

	res := &CompileResult{
		LockEffective: local.LockEffective(),
		LockWarning:   local.LockWarning(),
	}

	// The Android shape is decided once, here: the platform string covers a compile that has
	// no device open yet, and a descriptor covers a caller that supplied the device but no
	// platform name. Either one means "this config runs on a phone".
	isAndroid := in.Platform == "android" || in.TUNFileDescriptor > 0

	cfg := runtimeConfig{
		MixedPort:       local.MixedPort,
		AllowLan:        local.AllowLan,
		Mode:            string(local.Mode),
		LogLevel:        logLevel(shared.General.LogLevel),
		IPv6:            false,
		GeodataMode:     false,
		GeoAutoUpdate:   false,
		FindProcessMode: "always",
		UnifiedDelay:    true,
		// Concurrent dialling races the resolved addresses, which turns one unreachable
		// family into a fast fallback instead of a full timeout before the working one.
		TCPConcurrent:   true,
		Hosts:           dohHosts,
		ExternalControl: in.ControllerAddr,
		Secret:          in.ControllerSecret,
		Profile:         profile{StoreSelected: true, StoreFakeIP: true},
		DNS: dnsConfig{
			Enable:         true,
			IPv6:           false,
			EnhancedMode:   "fake-ip",
			FakeIPRange:    "198.18.0.1/16",
			DefaultServer:  domesticBootstrap,
			Nameserver:     domesticDoH,
			UseHosts:       true,
			UseSystemHosts: true,
			// No fallback list, on purpose. A fallback exists to ask a foreign resolver
			// when the domestic answer looks local, and on a machine that needs a proxy
			// those resolvers are exactly the ones that cannot be reached: the query
			// waits out a five-second timeout and the log says only "dns resolve
			// failed". The domestic DoH beside it is reachable without the tunnel, which
			// is the property that matters.
			//
			// A proxy server's own name has to resolve before anything can be proxied
			// through it, and that lookup cannot use the rules: they would send it to the
			// tunnel that is not up yet. Domestic DoH over pure IPs needs no bootstrap at
			// all, so it is the one list used here for every mode.
			ProxyServerNameserver: domesticDoH,
		},
		ProxyGroups: []outbound{},
		Rules:       []string{},
	}

	// Keep-alive is the one setting where the two platforms want opposite things.
	//
	// A desktop sits behind a NAT that forgets an idle mapping, and a probe every 15
	// seconds keeps a long-lived connection alive through it. A phone is on a radio, and
	// the same probe wakes it on a schedule for no traffic at all: there the interval is
	// disabled rather than tuned, and mihomo already forces that on Android.
	if isAndroid {
		cfg.DisableKeepAlive = true
	} else {
		cfg.KeepAliveIdle = 15
		cfg.KeepAliveInterval = 15
	}

	// A MagicDNS policy is only correct while a tailnet is answering on 100.100.100.100.
	// With no tailnet that address answers nothing, and a public Funnel name under *.ts.net
	// would hang instead of resolving; on a phone the policy is not this machine's business
	// at all. So it is written only for a desktop with a tailnet actually up.
	if !isAndroid && in.DevNet.TailscaleRunning {
		cfg.DNS.NameServerPolicy = map[string][]string{
			tailscaleSuffix: {tailscaleMagicDNS},
		}
	}

	// The phone's own tailnet is the third case: the tailnet is not a machine on this
	// device, it is an outbound inside the engine, so its resolver is the outbound's own
	// and the policy has to name it. `tailscale://<proxy>` is mihomo's spelling for "ask
	// this outbound's tsnet for an answer", which is what MagicDNS is.
	tailnet := tailnetFor(in, isAndroid)
	if tailnet != nil {
		if cfg.DNS.NameServerPolicy == nil {
			cfg.DNS.NameServerPolicy = map[string][]string{}
		}
		cfg.DNS.NameServerPolicy[tailscaleSuffix] = []string{"tailscale://" + tailnet.ProxyName()}

		// The egress itself. udp is on because a tailnet carries DNS and QUIC over it;
		// accept-routes and exit-node are off, because this phone is a node and not a
		// subnet router, and taking the tailnet's default route would send the public
		// internet through it - the opposite of what this switch is for.
		tsProxy := map[string]any{
			"name":      tailnet.ProxyName(),
			"type":      "tailscale",
			"hostname":  tailnet.Hostname,
			"state-dir": tailnet.StateDir,
			"udp":       true,
		}
		// Only pass auth-key before the node has persisted its tsnet state; passing it
		// on subsequent reloads makes tsnet log "Authkey is set; Ignoring authkey" every time.
		if !hasTailscaleState(tailnet.StateDir) {
			tsProxy["auth-key"] = tailnet.AuthKey
		}
		cfg.Proxies = append(cfg.Proxies, tsProxy)
	}


	cfg.Sniffer = buildSniffer(in.DevNet)
	// A TUN block on a machine that cannot provide a device makes the whole
	// config fail to load, so it is written only when TUN is actually in use.
	//
	// Two shapes, and they are not interchangeable. A descriptor is a device the
	// caller already opened: Android's VpnService owns the interface, its routing table
	// and its DNS, so the engine must not try to do any of that. A name is the Windows
	// case, where the engine creates the device itself.
	switch {
	case in.TUNFileDescriptor > 0:
		// Android. auto-route and strict-route are both off because the phone's
		// routing table belongs to the system, not to mihomo: asking for either makes
		// sing-tun attempt privileged netlink work that fails, and the whole config is
		// refused. auto-detect-interface is off for the same reason - the outbound
		// sockets are bound to the underlying network by the service, through the
		// socket hook, not by the engine guessing an interface name.
		//
		// "system" in the nameservers is the phone's own resolvers, which the service
		// pushes in through the engine's UpdateSystemDNS hook as the network changes.
		// Without it, a phone on a carrier-only DNS would have no resolver at all.
		cfg.TUN = &tunConfig{
			Enable:              true,
			Stack:               "gvisor",
			AutoRoute:           false,
			AutoDetectInterface: false,
			StrictRoute:         false,
			FileDescriptor:      in.TUNFileDescriptor,
			MTU:                 9000,
			Inet4Address:        []string{"172.19.0.1/30"},
			Inet6Address:        []string{"fdfe:dcba:9876::1/126"},
			// Both transports, for the same reason as on Windows: a resolver reached
			// over TCP would otherwise answer from the phone's own network.
			DNSHijack: []string{"any:53", "tcp://any:53"},
		}
		cfg.DNS.RespectRules = true
		cfg.DNS.DefaultServer = androidNameservers
		cfg.DNS.ProxyServerNameserver = androidNameservers

	case local.TakeoverEnabled && local.TakeoverMethod == config.TakeoverTUN:
		// A locked group under TUN is the one case where the lock can actually be kept,
		// so strict-route is forced on: it is what makes the promise true rather than
		// nominal, and a lock without it leaks exactly as a system proxy does.
		strict := local.TUNStrictDNS || anyGroupLocked(shared)

		cfg.TUN = &tunConfig{
			Enable:              true,
			Stack:               "mixed",
			AutoRoute:           true,
			AutoDetectInterface: true,
			StrictRoute:         strict,
			// Both transports are hijacked: a resolver that is reached over TCP would
			// otherwise answer from the machine's own network, which is the leak
			// strict-route is meant to close.
			DNSHijack:           []string{"any:53", "tcp://any:53"},
			RouteExcludeAddress: in.DevNet.TunExclude,
		}
		// A query for a name a rule sends DIRECT should be answered by the system's
		// resolver, not a remote one: the LAN's own DNS is the only one that knows its
		// names.
		cfg.DNS.RespectRules = true
		// mihomo rejects respect-rules without a resolver for the proxy servers' own
		// names, and the reason is sound: that name has to resolve before any rule can
		// send traffic to it. The base config's domestic DoH is left in place - it is
		// reachable without the tunnel, which is what a rule-based query cannot promise.
	}
	if len(in.DevNet.FakeIPFilter) > 0 || tailnet != nil {
		// The overlay's own entries, plus the tailnet zone: a MagicDNS name that was
		// assigned a fake address would be unreachable for as long as the fake answer was
		// cached, and that outlives a Vane restart. The zone is added only while a tailnet
		// is up, for the same reason the policy above is: with no tailnet, *.ts.net names
		// are ordinary public names and must resolve like any other.
		var filters []string
		if len(in.DevNet.FakeIPFilter) > 0 {
			if isAndroid || !in.DevNet.TailscaleRunning {
				filters = uniqueStrings(in.DevNet.FakeIPFilter)
			} else {
				filters = fakeIPFilterFor(in.DevNet.FakeIPFilter)
			}
		}
		if tailnet != nil {
			filters = uniqueStrings(append(filters, tailscaleSuffix))
		}
		cfg.DNS.FakeIPFilter = filters
	}

	// A provider's own routing replaces Vane's, and only one can be in use. If it
	// cannot be read, fall through to Vane's routing with a warning rather than
	// hand the engine a config with no rules.
	importedOK := false
	if shared.ImportedRoutingProviderID != "" {
		if warn := applyImportedRouting(in, &cfg); warn != "" {
			res.Warnings = append(res.Warnings, warn)
		} else {
			importedOK = true
			res.ImportedRouting = shared.ImportedRoutingProviderID
			res.Warnings = append(res.Warnings,
				"正在使用该订阅自带的路由：Vane 的路由组和规则已暂停。")
		}
	}

	// Rule data is staged before building Vane's routing so ruleLinesFor only emits
	// RULE-SET entries whose providers actually exist on disk (preventing mihomo from
	// rejecting a config after a partial sync hydration).
	rp, staged, err := stageRuleProviders(in, !importedOK)
	if err != nil {
		return nil, err
	}
	res.StagedAssets = staged
	if len(rp) > 0 && cfg.RuleProviders == nil {
		cfg.RuleProviders = rp
	}

	if importedOK {
		// An imported routing replaces Vane's rules, but not the switch the user flipped
		// on this phone: a tailnet the app enrolled into and then silently stopped
		// routing to would be a switch that lies. The three rules go in front, where the
		// imported rules cannot shadow them.
		if lines := tailnetRulesFor(tailnet); len(lines) > 0 {
			head := make([]string, 0, len(lines))
			for _, line := range lines {
				head = append(head, line.String())
			}
			cfg.Rules = append(head, cfg.Rules...)
		}
		res.RuleCount = len(cfg.Rules)
		appendProbeListeners(&cfg, in.ProbePorts, mapKeysSorted(cfg.ProxyProviders), importedProxyNames(cfg.Proxies))
	} else {
		if err := buildVaneRouting(in, &cfg, res, tailnetRulesFor(tailnet), rp); err != nil {
			return nil, err
		}
	}

	// On Android TUN, port 53 is already intercepted by dns-hijack before rules run.
	// Any remaining traffic targeting the virtual TUN DNS addresses (notably Android
	// Private DNS / DoT probes on TCP 853 to fdfe:dcba:9876::2) would otherwise match
	// geoip-private -> DIRECT and fail with "dns resolve failed: ip version error" when
	// IPv6 is disabled. Rejecting those probes immediately lets Android fall back cleanly.
	if in.TUNFileDescriptor > 0 {
		tunDNSReject := []string{
			"IP-CIDR,172.19.0.2/32,REJECT,no-resolve",
			"IP-CIDR6,fdfe:dcba:9876::2/128,REJECT,no-resolve",
		}
		cfg.Rules = append(tunDNSReject, cfg.Rules...)
		res.RuleCount = len(cfg.Rules)
	}

	body, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("routes: encode config: %w", err)
	}
	header := "# Generated by Vane. Edits are overwritten; change the app's settings instead.\n"
	res.ConfigYAML = append([]byte(header), body...)
	return res, nil
}

// ruleLinesFor builds the rule lines in group order, with the machine's own network and
// the per-app rules first.
//
// The compiler and the address test both go through it, so what "test an address" walks
// is exactly the order the engine was given.
func ruleLinesFor(shared config.SharedConfig, local config.LocalConfig, devnetRules []devnet.Rule, tailnetRules []ruleLine, stagedRuleProviders map[string]any) (lines []ruleLine, counts map[string]int, warnings []string) {
	counts = map[string]int{}
	for _, g := range shared.RouteGroups {
		counts[g.ID] = 0
	}

	for _, g := range shared.RouteGroups {
		target := outboundFor(g)

		for _, raw := range g.Rules {
			if raw.Disabled {
				continue
			}
			r := normalizeRule(raw)
			if r.Type == "" {
				warnings = append(warnings,
					fmt.Sprintf("%s：规则「%s」无法识别，已跳过。", g.Name, raw.Text))
				continue
			}
			ruleTarget := target
			if g.Action == config.ActionReject && r.Drop {
				ruleTarget = "REJECT-DROP"
			}
			lines = append(lines, ruleLine{
				Type: r.Type, Value: r.Value, Target: ruleTarget,
				NoResolve: !r.Resolve, Source: "user",
			})
			counts[g.ID]++
		}

		for _, ref := range g.Services {
			svc, ok := ServiceByID(string(ref))
			if !ok {
				warnings = append(warnings,
					fmt.Sprintf("%s：没有名为 %q 的内置规则集，已跳过。", g.Name, ref))
				continue
			}
			for _, asset := range svc.Assets {
				lines = append(lines, ruleLine{
					Type: "RULE-SET", Value: ProviderNameFor(asset.File), Target: target,
					NoResolve: true, Source: svc.Name,
				})
				counts[g.ID]++
			}
		}

		for _, rs := range shared.RuleSets {
			if rs.GroupID != g.ID || !rs.Enabled || rs.FileName == "" {
				continue
			}
			providerName := RuleSetProviderName(rs.ID)
			if stagedRuleProviders != nil {
				if _, ok := stagedRuleProviders[providerName]; !ok {
					warnings = append(warnings,
						fmt.Sprintf("%s：外部规则集「%s」尚未下载到本地，已暂时跳过。", g.Name, rs.Name))
					continue
				}
			}
			lines = append(lines, ruleLine{
				Type: "RULE-SET", Value: providerName, Target: target,
				NoResolve: true, Source: rs.Name,
			})
			counts[g.ID]++
		}
	}

	// Per-app rules are local and go before everything else, so an app the user
	// singled out goes where they said.
	var head []ruleLine
	for _, ar := range local.AppRules {
		if ar.Disabled || ar.Process == "" {
			continue
		}
		g, ok := shared.GroupByID(ar.GroupID)
		if !ok {
			warnings = append(warnings,
				fmt.Sprintf("按应用分流：找不到路由组 %q，已跳过 %s。", ar.GroupID, ar.Process))
			continue
		}
		head = append(head, ruleLine{
			Type: "PROCESS-NAME", Value: ar.Process, Target: outboundFor(g),
			Source: "app",
		})
	}

	// The tailnet goes between the per-app rules and the machine's own network.
	//
	// The order is the whole point. 100.64.0.0/10 is both Tailscale's range and the
	// carrier-grade NAT range, so the LAN rules claim it too; with the tailnet rules
	// first, a tailnet address reaches the tailnet and everything else in that range
	// still goes direct. A per-app rule stays in front of both, because a user who
	// singled out one program meant it.
	head = append(head, tailnetRules...)

	// The machine's own network goes after the per-app rules and before every scene
	// group: a user who singled out a program meant it, and a printer that is sent to a
	// node is a printer that is gone. These rules are already written as
	// "TYPE,value,DIRECT" or "...DIRECT,no-resolve", so they are parsed back into the
	// same shape the rest of this function builds.
	for _, devnetRule := range devnetRules {
		if len(tailnetRules) > 0 && claimsTailscaleRange(devnetRule.Text) {
			// The tailnet owns this range on this device now, and a DIRECT rule under the
			// tailnet rules could never be reached anyway. Dropping it keeps the compiled
			// config honest about what it decided.
			continue
		}
		line, ok := parseDevNetRule(devnetRule.Text)
		if !ok {
			warnings = append(warnings,
				fmt.Sprintf("本机网络：规则「%s」无法识别，已跳过。", devnetRule.Text))
			continue
		}
		head = append(head, line)
	}
	return append(head, lines...), counts, warnings
}

// claimsTailscaleRange reports whether a devnet rule is about an address range the
// phone's own tailnet has taken over.
func claimsTailscaleRange(text string) bool {
	parts := strings.Split(text, ",")
	if len(parts) < 2 {
		return false
	}
	value := strings.TrimSpace(parts[1])
	return strings.EqualFold(value, TailscaleCGNAT) || strings.EqualFold(value, TailscaleULA)
}

// tailnetRulesFor is the block that sends the tailnet to its own outbound.
//
// Three rules, in this order: the zone, because a name is what a person types; then the
// addresses, because a MagicDNS answer is what the engine dials. no-resolve on both
// address rules, because matching an address must never cost a lookup.
func tailnetRulesFor(e *TailscaleEgress) []ruleLine {
	if e == nil {
		return nil
	}
	name := e.ProxyName()
	return []ruleLine{
		{Type: "DOMAIN-SUFFIX", Value: TailscaleZone, Target: name, Source: "tailnet"},
		{Type: "IP-CIDR", Value: TailscaleCGNAT, Target: name, NoResolve: true, Source: "tailnet"},
		{Type: "IP-CIDR6", Value: TailscaleULA, Target: name, NoResolve: true, Source: "tailnet"},
	}
}

// tailnetFor decides whether the compiled config carries the phone's own tailnet.
//
// Three conditions, and missing any of them produces a config that cannot start: the
// platform has to be Android (a desktop's tailnet is the official client's), the user has
// to have turned it on, and there has to be both a key and a hostname. A missing key is
// reported as "no tailnet" rather than as an error, because the settings page is how a
// user fixes it and a config that failed to build would take the whole proxy down with it.
func tailnetFor(in CompileInput, isAndroid bool) *TailscaleEgress {
	e := in.Tailscale
	if !isAndroid || e == nil || strings.TrimSpace(e.AuthKey) == "" || strings.TrimSpace(e.Hostname) == "" {
		return nil
	}
	out := *e
	out.Name = e.ProxyName()
	return &out
}

// parseDevNetRule splits a devnet rule line into the shape the compiler writes.
//
// The devnet package produces complete lines because it also hands them to the UI; this
// is the one place that has to understand both representations.
func parseDevNetRule(text string) (ruleLine, bool) {
	parts := strings.Split(text, ",")
	if len(parts) < 2 {
		return ruleLine{}, false
	}
	line := ruleLine{Type: strings.TrimSpace(parts[0]), Value: strings.TrimSpace(parts[1]), Target: "DIRECT", Source: "devnet"}
	for _, option := range parts[2:] {
		if strings.EqualFold(strings.TrimSpace(option), "no-resolve") {
			line.NoResolve = true
		}
	}
	if line.Type == "" || line.Value == "" {
		return ruleLine{}, false
	}
	return line, true
}

// ExplainHost answers where a host would go, using the same rule order the
// compiler produces. The UI's "test an address" calls this, so it cannot drift
// from what the engine actually does.
func ExplainHost(shared config.SharedConfig, local config.LocalConfig, host string) TestResult {
	return ExplainHostWith(shared, local, nil, host)
}

// ExplainHostWith is ExplainHost for a device that carries the phone's own tailnet.
//
// The tailnet rules are the only ones the tester takes from outside the config's own
// groups, and they take them for the same reason the compiler writes them: on a phone,
// an address in 100.64.0.0/10 goes to the tailnet, and an explanation that said otherwise
// would send the user looking for a node problem that does not exist.
func ExplainHostWith(shared config.SharedConfig, local config.LocalConfig, tailnet *TailscaleEgress, host string) TestResult {
	lines, _, _ := ruleLinesFor(shared, local, nil, tailnetRulesFor(tailnet), nil)
	groups := map[string]config.RouteGroupSpec{}
	for _, g := range shared.RouteGroups {
		groups[OutboundSelector(g.ID)] = g
	}
	return Test(lines, groups, host)
}

// ExplainHostFull evaluates the full rule order including DevNet, Android Tailnet,
// local custom rule sets, and the catch-all default route group.
func ExplainHostFull(shared config.SharedConfig, local config.LocalConfig, devnetRules []devnet.Rule, tailnet *TailscaleEgress, ruleSetsDir, host string) TestResult {
	lines, _, _ := ruleLinesFor(shared, local, devnetRules, tailnetRulesFor(tailnet), nil)
	groups := map[string]config.RouteGroupSpec{}
	var defGroup *config.RouteGroupSpec
	for i := range shared.RouteGroups {
		g := shared.RouteGroups[i]
		groups[OutboundSelector(g.ID)] = g
		if g.ID == config.GroupDefault {
			gc := g
			defGroup = &gc
		}
	}

	rsByProvider := map[string]config.RuleSetSpec{}
	for _, rs := range shared.RuleSets {
		if rs.Enabled && rs.FileName != "" {
			rsByProvider[RuleSetProviderName(rs.ID)] = rs
		}
	}
	var matchRS RuleSetMatcher
	if ruleSetsDir != "" && len(rsByProvider) > 0 {
		matchRS = func(providerName, h string) (bool, string, bool) {
			rs, ok := rsByProvider[providerName]
			if !ok {
				return false, "", false
			}
			rsLines, err := ruleset.Load(ruleSetsDir, rs.FileName)
			if err != nil {
				return false, "", false
			}
			hit, by := ruleset.Matches(rsLines, h)
			return hit, by, true
		}
	}
	return testWithMatcher(lines, groups, host, matchRS, defGroup)
}

// buildVaneRouting writes Vane's own outbounds and rules, in group order.
func buildVaneRouting(in CompileInput, cfg *runtimeConfig, res *CompileResult, tailnetRules []ruleLine, stagedRuleProviders map[string]any) error {
	shared := in.Shared

	// Providers first: their node names are needed to order a fallback group.
	providers, providerNames, err := enabledProviders(in)
	if err != nil {
		return err
	}
	if len(providers) > 0 {
		cfg.ProxyProviders = providers
	}

	lines, counts, warnings := ruleLinesFor(shared, in.Local, in.DevNet.Rules, tailnetRules, stagedRuleProviders)
	res.Warnings = append(res.Warnings, warnings...)

	cfg.ProxyGroups = nil
	for _, g := range shared.RouteGroups {
		outs, warns := outboundsFor(g, in, providerNames)
		res.Warnings = append(res.Warnings, warns...)
		cfg.ProxyGroups = append(cfg.ProxyGroups, outs...)
		res.Groups = append(res.Groups, GroupPlan{
			ID: g.ID, Name: g.Name, Action: g.Action, Outbound: outboundFor(g),
			RuleCount: counts[g.ID],
			Locked:    g.Locked,
			// A lock written on a group is only kept when the device owns the
			// network stack; that is the boundary the UI must not overstate.
			LockEffective: g.Locked && res.LockEffective,
		})
	}

	var rules []string
	for _, line := range lines {
		rules = append(rules, line.String())
	}

	// The catch-all is always last and always the default group. Writing it here
	// rather than as a rule means it cannot be shadowed or removed.
	def, ok := shared.GroupByID(config.GroupDefault)
	if !ok {
		return fmt.Errorf("routes: the config has no default group")
	}
	cfg.Rules = append(rules, "MATCH,"+outboundFor(def))
	res.RuleCount = len(cfg.Rules)

	appendProbeListeners(cfg, in.ProbePorts, providerNames, nil)
	return nil
}

// anyGroupLocked reports whether any group asked for an exit lock.
//
// It is the condition that forces strict-route on: a lock that cannot be kept is worse
// than no lock, because it is a promise the UI would show as kept.
func anyGroupLocked(shared config.SharedConfig) bool {
	for _, group := range shared.RouteGroups {
		if group.Locked {
			return true
		}
	}
	return false
}

// outboundFor is the target name a group's traffic goes to.
func outboundFor(g config.RouteGroupSpec) string {
	switch g.Action {
	case config.ActionReject:
		if g.RejectDrop {
			return "REJECT-DROP"
		}
		return "REJECT"
	case config.ActionDirect:
		return "DIRECT"
	}
	return OutboundSelector(g.ID)
}

// outboundsFor writes one group's selector and the automatic groups it points
// at. A reject or direct group needs no automatic group of its own.
func outboundsFor(g config.RouteGroupSpec, in CompileInput, providerNames []string) ([]outbound, []string) {
	var warnings []string
	if g.Action != config.ActionProxy {
		return []outbound{{
			Name: OutboundSelector(g.ID), Type: "select",
			Proxies: []string{outboundFor(g)},
		}}, nil
	}

	url := g.TargetURL
	if url == "" {
		url = "http://www.gstatic.com/generate_204"
	}
	interval := 300
	if in.Shared.General.SpeedTestIntervalSec > 0 {
		interval = in.Shared.General.SpeedTestIntervalSec
	}
	lazy := true

	providerByName := make(map[string]config.ProviderSpec, len(in.Shared.Providers)*2)
	for _, p := range in.Shared.Providers {
		providerByName[p.ID] = p
		if p.FileName != "" {
			providerByName[ProviderNameFor(p.FileName)] = p
		}
	}
	var use []string
	var skippedChained []string
	for _, name := range providerNames {
		id := strings.TrimPrefix(name, "p-")
		if len(g.ProviderFilter) > 0 && !contains(g.ProviderFilter, id) && !contains(g.ProviderFilter, name) {
			continue
		}
		// Structural loop guard: a provider that dials out via this group must not
		// appear inside this group's own outbound pool.
		if p, ok := providerByName[name]; ok {
			if _, dialGroup := resolveDialerProxy(p.DialerProxy, in.Shared); dialGroup == g.ID {
				skippedChained = append(skippedChained, p.Name)
				continue
			}
		}
		use = append(use, name)
	}
	if len(skippedChained) > 0 && len(use) == 0 {
		warnings = append(warnings, fmt.Sprintf("%s：关联订阅（%s）以当前组作为前置中转，已跳过以防止路由成环。", g.Name, strings.Join(skippedChained, "、")))
	}
	sort.Strings(use)

	// Compile the group's include/exclude filters. A bad regex falls back to no
	// filter with a warning: a config that loads is worth more than one rejected
	// for a typo, and the preview refuses to save such a rule in the first place.
	filter, err := NodeFilterFor(g)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("%s：节点筛选规则无效（%v），已忽略筛选。", g.Name, err))
		filter = &NodeFilter{}
	}

	// Stale selections: a node the user ticked that a subscription refresh removed.
	// The compiler ignores it (an anchored regex that matches nothing is harmless)
	// and says so; the UI greys and clears the same names.
	if g.SelectionMode == config.SelectionInclude && len(g.SelectedNodes) == 0 {
		warnings = append(warnings, fmt.Sprintf("%s：只选模式未选择任何节点，已按全部节点处理。", g.Name))
	}
	if pool, known := ProviderNodePool(in.Shared, in.ProviderNodes, g.ProviderFilter); known && len(pool) > 0 {
		if len(g.SelectedNodes) > 0 {
			present := make(map[string]bool, len(pool))
			for _, node := range pool {
				present[node] = true
			}
			missing := 0
			for _, node := range g.SelectedNodes {
				if !present[node] {
					missing++
				}
			}
			if missing > 0 {
				warnings = append(warnings, fmt.Sprintf("%s：%d 个已勾选节点已失效，已忽略。", g.Name, missing))
			}
		}
		// Zero-hit guard. A filter that matches none of the pool leaves the group
		// with an empty member list; mihomo would refuse it (or the group would
		// carry nothing). With the pool known, that is detectable here, and an
		// unfiltered pool is a safer answer than an empty one. When the pool is
		// unknown the empty-fallback below keeps the config legal.
		if !filter.IsEmpty() {
			matched := 0
			for _, node := range pool {
				if filter.Matches(node) {
					matched++
				}
			}
			if matched == 0 {
				warnings = append(warnings, fmt.Sprintf("%s：节点筛选命中 0 个节点，已临时回落到未过滤节点池，避免空组。", g.Name))
				filter = &NodeFilter{}
			}
		}
	}

	// A locked group that cannot be honoured still gets the lock written, so
	// turning TUN on later starts enforcing it without another edit. What it does
	// not get is the claim that it works now.
	emptyFallback := "DIRECT"
	if g.Locked {
		emptyFallback = "REJECT"
	}

	common := outbound{
		Use:            use,
		URL:            url,
		Interval:       interval,
		Lazy:           &lazy,
		Filter:         filter.Include,
		ExcludeFilter:  filter.Exclude,
		ExpectedStatus: g.ExpectedStatus,
		EmptyFallback:  emptyFallback,
	}
	// A group with neither `use` nor `proxies` is refused by mihomo. A fresh
	// install has no providers yet, so the automatic groups must still name
	// something: DIRECT normally, REJECT when the user asked for a lock.
	if len(use) == 0 {
		common.Use = nil
		common.Proxies = []string{emptyFallback}
	}

	auto := common
	auto.Name, auto.Type = OutboundAuto(g.ID), "url-test"
	// A group that re-picks on any improvement flips between two nodes on measurement
	// noise, and every connection in flight rides a node the user did not choose. The
	// tolerance is what makes "fastest" mean "fastest by enough to matter".
	auto.Tolerance = autoTolerance
	if g.Tolerance > 0 {
		// A group may raise or lower its own hysteresis; the default stays 50.
		auto.Tolerance = g.Tolerance
	}

	fb := common
	fb.Name, fb.Type = OutboundFallback(g.ID), "fallback"
	// A fallback group walks its nodes in order. It keeps `use` plus the same
	// filter/exclude the group applies and lets mihomo take the provider nodes in
	// provider order: naming those nodes in `proxies` is rejected by the engine,
	// because a provider's nodes are not top-level proxies. So the order is the
	// provider's, narrowed by the same filter, which is exactly what a fallback
	// promises.

	var selector outbound
	selector.Name, selector.Type = OutboundSelector(g.ID), "select"

	// The selector lists both automatic groups and every provider node via `use`,
	// even when Policy is "fixed": putting a provider node into top-level `proxies`
	// is rejected by mihomo, and keeping -auto / -fallback present lets the user
	// switch between "auto", "fallback", and a pinned node through the controller
	// without recompiling or reloading the config.
	selector.Proxies = []string{OutboundAuto(g.ID), OutboundFallback(g.ID)}
	if g.Policy == config.PolicyFallback {
		selector.Proxies = []string{OutboundFallback(g.ID), OutboundAuto(g.ID)}
	}
	// `include-all-proxies` would add every node beneath the automatic groups;
	// the provider filter is what the group's own choice of nodes is.
	selector.Use = use
	selector.Filter = filter.Include
	selector.ExcludeFilter = filter.Exclude
	selector.EmptyFallback = emptyFallback

	return []outbound{selector, auto, fb}, warnings
}


// enabledProviders returns the proxy-provider block and its names, and stages each
// enabled provider's file into the work directory.
//
// The staging is not optional. mihomo resolves a provider's `path` relative to its
// own working directory, so a file left in the data directory under another name
// would make the engine refuse the whole config with a message about a missing
// provider.
func enabledProviders(in CompileInput) (map[string]any, []string, error) {
	shared := in.Shared
	out := map[string]any{}
	var names []string

	providersDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("routes: create providers dir: %w", err)
	}

	for _, p := range shared.Providers {
		if !p.Enabled || p.FileName == "" {
			continue
		}
		if p.FileName == "." || p.FileName == ".." || strings.ContainsAny(p.FileName, `/\`) || filepath.Base(p.FileName) != p.FileName {
			return nil, nil, fmt.Errorf("routes: provider %s has invalid fileName %q", p.Name, p.FileName)
		}
		if in.ProvidersDir != "" {
			src := filepath.Join(in.ProvidersDir, p.FileName)
			if _, statErr := os.Stat(src); statErr == nil {
				if err := copyFile(src, filepath.Join(providersDir, p.FileName)); err != nil {
					return nil, nil, fmt.Errorf("routes: provider %s: %w", p.Name, err)
				}
			} else {
				// Enabled but never downloaded. Leaving it out is right: a file
				// provider with a missing path is a hard error in the engine.
				continue
			}
		}

		name := ProviderNameFor(p.FileName)
		entry := map[string]any{
			"type": "file",
			// Relative to the engine's working directory, where the file was
			// staged.
			"path": "./providers/" + p.FileName,
		}
		override := map[string]any{}
		if p.Suffix != "" {
			// The suffix keeps one provider's "HK-01" from colliding with
			// another's. No interval: Vane updates the file itself and reloads,
			// where an interval would have the engine re-read it behind Vane's
			// back.
			override["additional-suffix"] = p.Suffix
		}
		if dialer, _ := resolveDialerProxy(p.DialerProxy, shared); dialer != "" {
			override["dialer-proxy"] = dialer
		}
		if len(override) > 0 {
			entry["override"] = override
		}
		// Only a subscription ships banner lines beside its nodes: remaining traffic,
		// the plan's expiry date, the operator's own site. Those parse as nodes and
		// then fail every health check, which is how a group ends up four hundred
		// milliseconds slower for no reason. A pasted node list or a local file is the
		// user's own text, so it is never filtered.
		if p.Kind == config.ProviderSubscription {
			entry["exclude-filter"] = subscriptionExcludeFilter
		}
		out[name] = entry
		names = append(names, name)
	}
	sort.Strings(names)
	return out, names, nil
}

// assetPath finds a shipped asset, preferring the layout fetch-core.ps1 writes
// (rules/ and geo/ subdirectories) and falling back to a flat directory, so a
// hand-assembled asset folder still works.
func assetPath(assetsDir, file string) string {
	sub := "rules"
	if strings.HasSuffix(file, ".metadb") {
		sub = "geo"
	}
	nested := filepath.Join(assetsDir, sub, file)
	if _, err := os.Stat(nested); err == nil {
		return nested
	}
	return filepath.Join(assetsDir, file)
}

// resolveAssetPath prefers an online-refreshed copy over the bundled one.
func resolveAssetPath(in CompileInput, file string) string {
	if in.AssetsOverrideDir != "" {
		p := assetPath(in.AssetsOverrideDir, file)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return p
		}
	}
	return assetPath(in.AssetsDir, file)
}

// stageRuleProviders copies every referenced rule asset into the work directory
// and returns the rule-providers block.
//
// A referenced asset missing from the asset directory is a hard error. A rule
// provider pointing at a missing file makes mihomo refuse the whole config, and
// its message does not say which rule set was the problem.
//
// With stageRules false only the country database is staged: an imported config
// brings its own rule providers, so copying Vane's .mrs files would be dead
// weight in the engine's directory.
func stageRuleProviders(in CompileInput, stageRules bool) (map[string]any, []string, error) {
	out := map[string]any{}
	var staged []string

	// The country database GEOIP rules read. It is memory-mapped, so it costs
	// nothing until a rule needs a country. Both Vane's rules and an imported
	// config's GEOIP rules need it.
	if err := copyFile(resolveAssetPath(in, "geoip.metadb"),
		filepath.Join(in.WorkDir, "geoip.metadb")); err != nil {
		return nil, nil, fmt.Errorf("routes: geoip.metadb: %w", err)
	}
	staged = append(staged, "geoip.metadb")

	if !stageRules {
		return out, staged, nil
	}

	rulesDir := filepath.Join(in.WorkDir, "rules")
	if err := os.MkdirAll(rulesDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("routes: create rules dir: %w", err)
	}

	// Only the assets the config's services actually name are staged, so an
	// unused rule set costs neither a copy nor memory in the engine.
	wanted := map[string]Behavior{}
	for _, g := range in.Shared.RouteGroups {
		for _, ref := range g.Services {
			svc, ok := ServiceByID(string(ref))
			if !ok {
				continue
			}
			for _, asset := range svc.Assets {
				wanted[asset.File] = asset.Behavior
			}
		}
	}

	for file, behavior := range wanted {
		src := resolveAssetPath(in, file)
		dst := filepath.Join(rulesDir, file)
		if err := copyFile(src, dst); err != nil {
			return nil, nil, fmt.Errorf("routes: rule data %s: %w", file, err)
		}
		staged = append(staged, file)
		out[ProviderNameFor(file)] = map[string]any{
			"type":     "file",
			"behavior": string(behavior),
			"format":   "mrs",
			"path":     "./rules/" + file,
		}
	}

	// Rule sets Vane fetched itself: a sanitised text payload, not .mrs.
	if in.RuleSetsDir != "" {
		rsDst := filepath.Join(in.WorkDir, "rulesets")
		if err := os.MkdirAll(rsDst, 0o700); err != nil {
			return nil, nil, fmt.Errorf("routes: create rulesets dir: %w", err)
		}
		for _, rs := range in.Shared.RuleSets {
			if !rs.Enabled || rs.FileName == "" {
				continue
			}
			src := filepath.Join(in.RuleSetsDir, rs.FileName)
			if _, statErr := os.Stat(src); statErr != nil {
				// Never downloaded: the config must still load.
				continue
			}
			if err := copyFile(src, filepath.Join(rsDst, rs.FileName)); err != nil {
				return nil, nil, fmt.Errorf("routes: rule set %s: %w", rs.ID, err)
			}
			staged = append(staged, rs.FileName)
			out[RuleSetProviderName(rs.ID)] = map[string]any{
				"type":     "file",
				"behavior": "classical",
				"path":     "./rulesets/" + rs.FileName,
			}
		}
	}

	sort.Strings(staged)
	return out, staged, nil
}

// applyImportedRouting replaces Vane's routing with a provider's own. It returns
// a warning on failure, having changed nothing, so the caller can fall back.
func applyImportedRouting(in CompileInput, cfg *runtimeConfig) string {
	var spec config.ProviderSpec
	found := false
	for _, p := range in.Shared.Providers {
		if p.ID == in.Shared.ImportedRoutingProviderID {
			spec, found = p, true
			break
		}
	}
	if !found {
		return "订阅自带路由：找不到该 Provider，已退回 Vane 的路由。"
	}
	if spec.FileName == "" {
		return fmt.Sprintf("订阅自带路由：%s 还没有下载内容，已退回 Vane 的路由。", spec.Name)
	}
	if spec.FileName == "." || spec.FileName == ".." || strings.ContainsAny(spec.FileName, `/\`) || filepath.Base(spec.FileName) != spec.FileName {
		return fmt.Sprintf("订阅自带路由：%s 文件名无效，已退回 Vane 的路由。", spec.Name)
	}

	dst := filepath.Join(in.WorkDir, "providers", spec.FileName)
	if in.ProvidersDir != "" {
		src := filepath.Join(in.ProvidersDir, spec.FileName)
		if _, statErr := os.Stat(src); statErr == nil {
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return fmt.Sprintf("订阅自带路由：准备 %s 失败，已退回 Vane 的路由。", spec.Name)
			}
			if err := copyFile(src, dst); err != nil {
				return fmt.Sprintf("订阅自带路由：同步 %s 失败，已退回 Vane 的路由。", spec.Name)
			}
		}
	}

	body, err := os.ReadFile(dst)
	if err != nil {
		return fmt.Sprintf("订阅自带路由：读取 %s 失败，已退回 Vane 的路由。", spec.Name)
	}

	var imported struct {
		Proxies        []map[string]any `yaml:"proxies"`
		ProxyGroups    []map[string]any `yaml:"proxy-groups"`
		Rules          []string         `yaml:"rules"`
		SubRules       []map[string]any `yaml:"sub-rules"`
		RuleProviders  map[string]any   `yaml:"rule-providers"`
		ProxyProviders map[string]any   `yaml:"proxy-providers"`
	}
	if err := yaml.Unmarshal(body, &imported); err != nil {
		return fmt.Sprintf("订阅自带路由：%s 不是可读的配置，已退回 Vane 的路由。", spec.Name)
	}
	if len(imported.ProxyGroups) == 0 || len(imported.Rules) == 0 {
		return fmt.Sprintf("订阅自带路由：%s 没有自带的代理组或规则，已退回 Vane 的路由。", spec.Name)
	}

	// Preserve any platform-injected proxies (e.g. Android's built-in vane-tailnet)
	// before appending the imported provider's nodes so rules referencing them stay valid.
	existing := cfg.Proxies
	cfg.Proxies = make([]map[string]any, 0, len(existing)+len(imported.Proxies))
	cfg.Proxies = append(cfg.Proxies, existing...)
	cfg.Proxies = append(cfg.Proxies, imported.Proxies...)

	cfg.ProxyGroups = nil
	for _, g := range imported.ProxyGroups {
		cfg.ProxyGroups = append(cfg.ProxyGroups, outboundFromMap(g))
	}
	cfg.Rules = imported.Rules
	cfg.SubRules = imported.SubRules

	// Its own rule and proxy providers, minus their paths: a path names a file on
	// someone else's machine, so the engine downloads them itself.
	cfg.RuleProviders = stripPaths(imported.RuleProviders)
	cfg.ProxyProviders = stripPaths(imported.ProxyProviders)
	return ""
}

// outboundFromMap reads the fields Vane needs to expose a group, keeping the rest
// of the group as its author intended.
func outboundFromMap(m map[string]any) outbound {
	g := outbound{}
	if name, ok := m["name"].(string); ok {
		g.Name = name
	}
	if typ, ok := m["type"].(string); ok {
		g.Type = typ
	}
	if proxies, ok := m["proxies"].([]any); ok {
		for _, p := range proxies {
			if s, ok := p.(string); ok {
				g.Proxies = append(g.Proxies, s)
			}
		}
	}
	if use, ok := m["use"].([]any); ok {
		for _, u := range use {
			if s, ok := u.(string); ok {
				g.Use = append(g.Use, s)
			}
		}
	}
	if url, ok := m["url"].(string); ok {
		g.URL = url
	}
	if interval, ok := m["interval"].(int); ok && interval > 0 {
		g.Interval = interval
	}
	if lazy, ok := m["lazy"].(bool); ok {
		b := lazy
		g.Lazy = &b
	}
	if tol, ok := m["tolerance"].(int); ok && tol > 0 {
		g.Tolerance = tol
	}
	if f, ok := m["filter"].(string); ok {
		g.Filter = f
	}
	if ef, ok := m["exclude-filter"].(string); ok {
		g.ExcludeFilter = ef
	}
	if v, ok := m["include-all"].(bool); ok {
		g.IncludeAll = v
	}
	if v, ok := m["include-all-proxies"].(bool); ok {
		g.IncludeAllProxies = v
	}
	if v, ok := m["include-all-providers"].(bool); ok {
		g.IncludeAllProviders = v
	}
	if strat, ok := m["strategy"].(string); ok {
		g.Strategy = strat
	}
	if v, ok := m["disable-udp"].(bool); ok {
		g.DisableUDP = v
	}
	if es, ok := m["expected-status"].(string); ok {
		g.ExpectedStatus = es
	}
	if fb, ok := m["empty-fallback"].(string); ok {
		g.EmptyFallback = fb
	}
	return g
}

// stripPaths copies a providers block without its `path` keys.
func stripPaths(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for name, raw := range in {
		m, ok := raw.(map[string]any)
		if !ok {
			out[name] = raw
			continue
		}
		clean := make(map[string]any, len(m))
		for k, v := range m {
			if k == "path" {
				continue
			}
			clean[k] = v
		}
		// A file provider with no path cannot work here; skip it rather than hand
		// the engine a broken entry.
		if t, _ := clean["type"].(string); t == "file" {
			continue
		}
		out[name] = clean
	}
	return out
}

// regionFilter turns region names into the regular expression mihomo applies to
// node names.
func regionFilter(regions []string) string {
	if len(regions) == 0 {
		return ""
	}
	var alts []string
	for _, r := range regions {
		alts = append(alts, regionAliases(r)...)
	}
	if len(alts) == 0 {
		return ""
	}
	return "(?i)(" + strings.Join(alts, "|") + ")"
}

// regionAliasesTable is the spellings a region appears as in node names. Node
// names use both languages, so both are matched.
var regionAliasesTable = map[string][]string{
	"hk": {"香港", "HK", "Hong Kong", "HongKong"},
	"tw": {"台湾", "台灣", "TW", "Taiwan"},
	"jp": {"日本", "JP", "Japan", "Tokyo", "Osaka"},
	"sg": {"新加坡", "狮城", "SG", "Singapore"},
	"us": {"美国", "US", "USA", "United States", "Los Angeles", "Seattle", "San Jose"},
	"kr": {"韩国", "韓國", "KR", "Korea", "Seoul"},
	"uk": {"英国", "UK", "GB", "United Kingdom", "London"},
	"de": {"德国", "DE", "Germany", "Frankfurt"},
	"fr": {"法国", "FR", "France", "Paris"},
	"ca": {"加拿大", "CA", "Canada", "Toronto"},
	"au": {"澳大利亚", "AU", "Australia", "Sydney"},
	"ru": {"俄罗斯", "RU", "Russia", "Moscow"},
	"in": {"印度", "IN", "India", "Mumbai"},
	"tr": {"土耳其", "TR", "Turkey", "Istanbul"},
}

func regionAliases(region string) []string {
	key := strings.ToLower(strings.TrimSpace(region))
	if aliases, ok := regionAliasesTable[key]; ok {
		return aliases
	}
	if strings.TrimSpace(region) == "" {
		return nil
	}
	return []string{region}
}

// regionMatches reports whether a node name looks like it is in one of the
// regions, for the ordered list a fallback group needs.
func regionMatches(regions []string, node string) bool {
	if len(regions) == 0 {
		return true
	}
	lower := strings.ToLower(node)
	for _, r := range regions {
		for _, alias := range regionAliases(r) {
			if strings.Contains(lower, strings.ToLower(alias)) {
				return true
			}
		}
	}
	return false
}

// hasTailscaleState reports whether tsnet already persisted node credentials in stateDir.
func hasTailscaleState(stateDir string) bool {
	if strings.TrimSpace(stateDir) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(stateDir, "tailscaled.state"))
	return err == nil && !info.IsDir() && info.Size() > 0
}

// logLevel clamps the stored level to what mihomo accepts.
func logLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug", "info", "warning", "error", "silent":
		return strings.ToLower(strings.TrimSpace(level))
	}
	return "warning"
}

// contains reports whether list holds s.
func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// fakeIPFilterFor is the overlay's filter list plus the tailnet zone, deduplicated.
//
// The tailnet is added whether or not one is up: a MagicDNS name that was given a fake
// address stays wrong for as long as the answer is cached, which outlives the read that
// could have noticed. The bare zone covers every tailnet's suffix without a live read.
func fakeIPFilterFor(entries []string) []string {
	return uniqueStrings(append(append([]string{}, entries...), tailscaleSuffix))
}

// uniqueStrings sorts and deduplicates, so a list's order is stable across compiles.
func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	sorted := append([]string{}, values...)
	sort.Strings(sorted)
	out := make([]string, 0, len(sorted))
	for i, value := range sorted {
		if i == 0 || value != sorted[i-1] {
			out = append(out, value)
		}
	}
	return out
}

// buildSniffer recovers the hostname of a connection that arrived as an address, while
// staying out of everything that must not be touched.
//
// The skips are the whole safety argument. A LAN address or a tailnet peer is read by its
// own device, not by a TLS handshake a sniffer can parse, and an SNI rewrite there would
// be a connection to a machine that is not there. The DevNet overlay supplies both lists
// so one source of truth decides what "the machine's own network" means.
func buildSniffer(overlay devnet.Overlay) *snifferConfig {
	skipDomain := []string{
		tailscaleSuffix,
		"+.local",
		"+.lan",
		"+.home.arpa",
		"+.mshome.net",
		"localhost",
		// An Apple push connection is one long-lived TLS session to a name the
		// client already knows; sniffing it gains nothing and its hostname is not a
		// routing decision.
		"+.push.apple.com",
		// Xiaomi's device cloud, which resolves through its own names and would be
		// rewritten to them for no benefit.
		"Mijia Cloud",
	}
	skipDomain = append(skipDomain, overlay.FakeIPFilter...)

	skipDst := []string{
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"169.254.0.0/16",
		"100.64.0.0/10",
		"127.0.0.0/8",
		"224.0.0.0/4",
		"::1/128",
		"fc00::/7",
		"fe80::/10",
		"ff00::/8",
		"fd7a:115c:a1e0::/48",
	}
	skipDst = append(skipDst, overlay.TunExclude...)

	return &snifferConfig{
		Enable:          true,
		ForceDnsMapping: true,
		ParsePureIP:     true,
		SkipDomain:      uniqueStrings(skipDomain),
		SkipDstAddress:  uniqueStrings(skipDst),
		Sniff: map[string]snifferProtocolConfig{
			// Only the ports a TLS handshake or an HTTP request line actually appears
			// on. A wider list would inspect traffic that carries neither and delay it
			// for nothing.
			"HTTP": {Ports: []string{"80", "8080-8880"}},
			"TLS":  {Ports: []string{"443", "8443"}},
			"QUIC": {Ports: []string{"443", "8443"}},
		},
	}
}

// copyFile copies src to dst atomically, skipping the copy when dst already has
// the same size and is not older. Rule data is large and rarely changes, so
// re-copying it on every reload would be waste.
func copyFile(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if dstInfo, statErr := os.Stat(dst); statErr == nil &&
		dstInfo.Size() == srcInfo.Size() && !dstInfo.ModTime().Before(srcInfo.ModTime()) {
		return nil
	}
	body, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}

// ProbeSelectorName returns the hidden mihomo selector outbound name for probe slot idx.
func ProbeSelectorName(idx int) string {
	return fmt.Sprintf("vane-probe-sel-%d", idx)
}

func resolveDialerProxy(raw string, shared config.SharedConfig) (outboundName, groupID string) {
	spec := strings.TrimSpace(raw)
	if spec == "" {
		return "", ""
	}
	if strings.HasPrefix(spec, "group:") {
		gid := strings.TrimSpace(strings.TrimPrefix(spec, "group:"))
		if gid == "" {
			return "", ""
		}
		if g, ok := shared.GroupByID(gid); ok && g.Action == config.ActionProxy {
			return OutboundSelector(gid), gid
		}
		return "", ""
	}
	if strings.HasPrefix(spec, "node:") {
		node := strings.TrimSpace(strings.TrimPrefix(spec, "node:"))
		if node != "" {
			return node, ""
		}
		return "", ""
	}
	return spec, ""
}

func appendProbeListeners(cfg *runtimeConfig, ports []int, providerNames, topProxies []string) {
	if len(ports) == 0 {
		return
	}
	proxies := append([]string(nil), topProxies...)
	if len(proxies) == 0 && len(providerNames) == 0 {
		proxies = []string{"DIRECT"}
	} else if !contains(proxies, "DIRECT") {
		proxies = append(proxies, "DIRECT")
	}
	for i, port := range ports {
		if port <= 0 {
			continue
		}
		selName := ProbeSelectorName(i)
		cfg.ProxyGroups = append(cfg.ProxyGroups, outbound{
			Name:    selName,
			Type:    "select",
			Proxies: proxies,
			Use:     providerNames,
		})
		cfg.Listeners = append(cfg.Listeners, map[string]any{
			"name":   fmt.Sprintf("vane-probe-%d", i),
			"type":   "http",
			"listen": "127.0.0.1",
			"port":   port,
			"proxy":  selName,
		})
	}
}

func importedProxyNames(proxies []map[string]any) []string {
	var names []string
	for _, p := range proxies {
		if name, ok := p["name"].(string); ok && name != "" {
			names = append(names, name)
		}
	}
	return names
}

func mapKeysSorted(m map[string]any) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
