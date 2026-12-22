package compiler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/redact"
	"github.com/vane-proxy/vane/core/sub"
	"github.com/vane-proxy/vane/core/sysproxy"
)

const (
	PlatformWindows = "windows"
	PlatformAndroid = "android"

	DefaultURLTestURL      = "http://www.gstatic.com/generate_204"
	DefaultURLTestInterval = "2m"
	// Keep URLTest health checks alive for the VPN's lifetime. sing-box stops
	// its probe ticker after idle_timeout, which leaves long-lived connections
	// pinned to a dead node because no new dial restarts the check loop.
	DefaultURLTestIdleTimeout = "8760h"
	DefaultURLTestTolerance   = 50
	DefaultTUNMTU             = 1400

	TUNIPv4PeerDNS = "172.19.0.2"
	TUNIPv6PeerDNS = "fdfe:dcba:9876::2"

	TailscaleEndpointTag  = "ep-tailnet"
	TailscaleDNSTag       = "dns-tailscale"
	RemoteDNSTag          = "dns-remote"
	DirectDNSTag          = "dns-direct"
	LocalDNSTag           = "dns-local"
	FakeIPDNSTag          = "dns-fakeip"
	ProviderPSNSDNSPrefix = "dns-psns-"
)

var (
	// googlePlayCNDomainSuffixes prevents China-ROM GMS Google Play delivery domains
	// (e.g. services.googleapis.cn, www.gstatic.cn) from falling into built-in geosite-cn
	// direct routing when play-fe.googleapis.com and *.xn--ngstr-lra8j.com egress via proxy.
	googlePlayCNDomainSuffixes = []string{"googleapis.cn", "gstatic.cn"}

	// defaultAndroidHTTPProxyBypass lists loopback and RFC1918 LAN patterns formatted
	// strictly to Android ProxyInfo.buildDirectProxy EXCL_REGEX rules so system HTTP/Cronet
	// clients (such as Google Play Store) tunnel public traffic over 127.0.0.1:mixedPort TCP
	// while keeping local LAN sockets direct.
	defaultAndroidHTTPProxyBypass = []string{
		"localhost",
		"*.local",
		"*.lan",
		"*.internal",
		"*.home.arpa",
		"127.*",
		"10.*",
		"172.16.*",
		"172.17.*",
		"172.18.*",
		"172.19.*",
		"172.2*",
		"172.30.*",
		"172.31.*",
		"192.168.*",
	}
)

// AndroidTailscaleInput configures the embedded tsnet endpoint on Android when
// local preference Enabled is set and either a Keystore-unsealed AuthKey or an
// already-enrolled tsnet state file (HasState) is present.
type AndroidTailscaleInput struct {
	Armed                  bool
	HasState               bool
	AuthKey                string
	StateDirectory         string
	TaildropDirectory      string
	Hostname               string
	MagicDNSSuffix         string
	Ephemeral              bool
	AcceptRoutes           bool
	ExitNode               string
	ExitNodeAllowLANAccess bool
	ControlURL             string
	Upstream               string
}

// CompileInput bundles all inputs required to compile a sing-box v1.14.9 plan.
type CompileInput struct {
	Config              *config.Config
	Local               config.LocalConfig
	Providers           map[string]*sub.ProviderCache
	Platform            string // "windows" | "android" (defaults to runtime.GOOS)
	AssetsDir           string // root directory containing rules/*.srs
	CacheDBPath         string // enables experimental.cache_file when non-empty
	HostNet             sysproxy.HostNetwork
	AndroidTUN          bool
	AndroidTailscale    AndroidTailscaleInput
	TUNStack            string // optional override ("mixed" | "gvisor")
	ListenAddr          string // optional override for mixed inbound listen address
	DisableMixedInbound bool
}

