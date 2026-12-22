// Package config implements Vane 2.0 configuration models, comment-preserving
// yaml.Node AST mutations for vane.yaml, device-local local.json persistence,
// and one-shot v1 shared.json migration.
package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/redact"
	"gopkg.in/yaml.v3"
)

const (
	YAMLFileName  = "vane.yaml"
	LocalFileName = "local.json"

	OutboundTypeAuto   = "auto"
	OutboundTypeSelect = "select"
	OutboundTypeDetour = "detour"
	OutboundTypeChain  = "chain"

	OutboundModeInclude = "include"
	OutboundModeExclude = "exclude"

	MatchDomain  = "domain"
	MatchSuffix  = "suffix"
	MatchKeyword = "keyword"
	MatchRegex   = "regex"
	MatchCIDR    = "cidr"
	MatchRuleset = "ruleset"
	MatchApp     = "app"

	DefaultInlineBadge = "自建"
)

// reservedOutboundIDs lists built-in outbound / group tags that user-defined
// providers, inline nodes, and custom outbound groups must never shadow.
var reservedOutboundIDs = map[string]struct{}{
	"direct":  {},
	"block":   {},
	"reject":  {},
	"proxy":   {},
	"auto":    {},
	"inline":  {},
	"dns-out": {},
}

// BoolPtr returns a pointer to b for optional *bool YAML fields.
func BoolPtr(b bool) *bool {
	return &b
}

// Config represents the declarative synced vane.yaml schema.
type Config struct {
	// ExplicitRouting removes every implicit destination policy. Only routes
	// written in this file are installed; absent or false keeps legacy configs.
	ExplicitRouting bool `yaml:"explicit_routing,omitempty" json:"explicitRouting,omitempty"`
	// ProxyFailClosed rejects proxy-intended traffic (and proxy DNS) when no
	// proxy outbound exists instead of degrading those routes to direct.
	// Nil defaults to true; explicit false restores the legacy direct fallback.
	ProxyFailClosed *bool `yaml:"proxy_fail_closed,omitempty" json:"proxyFailClosed,omitempty"`
	// MainOutbound is the synced preferred member of the built-in "proxy"
	// selector. When set it takes precedence over device-local local.json
	// selections and is refreshed across devices through vane.yaml sync.
	MainOutbound string                `yaml:"main_outbound,omitempty" json:"mainOutbound,omitempty"`
	Providers    []ProviderConfig      `yaml:"providers,omitempty" json:"providers,omitempty"`
	Nodes        []InlineNodeConfig    `yaml:"nodes,omitempty" json:"nodes,omitempty"`
	Outbounds    []OutboundGroupConfig `yaml:"outbounds,omitempty" json:"outbounds,omitempty"`
	// Routing assigns every installed rule to exactly one of three exits.
	// It is mutually exclusive with the legacy flat routes list.
	Routing *RoutingGroupsConfig `yaml:"routing,omitempty" json:"routing,omitempty"`
	// Rules is the single ordered, user-owned rule table. Every row carries
	// exactly one match value and its own target; there is no grouping layer.
	Rules []IndividualRuleConfig `yaml:"rules,omitempty" json:"rules,omitempty"`
	// Routes and Routing are legacy migration inputs only. New writes never
	// persist them; see IndividualRuleConfig and config.MigrateLegacyPolicy.
	Routes []RouteRuleConfig `yaml:"routes,omitempty" json:"-"`
}

// IndividualRuleConfig is one row of the ordered rule table. Priority is its
// position in Config.Rules (earlier rows win). Value is one canonical token
// such as suffix:example.com, regex:^ads?, domain:..., keyword:..., cidr:... or
// app:...; ruleset references are import syntax, never stored rows.
type IndividualRuleConfig struct {
	Value    string `yaml:"value" json:"value"`
	To       string `yaml:"to" json:"to"`
	Disabled bool   `yaml:"disabled,omitempty" json:"disabled,omitempty"`
}

