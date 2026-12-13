package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// MigrateReport summarizes a one-shot v1 shared.json -> v2 vane.yaml conversion.
type MigrateReport struct {
	ProvidersMigrated int      `json:"providersMigrated"`
	InlineNodesAdded  int      `json:"inlineNodesAdded"`
	RoutesMigrated    int      `json:"routesMigrated"`
	SkippedItems      []string `json:"skippedItems,omitempty"`
}

type v1SharedConfig struct {
	SchemaVersion int              `json:"schemaVersion"`
	Providers     []v1ProviderSpec `json:"providers"`
	RouteGroups   []v1RouteGroup   `json:"routeGroups"`
}

type v1ProviderSpec struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind"` // "subscription" | "inline" | "file"
	URL          string   `json:"url"`
	Links        []string `json:"links"`
	Enabled      bool     `json:"enabled"`
	UpdateHours  int      `json:"updateHours"`
	LocalPayload string   `json:"localPayload"`
}

type v1RouteGroup struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Action   string       `json:"action"` // "proxy" | "direct" | "reject"
	Services []string     `json:"services"`
	Rules    []v1UserRule `json:"rules"`
}

type v1UserRule struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
}

// MigrateV1File reads a v1 shared.json file and converts it into commented v2 vane.yaml bytes.
func MigrateV1File(sharedJSONPath string) ([]byte, MigrateReport, error) {
	raw, err := os.ReadFile(sharedJSONPath)
	if err != nil {
		return nil, MigrateReport{}, fmt.Errorf("config: read v1 shared.json: %w", err)
	}
	return MigrateV1(raw)
}

