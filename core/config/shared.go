// Package config owns the two halves of Vane's settings, which are kept in
// separate files on purpose.
//
//	shared.json   what follows the user between devices: providers, route
//	              groups, rules, rule sets, general preferences. Phase 2 syncs
//	              exactly this file and nothing else.
//	local.json    what belongs to one device and must never travel: the mixed
//	              port, whether takeover is on, how it takes over, per-app rules,
//	              the Android excluded-app list, which node each route is
//	              manually pinned to.
//
// The split is not cosmetic. Per-app rules name process names on Windows and
// package names on Android, and an excluded-app list only means anything on the
// phone; letting any of it sync would corrupt the other device's routing. So the
// two files are separate types, separate files and separate code paths, and
// nothing in the sync layer can reach local.json.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// SchemaVersion is the version of shared.json's shape. A reader refuses a file
// from a newer major version rather than guessing at its fields.
const SchemaVersion = 1

// Action is what a route group does with the traffic its rules recognise.
type Action string

const (
	// ActionProxy sends the traffic to a node.
	ActionProxy Action = "proxy"
	// ActionDirect sends it out over the local connection.
	ActionDirect Action = "direct"
	// ActionReject drops it.
	ActionReject Action = "reject"
)

// Policy is how a proxied route group picks its node.
type Policy string

const (
	// PolicyAuto is fastest-wins with failover: mihomo's url-test.
	PolicyAuto Policy = "auto"
	// PolicyFallback walks the group's order and takes the first node that
	// answers.
	PolicyFallback Policy = "fallback"
	// PolicyFixed never switches by itself; the user picks a node.
	PolicyFixed Policy = "fixed"
)

// ProviderKind says where a provider's nodes come from.
type ProviderKind string

const (
	// ProviderSubscription is a URL Vane downloads and keeps a local copy of.
	ProviderSubscription ProviderKind = "subscription"
	// ProviderFile is a config file the user picked.
	ProviderFile ProviderKind = "file"
	// ProviderInline holds node links the user pasted.
	ProviderInline ProviderKind = "inline"
)

// ProviderSpec is one node source, as stored in shared.json. It holds no nodes:
// the downloaded copy lives in the data directory and mihomo reads it as a
// file provider. Keeping nodes out of the synced file is what keeps it small
// and keeps a subscription's contents from being duplicated into the sync
// bundle.
type ProviderSpec struct {
	ID   string       `json:"id"`
	Name string       `json:"name"`
	Kind ProviderKind `json:"kind"`
	// URL is the subscription address, for ProviderSubscription.
	URL string `json:"url,omitempty"`
	// Links are pasted node links, for ProviderInline. They are kept verbatim;
	// mihomo parses them, Vane does not.
	Links []string `json:"links,omitempty"`
	// FileName is the config file's name inside the data directory, for
	// ProviderFile.
	FileName string `json:"fileName,omitempty"`
	// Enabled false keeps the provider out of the runtime config without
	// forgetting it.
	Enabled bool `json:"enabled"`
	// UpdateHours is how often Vane re-downloads a subscription. 0 means only
	// when asked.
	UpdateHours int `json:"updateHours,omitempty"`
	// Suffix separates this provider's node names from another's, so two
	// subscriptions that both ship "HK-01" stay distinguishable. It is applied
	// by mihomo through the provider's override.
	Suffix string `json:"suffix,omitempty"`
	// HasImportedRouting records that the downloaded config brought its own
	// proxy groups and rules, which makes it eligible for "use its routing".
	HasImportedRouting bool     `json:"hasImportedRouting,omitempty"`
	ImportedGroupNames []string `json:"importedGroupNames,omitempty"`
	// LocalPayload carries an imported local file's normalised bytes, for a
	// ProviderFile only. A subscription carries a URL it can be re-fetched from;
	// a file the user picked from disk has no such source, so its nodes must
	// travel with the snapshot or the other device comes up with a provider it
	// cannot stage. It is bounded by MaxLocalPayloadBytes and only ever lands in
	// the encrypted sync envelope on the wire - shared.json itself never leaves
	// this machine in the clear. Empty for every other kind.
	LocalPayload string `json:"localPayload,omitempty"`
	// DialerProxy configures chained proxying ("group:<groupId>" or "node:<nodeName>")
	// compiled into mihomo's provider override.dialer-proxy.
	DialerProxy string `json:"dialerProxy,omitempty"`
}