// ProxyFailClosedEnabled reports whether proxy-intended traffic must be
// rejected rather than degraded to direct when no proxy outbound exists.
// Omitted config keeps fail-closed behavior; only explicit false opts out.
func (c Config) ProxyFailClosedEnabled() bool {
	return c.ProxyFailClosed == nil || *c.ProxyFailClosed
}

// RoutingGroupsConfig is the policy-neutral rule model: three exit groups only.
// Precedence is block, then proxy overrides, then direct exceptions; unmatched
// traffic follows the selected main outbound.
type RoutingGroupsConfig struct {
	Block  []GroupRuleConfig `yaml:"block,omitempty" json:"block,omitempty"`
	Direct []GroupRuleConfig `yaml:"direct,omitempty" json:"direct,omitempty"`
}

// UnmarshalYAML rejects a proxy rule list: proxy is the default exit and must
// never compete with the two explicit exception lists.
func (r *RoutingGroupsConfig) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("config: routing must be a mapping with block and direct lists")
	}
	for i := 0; i+1 < len(value.Content); i += 2 {
		key := value.Content[i].Value
		if key != "block" && key != "direct" {
			return fmt.Errorf("config: routing.%s is not allowed; only block and direct are rule lists, proxy is the default exit", key)
		}
	}
	type plain RoutingGroupsConfig
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*r = RoutingGroupsConfig(p)
	return nil
}

// GroupRuleConfig is one matcher assigned to the enclosing exit group.
type GroupRuleConfig struct {
	Match   MatchList `yaml:"match,omitempty" json:"match,omitempty"`
	Exclude MatchList `yaml:"exclude,omitempty" json:"exclude,omitempty"`
}

// UnmarshalYAML accepts either a single token, a token list, or a mapping with
// match/exclude, so simple assignments stay one line.
func (g *GroupRuleConfig) UnmarshalYAML(value *yaml.Node) error {
	if value == nil {
		return fmt.Errorf("config: routing rule cannot be empty")
	}
	if value.Kind == yaml.MappingNode {
		type plain GroupRuleConfig
		var p plain
		if err := value.Decode(&p); err != nil {
			return err
		}
		*g = GroupRuleConfig(p)
		return nil
	}
	var m MatchList
	if err := m.UnmarshalYAML(value); err != nil {
		return err
	}
	g.Match = m
	return nil
}

// Flatten converts the two exception lists into compiler order: block first,
// then direct. Anything unmatched follows the default proxy main outbound.
func (r *RoutingGroupsConfig) Flatten() []RouteRuleConfig {
	if r == nil {
		return nil
	}
	out := make([]RouteRuleConfig, 0, len(r.Block)+len(r.Direct))
	appendGroup := func(group string, rules []GroupRuleConfig) {
		for _, rule := range rules {
			out = append(out, RouteRuleConfig{Group: group, Match: append(MatchList(nil), rule.Match...), Exclude: append(MatchList(nil), rule.Exclude...), To: group})
		}
	}
	appendGroup("block", r.Block)
	appendGroup("direct", r.Direct)
	return out
}

// ProviderConfig describes a remote subscription node provider in vane.yaml.
type ProviderConfig struct {
	ID      string `yaml:"id" json:"id"`
	Name    string `yaml:"name,omitempty" json:"name,omitempty"`
	Badge   string `yaml:"badge,omitempty" json:"badge,omitempty"`
	URL     string `yaml:"url" json:"url"`
	Enabled *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Update  string `yaml:"update,omitempty" json:"update,omitempty"`
}

// IsEnabled reports whether the provider is active (defaults to true when omitted).
func (p ProviderConfig) IsEnabled() bool {
	return p.Enabled == nil || *p.Enabled
}

// EffectiveBadge returns Badge if non-empty, otherwise up to the first 4 runes
// of Name, falling back to ID.
func (p ProviderConfig) EffectiveBadge() string {
	if b := strings.TrimSpace(p.Badge); b != "" {
		return b
	}
	if n := strings.TrimSpace(p.Name); n != "" {
		runes := []rune(n)
		if len(runes) > 4 {
			return string(runes[:4])
		}
		return n
	}
	return strings.TrimSpace(p.ID)
}