// MigrateV1 converts v1 shared.json bytes into a clean, commented v2 vane.yaml
// byte stream and returns a migration summary report.
func MigrateV1(v1SharedJSON []byte) ([]byte, MigrateReport, error) {
	var old v1SharedConfig
	if err := json.Unmarshal(v1SharedJSON, &old); err != nil {
		return nil, MigrateReport{}, fmt.Errorf("config: parse v1 shared.json: %w", err)
	}

	var (
		report    MigrateReport
		providers []ProviderConfig
		nodes     []InlineNodeConfig
		routes    []RouteRuleConfig

		seenProviderIDs = map[string]struct{}{}
		seenNodeIDs     = map[string]struct{}{}
		seenRoutes      = map[string]struct{}{}
	)

	for i, p := range old.Providers {
		kind := strings.ToLower(strings.TrimSpace(p.Kind))
		rawID := sanitizeV1ID(p.ID, fmt.Sprintf("sub-%d", i+1))

		switch kind {
		case "", "subscription":
			u := strings.TrimSpace(p.URL)
			if u == "" {
				report.SkippedItems = append(report.SkippedItems, fmt.Sprintf("provider %q: missing subscription url", rawID))
				continue
			}
			id := disambiguateID(rawID, "sub", seenProviderIDs)
			name := strings.TrimSpace(p.Name)
			if name == "" {
				name = id
			}
			var update string
			if p.UpdateHours > 0 {
				update = fmt.Sprintf("%dh", p.UpdateHours)
			}
			enabled := p.Enabled
			pc := ProviderConfig{
				ID:      id,
				Name:    name,
				URL:     u,
				Enabled: &enabled,
				Update:  update,
			}
			pc.Badge = pc.EffectiveBadge()
			providers = append(providers, pc)
			report.ProvidersMigrated++

		case "inline":
			added := 0
			for j, rawLink := range p.Links {
				for _, line := range strings.Split(rawLink, "\n") {
					uri := strings.TrimSpace(line)
					if uri == "" || strings.HasPrefix(uri, "#") {
						continue
					}
					if !strings.Contains(uri, "://") {
						report.SkippedItems = append(report.SkippedItems, fmt.Sprintf("inline provider %q link #%d: not a URI", rawID, j+1))
						continue
					}
					added++
					baseID := sanitizeV1ID(fmt.Sprintf("%s-%d", rawID, added), fmt.Sprintf("node-%d", len(nodes)+1))
					nodeID := disambiguateID(baseID, "node", seenNodeIDs)
					nodeName := extractURIFriendlyName(uri)
					if nodeName == "" {
						if strings.TrimSpace(p.Name) != "" {
							nodeName = fmt.Sprintf("%s-%d", strings.TrimSpace(p.Name), added)
						} else {
							nodeName = nodeID
						}
					}
					enabled := p.Enabled
					nodes = append(nodes, InlineNodeConfig{
						ID:      nodeID,
						Name:    nodeName,
						Badge:   DefaultInlineBadge,
						URI:     uri,
						Enabled: &enabled,
					})
					report.InlineNodesAdded++
				}
			}
			if added == 0 {
				report.SkippedItems = append(report.SkippedItems, fmt.Sprintf("inline provider %q: no valid share links", rawID))
			}

		case "file":
			report.SkippedItems = append(report.SkippedItems, fmt.Sprintf("file provider %q: local file providers are omitted in v2; re-import as subscription or inline nodes", rawID))

		default:
			report.SkippedItems = append(report.SkippedItems, fmt.Sprintf("provider %q: unsupported kind %q", rawID, p.Kind))
		}
	}

	// Always emit the Golden 3 baseline routes matching Mobile & Desktop defaults 1:1
	// (LAN/Tailscale & geosite-cn/geoip-cn -> direct and final -> proxy are already
	// handled automatically by compiler.go in ModeRule).
	goldenBaseline := []RouteRuleConfig{
		{Match: MatchList{"ruleset:ads"}, To: "block"},
		{Match: MatchList{"ruleset:ai"}, To: "proxy"},
		{Match: MatchList{"ruleset:steam-cn"}, To: "direct"},
	}
	for _, br := range goldenBaseline {
		key := fmt.Sprintf("%s->%s/false", br.Match[0], br.To)
		seenRoutes[key] = struct{}{}
		routes = append(routes, br)
	}

	for _, g := range old.RouteGroups {
		target := mapV1ActionTarget(g.Action)
		for _, r := range g.Rules {
			tok, ok := convertV1UserRule(r)
			if !ok {
				desc := strings.TrimSpace(r.Text)
				if desc == "" {
					desc = r.Type + ":" + r.Value
				}
				report.SkippedItems = append(report.SkippedItems, fmt.Sprintf("rule %q in group %q: unsupported rule syntax", desc, g.ID))
				continue
			}
			if isRedundantV1BuiltinPresetRule(tok, target) {
				continue
			}
			dedupKey := fmt.Sprintf("%s->%s/%v", strings.ToLower(tok), target, r.Disabled)
			if _, exists := seenRoutes[dedupKey]; exists {
				continue
			}
			seenRoutes[dedupKey] = struct{}{}
			routes = append(routes, RouteRuleConfig{
				Match:    MatchList{tok},
				To:       target,
				Disabled: r.Disabled,
			})
			report.RoutesMigrated++
		}
	}

	outYAML, err := renderMigratedYAML(Config{
		Providers: providers,
		Nodes:     nodes,
		Routes:    routes,
	})
	if err != nil {
		return nil, MigrateReport{}, err
	}
	return outYAML, report, nil
}