// MaxLocalPayloadBytes caps the payload a local file import may carry into
// shared.json, so one import cannot bloat every snapshot. It matches the import
// limit: a file bigger than this is not a node file worth syncing byte for byte.
const MaxLocalPayloadBytes = 1 << 20

// ServiceRef names one built-in rule set from the catalog. The compiler turns
// it into a rule-provider pointing at a local .mrs file.
type ServiceRef string

// UserRule is a rule the user added. Text is what the user typed, kept as typed
// so the editor can show it back and so an unparseable rule survives a reload.
// Type, Value and Resolve are what the compiler uses.
type UserRule struct {
	ID string `json:"id"`
	// Text is the rule as the user wrote it, e.g. "DOMAIN-SUFFIX,openai.com,AI"
	// or "openai.com".
	Text string `json:"text"`
	// Type is one of the mihomo rule types Vane supports, e.g. DOMAIN-SUFFIX.
	Type string `json:"type"`
	// Value is the pattern: a domain, keyword, CIDR or GeoIP code.
	Value string `json:"value"`
	// Resolve asks mihomo to resolve the domain before matching, for IP rules
	// that must see the address. Off by default: resolving costs a lookup on
	// every connection.
	Resolve bool `json:"resolve,omitempty"`
	// Disabled keeps the rule saved but out of the runtime config.
	Disabled bool `json:"disabled,omitempty"`
	// Drop compiles this rule to REJECT-DROP instead of REJECT. Only meaningful in a
	// reject group; Validate clears it anywhere else.
	Drop bool `json:"drop,omitempty"`
}

// RuleSetSpec is an external rule list Vane fetches and sanitises itself, then
// hands to mihomo as a local file provider.
type RuleSetSpec struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is where the list is fetched from. Empty for a list pasted or picked
	// locally, whose text is kept in FileName instead.
	URL string `json:"url,omitempty"`
	// FileName is the sanitised copy inside the data directory.
	FileName string `json:"fileName,omitempty"`
	// GroupID is the route group the set's rules belong to: a set's targets are
	// the group it lives in.
	GroupID string `json:"groupId"`
	Enabled bool   `json:"enabled"`
	// UpdateHours is how often the list is re-fetched. 0 means only when asked.
	UpdateHours int `json:"updateHours,omitempty"`
}