// InlineNodeConfig describes a self-hosted single proxy node in vane.yaml.
// Exactly one of URI or Outbound must be specified.
type InlineNodeConfig struct {
	ID       string         `yaml:"id" json:"id"`
	Name     string         `yaml:"name,omitempty" json:"name,omitempty"`
	Badge    string         `yaml:"badge,omitempty" json:"badge,omitempty"`
	URI      string         `yaml:"uri,omitempty" json:"uri,omitempty"`
	Outbound map[string]any `yaml:"outbound,omitempty" json:"outbound,omitempty"`
	Enabled  *bool          `yaml:"enabled,omitempty" json:"enabled,omitempty"`
}

// IsEnabled reports whether the inline node is active (defaults to true when omitted).
func (n InlineNodeConfig) IsEnabled() bool {
	return n.Enabled == nil || *n.Enabled
}

// EffectiveBadge returns Badge if non-empty, otherwise "自建".
func (n InlineNodeConfig) EffectiveBadge() string {
	if b := strings.TrimSpace(n.Badge); b != "" {
		return b
	}
	return DefaultInlineBadge
}

// OutboundGroupConfig defines a custom filtered group (auto/select) or chained
// landing proxy (detour).
type OutboundGroupConfig struct {
	ID        string   `yaml:"id" json:"id"`
	Name      string   `yaml:"name,omitempty" json:"name,omitempty"`
	Type      string   `yaml:"type" json:"type"`                       // "auto" | "select" | "detour" | "chain"
	Mode      string   `yaml:"mode,omitempty" json:"mode,omitempty"`   // "" / "include" (仅选定节点) | "exclude" (排除选定节点)
	Nodes     []string `yaml:"nodes,omitempty" json:"nodes,omitempty"` // 选定的节点 ID / Tag / Name 列表
	Providers []string `yaml:"providers,omitempty" json:"providers,omitempty"`
	Regions   []string `yaml:"regions,omitempty" json:"regions,omitempty"`
	Filter    string   `yaml:"filter,omitempty" json:"filter,omitempty"`
	Exclude   string   `yaml:"exclude,omitempty" json:"exclude,omitempty"`
	Node      string   `yaml:"node,omitempty" json:"node,omitempty"`
	Via       string   `yaml:"via,omitempty" json:"via,omitempty"`
}

// RouteRuleConfig defines an ordered routing exception rule in vane.yaml.
type RouteRuleConfig struct {
	Group    string    `yaml:"-" json:"group,omitempty"`
	Match    MatchList `yaml:"match" json:"match"`
	Exclude  MatchList `yaml:"exclude,omitempty" json:"exclude,omitempty"`
	To       string    `yaml:"to" json:"to"`
	Disabled bool      `yaml:"disabled,omitempty" json:"disabled,omitempty"`
}

// MatchList holds one or more "<kind>:<value>" match tokens for a route rule.
// Nested YAML MappingNodes are strictly forbidden by specification.
type MatchList []string