// NodeView exposes a single unified-pool node with its final unique sing-box tag.
type NodeView struct {
	Tag         string `json:"tag"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	SourceID    string `json:"sourceId"`
	SourceBadge string `json:"sourceBadge"`
	Protocol    string `json:"protocol"`
	Region      string `json:"region"`
}

// GroupView exposes a compiled outbound group or chained detour outbound.
type GroupView struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Type            string   `json:"type"` // "selector" | "urltest" | "detour"
	Builtin         bool     `json:"builtin,omitempty"`
	Mode            string   `json:"mode,omitempty"`            // "include" | "exclude"
	ConfiguredNodes []string `json:"configuredNodes,omitempty"` // 原样回传 g.Nodes 供 UI 编辑抽屉回显勾选态
	Members         []string `json:"members,omitempty"`
	Selected        string   `json:"selected,omitempty"`
	Node            string   `json:"node,omitempty"`
	Via             string   `json:"via,omitempty"`
}

// RouteView exposes the compiled status of a user route rule in vane.yaml.
type RouteView struct {
	Index            int              `json:"index"`
	Group            string           `json:"group,omitempty"`     // "block" | "direct" | "proxy" for grouped policies
	RuleCount        int              `json:"ruleCount,omitempty"` // effective entries when the source can be expanded
	Match            config.MatchList `json:"match,omitempty"`
	Exclude          config.MatchList `json:"exclude,omitempty"`
	ConfiguredTarget string           `json:"configuredTarget"`
	EffectiveTarget  string           `json:"effectiveTarget"`
	Action           string           `json:"action"` // "route" | "reject" | "skipped"
	Degraded         bool             `json:"degraded,omitempty"`
	Disabled         bool             `json:"disabled,omitempty"`
	Skipped          bool             `json:"skipped,omitempty"`
	SkipReason       string           `json:"skipReason,omitempty"`
}

type compiledCondition struct {
	Domains      []string
	Suffixes     []string
	Keywords     []string
	Regexes      []string
	CIDRs        []string
	RuleSets     []string
	DNSRuleSets  []string
	ProcessNames []string
	PackageNames []string
}

func (c compiledCondition) isEmpty() bool {
	return len(c.Domains) == 0 &&
		len(c.Suffixes) == 0 &&
		len(c.Keywords) == 0 &&
		len(c.Regexes) == 0 &&
		len(c.CIDRs) == 0 &&
		len(c.RuleSets) == 0 &&
		len(c.ProcessNames) == 0 &&
		len(c.PackageNames) == 0
}

func (c compiledCondition) hasDestination() bool {
	return len(c.Domains) > 0 || len(c.Suffixes) > 0 || len(c.Keywords) > 0 || len(c.Regexes) > 0 || len(c.CIDRs) > 0
}

func (c compiledCondition) hasDNSDomain() bool {
	return len(c.Domains) > 0 || len(c.Suffixes) > 0 || len(c.Keywords) > 0 || len(c.Regexes) > 0
}

type compiledUserRoute struct {
	view        RouteView
	cond        compiledCondition
	excludeCond compiledCondition
	// flatIndexes maps canonical token -> zero-based row in Config.Rules for
	// policies compiled from the single ordered table. Buckets only coalesce
	// adjacent same-target rows for engine efficiency and are never persisted.
	flatIndexes map[string]int
}

// RuleTargetCount is an aggregate for status display, not a persisted group.
type RuleTargetCount struct {
	Target string `json:"target"`
	Count  int    `json:"count"`
}

// CompilePlan holds the engine-verified sing-box Options, raw JSON, structured
// pool/group/route metadata, degradation warnings, and Explain simulator state.
type CompilePlan struct {
	Platform        string            `json:"platform"`
	Mode            string            `json:"mode"`
	ExplicitRouting bool              `json:"explicitRouting,omitempty"`
	TUNEnabled      bool              `json:"tunEnabled"`
	FakeIPEnabled   bool              `json:"fakeIpEnabled"`
	TailscaleMode   string            `json:"tailscaleMode,omitempty"` // "" | "windows-host" | "android-endpoint"
	ProxyFailClosed bool              `json:"proxyFailClosed"`
	MainOutbound    string            `json:"mainOutbound"` // "proxy" | "direct" (legacy/empty or mode direct) | "block" (strict empty pool)
	RawJSON         []byte            `json:"-"`
	Options         option.Options    `json:"-"`
	Nodes           []NodeView        `json:"nodes"`
	Groups          []GroupView       `json:"groups"`
	Routes          []RouteView       `json:"routes"`
	FlatRules       bool              `json:"flatRules,omitempty"`
	RuleCount       int               `json:"ruleCount,omitempty"`
	RuleTargets     []RuleTargetCount `json:"ruleTargets,omitempty"`
	RuleSets        []RuleSetView     `json:"ruleSets,omitempty"`
	Selections      map[string]string `json:"selections,omitempty"`
	Warnings        []string          `json:"warnings,omitempty"`

	// Internal simulator metadata for Explain().
	compiledRoutes    []compiledUserRoute
	privateRuleSets   []string
	cnRuleSets        []string
	magicDNSSuffix    string
	groupMap          map[string]GroupView
	nodeTags          map[string]NodeView
	srsCacheOnce      sync.Once
	srsLoadedRuleSets map[string][]adapter.HeadlessRule
}

// Compile builds and validates a fault-tolerant sing-box v1.14.9 configuration
// from CompileInput. Single-source failures, malformed inline nodes, empty
// filtered groups, missing .srs files, and dangling route targets never fail
// Compile; they append human-readable entries to Warnings. Proxy-intended routes
// reject when no proxy outbound exists (default proxy_fail_closed); explicit
// proxy_fail_closed=false preserves the legacy degrade-to-direct behavior.
func Compile(ctx context.Context, in CompileInput) (*CompilePlan, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := in.Config
	if cfg == nil {
		cfg = &config.Config{}
	}
	local := in.Local
	local.Normalize(local.MixedPort)
	failClosed := cfg.ProxyFailClosedEnabled()

	platform := strings.ToLower(strings.TrimSpace(in.Platform))
	if platform == "" {
		platform = runtime.GOOS
	}

	var warnings []string
	rsReg := newRulesetRegistry(in.AssetsDir, &warnings)

	// Reserve built-in tags and user custom outbound group IDs so disambiguated
	// pool node tags can never collide with structural outbounds or group IDs.
	reservedTags := map[string]struct{}{
		"direct":             {},
		"proxy":              {},
		"auto":               {},
		"block":              {},
		"reject":             {},
		"dns-out":            {},
		TailscaleEndpointTag: {},
	}
	for _, g := range cfg.Outbounds {
		if id := strings.ToLower(strings.TrimSpace(g.ID)); id != "" {
			reservedTags[id] = struct{}{}
		}
	}

	// 1. Build Unified Node Pool (enabled subscription caches + enabled inline nodes)
	// and per-provider proxy-server-nameserver DNS transports when specified by Clash Meta YAML.
	var (
		pool                []poolEntry
		usedNodeTags        = make(map[string]struct{})
		providerPSNSServers []map[string]any
		usedDNSTags         = map[string]struct{}{
			strings.ToLower(RemoteDNSTag):    {},
			strings.ToLower(DirectDNSTag):    {},
			strings.ToLower(LocalDNSTag):     {},
			strings.ToLower(TailscaleDNSTag): {},
			strings.ToLower(FakeIPDNSTag):    {},
		}
	)

	allocPSNSTag := func(providerID string) string {
		clean := sanitizeDNSTagToken(providerID)
		base := ProviderPSNSDNSPrefix + clean
		candidate := base
		for seq := 1; ; seq++ {
			lower := strings.ToLower(candidate)
			if _, taken := usedDNSTags[lower]; !taken {
				usedDNSTags[lower] = struct{}{}
				return candidate
			}
			candidate = fmt.Sprintf("%s-%d", base, seq)
		}
	}

	allocNodeTag := func(preferred string, sourceID string) string {
		base := strings.TrimSpace(preferred)
		if base == "" {
			base = "node"
		}
		candidate := base
		for seq := 1; ; seq++ {
			lower := strings.ToLower(candidate)
			_, reserved := reservedTags[lower]
			_, taken := usedNodeTags[lower]
			if !reserved && !taken {
				usedNodeTags[lower] = struct{}{}
				return candidate
			}
			if seq == 1 && sourceID != "" && !strings.HasPrefix(strings.ToLower(base), strings.ToLower(sourceID)+":") {
				candidate = sourceID + ":" + base
			} else {
				candidate = fmt.Sprintf("%s#%d", base, seq)
			}
		}
	}

	for _, p := range cfg.Providers {
		if !p.IsEnabled() {
			continue
		}
		cache := in.Providers[p.ID]
		if cache == nil || len(cache.Nodes) == 0 {
			warnings = append(warnings, fmt.Sprintf("provider %q has no cached nodes", p.ID))
			continue
		}
		var psnsTag string
		if len(cache.ProxyServerNameservers) > 0 {
			candidateTag := allocPSNSTag(p.ID)
			for _, rawNS := range cache.ProxyServerNameservers {
				parsedNS, ok := sub.ParseProxyServerNameserver(rawNS)
				if !ok {
					continue
				}
				srvMap := sub.BuildSingBoxDNSServerMap(parsedNS, candidateTag, DirectDNSTag)
				if err := validateProviderDNSServer(ctx, srvMap); err != nil {
					warnings = append(warnings, fmt.Sprintf(
						"provider %q proxy-server-nameserver (%s) ignored: %s",
						p.ID, redact.RedactURL(rawNS), redact.RedactText(err.Error()),
					))
					continue
				}
				psnsTag = candidateTag
				providerPSNSServers = append(providerPSNSServers, srvMap)
				break
			}
		}

		badge := p.EffectiveBadge()
		for _, spec := range cache.Nodes {
			if len(spec.OutboundJSON) == 0 {
				continue
			}
			tag := allocNodeTag(spec.ID, p.ID)
			outBytes, err := rewriteOutboundTagDetourAndResolver(spec.OutboundJSON, tag, "", psnsTag)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("provider %q node %q skipped: %v", p.ID, spec.Name, err))
				continue
			}
			region := strings.ToUpper(strings.TrimSpace(spec.Region))
			if region == "" || region == sub.RegionOther {
				region = sub.DetectRegion(spec.Name)
				if region == sub.RegionOther {
					region = sub.DetectRegion(p.Name + " " + badge)
				}
			}
			pool = append(pool, poolEntry{
				view: NodeView{
					Tag:         tag,
					ID:          spec.ID,
					Name:        spec.Name,
					SourceID:    p.ID,
					SourceBadge: badge,
					Protocol:    spec.Protocol,
					Region:      region,
				},
				udpDisabled:  spec.UDPDisabled || rawOutboundDisablesUDP(outBytes),
				dialerProxy:  strings.TrimSpace(spec.DialerProxy),
				endpoint:     spec.Endpoint,
				outboundJSON: outBytes,
			})
		}
	}

	for _, n := range cfg.Nodes {
		if !n.IsEnabled() {
			continue
		}
		spec, err := sub.ConvertInlineNode(ctx, n.ID, n.Name, n.EffectiveBadge(), n.URI, n.Outbound)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("inline node %q skipped: %s", n.ID, redact.RedactText(err.Error())))
			continue
		}
		tag := allocNodeTag(spec.ID, "inline")
		outBytes, err := rewriteOutboundTagDetourAndResolver(spec.OutboundJSON, tag, "", "")
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("inline node %q skipped: %v", n.ID, err))
			continue
		}
		inlineRegion := strings.ToUpper(strings.TrimSpace(spec.Region))
		if inlineRegion == "" || inlineRegion == sub.RegionOther {
			inlineRegion = sub.DetectRegion(spec.Name + " " + spec.SourceBadge)
		}
		pool = append(pool, poolEntry{
			view: NodeView{
				Tag:         tag,
				ID:          n.ID,
				Name:        spec.Name,
				SourceID:    "inline",
				SourceBadge: spec.SourceBadge,
				Protocol:    spec.Protocol,
				Region:      inlineRegion,
			},
			udpDisabled:  spec.UDPDisabled || rawOutboundDisablesUDP(outBytes),
			endpoint:     spec.Endpoint,
			outboundJSON: outBytes,
		})
	}

	// Resolve Clash dialer-proxy declarations against active nodes from the same
	// provider. A reference is intentionally never matched across providers:
	// two subscriptions may reuse a node name for unrelated endpoints. Invalid
	// links fail closed by omitting the dependent node so the global auto group
	// can never silently select it without its required upstream chain.
	if len(pool) > 0 {
		const (
			dialerUnknown = iota
			dialerValid
			dialerInvalid
		)
		providerNames := make(map[string]map[string]int)
		for i := range pool {
			entry := pool[i]
			names := providerNames[entry.view.SourceID]
			if names == nil {
				names = make(map[string]int)
				providerNames[entry.view.SourceID] = names
			}
			if _, exists := names[entry.view.Name]; !exists {
				names[entry.view.Name] = i
			}
		}

		state := make([]int, len(pool))
		var pending []int
		for i := range pool {
			if strings.TrimSpace(pool[i].dialerProxy) == "" {
				state[i] = dialerValid
			} else {
				pending = append(pending, i)
			}
		}

		// Resolve iteratively so a chain may reference a node declared later in
		// the subscription. Progress is guaranteed: each pass either validates a
		// node, rejects one, or proves every remaining node is stuck in a cycle.
		for len(pending) > 0 {
			progressed := false
			nextPending := make([]int, 0, len(pending))
			for _, i := range pending {
				entry := &pool[i]
				ref := strings.TrimSpace(entry.dialerProxy)
				targetIndex, ok := providerNames[entry.view.SourceID][ref]
				if !ok {
					warnings = append(warnings, fmt.Sprintf(
						"provider %q node %q skipped: dialer-proxy target %q not found in the same provider",
						entry.view.SourceID, entry.view.Name, ref,
					))
					state[i] = dialerInvalid
					progressed = true
					continue
				}
				if targetIndex == i {
					warnings = append(warnings, fmt.Sprintf(
						"provider %q node %q skipped: self-loop on dialer-proxy %q",
						entry.view.SourceID, entry.view.Name, ref,
					))
					state[i] = dialerInvalid
					progressed = true
					continue
				}
				switch state[targetIndex] {
				case dialerValid:
					viaTag := pool[targetIndex].view.Tag
					rewritten, err := rewriteOutboundTagDetourAndResolver(entry.outboundJSON, entry.view.Tag, viaTag, "")
					if err != nil {
						warnings = append(warnings, fmt.Sprintf(
							"provider %q node %q skipped: apply dialer-proxy via %q: %v",
							entry.view.SourceID, entry.view.Name, viaTag, err,
						))
						state[i] = dialerInvalid
					} else {
						entry.outboundJSON = rewritten
						state[i] = dialerValid
					}
					progressed = true
				case dialerInvalid:
					warnings = append(warnings, fmt.Sprintf(
						"provider %q node %q skipped: dialer-proxy target %q was skipped",
						entry.view.SourceID, entry.view.Name, ref,
					))
					state[i] = dialerInvalid
					progressed = true
				default:
					nextPending = append(nextPending, i)
				}
			}
			if !progressed {
				for _, i := range nextPending {
					entry := &pool[i]
					warnings = append(warnings, fmt.Sprintf(
						"provider %q node %q skipped: circular dialer-proxy chain via %q",
						entry.view.SourceID, entry.view.Name, entry.dialerProxy,
					))
					state[i] = dialerInvalid
				}
				break
			}
			pending = nextPending
		}

		validPool := make([]poolEntry, 0, len(pool))
		for i := range pool {
			if state[i] == dialerValid {
				validPool = append(validPool, pool[i])
			}
		}
		pool = validPool
	}

	allNodeTags := make([]string, 0, len(pool))
	nodeViews := make([]NodeView, 0, len(pool))
	nodeByTagLower := make(map[string]poolEntry, len(pool))
	nodeByIDLower := make(map[string]poolEntry, len(pool))
	nodeByExactName := make(map[string][]poolEntry, len(pool))
	for _, entry := range pool {
		allNodeTags = append(allNodeTags, entry.view.Tag)
		nodeViews = append(nodeViews, entry.view)
		nodeByTagLower[strings.ToLower(entry.view.Tag)] = entry
		nodeByIDLower[strings.ToLower(entry.view.ID)] = entry
		nodeByExactName[entry.view.Name] = append(nodeByExactName[entry.view.Name], entry)
	}

	// validOutbounds maps lowercase outbound tag -> canonical outbound tag.
	validOutbounds := map[string]string{
		"direct": "direct",
	}
	for _, entry := range pool {
		validOutbounds[strings.ToLower(entry.view.Tag)] = entry.view.Tag
	}

	var (
		outboundsJSON []json.RawMessage
		endpointsJSON []json.RawMessage
		groupViews    []GroupView
		selections    = make(map[string]string)
	)

	// Always emit "direct" outbound (never emit deprecated "block" or "dns" outbounds).
	directRaw, _ := json.Marshal(map[string]any{
		"type": "direct",
		"tag":  "direct",
	})
	outboundsJSON = append(outboundsJSON, directRaw)

	// 2. Global built-in "auto" urltest group (no automatic regional groups).
	if len(allNodeTags) > 0 {
		autoRaw, _ := json.Marshal(map[string]any{
			"type":                        "urltest",
			"tag":                         "auto",
			"outbounds":                   allNodeTags,
			"url":                         DefaultURLTestURL,
			"interval":                    DefaultURLTestInterval,
			"idle_timeout":                DefaultURLTestIdleTimeout,
			"tolerance":                   DefaultURLTestTolerance,
			"interrupt_exist_connections": true,
		})
		outboundsJSON = append(outboundsJSON, autoRaw)
		validOutbounds["auto"] = "auto"
		groupViews = append(groupViews, GroupView{
			ID:       "auto",
			Name:     "自动选择",
			Type:     "urltest",
			Builtin:  true,
			Members:  append([]string(nil), allNodeTags...),
			Selected: allNodeTags[0],
		})
	}

	// 3. Custom outbounds: auto (urltest) and select (selector) first, then detour
	// and multi-hop chain groups.
	type customCompiled struct {
		raws         []json.RawMessage
		endpointRaws []json.RawMessage
		view         GroupView
	}
	compiledCustoms := make(map[int]customCompiled, len(cfg.Outbounds))

	// Resolve lookup helper for node or outbound reference (by Tag, ID, or unique exact Name).
	findPoolNode := func(ref string) (poolEntry, bool) {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" {
			return poolEntry{}, false
		}
		lower := strings.ToLower(trimmed)
		if e, ok := nodeByTagLower[lower]; ok {
			return e, true
		}
		if e, ok := nodeByIDLower[lower]; ok {
			return e, true
		}
		if list := nodeByExactName[trimmed]; len(list) > 0 {
			return list[0], true
		}
		return poolEntry{}, false
	}

	// Chain groups may need internal sing-box outbounds for intermediate hops.
	// Keep those tags private, deterministic, and collision-free against every
	// configured group and pool tag.
	occupiedOutboundTags := make(map[string]struct{}, len(validOutbounds)+len(cfg.Outbounds)+3)
	for tag := range validOutbounds {
		occupiedOutboundTags[tag] = struct{}{}
	}
	for _, reserved := range []string{"proxy", "block", "reject"} {
		occupiedOutboundTags[reserved] = struct{}{}
	}
	for _, og := range cfg.Outbounds {
		if id := strings.ToLower(strings.TrimSpace(og.ID)); id != "" {
			occupiedOutboundTags[id] = struct{}{}
		}
	}
	allocChainHopTag := func(groupID string, hop int) string {
		base := fmt.Sprintf("%s::hop-%d", groupID, hop)
		candidate := base
		for seq := 2; ; seq++ {
			key := strings.ToLower(candidate)
			if _, taken := occupiedOutboundTags[key]; !taken {
				occupiedOutboundTags[key] = struct{}{}
				return candidate
			}
			candidate = fmt.Sprintf("%s-%d", base, seq)
		}
	}

	for idx, g := range cfg.Outbounds {
		typ := strings.ToLower(strings.TrimSpace(g.Type))
		if typ == "" {
			typ = config.OutboundTypeAuto
		}
		if typ == config.OutboundTypeChain {
			refs := trimGroupNodeRefs(g.Nodes)
			if len(refs) < 2 {
				warnings = append(warnings, fmt.Sprintf("chain outbound %q skipped: at least two nodes are required", g.ID))
				continue
			}
			entries := make([]poolEntry, 0, len(refs))
			orderedTags := make([]string, 0, len(refs))
			invalid := false
			for _, ref := range refs {
				entry, ok := findPoolNode(ref)
				if !ok {
					warnings = append(warnings, fmt.Sprintf("chain outbound %q skipped: node %q not found in active pool", g.ID, ref))
					invalid = true
					break
				}
				for _, existing := range orderedTags {
					if strings.EqualFold(existing, entry.view.Tag) {
						warnings = append(warnings, fmt.Sprintf("chain outbound %q skipped: node %q resolves to the same endpoint as %q", g.ID, ref, existing))
						invalid = true
						break
					}
				}
				if invalid {
					break
				}
				entries = append(entries, entry)
				orderedTags = append(orderedTags, entry.view.Tag)
			}
			if invalid {
				continue
			}

			// The first selected node is the entry and dials directly. Each later
			// node gets a cloned outbound whose detour points at the previous hop;
			// only the last clone is exposed under the group ID.
			raws := make([]json.RawMessage, 0, len(entries)-1)
			endpointRaws := make([]json.RawMessage, 0, len(entries)-1)
			previousTag := entries[0].view.Tag
			buildFailed := false
			for hop := 1; hop < len(entries); hop++ {
				hopTag := g.ID
				if hop < len(entries)-1 {
					hopTag = allocChainHopTag(g.ID, hop+1)
				}
				rewritten, err := rewriteOutboundTagDetourAndResolver(entries[hop].outboundJSON, hopTag, previousTag, "")
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("chain outbound %q skipped: apply hop %d via %q: %v", g.ID, hop+1, previousTag, err))
					buildFailed = true
					break
				}
				if entries[hop].endpoint {
					endpointRaws = append(endpointRaws, rewritten)
				} else {
					raws = append(raws, rewritten)
				}
				previousTag = hopTag
			}
			if buildFailed {
				continue
			}
			validOutbounds[strings.ToLower(g.ID)] = g.ID
			displayName := strings.TrimSpace(g.Name)
			if displayName == "" {
				displayName = g.ID
			}
			compiledCustoms[idx] = customCompiled{
				raws:         raws,
				endpointRaws: endpointRaws,
				view: GroupView{
					ID:              g.ID,
					Name:            displayName,
					Type:            "chain",
					ConfiguredNodes: trimGroupNodeRefs(g.Nodes),
					Members:         append([]string(nil), orderedTags...),
					Selected:        orderedTags[len(orderedTags)-1],
					Node:            orderedTags[len(orderedTags)-1],
					Via:             orderedTags[len(orderedTags)-2],
				},
			}
			continue
		}
		if typ != config.OutboundTypeAuto && typ != config.OutboundTypeSelect {
			continue
		}
		effectiveMode := normalizeGroupSelectionMode(g)
		configuredNodes := trimGroupNodeRefs(g.Nodes)
		members := filterPoolNodes(pool, g, &warnings)
		if len(members) == 0 {
			warnings = append(warnings, fmt.Sprintf("custom outbound %q matched 0 nodes and was omitted", g.ID))
			continue
		}
		validOutbounds[strings.ToLower(g.ID)] = g.ID
		displayName := strings.TrimSpace(g.Name)
		if displayName == "" {
			displayName = g.ID
		}

		if typ == config.OutboundTypeAuto {
			raw, _ := json.Marshal(map[string]any{
				"type":                        "urltest",
				"tag":                         g.ID,
				"outbounds":                   members,
				"url":                         DefaultURLTestURL,
				"interval":                    DefaultURLTestInterval,
				"idle_timeout":                DefaultURLTestIdleTimeout,
				"tolerance":                   DefaultURLTestTolerance,
				"interrupt_exist_connections": true,
			})
			compiledCustoms[idx] = customCompiled{
				raws: []json.RawMessage{raw},
				view: GroupView{
					ID:              g.ID,
					Name:            displayName,
					Type:            "urltest",
					Mode:            effectiveMode,
					ConfiguredNodes: configuredNodes,
					Members:         members,
					Selected:        members[0],
				},
			}
		} else {
			selTarget := pickSelectedMember(local.Selected[g.ID], "", members)
			selections[g.ID] = selTarget
			obj := map[string]any{
				"type":                        "selector",
				"tag":                         g.ID,
				"outbounds":                   members,
				"default":                     selTarget,
				"interrupt_exist_connections": true,
			}
			raw, _ := json.Marshal(obj)
			compiledCustoms[idx] = customCompiled{
				raws: []json.RawMessage{raw},
				view: GroupView{
					ID:              g.ID,
					Name:            displayName,
					Type:            "selector",
					Mode:            effectiveMode,
					ConfiguredNodes: configuredNodes,
					Members:         members,
					Selected:        selTarget,
				},
			}
		}
	}

	resolveExistingOutbound := func(ref string) (string, bool) {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" {
			return "", false
		}
		if canonical, ok := validOutbounds[strings.ToLower(trimmed)]; ok {
			return canonical, true
		}
		if e, ok := findPoolNode(trimmed); ok {
			return e.view.Tag, true
		}
		return "", false
	}

	// Iteratively resolve detour outbounds so valid chains (A via B via auto)
	// work while missing targets, self-loops, or cycles (A via B, B via A) are
	// safely rejected into Warnings.
	type pendingDetour struct {
		idx int
		cfg config.OutboundGroupConfig
	}
	var pendingDetours []pendingDetour
	for idx, g := range cfg.Outbounds {
		if strings.ToLower(strings.TrimSpace(g.Type)) == config.OutboundTypeDetour {
			pendingDetours = append(pendingDetours, pendingDetour{idx: idx, cfg: g})
		}
	}

	detourViaGraph := make(map[string]string) // lower(detourTag) -> lower(viaTag)
	hasDetourCycle := func(newTagLower, viaTagLower string) bool {
		cur := viaTagLower
		for step := 0; step <= len(cfg.Outbounds)+2; step++ {
			if cur == newTagLower {
				return true
			}
			next, ok := detourViaGraph[cur]
			if !ok {
				return false
			}
			cur = next
		}
		return true
	}

	for len(pendingDetours) > 0 {
		progressed := false
		var nextPending []pendingDetour
		for _, item := range pendingDetours {
			g := item.cfg
			idLower := strings.ToLower(g.ID)
			targetNode, nodeOK := findPoolNode(g.Node)
			if !nodeOK {
				warnings = append(warnings, fmt.Sprintf("detour outbound %q skipped: target node %q not found in active pool", g.ID, g.Node))
				progressed = true
				continue
			}
			viaRaw := strings.TrimSpace(g.Via)
			if strings.EqualFold(viaRaw, "block") || strings.EqualFold(viaRaw, "reject") {
				warnings = append(warnings, fmt.Sprintf("detour outbound %q skipped: invalid via target %q", g.ID, g.Via))
				progressed = true
				continue
			}
			if strings.EqualFold(viaRaw, g.ID) || strings.EqualFold(viaRaw, targetNode.view.Tag) || strings.EqualFold(viaRaw, targetNode.view.ID) {
				warnings = append(warnings, fmt.Sprintf("detour outbound %q skipped: self-loop on via %q", g.ID, g.Via))
				progressed = true
				continue
			}
			viaCanonical, viaOK := resolveExistingOutbound(viaRaw)
			if !viaOK {
				nextPending = append(nextPending, item)
				continue
			}
			if hasDetourCycle(idLower, strings.ToLower(viaCanonical)) {
				warnings = append(warnings, fmt.Sprintf("detour outbound %q skipped: circular detour chain via %q", g.ID, viaCanonical))
				progressed = true
				continue
			}

			// Note: sing-box DetourDialer forbids `"detour": "direct"` on an
			// empty direct outbound ("detour to an empty direct outbound makes no sense");
			// omitting detour dials directly as intended.
			injectDetour := viaCanonical
			if strings.EqualFold(viaCanonical, "direct") {
				injectDetour = ""
			}
			clonedJSON, err := rewriteOutboundTagDetourAndResolver(targetNode.outboundJSON, g.ID, injectDetour, "")
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("detour outbound %q skipped: %v", g.ID, err))
				progressed = true
				continue
			}
			validOutbounds[idLower] = g.ID
			detourViaGraph[idLower] = strings.ToLower(viaCanonical)
			displayName := strings.TrimSpace(g.Name)
			if displayName == "" {
				displayName = g.ID
			}
			compiledCustoms[item.idx] = customCompiled{
				raws:         optionalRaw(!targetNode.endpoint, clonedJSON),
				endpointRaws: optionalRaw(targetNode.endpoint, clonedJSON),
				view: GroupView{
					ID:       g.ID,
					Name:     displayName,
					Type:     "detour",
					Selected: targetNode.view.Tag,
					Node:     targetNode.view.Tag,
					Via:      viaCanonical,
				},
			}
			progressed = true
		}
		if !progressed {
			for _, unresolved := range nextPending {
				warnings = append(warnings, fmt.Sprintf(
					"detour outbound %q skipped: via %q is missing, empty, or forms a cycle",
					unresolved.cfg.ID, unresolved.cfg.Via,
				))
			}
			break
		}
		pendingDetours = nextPending
	}

	var customGroupTags []string
	for idx := range cfg.Outbounds {
		if cc, ok := compiledCustoms[idx]; ok {
			outboundsJSON = append(outboundsJSON, cc.raws...)
			endpointsJSON = append(endpointsJSON, cc.endpointRaws...)
			groupViews = append(groupViews, cc.view)
			customGroupTags = append(customGroupTags, cc.view.ID)
		}
	}

	// 4. Main "proxy" selector (omitted when pool has 0 nodes so sing-box never
	// receives an empty selector). Under proxy_fail_closed (default) an empty
	// pool renders proxy-intended routes/DNS as reject; legacy opt-out degrades
	// them to direct.
	mainOutbound := "direct"
	if len(allNodeTags) > 0 {
		proxyMembers := make([]string, 0, 2+len(customGroupTags)+len(allNodeTags))
		seenMember := make(map[string]struct{})
		addProxyMember := func(t string) {
			if t == "" {
				return
			}
			if _, dup := seenMember[t]; dup {
				return
			}
			seenMember[t] = struct{}{}
			proxyMembers = append(proxyMembers, t)
		}
		addProxyMember("auto")
		for _, ct := range customGroupTags {
			addProxyMember(ct)
		}
		if !failClosed {
			addProxyMember("direct")
		}
		for _, nt := range allNodeTags {
			addProxyMember(nt)
		}

		// A synced main_outbound in vane.yaml is authoritative across devices;
		// local.json remains the backwards-compatible fallback for configs that
		// have not recorded a synced preference yet.
		syncedMain := strings.TrimSpace(cfg.MainOutbound)
		proxySelected := ""
		if syncedMain != "" {
			for _, m := range proxyMembers {
				if strings.EqualFold(m, syncedMain) {
					proxySelected = m
					break
				}
			}
			if proxySelected == "" {
				warnings = append(warnings, fmt.Sprintf(
					"main_outbound %q is unavailable in the active proxy selector; using device-local main outbound instead",
					syncedMain,
				))
			}
		}
		if proxySelected == "" {
			proxySelected = pickSelectedMember(local.Selected["proxy"], local.MainOutbound, proxyMembers)
		}
		selections["proxy"] = proxySelected
		proxyRaw, _ := json.Marshal(map[string]any{
			"type":                        "selector",
			"tag":                         "proxy",
			"outbounds":                   proxyMembers,
			"default":                     proxySelected,
			"interrupt_exist_connections": true,
		})
		// Insert "proxy" right after "direct" for clean outbound ordering.
		outboundsJSON = append(
			[]json.RawMessage{outboundsJSON[0], proxyRaw},
			outboundsJSON[1:]...,
		)
		groupViews = append(
			[]GroupView{{
				ID:       "proxy",
				Name:     "主出口",
				Type:     "selector",
				Builtin:  true,
				Members:  proxyMembers,
				Selected: proxySelected,
			}},
			groupViews...,
		)
		validOutbounds["proxy"] = "proxy"
		mainOutbound = "proxy"
	} else if failClosed {
		if local.Mode == config.ModeDirect {
			mainOutbound = "direct"
		} else {
			mainOutbound = "block"
			warnings = append(warnings, "active node pool is empty (0 nodes); proxy-intended routes and DNS are blocked (proxy_fail_closed)")
		}
	} else {
		warnings = append(warnings, "active node pool is empty (0 nodes); omitted proxy selector and degraded proxy routes to direct")
	}

	// Append all pool node outbounds.
	for _, entry := range pool {
		if entry.endpoint {
			endpointsJSON = append(endpointsJSON, entry.outboundJSON)
		} else {
			outboundsJSON = append(outboundsJSON, entry.outboundJSON)
		}
	}

	// 5. Tailscale & TUN state detection.
	winTUN := platform == PlatformWindows && local.TakeoverEnabled && local.TakeoverMethod == config.TakeoverTUN
	andTUN := platform == PlatformAndroid && in.AndroidTUN
	isTUN := winTUN || andTUN

	winTailscale := platform == PlatformWindows && in.HostNet.TailscaleActive
	// With neither an auth key nor saved state tsnet enters interactive login;
	// its AuthURL is delivered through PlatformInterface.SendNotification.
	andTailscale := platform == PlatformAndroid && in.AndroidTailscale.Armed

	tailscaleMode := ""
	magicSuffix := ""
	if winTailscale {
		tailscaleMode = "windows-host"
		magicSuffix = normalizeDomainSuffix(in.HostNet.MagicDNSSuffix)
	} else if andTailscale {
		tailscaleMode = "android-endpoint"
		magicSuffix = normalizeDomainSuffix(in.AndroidTailscale.MagicDNSSuffix)
		if magicSuffix == "" {
			magicSuffix = normalizeDomainSuffix(local.Tailscale.MagicDNSSuffix)
		}
		hostname := strings.TrimSpace(in.AndroidTailscale.Hostname)
		if hostname == "" {
			hostname = strings.TrimSpace(local.Tailscale.Hostname)
		}
		if hostname == "" {
			hostname = config.DefaultTailscaleHostname
		}
		stateDir := strings.TrimSpace(in.AndroidTailscale.StateDirectory)
		if stateDir == "" {
			stateDir = "tailscale"
		}
		epObj := map[string]any{
			"type":            "tailscale",
			"tag":             TailscaleEndpointTag,
			"state_directory": stateDir,
			"hostname":        hostname,
			"accept_routes":   in.AndroidTailscale.AcceptRoutes,
		}
		// sing-box 1.14 resolves an omitted taildrop_directory relative to
		// filemanager's base path ("/Taildrop" on Android), which is read-only.
		// Always provide an app-private writable directory explicitly.
		taildropDir := strings.TrimSpace(in.AndroidTailscale.TaildropDirectory)
		if taildropDir == "" {
			cleanState := strings.TrimRight(strings.TrimSpace(stateDir), `/\`)
			if cleanState != "" {
				taildropDir = cleanState + "/Taildrop"
			} else {
				taildropDir = "tailscale/Taildrop"
			}
		}
		epObj["taildrop_directory"] = taildropDir
		if in.AndroidTailscale.Ephemeral {
			epObj["ephemeral"] = true
		}
		if node := strings.TrimSpace(in.AndroidTailscale.ExitNode); node != "" {
			epObj["exit_node"] = node
		}
		if in.AndroidTailscale.ExitNodeAllowLANAccess {
			epObj["exit_node_allow_lan_access"] = true
		}
		if control := strings.TrimSpace(in.AndroidTailscale.ControlURL); control != "" && control != "https://controlplane.tailscale.com" {
			epObj["control_url"] = control
		}
		if upstream := strings.TrimSpace(in.AndroidTailscale.Upstream); upstream != "" && upstream != "direct" {
			epObj["detour"] = upstream
		}
		if authKey := strings.TrimSpace(in.AndroidTailscale.AuthKey); authKey != "" {
			epObj["auth_key"] = authKey
		}
		epRaw, _ := json.Marshal(epObj)
		endpointsJSON = append(endpointsJSON, epRaw)
		validOutbounds[TailscaleEndpointTag] = TailscaleEndpointTag
	}

	// 6. Compile user routes (platform-filtered app:, verified .srs rulesets,
	// empty-condition skip safeguard, and dangling target fallback).
	flatPolicy := len(cfg.Rules) > 0
	var (
		effectiveRoutes []config.RouteRuleConfig
		routeFlatMaps   []map[string]int
		targetCounts    []RuleTargetCount
	)
	if flatPolicy {
		// User data is one flat ordered table. Coalesce only adjacent enabled
		// rows with the same target into one OR matcher for sing-box; row order
		// and per-row targets remain the source of truth and Explain reports the
		// exact original row number.
		for i, row := range cfg.Rules {
			if row.Disabled {
				continue
			}
			last := len(effectiveRoutes) - 1
			if last < 0 || effectiveRoutes[last].To != row.To {
				effectiveRoutes = append(effectiveRoutes, config.RouteRuleConfig{Match: config.MatchList{row.Value}, To: row.To})
				routeFlatMaps = append(routeFlatMaps, make(map[string]int))
				last++
			} else {
				effectiveRoutes[last].Match = append(effectiveRoutes[last].Match, row.Value)
			}
			if _, seen := routeFlatMaps[last][row.Value]; !seen {
				routeFlatMaps[last][row.Value] = i
			}
			found := false
			for ti := range targetCounts {
				if targetCounts[ti].Target == row.To {
					targetCounts[ti].Count++
					found = true
					break
				}
			}
			if !found {
				targetCounts = append(targetCounts, RuleTargetCount{Target: row.To, Count: 1})
			}
		}
	} else {
		effectiveRoutes = cfg.Routes
		if cfg.Routing != nil {
			effectiveRoutes = cfg.Routing.Flatten()
		}
	}
	routeViews := make([]RouteView, 0, len(effectiveRoutes))
	var compiledUserRoutes []compiledUserRoute

	resolveRouteTarget := func(rawTo string, ruleIdx int) (action string, effective string, degraded bool) {
		trimmed := strings.TrimSpace(rawTo)
		switch strings.ToLower(trimmed) {
		case "block", "reject":
			return "reject", "block", false
		case "direct":
			return "route", "direct", false
		case "proxy":
			if mainOutbound == "proxy" {
				return "route", "proxy", false
			}
			if failClosed {
				return "reject", "block", true
			}
			return "route", "direct", true
		default:
			if canonical, ok := resolveExistingOutbound(trimmed); ok {
				return "route", canonical, false
			}
			if failClosed {
				warnings = append(warnings, fmt.Sprintf(
					"routes[%d] target %q is unavailable or empty; rejected (proxy_fail_closed)",
					ruleIdx, trimmed,
				))
				return "reject", "block", true
			}
			warnings = append(warnings, fmt.Sprintf(
				"routes[%d] target %q is unavailable or empty; degraded to %q",
				ruleIdx, trimmed, mainOutbound,
			))
			return "route", mainOutbound, true
		}
	}

	for idx, r := range effectiveRoutes {
		exclCopy := append(config.MatchList(nil), r.Exclude...)
		if r.Disabled {
			routeViews = append(routeViews, RouteView{
				Index:            idx,
				Group:            r.Group,
				Match:            append(config.MatchList(nil), r.Match...),
				Exclude:          exclCopy,
				ConfiguredTarget: r.To,
				EffectiveTarget:  r.To,
				Action:           "skipped",
				Disabled:         true,
				Skipped:          true,
				SkipReason:       "disabled",
			})
			continue
		}

		cond, hadOtherPlatformApp := compileMatchList(r.Match, platform, rsReg, &warnings, idx)
		if cond.isEmpty() {
			reason := "no active match conditions remaining on platform " + platform
			if !hadOtherPlatformApp {
				warnings = append(warnings, fmt.Sprintf("routes[%d] skipped: %s", idx, reason))
			}
			routeViews = append(routeViews, RouteView{
				Index:            idx,
				Group:            r.Group,
				Match:            append(config.MatchList(nil), r.Match...),
				Exclude:          exclCopy,
				ConfiguredTarget: r.To,
				EffectiveTarget:  r.To,
				Action:           "skipped",
				Skipped:          true,
				SkipReason:       reason,
			})
			continue
		}

		var excludeCond compiledCondition
		if len(r.Exclude) > 0 {
			excludeCond, _ = compileMatchList(r.Exclude, platform, rsReg, &warnings, idx)
		}

		act, eff, deg := resolveRouteTarget(r.To, idx)
		rv := RouteView{
			Index:            idx,
			Group:            r.Group,
			Match:            append(config.MatchList(nil), r.Match...),
			Exclude:          exclCopy,
			ConfiguredTarget: r.To,
			EffectiveTarget:  eff,
			Action:           act,
			Degraded:         deg,
		}
		routeViews = append(routeViews, rv)
		var flatIdx map[string]int
		if flatPolicy && idx < len(routeFlatMaps) {
			flatIdx = routeFlatMaps[idx]
		}
		compiledUserRoutes = append(compiledUserRoutes, compiledUserRoute{
			view:        rv,
			cond:        cond,
			excludeCond: excludeCond,
			flatIndexes: flatIdx,
		})
	}

	// 7. Built-in private & cn rulesets (optional if AssetsDir has them; missing
	// built-in rulesets in minimal unit tests without AssetsDir do not crash).
	warnBuiltinSRS := strings.TrimSpace(in.AssetsDir) != ""
	var privateRuleSets, privateDNSRuleSets []string
	if !cfg.ExplicitRouting {
		privateRuleSets = rsReg.resolve("private", warnBuiltinSRS)
		privateDNSRuleSets = rsReg.resolveDomainOnly("private", false)
	}

	var cnRuleSets, cnDNSRuleSets []string
	if local.Mode == config.ModeRule && !cfg.ExplicitRouting {
		cnRuleSets = rsReg.resolve("cn", warnBuiltinSRS)
		cnDNSRuleSets = rsReg.resolveDomainOnly("cn", false)
	}

	// 8. Assemble Inbounds (mixed + optional Windows/Android TUN).
	var inboundsJSON []map[string]any
	if !in.DisableMixedInbound && local.MixedPort > 0 {
		listenAddr := strings.TrimSpace(in.ListenAddr)
		if listenAddr == "" {
			if local.AllowLan {
				listenAddr = "0.0.0.0"
			} else {
				listenAddr = "127.0.0.1"
			}
		}
		inboundsJSON = append(inboundsJSON, map[string]any{
			"type":        "mixed",
			"tag":         "mixed-in",
			"listen":      listenAddr,
			"listen_port": local.MixedPort,
		})
	}

	if winTUN {
		stack := strings.TrimSpace(in.TUNStack)
		if stack == "" {
			stack = "mixed"
		}
		excludes := normalizePrefixStrings(in.HostNet.TUNExcludePrefixes)
		if winTailscale {
			excludes = ensureTailscaleExcludes(excludes)
		}
		tunMap := map[string]any{
			"type":         "tun",
			"tag":          "tun-in",
			"address":      []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
			"mtu":          DefaultTUNMTU,
			"auto_route":   true,
			"strict_route": true,
			"stack":        stack,
		}
		if len(excludes) > 0 {
			tunMap["route_exclude_address"] = excludes
		}
		inboundsJSON = append(inboundsJSON, tunMap)
	} else if andTUN {
		stack := strings.TrimSpace(in.TUNStack)
		if stack == "" {
			stack = "gvisor"
		}
		tunMap := map[string]any{
			"type":       "tun",
			"tag":        "tun-in",
			"address":    []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
			"mtu":        DefaultTUNMTU,
			"auto_route": true,
			"stack":      stack,
		}
		if len(local.SplitTunnelApps) > 0 {
			if local.SplitTunnelMode == config.SplitTunnelInclude {
				tunMap["include_package"] = local.SplitTunnelApps
			} else {
				tunMap["exclude_package"] = local.SplitTunnelApps
			}
		}
		if !in.DisableMixedInbound && local.MixedPort > 0 {
			tunMap["platform"] = map[string]any{
				"http_proxy": map[string]any{
					"enabled":       true,
					"server":        "127.0.0.1",
					"server_port":   local.MixedPort,
					"bypass_domain": defaultAndroidHTTPProxyBypass,
				},
			}
		}
		inboundsJSON = append(inboundsJSON, tunMap)
	}

	// 9. Assemble Native DNS Servers & DNS Rules.
	var dnsServers []map[string]any
	if mainOutbound == "proxy" || !failClosed {
		remoteDNS := map[string]any{
			"type":        "https",
			"tag":         RemoteDNSTag,
			"server":      "1.1.1.1",
			"server_port": 443,
		}
		if mainOutbound == "proxy" {
			remoteDNS["detour"] = "proxy"
		}
		dnsServers = append(dnsServers, remoteDNS)
	}
	dnsServers = append(dnsServers,
		map[string]any{
			"type":        "https",
			"tag":         DirectDNSTag,
			"server":      "223.5.5.5",
			"server_port": 443,
		},
		map[string]any{
			"type": "local",
			"tag":  LocalDNSTag,
		},
	)
	if len(providerPSNSServers) > 0 {
		dnsServers = append(dnsServers, providerPSNSServers...)
	}

	// Route-target DNS alignment: a route that sends matching domains through a
	// non-default outbound (for example a fixed residential node or a custom
	// group) gets its own DoH server whose detour is that same outbound. This
	// keeps DNS resolution on the same exit as the TCP/UDP flow instead of
	// resolving everything through the main "proxy" selector.
	var routeDNSServers []map[string]any
	routeDNSServerTags := make(map[string]string)
	getRouteDNSServer := func(target string) string {
		target = strings.TrimSpace(target)
		if target == "" {
			return ""
		}
		if strings.EqualFold(target, "proxy") {
			return RemoteDNSTag
		}
		key := strings.ToLower(target)
		if tag, ok := routeDNSServerTags[key]; ok {
			return tag
		}
		base := "dns-route-" + sanitizeDNSTagToken(target)
		candidate := base
		for seq := 1; ; seq++ {
			lower := strings.ToLower(candidate)
			if _, taken := usedDNSTags[lower]; !taken {
				usedDNSTags[lower] = struct{}{}
				break
			}
			candidate = fmt.Sprintf("%s-%d", base, seq)
		}
		routeDNSServerTags[key] = candidate
		routeDNSServers = append(routeDNSServers, map[string]any{
			"type":        "https",
			"tag":         candidate,
			"server":      "1.1.1.1",
			"server_port": 443,
			"detour":      target,
		})
		return candidate
	}

	if winTailscale {
		if iface := strings.TrimSpace(in.HostNet.TailscaleInterface); iface != "" {
			dnsServers = append(dnsServers, map[string]any{
				"type":           "udp",
				"tag":            TailscaleDNSTag,
				"server":         "100.100.100.100",
				"server_port":    53,
				"bind_interface": iface,
			})
		} else {
			dnsServers = append(dnsServers, map[string]any{
				"type": "local",
				"tag":  TailscaleDNSTag,
			})
		}
	} else if andTailscale {
		dnsServers = append(dnsServers, map[string]any{
			"type":     "tailscale",
			"tag":      TailscaleDNSTag,
			"endpoint": TailscaleEndpointTag,
		})
	}

	proxyBlocked := failClosed && mainOutbound != "proxy" && local.Mode != config.ModeDirect
	fakeIPEnabled := isTUN && local.Mode != config.ModeDirect
	if isTUN {
		dnsServers = append(dnsServers, map[string]any{
			"type":        "fakeip",
			"tag":         FakeIPDNSTag,
			"inet4_range": "198.18.0.0/15",
			"inet6_range": "fc00::/18",
		})
	}

	var dnsRules []map[string]any
	if winTailscale || andTailscale {
		tsSuffixes := tailscaleDomainSuffixes(magicSuffix)
		dnsRules = append(dnsRules, map[string]any{
			"domain_suffix": tsSuffixes,
			"action":        "route",
			"server":        TailscaleDNSTag,
		})
	}

	dnsRules = append(dnsRules, map[string]any{
		"domain":        []string{"localhost"},
		"domain_suffix": []string{".local", ".lan", ".internal", ".home.arpa"},
		"action":        "route",
		"server":        LocalDNSTag,
	})
	if winTailscale {
		// Route unqualified single-label hostnames (e.g. bare MagicDNS peer name "node-a"
		// sent directly to TUN :53 without Windows suffix expansion) to dns-tailscale
		// (or its local fallback) ahead of Fake-IP so they never receive 198.18.0.0/15.
		dnsRules = append(dnsRules, map[string]any{
			"domain_regex": []string{"^[^.]+$"},
			"action":       "route",
			"server":       TailscaleDNSTag,
		})
	}
	if len(privateDNSRuleSets) > 0 {
		dnsRules = append(dnsRules, map[string]any{
			"rule_set": privateDNSRuleSets,
			"action":   "route",
			"server":   LocalDNSTag,
		})
	}

	dnsFinal := DirectDNSTag
	switch local.Mode {
	case config.ModeDirect:
		dnsFinal = DirectDNSTag

	case config.ModeGlobal:
		if fakeIPEnabled && !proxyBlocked {
			dnsRules = append(dnsRules,
				map[string]any{
					"query_type": []string{"HTTPS", "SVCB"},
					"action":     "predefined",
					"rcode":      "NOERROR",
				},
				map[string]any{
					"query_type": []string{"A", "AAAA"},
					"action":     "route",
					"server":     FakeIPDNSTag,
				},
			)
		}
		if mainOutbound == "proxy" {
			dnsFinal = RemoteDNSTag
		} else {
			dnsFinal = DirectDNSTag
		}

	default: // ModeRule
		for _, cr := range compiledUserRoutes {
			if cr.view.Action == "reject" {
				if dnsRule, ok := buildDNSRuleMap(cr.cond, cr.excludeCond, "reject", ""); ok {
					dnsRules = append(dnsRules, dnsRule)
				}
				continue
			}
			if strings.EqualFold(cr.view.EffectiveTarget, "direct") {
				if dnsRule, ok := buildDNSRuleMap(cr.cond, cr.excludeCond, "route", DirectDNSTag); ok {
					dnsRules = append(dnsRules, dnsRule)
				}
			} else if cr.view.EffectiveTarget == TailscaleEndpointTag && (winTailscale || andTailscale) {
				if dnsRule, ok := buildDNSRuleMap(cr.cond, cr.excludeCond, "route", TailscaleDNSTag); ok {
					dnsRules = append(dnsRules, dnsRule)
				}
			} else if cr.view.Action == "route" && strings.TrimSpace(cr.view.EffectiveTarget) != "" {
				// Custom nodes/groups (and explicit "proxy") resolve through the same
				// outbound that carries their traffic. Domain-only rules whose
				// destination is an IP/CIDR still fall through to the final DNS server.
				if server := getRouteDNSServer(cr.view.EffectiveTarget); server != "" {
					if dnsRule, ok := buildDNSRuleMap(cr.cond, cr.excludeCond, "route", server); ok {
						dnsRules = append(dnsRules, dnsRule)
					}
				}
			}
		}
		if mainOutbound == "proxy" {
			if fakeIPEnabled {
				dnsRules = append(dnsRules,
					map[string]any{
						"domain_suffix": googlePlayCNDomainSuffixes,
						"query_type":    []string{"HTTPS", "SVCB"},
						"action":        "predefined",
						"rcode":         "NOERROR",
					},
					map[string]any{
						"domain_suffix": googlePlayCNDomainSuffixes,
						"query_type":    []string{"A", "AAAA"},
						"action":        "route",
						"server":        FakeIPDNSTag,
					},
				)
			}
			dnsRules = append(dnsRules, map[string]any{
				"domain_suffix": googlePlayCNDomainSuffixes,
				"action":        "route",
				"server":        RemoteDNSTag,
			})
		} else if proxyBlocked {
			// These CN delivery domains are proxy-intended by the built-in
			// legacy policy. Reject them before the CN direct fallback below
			// instead of letting an empty proxy pool expose them directly.
			dnsRules = append(dnsRules, map[string]any{
				"domain_suffix": googlePlayCNDomainSuffixes,
				"action":        "reject",
			})
		}
		if len(cnDNSRuleSets) > 0 {
			dnsRules = append(dnsRules, map[string]any{
				"rule_set": cnDNSRuleSets,
				"action":   "route",
				"server":   DirectDNSTag,
			})
		}
		if fakeIPEnabled && !proxyBlocked {
			dnsRules = append(dnsRules,
				map[string]any{
					"query_type": []string{"HTTPS", "SVCB"},
					"action":     "predefined",
					"rcode":      "NOERROR",
				},
				map[string]any{
					"query_type": []string{"A", "AAAA"},
					"action":     "route",
					"server":     FakeIPDNSTag,
				},
			)
		}
		if mainOutbound == "proxy" {
			dnsFinal = RemoteDNSTag
		} else {
			dnsFinal = DirectDNSTag
		}
	}
	if proxyBlocked {
		// Catch-all only after every direct/Tailscale/private rule has been
		// emitted: direct-classified DNS keeps resolving directly, while any
		// proxy-intended query is rejected instead of leaking to dns-direct.
		dnsRules = append(dnsRules, map[string]any{"action": "reject"})
	}

	if len(routeDNSServers) > 0 {
		dnsServers = append(dnsServers, routeDNSServers...)
	}

	// 10. Assemble Native Route Rules & Rule Sets (zero legacy outbounds).
	// Hijack port 53 immediately before sniff so both UDP and TCP DNS hit Fake-IP in 0ms;
	// on TUN, fast-reject DoT (:853) probes to virtual TUN peer DNS IPs so Android
	// opportunistic Private DNS falls back immediately to port 53 instead of timing out.
	routeRules := []map[string]any{
		{"port": 53, "action": "hijack-dns"},
	}
	if isTUN {
		routeRules = append(routeRules, map[string]any{
			"ip_cidr": []string{TUNIPv4PeerDNS + "/32", TUNIPv6PeerDNS + "/128"},
			"port":    853,
			"action":  "reject",
			"no_drop": true,
		})
	}
	routeRules = append(routeRules,
		map[string]any{"action": "sniff"},
		map[string]any{"protocol": "dns", "action": "hijack-dns"},
	)

	if andTailscale {
		routeRules = append(routeRules,
			map[string]any{
				"domain_suffix": tailscaleDomainSuffixes(magicSuffix),
				"action":        "route",
				"outbound":      TailscaleEndpointTag,
			},
			map[string]any{
				"ip_cidr":  []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"},
				"action":   "route",
				"outbound": TailscaleEndpointTag,
			},
		)
	} else if winTailscale {
		routeRules = append(routeRules,
			map[string]any{
				"domain_suffix": tailscaleDomainSuffixes(magicSuffix),
				"action":        "route",
				"outbound":      "direct",
			},
			map[string]any{
				"ip_cidr":  []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"},
				"action":   "route",
				"outbound": "direct",
			},
		)
	}

	// Legacy configs receive an implicit LAN/loopback bypass. Explicit configs
	// install only the routes they declare, including any private-network pack.
	if !cfg.ExplicitRouting {
		routeRules = append(routeRules, map[string]any{
			"ip_is_private": true,
			"action":        "route",
			"outbound":      "direct",
		})
		if len(privateRuleSets) > 0 {
			routeRules = append(routeRules, map[string]any{
				"rule_set": privateRuleSets,
				"action":   "route",
				"outbound": "direct",
			})
		}
	}

	routeFinal := mainOutbound
	switch local.Mode {
	case config.ModeDirect:
		routeFinal = "direct"

	case config.ModeGlobal:
		routeFinal = mainOutbound

	default: // ModeRule
		for _, cr := range compiledUserRoutes {
			routeRules = append(routeRules, buildRouteRuleMap(cr.cond, cr.excludeCond, cr.view.Action, cr.view.EffectiveTarget))
		}
		if mainOutbound == "proxy" && !cfg.ExplicitRouting {
			routeRules = append(routeRules, map[string]any{
				"domain_suffix": googlePlayCNDomainSuffixes,
				"action":        "route",
				"outbound":      mainOutbound,
			})
		} else if proxyBlocked && !cfg.ExplicitRouting {
			// Keep the built-in China-ROM Play delivery domains proxy-intended
			// even when the proxy pool is empty; reject them before the CN
			// direct rules below so they cannot silently fall through.
			routeRules = append(routeRules, map[string]any{
				"domain_suffix": googlePlayCNDomainSuffixes,
				"action":        "reject",
			})
		}
		if len(cnRuleSets) > 0 && !cfg.ExplicitRouting {
			routeRules = append(routeRules, map[string]any{
				"rule_set": cnRuleSets,
				"action":   "route",
				"outbound": "direct",
			})
		}
		routeFinal = mainOutbound
	}
	if routeFinal == "block" {
		// sing-box requires route.final to name a real outbound. The catch-all
		// reject rule below is evaluated before final and makes the placeholder
		// unreachable, while direct rules above keep working normally.
		routeFinal = "direct"
	}
	if proxyBlocked {
		routeRules = append(routeRules, map[string]any{"action": "reject"})
	}

	if isTUN && local.Mode != config.ModeDirect && mainOutbound == "proxy" && allPoolEntriesDisableUDP(pool) {
		routeRules = append(routeRules, map[string]any{
			"network": "udp",
			"port":    443,
			"action":  "reject",
		})
	}

	var ruleSetsJSON []map[string]any
	for _, rs := range rsReg.ordered {
		ruleSetsJSON = append(ruleSetsJSON, map[string]any{
			"type":   "local",
			"tag":    rs.Tag,
			"format": "binary",
			"path":   rs.Path,
		})
	}

	routeMap := map[string]any{
		"rules":                   routeRules,
		"final":                   routeFinal,
		"default_domain_resolver": DirectDNSTag,
	}
	if len(ruleSetsJSON) > 0 {
		routeMap["rule_set"] = ruleSetsJSON
	}
	if isTUN {
		routeMap["auto_detect_interface"] = true
		if platform == PlatformAndroid {
			routeMap["find_process"] = true
		}
	}

	rootDoc := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"dns": map[string]any{
			"servers":         dnsServers,
			"rules":           dnsRules,
			"final":           dnsFinal,
			"strategy":        "prefer_ipv4",
			"reverse_mapping": true,
		},
		"outbounds": outboundsJSON,
		"route":     routeMap,
	}
	if len(inboundsJSON) > 0 {
		rootDoc["inbounds"] = inboundsJSON
	}
	if len(endpointsJSON) > 0 {
		rootDoc["endpoints"] = endpointsJSON
	}
	if cacheDB := strings.TrimSpace(in.CacheDBPath); cacheDB != "" {
		rootDoc["experimental"] = map[string]any{
			"cache_file": map[string]any{
				"enabled":      true,
				"path":         cacheDB,
				"store_fakeip": true,
			},
		}
	}

	rawJSON, err := json.MarshalIndent(rootDoc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("compiler: marshal sing-box options: %w", err)
	}

	parsedOpts, err := engine.UnmarshalOptions(ctx, rawJSON)
	if err != nil {
		return nil, fmt.Errorf("compiler: validate sing-box v1.14.9 options: %w", err)
	}

	groupMap := make(map[string]GroupView, len(groupViews))
	for _, gv := range groupViews {
		groupMap[strings.ToLower(gv.ID)] = gv
	}
	nodeTagMap := make(map[string]NodeView, len(nodeViews))
	for _, nv := range nodeViews {
		nodeTagMap[strings.ToLower(nv.Tag)] = nv
	}

	plan := &CompilePlan{
		Platform:        platform,
		Mode:            local.Mode,
		ExplicitRouting: cfg.ExplicitRouting,
		ProxyFailClosed: failClosed,
		TUNEnabled:      isTUN,
		FakeIPEnabled:   fakeIPEnabled,
		TailscaleMode:   tailscaleMode,
		MainOutbound:    mainOutbound,
		RawJSON:         rawJSON,
		Options:         parsedOpts,
		Nodes:           nodeViews,
		Groups:          groupViews,
		Routes:          routeViews,
		FlatRules:       flatPolicy,
		RuleCount:       len(cfg.Rules),
		RuleTargets:     targetCounts,
		RuleSets:        rsReg.ordered,
		Selections:      selections,
		Warnings:        warnings,
		compiledRoutes:  compiledUserRoutes,
		privateRuleSets: privateRuleSets,
		cnRuleSets:      cnRuleSets,
		magicDNSSuffix:  magicSuffix,
		groupMap:        groupMap,
		nodeTags:        nodeTagMap,
	}
	// Publish the same effective counts the white-box inspector shows, so an
	// exit row never counts configuration containers instead of real rules.
	for i, rv := range plan.Routes {
		if rv.Disabled || rv.Skipped {
			continue
		}
		if !ContainsRulesetReference(rv.Match) {
			// Materialized policies are already flat user-owned rows. Count them
			// directly instead of building the legacy white-box expansion view.
			count := len(rv.Match) - len(rv.Exclude)
			if count < 0 {
				count = 0
			}
			plan.Routes[i].RuleCount = count
			continue
		}
		if inspected, ierr := InspectRoute(plan, i, "", 1); ierr == nil {
			count := inspected.BuiltinTotal + len(inspected.AddedRules) - len(inspected.ExcludedRules)
			if count < 0 {
				count = 0
			}
			plan.Routes[i].RuleCount = count
		}
	}
	return plan, nil
}

func rewriteOutboundTagDetourAndResolver(raw json.RawMessage, tag string, detour string, domainResolver string) (json.RawMessage, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode outbound json: %w", err)
	}
	m["tag"] = tag
	if detour != "" {
		m["detour"] = detour
		if drStr, ok := m["domain_resolver"].(string); ok && strings.HasPrefix(drStr, ProviderPSNSDNSPrefix) {
			delete(m, "domain_resolver")
		}
	} else {
		delete(m, "detour")
		if domainResolver != "" && m["domain_resolver"] == nil {
			serverHost := ""
			if srvStr, _ := m["server"].(string); srvStr != "" {
				serverHost = srvStr
			} else if peers, ok := m["peers"].([]any); ok {
				for _, rawPeer := range peers {
					peer, _ := rawPeer.(map[string]any)
					addr, _ := peer["address"].(string)
					addr = strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(addr), "]"), "[")
					if addr == "" {
						continue
					}
					if _, ipErr := netip.ParseAddr(addr); ipErr != nil {
						serverHost = addr
						break
					}
				}
			}
			if serverHost != "" {
				cleanSrv := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(serverHost), "]"), "[")
				if _, ipErr := netip.ParseAddr(cleanSrv); ipErr != nil {
					m["domain_resolver"] = domainResolver
				}
			}
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("encode outbound json: %w", err)
	}
	return json.RawMessage(out), nil
}

func sanitizeDNSTagToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "provider"
	}
	return out
}

func validateProviderDNSServer(ctx context.Context, srvMap map[string]any) error {
	doc := map[string]any{
		"dns": map[string]any{
			"servers": []map[string]any{
				{
					"type":        "https",
					"tag":         DirectDNSTag,
					"server":      "223.5.5.5",
					"server_port": 443,
				},
				srvMap,
			},
			"final": DirectDNSTag,
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = engine.UnmarshalOptions(ctx, raw)
	return err
}

type poolEntry struct {
	view         NodeView
	udpDisabled  bool
	dialerProxy  string
	endpoint     bool
	outboundJSON json.RawMessage
}

func optionalRaw(include bool, raw json.RawMessage) []json.RawMessage {
	if !include {
		return nil
	}
	return []json.RawMessage{raw}
}

func allPoolEntriesDisableUDP(pool []poolEntry) bool {
	if len(pool) == 0 {
		return false
	}
	for _, entry := range pool {
		if !entry.udpDisabled {
			return false
		}
	}
	return true
}

func rawOutboundDisablesUDP(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var m struct {
		Network string `json:"network"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(m.Network), "tcp")
}