// RouteGroupSpec is one route group: a name, a set of services and rules that
// recognise its traffic, and the action or node policy for that traffic. Its
// position in SharedConfig.RouteGroups is its priority: first match wins, and
// the list is the only ordering that exists.
type RouteGroupSpec struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Builtin marks the six groups Vane ships with. A builtin can be renamed,
	// reordered, retargeted and switched off, but not deleted, so a config can
	// always recognise the traffic Vane's services describe.
	Builtin bool   `json:"builtin,omitempty"`
	Action  Action `json:"action"`
	// RejectDrop makes a reject group's services and rule sets REJECT-DROP (silent
	// discard) instead of REJECT (immediate refusal). Reject groups only.
	RejectDrop bool `json:"rejectDrop,omitempty"`
	// Policy applies to ActionProxy only.
	Policy Policy `json:"policy,omitempty"`
	// TargetURL is the probe address a speed test and an automatic group use
	// for this route. It is per route because "fast" means fast to the sites
	// the route carries: a node quick to Cloudflare can be useless to OpenAI.
	TargetURL string `json:"targetUrl,omitempty"`
	// ExpectedStatus is the HTTP status that means "this site answered through
	// this node", for sites that answer 403 to a place they do not serve and
	// 401 to any other. Without it a working node reads as broken.
	ExpectedStatus string `json:"expectedStatus,omitempty"`
	// RefusedStatus is the HTTP status that means the site refused this node's
	// location. Empty means 403 only. It is separate from ExpectedStatus because
	// the two are not opposites: an API answers 401 to a request with no key, so
	// 401 is expected and a healthy answer, not a region block.
	RefusedStatus string `json:"refusedStatus,omitempty"`
	// Services are the built-in rule sets this group recognises.
	Services []ServiceRef `json:"services,omitempty"`
	// Rules are the user's own rules, tried before the services.
	Rules []UserRule `json:"rules,omitempty"`
	// Filters narrow which nodes the group may use. Empty means all of them.
	//
	// RegionFilter is the original region allow list. IncludeFilter and
	// ExcludeFilter are the newer node-name selectors: an include list (只选) and
	// an exclude list (排除). All three are positive/negative name filters
	// compiled into mihomo's group-level `filter` and `exclude-filter`.
	RegionFilter   []string `json:"regionFilter,omitempty"`
	ProviderFilter []string `json:"providerFilter,omitempty"`
	// SelectionMode is the node-picking model the editor leads with:
	//
	//	""       legacy/unset, treated as "all"
	//	"all"    every node of the group's providers (optionally narrowed by the
	//	         advanced filters below)
	//	"include" only the nodes named in SelectedNodes
	//	"exclude" every node except the ones named in SelectedNodes
	//
	// It is the primary control; the keyword/regex filters are the secondary
	// "advanced match" that most users never open.
	SelectionMode string `json:"selectionMode,omitempty"`
	// SelectedNodes are exact node names (including a provider's suffix) for
	// include/exclude mode. They are matched verbatim; a name that no longer
	// exists after a subscription refresh is reported as stale by the UI and
	// ignored by the compiler rather than generating a rule that matches nothing.
	SelectedNodes []string `json:"selectedNodes,omitempty"`
	// IncludeFilter and ExcludeFilter are the raw text a user typed: keywords
	// separated by spaces or commas, or a regular expression when FilterRegex is
	// set. In keyword mode each term is escaped and joined into a case-insensitive
	// alternation, so a term is matched literally. They are the advanced option.
	IncludeFilter string `json:"includeFilter,omitempty"`
	ExcludeFilter string `json:"excludeFilter,omitempty"`
	// FilterRegex treats IncludeFilter/ExcludeFilter as raw regular expressions
	// instead of a keyword list.
	FilterRegex bool `json:"filterRegex,omitempty"`
	// Tolerance is how much worse the current node may measure before a url-test
	// group switches away, in milliseconds. 0 means the built-in default (50ms).
	Tolerance int `json:"tolerance,omitempty"`
	// Locked asks that this group's traffic never fall back to a direct
	// connection. It is only enforceable under TUN or a VPN; see
	// LockEffective in the compiled plan and the warning the API reports.
	Locked bool `json:"locked,omitempty"`
	// PinnedNodeID is the node the user chose by hand, when Policy is fixed or
	// the user overrode an automatic choice. It lives in local.json, not here;
	// this field only carries it into a compiled plan.
	PinnedNodeID string `json:"-"`
}

// GeneralPrefs are the preferences that follow the user.
type GeneralPrefs struct {
	SpeedTestIntervalSec int    `json:"speedTestIntervalSec"`
	SpeedTestConcurrency int    `json:"speedTestConcurrency"`
	LogLevel             string `json:"logLevel"`
	Theme                string `json:"theme"`
	Language             string `json:"language"`
	// AutoUpdateAssets lets the core refresh the bundled rule data weekly, silently.
	AutoUpdateAssets bool `json:"autoUpdateAssets"`
	// AutoAvoidBadExit controls automatic bad-exit node switching:
	// "" / "strict" (default: avoid CN + country spoof), "cn-only" (avoid CN exits only), or "off".
	AutoAvoidBadExit string `json:"autoAvoidBadExit,omitempty"`
}