// UnmarshalYAML enforces that routes[].match is strictly either a single
// "<kind>:<value>" ScalarNode or a flat SequenceNode of ScalarNode strings.
// Nested maps (yaml.MappingNode) are rejected with an explicit error.
func (m *MatchList) UnmarshalYAML(value *yaml.Node) error {
	if value == nil {
		return fmt.Errorf("config: match cannot be empty")
	}
	switch value.Kind {
	case yaml.MappingNode:
		return fmt.Errorf("config: routes[].match forbids nested map at line %d; use \"<kind>:<value>\" string or string array", value.Line)
	case yaml.ScalarNode:
		if value.Tag == "!!null" {
			return fmt.Errorf("config: routes[].match cannot be null at line %d", value.Line)
		}
		kind, val, err := ParseMatchToken(value.Value)
		if err != nil {
			return fmt.Errorf("config: line %d: %w", value.Line, err)
		}
		*m = MatchList{kind + ":" + val}
		return nil
	case yaml.SequenceNode:
		if len(value.Content) == 0 {
			return fmt.Errorf("config: routes[].match list cannot be empty at line %d", value.Line)
		}
		out := make(MatchList, 0, len(value.Content))
		for i, elem := range value.Content {
			if elem.Kind == yaml.MappingNode {
				return fmt.Errorf("config: routes[].match[%d] forbids nested map at line %d; use \"<kind>:<value>\"", i, elem.Line)
			}
			if elem.Kind != yaml.ScalarNode || elem.Tag == "!!null" {
				return fmt.Errorf("config: routes[].match[%d] must be a string token at line %d", i, elem.Line)
			}
			kind, val, err := ParseMatchToken(elem.Value)
			if err != nil {
				return fmt.Errorf("config: line %d: %w", elem.Line, err)
			}
			out = append(out, kind+":"+val)
		}
		*m = out
		return nil
	default:
		return fmt.Errorf("config: unsupported YAML node kind %d for routes[].match at line %d", value.Kind, value.Line)
	}
}

// MarshalYAML encodes single-element MatchLists as a plain scalar string,
// small lists as compact flow sequences, and materialized rule snapshots as
// block sequences so a large user-owned rule table stays readable and diffable.
func (m MatchList) MarshalYAML() (any, error) {
	if len(m) == 1 {
		return m[0], nil
	}
	node := &yaml.Node{
		Kind:  yaml.SequenceNode,
		Tag:   "!!seq",
		Style: yaml.FlowStyle,
	}
	if len(m) > 8 {
		node.Style = 0
	}
	for _, item := range m {
		node.Content = append(node.Content, &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: item,
		})
	}
	return node, nil
}

// UnmarshalJSON accepts either a single "<kind>:<value>" JSON string or a JSON
// array of strings.
func (m *MatchList) UnmarshalJSON(data []byte) error {
	if strings.TrimSpace(string(data)) == "null" {
		*m = nil
		return nil
	}
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		kind, val, err := ParseMatchToken(single)
		if err != nil {
			return err
		}
		*m = MatchList{kind + ":" + val}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("config: match must be a string or string array: %w", err)
	}
	if len(list) == 0 {
		return fmt.Errorf("config: match list cannot be empty")
	}
	out := make(MatchList, 0, len(list))
	for _, tok := range list {
		kind, val, err := ParseMatchToken(tok)
		if err != nil {
			return err
		}
		out = append(out, kind+":"+val)
	}
	*m = out
	return nil
}

// ParseMatchToken validates and normalizes a "<kind>:<value>" route match token.
// Supported kinds (case-insensitive, normalized to lowercase):
// domain, suffix, keyword, regex, cidr, ruleset, app.
func ParseMatchToken(token string) (kind, value string, err error) {
	trimmed := strings.TrimSpace(token)
	rawKind, rawVal, ok := strings.Cut(trimmed, ":")
	if !ok {
		return "", "", fmt.Errorf("invalid match token %q: expected \"<kind>:<value>\"", token)
	}
	kind = strings.ToLower(strings.TrimSpace(rawKind))
	switch kind {
	case MatchDomain, MatchSuffix, MatchKeyword, MatchRegex, MatchCIDR, MatchRuleset, MatchApp:
	default:
		return "", "", fmt.Errorf("invalid match kind %q in %q: allowed kinds are domain, suffix, keyword, regex, cidr, ruleset, app", rawKind, token)
	}
	value = strings.TrimSpace(rawVal)
	if value == "" {
		return "", "", fmt.Errorf("empty match value for kind %q in %q", kind, token)
	}
	return kind, value, nil
}

// NormalizeMatchList validates and canonicalizes every token in list.
func NormalizeMatchList(list MatchList) (MatchList, error) {
	if len(list) == 0 {
		return nil, fmt.Errorf("config: route match list cannot be empty")
	}
	out := make(MatchList, 0, len(list))
	for _, item := range list {
		kind, val, err := ParseMatchToken(item)
		if err != nil {
			return nil, err
		}
		out = append(out, kind+":"+val)
	}
	return out, nil
}