func normalizeGroupSelectionMode(g config.OutboundGroupConfig) string {
	m := strings.ToLower(strings.TrimSpace(g.Mode))
	switch m {
	case config.OutboundModeExclude:
		return config.OutboundModeExclude
	case config.OutboundModeInclude:
		return config.OutboundModeInclude
	default:
		if len(trimGroupNodeRefs(g.Nodes)) > 0 {
			return config.OutboundModeInclude
		}
		return ""
	}
}

func trimGroupNodeRefs(nodes []string) []string {
	if len(nodes) == 0 {
		return nil
	}
	out := make([]string, 0, len(nodes))
	for _, raw := range nodes {
		if t := strings.TrimSpace(raw); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func filterPoolNodes(pool []poolEntry, g config.OutboundGroupConfig, warnings *[]string) []string {
	mode := normalizeGroupSelectionMode(g)
	var selectedSet map[string]struct{}
	if cleanedNodes := trimGroupNodeRefs(g.Nodes); len(cleanedNodes) > 0 {
		selectedSet = make(map[string]struct{}, len(cleanedNodes))
		for _, ref := range cleanedNodes {
			selectedSet[ref] = struct{}{}
		}
	}

	matchesSelected := func(v NodeView) bool {
		if len(selectedSet) == 0 {
			return false
		}
		if _, ok := selectedSet[strings.TrimSpace(v.ID)]; ok {
			return true
		}
		if _, ok := selectedSet[strings.TrimSpace(v.Tag)]; ok {
			return true
		}
		if _, ok := selectedSet[strings.TrimSpace(v.Name)]; ok {
			return true
		}
		return false
	}

	var providerSet map[string]struct{}
	if len(g.Providers) > 0 {
		providerSet = make(map[string]struct{}, len(g.Providers))
		for _, pid := range g.Providers {
			if t := strings.ToLower(strings.TrimSpace(pid)); t != "" {
				providerSet[t] = struct{}{}
			}
		}
	}

	var regionSet map[string]struct{}
	if len(g.Regions) > 0 {
		regionSet = make(map[string]struct{}, len(g.Regions))
		for _, reg := range g.Regions {
			if t := strings.ToUpper(strings.TrimSpace(reg)); t != "" {
				regionSet[t] = struct{}{}
			}
		}
	}

	includeMatch := compileTextMatcher(g.Filter, g.ID, "filter", warnings)
	excludeMatch := compileTextMatcher(g.Exclude, g.ID, "exclude", warnings)

	var out []string
	for _, entry := range pool {
		switch mode {
		case config.OutboundModeExclude:
			if matchesSelected(entry.view) {
				continue
			}
		case config.OutboundModeInclude:
			if !matchesSelected(entry.view) {
				continue
			}
		}
		if len(providerSet) > 0 {
			if _, ok := providerSet[strings.ToLower(entry.view.SourceID)]; !ok {
				continue
			}
		}
		if len(regionSet) > 0 {
			if _, ok := regionSet[strings.ToUpper(entry.view.Region)]; !ok {
				continue
			}
		}
		if includeMatch != nil && !includeMatch(entry.view.Name, entry.view.Tag) {
			continue
		}
		if excludeMatch != nil && excludeMatch(entry.view.Name, entry.view.Tag) {
			continue
		}
		out = append(out, entry.view.Tag)
	}
	return out
}

func compileTextMatcher(pattern, groupID, field string, warnings *[]string) func(name, tag string) bool {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" {
		return nil
	}
	if re, err := regexp.Compile("(?i)(?:" + trimmed + ")"); err == nil {
		return func(name, tag string) bool {
			return re.MatchString(name) || re.MatchString(tag)
		}
	}
	if re, err := regexp.Compile(trimmed); err == nil {
		return func(name, tag string) bool {
			return re.MatchString(name) || re.MatchString(tag)
		}
	}
	*warnings = append(*warnings, fmt.Sprintf("outbound %q invalid %s regex %q; falling back to substring match", groupID, field, trimmed))
	lower := strings.ToLower(trimmed)
	return func(name, tag string) bool {
		return strings.Contains(strings.ToLower(name), lower) || strings.Contains(strings.ToLower(tag), lower)
	}
}

func pickSelectedMember(explicitSel, fallbackSel string, members []string) string {
	for _, candidate := range []string{strings.TrimSpace(explicitSel), strings.TrimSpace(fallbackSel)} {
		if candidate == "" {
			continue
		}
		for _, m := range members {
			if m == candidate {
				return m
			}
		}
		for _, m := range members {
			if strings.EqualFold(m, candidate) {
				return m
			}
		}
	}
	return members[0]
}

// ClassifyAppForPlatform extracts the Windows process_name or Android package_name
// for an app:<value> token.
//   - Windows: accepts *.exe (basename) or process names without dots.
//   - Android: accepts package names containing '.' and not ending in '.exe'.
func ClassifyAppForPlatform(appValue, platform string) (field string, normalized string, matchedPlatform bool) {
	val := strings.TrimSpace(appValue)
	if val == "" {
		return "", "", false
	}
	base := val
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 && idx+1 < len(base) {
		base = base[idx+1:]
	}
	lowerBase := strings.ToLower(base)
	isExe := strings.HasSuffix(lowerBase, ".exe")
	hasDot := strings.Contains(base, ".")

	switch strings.ToLower(strings.TrimSpace(platform)) {
	case PlatformAndroid:
		if hasDot && !isExe && !strings.ContainsAny(val, `/\ `) {
			return "package_name", val, true
		}
		return "", "", false
	default: // Windows / desktop
		if isExe || !hasDot {
			return "process_name", base, true
		}
		return "", "", false
	}
}

func compileMatchList(
	list config.MatchList,
	platform string,
	rsReg *rulesetRegistry,
	warnings *[]string,
	ruleIdx int,
) (cond compiledCondition, hadOtherPlatformApp bool) {
	// Materialized policies can contain six-figure counts of individual rules.
	// Keep canonicalization O(n) instead of scanning the growing slices.
	seen := make(map[string]struct{}, len(list))
	add := func(kind, value string, dst *[]string) {
		key := kind + "\x00" + value
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		*dst = append(*dst, value)
	}
	for _, rawTok := range list {
		kind, val, err := config.ParseMatchToken(rawTok)
		if err != nil {
			*warnings = append(*warnings, fmt.Sprintf("routes[%d] invalid token %q skipped: %v", ruleIdx, rawTok, err))
			continue
		}
		switch kind {
		case config.MatchDomain:
			d := strings.ToLower(strings.Trim(strings.TrimSpace(val), "."))
			if d != "" {
				add("domain", d, &cond.Domains)
			}
		case config.MatchSuffix:
			// Strip leading '.' or '+.' so sing-box domain_suffix matches both
			// bare root domain (e.g. anthropic.com) and subdomains (*.anthropic.com).
			s := strings.ToLower(strings.TrimSpace(val))
			s = strings.TrimPrefix(s, "+.")
			s = strings.Trim(s, ".")
			if s != "" {
				add("suffix", s, &cond.Suffixes)
			}
		case config.MatchKeyword:
			kw := strings.ToLower(strings.TrimSpace(val))
			if kw != "" {
				add("keyword", kw, &cond.Keywords)
			}
		case config.MatchRegex:
			expr := strings.TrimSpace(val)
			if expr != "" {
				if _, rerr := regexp.Compile(expr); rerr != nil {
					*warnings = append(*warnings, fmt.Sprintf("routes[%d] invalid regex %q skipped: %v", ruleIdx, expr, rerr))
					continue
				}
				add("regex", expr, &cond.Regexes)
			}
		case config.MatchCIDR:
			cidr, cerr := normalizeCIDR(val)
			if cerr != nil {
				*warnings = append(*warnings, fmt.Sprintf("routes[%d] invalid cidr %q skipped: %v", ruleIdx, val, cerr))
				continue
			}
			add("cidr", cidr, &cond.CIDRs)
		case config.MatchRuleset:
			tags := rsReg.resolve(val, true)
			for _, t := range tags {
				cond.RuleSets = appendUniqueString(cond.RuleSets, t)
				if strings.HasPrefix(t, "geosite-") {
					cond.DNSRuleSets = appendUniqueString(cond.DNSRuleSets, t)
				}
			}
			applyBuiltinRulesetSupplement(&cond, val)
		case config.MatchApp:
			field, norm, ok := ClassifyAppForPlatform(val, platform)
			if !ok {
				hadOtherPlatformApp = true
				continue
			}
			if field == "package_name" {
				cond.PackageNames = appendUniqueString(cond.PackageNames, norm)
			} else {
				cond.ProcessNames = appendUniqueString(cond.ProcessNames, norm)
			}
		}
	}
	return cond, hadOtherPlatformApp
}

func buildRouteConditionNode(cond compiledCondition) map[string]any {
	var branches []map[string]any

	if cond.hasDestination() {
		b := map[string]any{}
		if len(cond.Domains) > 0 {
			b["domain"] = cond.Domains
		}
		if len(cond.Suffixes) > 0 {
			b["domain_suffix"] = cond.Suffixes
		}
		if len(cond.Keywords) > 0 {
			b["domain_keyword"] = cond.Keywords
		}
		if len(cond.Regexes) > 0 {
			b["domain_regex"] = cond.Regexes
		}
		if len(cond.CIDRs) > 0 {
			b["ip_cidr"] = cond.CIDRs
		}
		branches = append(branches, b)
	}
	if len(cond.RuleSets) > 0 {
		branches = append(branches, map[string]any{
			"rule_set": cond.RuleSets,
		})
	}
	if len(cond.ProcessNames) > 0 {
		branches = append(branches, map[string]any{
			"process_name": cond.ProcessNames,
		})
	}
	if len(cond.PackageNames) > 0 {
		branches = append(branches, map[string]any{
			"package_name": cond.PackageNames,
		})
	}
	if len(branches) == 1 {
		return branches[0]
	}
	return map[string]any{
		"type":  "logical",
		"mode":  "or",
		"rules": branches,
	}
}

// buildRouteRuleMap builds either a single flat DefaultRule, an OR LogicalRule
// across disjoint categories, or an AND LogicalRule pairing match with an
// inverted exclude condition when exemptions are configured.
func buildRouteRuleMap(cond, excludeCond compiledCondition, action, outbound string) map[string]any {
	rule := buildRouteConditionNode(cond)
	if !excludeCond.isEmpty() {
		exclNode := buildRouteConditionNode(excludeCond)
		exclNode["invert"] = true
		rule = map[string]any{
			"type":  "logical",
			"mode":  "and",
			"rules": []map[string]any{rule, exclNode},
		}
	}
	if action == "reject" {
		rule["action"] = "reject"
	} else {
		rule["action"] = "route"
		rule["outbound"] = outbound
	}
	return rule
}

func buildDNSConditionNode(cond compiledCondition) (map[string]any, bool) {
	var branches []map[string]any
	if cond.hasDNSDomain() {
		b := map[string]any{}
		if len(cond.Domains) > 0 {
			b["domain"] = cond.Domains
		}
		if len(cond.Suffixes) > 0 {
			b["domain_suffix"] = cond.Suffixes
		}
		if len(cond.Keywords) > 0 {
			b["domain_keyword"] = cond.Keywords
		}
		if len(cond.Regexes) > 0 {
			b["domain_regex"] = cond.Regexes
		}
		branches = append(branches, b)
	}
	if len(cond.DNSRuleSets) > 0 {
		branches = append(branches, map[string]any{
			"rule_set": cond.DNSRuleSets,
		})
	}
	if len(cond.ProcessNames) > 0 {
		branches = append(branches, map[string]any{
			"process_name": cond.ProcessNames,
		})
	}
	if len(cond.PackageNames) > 0 {
		branches = append(branches, map[string]any{
			"package_name": cond.PackageNames,
		})
	}
	if len(branches) == 0 {
		return nil, false
	}
	if len(branches) == 1 {
		return branches[0], true
	}
	return map[string]any{
		"type":  "logical",
		"mode":  "or",
		"rules": branches,
	}, true
}

func buildDNSRuleMap(cond, excludeCond compiledCondition, action, server string) (map[string]any, bool) {
	rule, ok := buildDNSConditionNode(cond)
	if !ok {
		return nil, false
	}
	if exclNode, exOk := buildDNSConditionNode(excludeCond); exOk {
		exclNode["invert"] = true
		rule = map[string]any{
			"type":  "logical",
			"mode":  "and",
			"rules": []map[string]any{rule, exclNode},
		}
	}
	if action == "reject" {
		rule["action"] = "reject"
	} else {
		rule["action"] = "route"
		rule["server"] = server
	}
	return rule, true
}

func normalizeCIDR(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if pfx, err := netip.ParsePrefix(s); err == nil {
		return pfx.Masked().String(), nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return "", err
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String() + "/32", nil
	}
	return addr.String() + "/128", nil
}

func normalizeDomainSuffix(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "+.")
	return strings.Trim(s, ".")
}