// SharedConfig is shared.json: everything that syncs.
type SharedConfig struct {
	SchemaVersion int `json:"schemaVersion"`
	// Providers are the node sources, in the order the user added them.
	Providers []ProviderSpec `json:"providers"`
	// RouteGroups in priority order, first match wins. "default" is pinned
	// last; see Validate.
	RouteGroups []RouteGroupSpec `json:"routeGroups"`
	// RuleSets are the external lists, each belonging to one group.
	RuleSets []RuleSetSpec `json:"ruleSets"`
	// ImportedRoutingProviderID names the one provider whose own groups and
	// rules are in use, or "" for Vane's routing. Only one can be, because two
	// configs' MATCH rules cannot both be honoured.
	ImportedRoutingProviderID string `json:"importedRoutingProviderId,omitempty"`
	General                   GeneralPrefs `json:"general"`
}

// Node selection modes a route group can use.
const (
	// SelectionAll uses every node of the participating providers.
	SelectionAll = "all"
	// SelectionInclude uses only the nodes named in SelectedNodes.
	SelectionInclude = "include"
	// SelectionExclude uses every node except the ones named in SelectedNodes.
	SelectionExclude = "exclude"
)

// GroupIDs of the six groups Vane ships with.
const (
	GroupBlock     = "block"
	GroupAI        = "ai"
	GroupStreaming = "streaming"
	GroupDev       = "dev"
	GroupDirect    = "direct"
	GroupDefault   = "default"
)

// DefaultShared returns the configuration a fresh install starts from: the six
// scene groups in the order they are tried.
func DefaultShared() SharedConfig {
	return SharedConfig{
		SchemaVersion: SchemaVersion,
		Providers:     []ProviderSpec{},
		RouteGroups: []RouteGroupSpec{
			{
				ID:       GroupBlock,
				Name:     "拦截",
				Builtin:  true,
				Action:   ActionReject,
				Services: []ServiceRef{"ads"},
			},
			{
				ID:             GroupAI,
				Name:           "AI 服务",
				Builtin:        true,
				Action:         ActionProxy,
				Policy:         PolicyAuto,
				TargetURL:      "http://www.gstatic.com/generate_204",
				ExpectedStatus: "204",
				Services:       []ServiceRef{"openai", "anthropic", "gemini", "ai-other"},
			},
			{
				ID:             GroupStreaming,
				Name:           "流媒体",
				Builtin:        true,
				Action:         ActionProxy,
				Policy:         PolicyAuto,
				TargetURL:      "http://www.gstatic.com/generate_204",
				ExpectedStatus: "204",
				Services:       []ServiceRef{"youtube", "netflix", "disney", "spotify"},
			},
			{
				ID:             GroupDev,
				Name:           "开发",
				Builtin:        true,
				Action:         ActionProxy,
				Policy:         PolicyAuto,
				TargetURL:      "http://www.gstatic.com/generate_204",
				ExpectedStatus: "204",
				Services:       []ServiceRef{"github", "google"},
			},
			{
				ID:       GroupDirect,
				Name:     "直连",
				Builtin:  true,
				Action:   ActionDirect,
				Services: []ServiceRef{"private", "cn"},
			},
			{
				ID:             GroupDefault,
				Name:           "其他流量",
				Builtin:        true,
				Action:         ActionProxy,
				Policy:         PolicyAuto,
				TargetURL:      "http://www.gstatic.com/generate_204",
				ExpectedStatus: "204",
			},
		},
		RuleSets: []RuleSetSpec{},
		General: GeneralPrefs{
			SpeedTestIntervalSec: 300,
			SpeedTestConcurrency: 8,
			LogLevel:             "warning",
			Theme:                "system",
			Language:             "zh-Hans",
			AutoUpdateAssets:     true,
		},
	}
}