// DefaultYAML returns the minimal initial vane.yaml template with clear Chinese
// comments. It is guaranteed to pass ParseAndValidate.
func DefaultYAML() []byte {
	return []byte(`# Vane 2.0 声明式路由与节点池配置（跨设备端到端加密同步）
# 提示：通过界面或命令行修改开关与分流规则时，您手写的注释将完整保留。

# 1. 订阅节点源（节点列表缓存在本机 cache/providers/，不参与跨设备同步）
providers: []
#  - id: main
#    name: 主力专线
#    badge: 主力
#    url: https://sub.example.com/clash
#    enabled: true
#    update: 24h

# 2. 自建单节点（与订阅节点平权汇入统一节点池，随本文件加密同步）
nodes: []
#  - id: self-vps
#    name: 自建落地
#    uri: vless://uuid@1.2.3.4:443?security=reality&sni=example.com&pbk=...#Self

# 3. 自定义出站组与链式代理（type 支持 auto | select | detour | chain）
outbounds: []

# 4. 唯一的用户规则表：有序数组，每行一条规则并自带目标。没有规则组，也没有运行时规则集引用。
#    自上而下首条命中；未命中走主出口。规则集只用于显式导入，立即展开为一条条 {value,to} 快照。
explicit_routing: true
# 代理失败策略：代理不可用时，只拒绝原本走代理的流量和代理 DNS，绝不降级直连；
# 原本走直连的规则继续直连。设为 false 可恢复旧的"空节点池把代理路由降级为直连"行为。
proxy_fail_closed: true
rules: []
#  - value: suffix:ads.example.com
#    to: block
#  - value: regex:^tracker-[0-9]+\\.example\\.net$
#    to: block
#  - value: suffix:direct.example.com
#    to: direct
`)
}