func tailscaleDomainSuffixes(magicSuffix string) []string {
	out := []string{".ts.net", "ts.net"}
	if magicSuffix != "" && magicSuffix != "ts.net" && !strings.HasSuffix(magicSuffix, ".ts.net") {
		out = append(out, "."+magicSuffix, magicSuffix)
	} else if magicSuffix != "" && magicSuffix != "ts.net" {
		out = appendUniqueString(out, magicSuffix)
	}
	return out
}

func normalizePrefixStrings(in []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		pfx, err := netip.ParsePrefix(s)
		if err != nil {
			continue
		}
		canon := pfx.Masked().String()
		if _, dup := seen[canon]; dup {
			continue
		}
		seen[canon] = struct{}{}
		out = append(out, canon)
	}
	return out
}

func ensureTailscaleExcludes(prefixes []string) []string {
	out := append([]string(nil), prefixes...)
	for _, req := range []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"} {
		found := false
		for _, existing := range out {
			if existing == req {
				found = true
				break
			}
		}
		if !found {
			out = append(out, req)
		}
	}
	return out
}

func appendUniqueString(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

// RulesDirFromAssets returns the normalized rules directory under assetsDir.
func RulesDirFromAssets(assetsDir string) string {
	if assetsDir == "" {
		return ""
	}
	return filepath.Join(assetsDir, "rules")
}