// Validate reports what is wrong with a shared config, and fixes what it can
// safely fix. It is the one place that knows the invariants the compiler and
// the UI both rely on, so both can call it and get the same answer.
func (c *SharedConfig) Validate() error {
	if c.SchemaVersion == 0 {
		c.SchemaVersion = SchemaVersion
	}
	if c.SchemaVersion > SchemaVersion {
		return fmt.Errorf("config: shared.json is version %d, this build understands %d",
			c.SchemaVersion, SchemaVersion)
	}

	seenProviders := map[string]bool{}
	for i := range c.Providers {
		p := &c.Providers[i]
		if p.ID == "" {
			return fmt.Errorf("config: provider %d has no id", i)
		}
		switch p.Kind {
		case "", ProviderSubscription, ProviderInline, ProviderFile:
		default:
			return fmt.Errorf("config: provider %q has unknown kind %q", p.ID, p.Kind)
		}
		if err := validatePlainFileName(p.FileName, "provider", p.ID); err != nil {
			return err
		}
		if seenProviders[p.ID] {
			return fmt.Errorf("config: duplicate provider id %q", p.ID)
		}
		seenProviders[p.ID] = true
		if p.Suffix == "" {
			p.Suffix = " · " + shortID(p.ID)
		}
		// A payload over the cap can only come from a hand edit or a bad import; it
		// must never reach the snapshot, where it would be carried on every sync.
		if len(p.LocalPayload) > MaxLocalPayloadBytes {
			return fmt.Errorf("config: provider %q carries a local payload of %d bytes, over the %d limit",
				p.ID, len(p.LocalPayload), MaxLocalPayloadBytes)
		}
	}

	seen := map[string]bool{}
	for i := range c.RouteGroups {
		g := &c.RouteGroups[i]
		if g.ID == "" {
			return fmt.Errorf("config: route group %d has no id", i)
		}
		if seen["g:"+g.ID] {
			return fmt.Errorf("config: duplicate route group id %q", g.ID)
		}
		seen["g:"+g.ID] = true
		if g.Name == "" {
			g.Name = g.ID
		}
		if g.Action == "" {
			g.Action = ActionProxy
		}
		if g.Action == ActionProxy && g.Policy == "" {
			g.Policy = PolicyAuto
		}
		migrateBuiltinProbeDefaults(g)
		switch g.SelectionMode {
		case SelectionAll, SelectionInclude, SelectionExclude:
		default:
			g.SelectionMode = SelectionAll
		}
		g.SelectedNodes = uniqueTrimmed(g.SelectedNodes)
		if g.Action != ActionReject {
			g.RejectDrop = false
			for j := range g.Rules {
				g.Rules[j].Drop = false
			}
		}
		if g.ID == GroupDefault {
			// The fallback group is last by definition: any rule inside it
			// could never change an outcome, so it holds none.
			g.Rules = nil
			g.Services = nil
		}
	}

	// Move "default" to the end if it is anywhere else. Silently, because a
	// user cannot express any other meaning and an error would block a load.
	for i, g := range c.RouteGroups {
		if g.ID != GroupDefault || i == len(c.RouteGroups)-1 {
			continue
		}
		def := g
		rest := append(append([]RouteGroupSpec{}, c.RouteGroups[:i]...), c.RouteGroups[i+1:]...)
		c.RouteGroups = append(rest, def)
		break
	}
	if !seen["g:"+GroupDefault] {
		return fmt.Errorf("config: the config has no %q route group", GroupDefault)
	}

	groupIDs := map[string]bool{}
	for _, g := range c.RouteGroups {
		groupIDs[g.ID] = true
	}
	for i := range c.RuleSets {
		rs := &c.RuleSets[i]
		if rs.ID == "" {
			return fmt.Errorf("config: rule set %d has no id", i)
		}
		if err := validatePlainFileName(rs.FileName, "rule set", rs.ID); err != nil {
			return err
		}
		if rs.GroupID != "" && !groupIDs[rs.GroupID] {
			return fmt.Errorf("config: rule set %q belongs to unknown group %q", rs.ID, rs.GroupID)
		}
	}

	if c.ImportedRoutingProviderID != "" && !seenProviders[c.ImportedRoutingProviderID] {
		// The provider was deleted while its routing was in use. Fall back
		// rather than refuse the whole config.
		c.ImportedRoutingProviderID = ""
	}
	return nil
}