var (
	v1RedundantAISupplements = map[string]struct{}{
		"domain:openai-api.arkoselabs.com":    {},
		"suffix:client-api.arkoselabs.com":    {},
		"suffix:arkoselabs.com":               {},
		"suffix:ai.com":                       {},
		"suffix:featuregates.org":             {},
		"suffix:openaiapi-site.azureedge.net": {},
		"suffix:openaicom.imgix.net":          {},
		"suffix:v0.dev":                       {},
		"cidr:24.199.123.28/32":               {},
		"cidr:64.23.132.171/32":               {},
		"cidr:160.79.104.0/21":                {},
		"cidr:153.61.208.0/20":                {},
		"cidr:153.61.224.0/22":                {},
		"cidr:2607:6bc0::/48":                 {},
	}

	v1RedundantSteamCNSupplements = map[string]struct{}{
		"suffix:steamcontent.com":                   {},
		"suffix:steamserver.net":                    {},
		"suffix:steamcdn-a.akamaihd.net":            {},
		"suffix:steamchina.com":                     {},
		"suffix:wmsjsteam.com":                      {},
		"suffix:dl.steam.clngaa.com":                {},
		"suffix:st.dl.eccdnx.com":                   {},
		"suffix:st.dl.pinyuncloud.com":              {},
		"suffix:st.dl.bscstorage.net":               {},
		"suffix:cdn.steam.tools":                    {},
		"domain:steampipe.steamcontent.tnkjmec.com": {},
	}

	v1RedundantDownloadToolApps = map[string]struct{}{
		"app:qbittorrent.exe":  {},
		"app:aria2c.exe":       {},
		"app:thunder.exe":      {},
		"app:baidunetdisk.exe": {},
		"app:weiyun.exe":       {},
		"app:fdm.exe":          {},
		"app:utorrent.exe":     {},
		"app:transmission.exe": {},
		"app:motrix.exe":       {},
	}
)

// isRedundantV1BuiltinPresetRule omits legacy v1 built-in preset rules that are
// already baked into the Golden 3 rulesets (ruleset:ai, ruleset:steam-cn) or
// legacy desktop download-tool .exe presets, while keeping genuine user-added
// custom domain, CIDR, keyword, and app rules.
func isRedundantV1BuiltinPresetRule(tok, target string) bool {
	lower := strings.ToLower(strings.TrimSpace(tok))
	switch target {
	case "proxy":
		if _, ok := v1RedundantAISupplements[lower]; ok {
			return true
		}
	case "direct":
		if _, ok := v1RedundantSteamCNSupplements[lower]; ok {
			return true
		}
		if _, ok := v1RedundantDownloadToolApps[lower]; ok {
			return true
		}
	}
	return false
}

func renderMigratedYAML(cfg Config) ([]byte, error) {
	root := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
	}
	doc := &yaml.Node{
		Kind:        yaml.DocumentNode,
		HeadComment: "# Vane 2.0 配置文件（由 vane migrate-v1 自动从 v1 shared.json 迁移生成）",
		Content:     []*yaml.Node{root},
	}

	providersKey := &yaml.Node{
		Kind:        yaml.ScalarNode,
		Tag:         "!!str",
		Value:       "providers",
		HeadComment: "# 1. 订阅节点源（节点列表落本地缓存，不同步）",
	}
	providersVal := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if len(cfg.Providers) == 0 {
		providersVal.Style = yaml.FlowStyle
	}
	for _, p := range cfg.Providers {
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		appendMappingScalar(m, "id", "!!str", p.ID)
		if p.Name != "" {
			appendMappingScalar(m, "name", "!!str", p.Name)
		}
		if p.Badge != "" {
			appendMappingScalar(m, "badge", "!!str", p.Badge)
		}
		appendMappingScalar(m, "url", "!!str", p.URL)
		appendMappingScalar(m, "enabled", "!!bool", fmt.Sprintf("%v", p.IsEnabled()))
		if p.Update != "" {
			appendMappingScalar(m, "update", "!!str", p.Update)
		}
		providersVal.Content = append(providersVal.Content, m)
	}

	nodesKey := &yaml.Node{
		Kind:        yaml.ScalarNode,
		Tag:         "!!str",
		Value:       "nodes",
		HeadComment: "# 2. 自建单节点（与订阅节点平权入池，随 vane.yaml 加密同步）",
	}
	nodesVal := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if len(cfg.Nodes) == 0 {
		nodesVal.Style = yaml.FlowStyle
	}
	for _, n := range cfg.Nodes {
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		appendMappingScalar(m, "id", "!!str", n.ID)
		if n.Name != "" {
			appendMappingScalar(m, "name", "!!str", n.Name)
		}
		if n.Badge != "" {
			appendMappingScalar(m, "badge", "!!str", n.Badge)
		}
		appendMappingScalar(m, "uri", "!!str", n.URI)
		appendMappingScalar(m, "enabled", "!!bool", fmt.Sprintf("%v", n.IsEnabled()))
		nodesVal.Content = append(nodesVal.Content, m)
	}

	outboundsKey := &yaml.Node{
		Kind:        yaml.ScalarNode,
		Tag:         "!!str",
		Value:       "outbounds",
		HeadComment: "# 3. 自定义出站组与链式落地",
	}
	outboundsVal := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}

	routesKey := &yaml.Node{
		Kind:        yaml.ScalarNode,
		Tag:         "!!str",
		Value:       "routes",
		HeadComment: "# 4. 例外分流指派（自上而下首条命中）",
	}
	routesVal := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if len(cfg.Routes) == 0 {
		routesVal.Style = yaml.FlowStyle
	}
	for _, r := range cfg.Routes {
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		m.Content = append(m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "match"},
			buildMatchYAMLNode(r.Match),
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "to"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: r.To},
		)
		if r.Disabled {
			appendMappingScalar(m, "disabled", "!!bool", "true")
		}
		routesVal.Content = append(routesVal.Content, m)
	}

	root.Content = append(root.Content,
		providersKey, providersVal,
		nodesKey, nodesVal,
		outboundsKey, outboundsVal,
		routesKey, routesVal,
	)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		_ = enc.Close()
		return nil, fmt.Errorf("config: encode migrated yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("config: close migrated yaml encoder: %w", err)
	}
	out := buf.Bytes()
	if _, err := ParseAndValidate(out); err != nil {
		return nil, fmt.Errorf("config: validate migrated yaml: %w", err)
	}
	return out, nil
}