// ParseAndValidate parses raw vane.yaml bytes, validates all structural and ID
// constraints (including duplicate IDs, reserved built-in IDs, and MatchList
// token syntax), and populates effective runtime defaults on the returned Config.
func ParseAndValidate(raw []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("config: parse vane.yaml: %w", err)
	}
	cfg.MainOutbound = strings.TrimSpace(cfg.MainOutbound)

	seenProviders := make(map[string]struct{}, len(cfg.Providers))
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		p.ID = strings.TrimSpace(p.ID)
		p.Name = strings.TrimSpace(p.Name)
		p.URL = strings.TrimSpace(p.URL)
		p.Update = strings.TrimSpace(p.Update)

		if p.ID == "" {
			return nil, fmt.Errorf("config: providers[%d].id cannot be empty", i)
		}
		if err := validateSafeID(p.ID, "provider"); err != nil {
			return nil, err
		}
		if isReservedID(p.ID) {
			return nil, fmt.Errorf("config: provider id %q conflicts with built-in reserved identifier", p.ID)
		}
		lowerID := strings.ToLower(p.ID)
		if _, dup := seenProviders[lowerID]; dup {
			return nil, fmt.Errorf("config: duplicate provider id %q", p.ID)
		}
		seenProviders[lowerID] = struct{}{}

		if p.URL == "" {
			return nil, fmt.Errorf("config: provider %q url cannot be empty", p.ID)
		}
		if p.Name == "" {
			p.Name = p.ID
		}
		p.Badge = p.EffectiveBadge()

		if p.Update != "" {
			if _, err := ParseUpdateDuration(p.Update); err != nil {
				return nil, fmt.Errorf("config: provider %q invalid update interval %q: %w", p.ID, p.Update, err)
			}
		}
	}

	// Inline nodes and custom outbound groups share the outbound target namespace.
	seenTargets := make(map[string]string, len(cfg.Nodes)+len(cfg.Outbounds))

	for i := range cfg.Nodes {
		n := &cfg.Nodes[i]
		n.ID = strings.TrimSpace(n.ID)
		n.Name = strings.TrimSpace(n.Name)
		n.URI = strings.TrimSpace(n.URI)

		if n.ID == "" {
			return nil, fmt.Errorf("config: nodes[%d].id cannot be empty", i)
		}
		if isReservedID(n.ID) {
			return nil, fmt.Errorf("config: node id %q conflicts with built-in reserved identifier", n.ID)
		}
		lowerID := strings.ToLower(n.ID)
		if prevKind, dup := seenTargets[lowerID]; dup {
			return nil, fmt.Errorf("config: duplicate %s/node id %q", prevKind, n.ID)
		}
		seenTargets[lowerID] = "node"

		hasURI := n.URI != ""
		hasOutbound := len(n.Outbound) > 0
		if hasURI == hasOutbound {
			return nil, fmt.Errorf("config: node %q must specify exactly one of uri or outbound", n.ID)
		}
		if n.Name == "" {
			n.Name = n.ID
		}
		n.Badge = n.EffectiveBadge()
	}

	for i := range cfg.Outbounds {
		g := &cfg.Outbounds[i]
		g.ID = strings.TrimSpace(g.ID)
		g.Name = strings.TrimSpace(g.Name)
		g.Type = strings.ToLower(strings.TrimSpace(g.Type))
		if g.Type == "" {
			g.Type = OutboundTypeAuto
		}
		g.Mode = strings.ToLower(strings.TrimSpace(g.Mode))
		g.Node = strings.TrimSpace(g.Node)
		g.Via = strings.TrimSpace(g.Via)
		if len(g.Nodes) > 0 {
			cleaned := make([]string, 0, len(g.Nodes))
			for _, nd := range g.Nodes {
				if t := strings.TrimSpace(nd); t != "" {
					cleaned = append(cleaned, t)
				}
			}
			g.Nodes = cleaned
		}

		if g.ID == "" {
			return nil, fmt.Errorf("config: outbounds[%d].id cannot be empty", i)
		}
		if isReservedID(g.ID) {
			return nil, fmt.Errorf("config: outbound id %q conflicts with built-in reserved identifier", g.ID)
		}
		lowerID := strings.ToLower(g.ID)
		if prevKind, dup := seenTargets[lowerID]; dup {
			return nil, fmt.Errorf("config: duplicate %s/outbound id %q", prevKind, g.ID)
		}
		seenTargets[lowerID] = "outbound"

		if g.Name == "" {
			g.Name = g.ID
		}

		switch g.Type {
		case OutboundTypeAuto, OutboundTypeSelect:
			switch g.Mode {
			case "", OutboundModeInclude, OutboundModeExclude:
			default:
				return nil, fmt.Errorf("config: outbound %q has unsupported mode %q (expected include or exclude)", g.ID, g.Mode)
			}
			if g.Filter != "" {
				if _, err := regexp.Compile(g.Filter); err != nil {
					return nil, fmt.Errorf("config: outbound %q invalid filter regex %q: %w", g.ID, g.Filter, err)
				}
			}
			if g.Exclude != "" {
				if _, err := regexp.Compile(g.Exclude); err != nil {
					return nil, fmt.Errorf("config: outbound %q invalid exclude regex %q: %w", g.ID, g.Exclude, err)
				}
			}
		case OutboundTypeDetour:
			if g.Node == "" || g.Via == "" {
				return nil, fmt.Errorf("config: detour outbound %q requires both node and via", g.ID)
			}
			if strings.EqualFold(g.Via, g.ID) || strings.EqualFold(g.Node, g.ID) {
				return nil, fmt.Errorf("config: detour outbound %q cannot reference itself", g.ID)
			}
		case OutboundTypeChain:
			if len(g.Nodes) < 2 {
				return nil, fmt.Errorf("config: chain outbound %q requires at least two nodes (entry first, exit last)", g.ID)
			}
			chainNodes := make(map[string]struct{}, len(g.Nodes))
			for _, nodeRef := range g.Nodes {
				key := strings.ToLower(strings.TrimSpace(nodeRef))
				if _, dup := chainNodes[key]; dup {
					return nil, fmt.Errorf("config: chain outbound %q repeats node %q", g.ID, nodeRef)
				}
				chainNodes[key] = struct{}{}
			}
		default:
			return nil, fmt.Errorf("config: outbound %q has unsupported type %q (expected auto, select, detour, or chain)", g.ID, g.Type)
		}

		for j := range g.Regions {
			g.Regions[j] = strings.ToUpper(strings.TrimSpace(g.Regions[j]))
		}
	}

	for i := range cfg.Routes {
		r := &cfg.Routes[i]
		r.To = strings.TrimSpace(r.To)
		normMatch, err := NormalizeMatchList(r.Match)
		if err != nil {
			return nil, fmt.Errorf("config: routes[%d]: %w", i, err)
		}
		r.Match = normMatch
		if len(r.Exclude) > 0 {
			normExclude, eerr := NormalizeMatchList(r.Exclude)
			if eerr != nil {
				return nil, fmt.Errorf("config: routes[%d].exclude: %w", i, eerr)
			}
			r.Exclude = normExclude
		}
		if r.To == "" {
			return nil, fmt.Errorf("config: routes[%d].to cannot be empty", i)
		}
	}

	if len(cfg.Rules) > 0 {
		if len(cfg.Routes) > 0 || cfg.Routing != nil {
			return nil, fmt.Errorf("config: rules cannot be combined with legacy routes or routing")
		}
		cfg.ExplicitRouting = true
		for i := range cfg.Rules {
			r := &cfg.Rules[i]
			kind, val, err := ParseMatchToken(r.Value)
			if err != nil {
				return nil, fmt.Errorf("config: rules[%d]: %w", i, err)
			}
			if kind == MatchRuleset {
				return nil, fmt.Errorf("config: rules[%d] uses unexpanded template reference %q; rule sets are import-only", i, r.Value)
			}
			r.Value = kind + ":" + val
			r.To = strings.TrimSpace(r.To)
			if r.To == "" {
				return nil, fmt.Errorf("config: rules[%d].to cannot be empty", i)
			}
		}
	}

	if cfg.Routing != nil {
		if len(cfg.Routes) > 0 {
			return nil, fmt.Errorf("config: routing groups and legacy routes cannot be used together")
		}
		cfg.ExplicitRouting = true
		groups := []struct {
			name  string
			rules []GroupRuleConfig
		}{{"block", cfg.Routing.Block}, {"direct", cfg.Routing.Direct}}
		for _, group := range groups {
			for i := range group.rules {
				r := &group.rules[i]
				norm, err := NormalizeMatchList(r.Match)
				if err != nil {
					return nil, fmt.Errorf("config: routing.%s[%d]: %w", group.name, i, err)
				}
				if len(norm) == 0 {
					return nil, fmt.Errorf("config: routing.%s[%d].match cannot be empty", group.name, i)
				}
				r.Match = norm
				for _, token := range norm {
					if strings.HasPrefix(strings.ToLower(strings.TrimSpace(token)), "ruleset:") {
						return nil, fmt.Errorf("config: routing.%s[%d] uses template reference %q; explicit routing accepts atomic rules only", group.name, i, token)
					}
				}
				if len(r.Exclude) > 0 {
					ex, err := NormalizeMatchList(r.Exclude)
					if err != nil {
						return nil, fmt.Errorf("config: routing.%s[%d].exclude: %w", group.name, i, err)
					}
					r.Exclude = ex
				}
			}
		}
	}

	return &cfg, nil
}