func validatePlainFileName(name, kind, id string) error {
	if name == "" {
		return nil
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return fmt.Errorf("config: %s %q has invalid fileName %q", kind, id, name)
	}
	return nil
}

// migrateBuiltinProbeDefaults upgrades unmodified legacy builtin probe defaults
// (e.g. api.openai.com returning HTTP 421 instead of 401) while preserving any
// custom TargetURL or ExpectedStatus configured by the user.
func migrateBuiltinProbeDefaults(g *RouteGroupSpec) {
	const defaultProbeURL = "http://www.gstatic.com/generate_204"
	switch g.ID {
	case GroupAI:
		if ((g.TargetURL == "https://api.openai.com" || g.TargetURL == "https://api.openai.com/v1/models") && (g.ExpectedStatus == "" || g.ExpectedStatus == "401")) ||
			(g.TargetURL == "https://www.gstatic.com/generate_204" && (g.ExpectedStatus == "" || g.ExpectedStatus == "204")) {
			g.TargetURL = defaultProbeURL
			g.ExpectedStatus = "204"
		} else if g.TargetURL == defaultProbeURL && g.ExpectedStatus == "" {
			g.ExpectedStatus = "204"
		}
	case GroupStreaming:
		if (g.TargetURL == "https://www.youtube.com/generate_204" || g.TargetURL == "https://www.gstatic.com/generate_204") &&
			(g.ExpectedStatus == "" || g.ExpectedStatus == "204") {
			g.TargetURL = defaultProbeURL
			g.ExpectedStatus = "204"
		} else if g.TargetURL == defaultProbeURL && g.ExpectedStatus == "" {
			g.ExpectedStatus = "204"
		}
	case GroupDev:
		if (g.TargetURL == "https://github.com" && (g.ExpectedStatus == "" || g.ExpectedStatus == "200")) ||
			(g.TargetURL == "https://www.gstatic.com/generate_204" && (g.ExpectedStatus == "" || g.ExpectedStatus == "204")) {
			g.TargetURL = defaultProbeURL
			g.ExpectedStatus = "204"
		} else if g.TargetURL == defaultProbeURL && g.ExpectedStatus == "" {
			g.ExpectedStatus = "204"
		}
	case GroupDefault:
		if g.TargetURL == "https://www.gstatic.com/generate_204" && (g.ExpectedStatus == "" || g.ExpectedStatus == "204") {
			g.TargetURL = defaultProbeURL
			g.ExpectedStatus = "204"
		} else if g.TargetURL == defaultProbeURL && g.ExpectedStatus == "" {
			g.ExpectedStatus = "204"
		}
	}
}

// CanonicalHash is the hash that decides whether two devices' shared configs
// differ, and therefore what Phase 2's sync compares. It must be stable across
// machines, so it is taken over a canonical form: JSON with sorted keys, which
// encoding/json produces for structs and which this function enforces for maps.
func (c SharedConfig) CanonicalHash() (string, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("config: hash: %w", err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// ProviderByID returns the provider with that id.
func (c SharedConfig) ProviderByID(id string) (ProviderSpec, bool) {
	for _, p := range c.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return ProviderSpec{}, false
}

// GroupByID returns the route group with that id.
func (c SharedConfig) GroupByID(id string) (RouteGroupSpec, bool) {
	for _, g := range c.RouteGroups {
		if g.ID == id {
			return g, true
		}
	}
	return RouteGroupSpec{}, false
}

// GroupIndex returns the group's priority, or -1.
func (c SharedConfig) GroupIndex(id string) int {
	for i, g := range c.RouteGroups {
		if g.ID == id {
			return i
		}
	}
	return -1
}

// SortProviderIDs sorts ids, used where a deterministic order matters.
func SortProviderIDs(ids []string) { sort.Strings(ids) }

// uniqueTrimmed trims, drops blanks and de-duplicates a list, keeping order.
func uniqueTrimmed(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, item := range list {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

// shortID is the last four characters of an id, enough to tell two providers
// apart in a suffix without making node names unreadable.
func shortID(id string) string {
	if len(id) <= 4 {
		return id
	}
	return id[len(id)-4:]
}