func sanitizeV1ID(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	cleaned := strings.Trim(b.String(), "-")
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

func disambiguateID(base, prefix string, seen map[string]struct{}) string {
	candidate := base
	if isReservedID(candidate) {
		candidate = prefix + "-" + candidate
	}
	for n := 2; ; n++ {
		lower := strings.ToLower(candidate)
		if _, exists := seen[lower]; !exists && !isReservedID(candidate) {
			seen[lower] = struct{}{}
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
}

func extractURIFriendlyName(uri string) string {
	idx := strings.LastIndexByte(uri, '#')
	if idx < 0 || idx+1 >= len(uri) {
		return ""
	}
	frag := strings.TrimSpace(uri[idx+1:])
	if decoded, err := url.QueryUnescape(frag); err == nil && strings.TrimSpace(decoded) != "" {
		return strings.TrimSpace(decoded)
	}
	return frag
}

func mapV1ActionTarget(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "direct":
		return "direct"
	case "reject":
		return "block"
	default:
		return "proxy"
	}
}

func convertV1UserRule(r v1UserRule) (string, bool) {
	typ := strings.ToUpper(strings.TrimSpace(r.Type))
	val := strings.TrimSpace(r.Value)
	if typ == "" && r.Text != "" {
		parts := strings.Split(r.Text, ",")
		if len(parts) >= 2 {
			typ = strings.ToUpper(strings.TrimSpace(parts[0]))
			val = strings.TrimSpace(parts[1])
		}
	}
	if val == "" {
		return "", false
	}
	var kind string
	switch typ {
	case "DOMAIN":
		kind = MatchDomain
	case "DOMAIN-SUFFIX":
		kind = MatchSuffix
	case "DOMAIN-KEYWORD":
		kind = MatchKeyword
	case "IP-CIDR", "IP-CIDR6":
		kind = MatchCIDR
	case "PROCESS-NAME":
		kind = MatchApp
	default:
		return "", false
	}
	k, v, err := ParseMatchToken(kind + ":" + val)
	if err != nil {
		return "", false
	}
	return k + ":" + v, true
}