// ParseUpdateDuration parses update interval strings like "24h", "72h", or "7d".
func ParseUpdateDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0, nil
	}
	if strings.HasSuffix(strings.ToLower(s), "d") {
		days, err := strconv.Atoi(s[:len(s)-1])
		if err != nil || days < 0 {
			return 0, fmt.Errorf("invalid day duration %q", s)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("negative duration %q", s)
	}
	return d, nil
}

// Redacted returns a deep-copied Config with provider URLs and inline node
// credentials scrubbed via core/redact for safe MCP and diagnostic output.
func (c Config) Redacted() Config {
	out := Config{
		ExplicitRouting: c.ExplicitRouting,
		MainOutbound:    c.MainOutbound,
		Providers:       make([]ProviderConfig, len(c.Providers)),
		Nodes:           make([]InlineNodeConfig, len(c.Nodes)),
		Outbounds:       make([]OutboundGroupConfig, len(c.Outbounds)),
		Rules:           append([]IndividualRuleConfig(nil), c.Rules...),
		Routes:          make([]RouteRuleConfig, len(c.Routes)),
	}
	if c.ProxyFailClosed != nil {
		v := *c.ProxyFailClosed
		out.ProxyFailClosed = &v
	}
	for i, p := range c.Providers {
		if p.Enabled != nil {
			v := *p.Enabled
			p.Enabled = &v
		}
		p.URL = redact.RedactURL(p.URL)
		out.Providers[i] = p
	}
	for i, n := range c.Nodes {
		if n.Enabled != nil {
			v := *n.Enabled
			n.Enabled = &v
		}
		if n.URI != "" {
			n.URI = redact.RedactText(n.URI)
		}
		if len(n.Outbound) > 0 {
			n.Outbound = redactMap(n.Outbound)
		}
		out.Nodes[i] = n
	}
	for i, g := range c.Outbounds {
		g.Nodes = append([]string(nil), g.Nodes...)
		g.Providers = append([]string(nil), g.Providers...)
		g.Regions = append([]string(nil), g.Regions...)
		out.Outbounds[i] = g
	}
	for i, r := range c.Routes {
		r.Match = append(MatchList(nil), r.Match...)
		if len(r.Exclude) > 0 {
			r.Exclude = append(MatchList(nil), r.Exclude...)
		}
		out.Routes[i] = r
	}
	return out
}

func redactMap(m map[string]any) map[string]any {
	res := make(map[string]any, len(m))
	for k, v := range m {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "url" || lk == "baseurl" {
			if s, ok := v.(string); ok {
				res[k] = redact.RedactURL(s)
				continue
			}
		}
		if isSensitiveFieldName(lk) {
			if s, ok := v.(string); ok {
				res[k] = redact.MaskSecret(s)
			} else if v != nil {
				res[k] = redact.RedactedPlaceholder
			} else {
				res[k] = nil
			}
			continue
		}
		res[k] = redactValue(v)
	}
	return res
}

func redactSlice(in []any) []any {
	out := make([]any, len(in))
	for i, item := range in {
		out[i] = redactValue(item)
	}
	return out
}

func redactValue(v any) any {
	switch sub := v.(type) {
	case map[string]any:
		return redactMap(sub)
	case map[string]string:
		m := make(map[string]any, len(sub))
		for k, val := range sub {
			m[k] = val
		}
		return redactMap(m)
	case []any:
		return redactSlice(sub)
	case []map[string]any:
		out := make([]any, len(sub))
		for i, item := range sub {
			out[i] = redactMap(item)
		}
		return out
	case []string:
		out := make([]string, len(sub))
		for i, item := range sub {
			out[i] = redact.RedactText(item)
		}
		return out
	case string:
		return redact.RedactText(sub)
	default:
		return v
	}
}

func isSensitiveFieldName(lowerKey string) bool {
	switch lowerKey {
	case "password", "passwd", "uuid", "private_key", "private-key", "pre_shared_key", "pre-shared-key",
		"preshared_key", "auth_key", "authkey", "secret", "token", "passphrase", "pbk",
		"public_key", "public-key", "short_id", "short-id",
		"authorization", "proxy-authorization", "proxy_authorization":
		return true
	default:
		return false
	}
}

func isReservedID(id string) bool {
	_, ok := reservedOutboundIDs[strings.ToLower(strings.TrimSpace(id))]
	return ok
}

func validateSafeID(id, kind string) error {
	if id == "." || id == ".." || strings.ContainsAny(id, `/\:`) || strings.ContainsRune(id, 0) {
		return fmt.Errorf("config: %s id %q contains unsafe path characters", kind, id)
	}
	return nil
}
