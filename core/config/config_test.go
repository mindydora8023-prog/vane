package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/config"
)

func TestDefaultYAMLAndMatchTokens(t *testing.T) {
	cfg, err := config.ParseAndValidate(config.DefaultYAML())
	if err != nil {
		t.Fatalf("DefaultYAML failed ParseAndValidate: %v", err)
	}
	if len(cfg.Routes) != 3 ||
		cfg.Routes[0].To != "block" || !slices.Equal([]string(cfg.Routes[0].Match), []string{"ruleset:ads"}) ||
		cfg.Routes[1].To != "proxy" || !slices.Equal([]string(cfg.Routes[1].Match), []string{"ruleset:ai"}) ||
		cfg.Routes[2].To != "direct" || !slices.Equal([]string(cfg.Routes[2].Match), []string{"ruleset:steam-cn"}) {
		t.Fatalf("unexpected DefaultYAML Golden 3 routes: %+v", cfg.Routes)
	}

	validTokens := []struct {
		in   string
		kind string
		val  string
	}{
		{"DOMAIN:Claude.ai", "domain", "Claude.ai"},
		{" suffix : anthropic.com ", "suffix", "anthropic.com"},
		{"Keyword:google", "keyword", "google"},
		{"CIDR:100.64.0.0/10", "cidr", "100.64.0.0/10"},
		{"ruleset:ai", "ruleset", "ai"},
		{"APP:Weixin.exe", "app", "Weixin.exe"},
	}
	for _, tc := range validTokens {
		k, v, err := config.ParseMatchToken(tc.in)
		if err != nil {
			t.Fatalf("ParseMatchToken(%q) error: %v", tc.in, err)
		}
		if k != tc.kind || v != tc.val {
			t.Fatalf("ParseMatchToken(%q) = (%q, %q), want (%q, %q)", tc.in, k, v, tc.kind, tc.val)
		}
	}

	invalidTokens := []string{
		"",
		"domain",
		"domain:",
		"domain:   ",
		"geoip:cn",
		"port:443",
		":example.com",
	}
	for _, tok := range invalidTokens {
		if _, _, err := config.ParseMatchToken(tok); err == nil {
			t.Fatalf("ParseMatchToken(%q) unexpectedly succeeded", tok)
		}
	}
}

func TestMatchListRejectsNestedMapAndAcceptsScalarOrList(t *testing.T) {
	validYAML := `
providers:
  - id: main
    name: 主力专线机场
    url: https://sub.example.com/clash
nodes:
  - id: self-us
    name: 美西自建
    uri: vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?security=tls#US
outbounds:
  - id: main-us
    name: 美区优选
    type: auto
    providers: [main]
    regions: [us]
    exclude: "倍率|x5"
  - id: clean-us
    type: detour
    node: self-us
    via: auto
routes:
  - match: DOMAIN:claude.ai
    to: clean-us
  - match: [Suffix:anthropic.com, app:Weixin.exe, app:com.tencent.mm]
    to: direct
`
	cfg, err := config.ParseAndValidate([]byte(validYAML))
	if err != nil {
		t.Fatalf("ParseAndValidate validYAML failed: %v", err)
	}
	if cfg.Providers[0].Badge != "主力专线" || !cfg.Providers[0].IsEnabled() {
		t.Fatalf("unexpected provider defaults: %+v", cfg.Providers[0])
	}
	if cfg.Nodes[0].Badge != "自建" || !cfg.Nodes[0].IsEnabled() {
		t.Fatalf("unexpected node defaults: %+v", cfg.Nodes[0])
	}
	if !slices.Equal([]string(cfg.Routes[0].Match), []string{"domain:claude.ai"}) {
		t.Fatalf("unexpected route[0].Match: %v", cfg.Routes[0].Match)
	}
	if !slices.Equal([]string(cfg.Routes[1].Match), []string{"suffix:anthropic.com", "app:Weixin.exe", "app:com.tencent.mm"}) {
		t.Fatalf("unexpected route[1].Match: %v", cfg.Routes[1].Match)
	}

	rejectedCases := []struct {
		name string
		yaml string
	}{
		{
			name: "nested map directly in match",
			yaml: `
routes:
  - match:
      domain: claude.ai
    to: direct
`,
		},
		{
			name: "nested map inside match sequence",
			yaml: `
routes:
  - match:
      - domain: claude.ai
    to: direct
`,
		},
		{
			name: "reserved provider id",
			yaml: `
providers:
  - id: direct
    url: https://sub.example.com
`,
		},
		{
			name: "reserved outbound id auto",
			yaml: `
outbounds:
  - id: auto
    type: select
`,
		},
		{
			name: "reserved builtin outbound id proxy",
			yaml: `
outbounds:
  - id: proxy
    type: auto
`,
		},
		{
			name: "invalid outbound selection mode",
			yaml: `
outbounds:
  - id: ai
    type: auto
    mode: fuzzy
    nodes: [HK-01]
`,
		},
		{
			name: "duplicate node and outbound id",
			yaml: `
nodes:
  - id: shared-id
    uri: socks5://127.0.0.1:1080#local
outbounds:
  - id: shared-id
    type: select
`,
		},
		{
			name: "node with both uri and outbound",
			yaml: `
nodes:
  - id: bad-node
    uri: socks5://127.0.0.1:1080
    outbound:
      type: socks
`,
		},
	}

	for _, tc := range rejectedCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := config.ParseAndValidate([]byte(tc.yaml)); err == nil {
				t.Fatalf("expected ParseAndValidate error for %s, got nil", tc.name)
			}
		})
	}
}

func TestASTCommentAndUnrelatedSectionPreservation(t *testing.T) {
	handwritten := `# Vane 2.0 个人核心配置（顶部手写注释第一行）
# 顶部手写注释第二行：请勿丢失

# 一、机场订阅段落注释
providers:
  - id: main # 主力 ID 行尾注释
    name: 主力专线
    badge: 主力
    url: https://sub1.example.com/clash
    enabled: true # 主力开关注释
    update: 24h
  # 备用机场项前独立注释
  - id: backup
    name: 备用机场
    url: https://sub2.example.com/clash
    enabled: true

# 二、无关自定义备忘段落（必须原样保留）
x-notes:
  maintainer: fold-and-desktop # 无关段落行尾注释

# 三、例外分流指派注释
routes:
  # 广告拦截规则注释
  - match: ruleset:ads # match 行尾注释
    to: block # to 行尾注释
  - match: [domain:claude.ai, suffix:anthropic.com]
    to: auto
# 文件末尾守卫注释
`

	step1, err := config.SetProviderEnabled([]byte(handwritten), "main", false)
	if err != nil {
		t.Fatalf("SetProviderEnabled: %v", err)
	}
	step2, err := config.UpsertProvider(step1, config.ProviderConfig{
		ID:      "third",
		Name:    "第三机场",
		Badge:   "三号",
		URL:     "https://sub3.example.com/v2",
		Enabled: config.BoolPtr(true),
		Update:  "72h",
	})
	if err != nil {
		t.Fatalf("UpsertProvider insert: %v", err)
	}
	step3, err := config.SetRouteTarget(step2, 1, "direct")
	if err != nil {
		t.Fatalf("SetRouteTarget: %v", err)
	}
	// UpsertRoute with identical match updates existing target instead of duplicating.
	step4, err := config.UpsertRoute(step3, config.MatchList{"DOMAIN:claude.ai", "suffix:anthropic.com"}, "proxy")
	if err != nil {
		t.Fatalf("UpsertRoute update existing: %v", err)
	}
	// UpsertRoute with new match appends to end.
	step5, err := config.UpsertRoute(step4, config.MatchList{"app:Weixin.exe", "app:com.tencent.mm"}, "direct")
	if err != nil {
		t.Fatalf("UpsertRoute append: %v", err)
	}
	step6, err := config.RemoveProvider(step5, "backup")
	if err != nil {
		t.Fatalf("RemoveProvider: %v", err)
	}
	// UpsertOutboundGroup when top-level outbounds: does not exist yet (inserts before routes:, auto-derives ID when omitted).
	step6b, err := config.UpsertOutboundGroup(step6, config.OutboundGroupConfig{
		Name:  "AI 服务",
		Type:  config.OutboundTypeAuto,
		Mode:  config.OutboundModeInclude,
		Nodes: []string{"main:US-01", "main:SG-01"},
	})
	if err != nil {
		t.Fatalf("UpsertOutboundGroup insert: %v", err)
	}
	// Update existing outbound group in-place to exclude mode.
	step6c, err := config.UpsertOutboundGroup(step6b, config.OutboundGroupConfig{
		ID:    "ai",
		Name:  "AI 优选",
		Mode:  "EXCLUDE",
		Nodes: []string{"main:HK-01"},
	})
	if err != nil {
		t.Fatalf("UpsertOutboundGroup update: %v", err)
	}
	// Auto-generate g-<hash6> ID for pure-Chinese group name, then remove it.
	step6d, err := config.UpsertOutboundGroup(step6c, config.OutboundGroupConfig{
		Name:  "流媒体纯中文组",
		Mode:  config.OutboundModeInclude,
		Nodes: []string{"main:JP-01"},
	})
	if err != nil {
		t.Fatalf("UpsertOutboundGroup pure-Chinese insert: %v", err)
	}
	parsedWithOutbounds, err := config.ParseAndValidate(step6d)
	if err != nil {
		t.Fatalf("ParseAndValidate after UpsertOutboundGroup: %v", err)
	}
	if len(parsedWithOutbounds.Outbounds) != 2 ||
		parsedWithOutbounds.Outbounds[0].ID != "ai" ||
		parsedWithOutbounds.Outbounds[0].Name != "AI 优选" ||
		parsedWithOutbounds.Outbounds[0].Mode != config.OutboundModeExclude ||
		!slices.Equal(parsedWithOutbounds.Outbounds[0].Nodes, []string{"main:HK-01"}) ||
		!strings.HasPrefix(parsedWithOutbounds.Outbounds[1].ID, "g-") {
		t.Fatalf("unexpected outbounds after UpsertOutboundGroup: %+v", parsedWithOutbounds.Outbounds)
	}
	step6e, err := config.RemoveOutboundGroup(step6d, parsedWithOutbounds.Outbounds[1].ID)
	if err != nil {
		t.Fatalf("RemoveOutboundGroup: %v", err)
	}

	rendered := string(step6e)
	mustKeep := []string{
		"# Vane 2.0 个人核心配置（顶部手写注释第一行）",
		"# 顶部手写注释第二行：请勿丢失",
		"# 一、机场订阅段落注释",
		"# 主力 ID 行尾注释",
		"# 主力开关注释",
		"# 二、无关自定义备忘段落（必须原样保留）",
		"x-notes:",
		"maintainer: fold-and-desktop # 无关段落行尾注释",
		"# 三、例外分流指派注释",
		"# 广告拦截规则注释",
		"# match 行尾注释",
		"# to 行尾注释",
		"# 文件末尾守卫注释",
	}
	for _, comment := range mustKeep {
		if !strings.Contains(rendered, comment) {
			t.Fatalf("AST mutation lost comment/section %q in output:\n%s", comment, rendered)
		}
	}

	parsed, err := config.ParseAndValidate(step6e)
	if err != nil {
		t.Fatalf("ParseAndValidate after AST mutations: %v", err)
	}
	if len(parsed.Providers) != 2 || parsed.Providers[0].ID != "main" || parsed.Providers[0].IsEnabled() || parsed.Providers[1].ID != "third" {
		t.Fatalf("unexpected providers after AST mutations: %+v", parsed.Providers)
	}
	if len(parsed.Outbounds) != 1 || parsed.Outbounds[0].ID != "ai" {
		t.Fatalf("unexpected outbounds after AST mutations: %+v", parsed.Outbounds)
	}
	if len(parsed.Routes) != 3 || parsed.Routes[1].To != "proxy" || parsed.Routes[2].To != "direct" {
		t.Fatalf("unexpected routes after AST mutations: %+v", parsed.Routes)
	}

	// UpdateRouteRules: add custom supplement + exclude exemption in-place on routes[0], preserving comments.
	step6f, err := config.UpdateRouteRules(
		step6e,
		0,
		config.MatchList{"ruleset:ads", "SUFFIX:ad-extra.example.com"},
		config.MatchList{"DOMAIN:addata.jd.com"},
	)
	if err != nil {
		t.Fatalf("UpdateRouteRules add supplement+exclude: %v", err)
	}
	parsedWithExcl, err := config.ParseAndValidate(step6f)
	if err != nil {
		t.Fatalf("ParseAndValidate after UpdateRouteRules: %v", err)
	}
	if !slices.Equal([]string(parsedWithExcl.Routes[0].Match), []string{"ruleset:ads", "suffix:ad-extra.example.com"}) ||
		!slices.Equal([]string(parsedWithExcl.Routes[0].Exclude), []string{"domain:addata.jd.com"}) {
		t.Fatalf("unexpected routes[0] after UpdateRouteRules: %+v", parsedWithExcl.Routes[0])
	}
	// Clearing exclude removes the exclude: key completely while preserving comments.
	step6g, err := config.UpdateRouteRules(
		step6f,
		0,
		config.MatchList{"ruleset:ads"},
		nil,
	)
	if err != nil {
		t.Fatalf("UpdateRouteRules clear exclude: %v", err)
	}
	if strings.Contains(string(step6g), "exclude:") || !strings.Contains(string(step6g), "# 广告拦截规则注释") {
		t.Fatalf("expected exclude: key removed and comments preserved:\n%s", string(step6g))
	}

	step7, err := config.RemoveRoute(step6g, 2)
	if err != nil {
		t.Fatalf("RemoveRoute: %v", err)
	}
	if !strings.Contains(string(step7), "# 文件末尾守卫注释") {
		t.Fatalf("RemoveRoute lost trailing file comment:\n%s", string(step7))
	}
}

func TestYAMLFileAndRedactedConfig(t *testing.T) {
	dir := t.TempDir()
	yf, err := config.OpenYAMLFile(filepath.Join(dir, config.YAMLFileName))
	if err != nil {
		t.Fatalf("OpenYAMLFile: %v", err)
	}

	if err := yf.Mutate(func(raw []byte) ([]byte, error) {
		return config.UpsertProvider(raw, config.ProviderConfig{
			ID:  "main",
			URL: "https://sub.example.com:8443/api/v1?token=supersecret",
		})
	}); err != nil {
		t.Fatalf("YAMLFile.Mutate: %v", err)
	}

	cfg, err := yf.Load()
	if err != nil {
		t.Fatalf("YAMLFile.Load: %v", err)
	}
	red := cfg.Redacted()
	if red.Providers[0].URL != "https://sub.example.com:8443" {
		t.Fatalf("Redacted provider URL = %q, want https://sub.example.com:8443", red.Providers[0].URL)
	}

	// Regression: nested []any slices (e.g. WireGuard peers[].pre_shared_key)
	// and HTTP headers (Authorization / Proxy-Authorization) inside nodes[].outbound
	// must be deep-copied and scrubbed without mutating the original Config.
	rawNested := `providers: []
nodes:
  - id: wg-edge
    name: WireGuard 自建
    outbound:
      type: wireguard
      private_key: WG_PRIV_CANARY_SECRET
      peers:
        - server: 198.51.100.10
          server_port: 51820
          public_key: WG_PEER_PUB_CANARY
          pre_shared_key: WG_PSK_CANARY_SECRET
          reserved: [1, 2, 3]
      transport:
        type: http
        path: /tunnel
        url: https://cdn.example.com:8443/secret/path?token=URL_CANARY_TOKEN
        headers:
          Authorization: Bearer BEARER_CANARY_SECRET
          Proxy-Authorization: Basic PROXY_AUTH_CANARY_SECRET
          X-Trace: "auth_key=INLINE_KV_CANARY"
routes: []
`
	nestedCfg, err := config.ParseAndValidate([]byte(rawNested))
	if err != nil {
		t.Fatalf("ParseAndValidate nested outbound: %v", err)
	}
	redNested := nestedCfg.Redacted()
	encodedRed, err := json.Marshal(redNested)
	if err != nil {
		t.Fatalf("json.Marshal redacted nested config: %v", err)
	}
	redStr := string(encodedRed)
	for _, secret := range []string{
		"WG_PRIV_CANARY_SECRET",
		"WG_PEER_PUB_CANARY",
		"WG_PSK_CANARY_SECRET",
		"URL_CANARY_TOKEN",
		"/secret/path",
		"BEARER_CANARY_SECRET",
		"PROXY_AUTH_CANARY_SECRET",
		"INLINE_KV_CANARY",
	} {
		if strings.Contains(redStr, secret) {
			t.Fatalf("Redacted() leaked nested secret %q in:\n%s", secret, redStr)
		}
	}

	// Verify original unredacted Config was not mutated in place (deep copy check).
	origPeers := nestedCfg.Nodes[0].Outbound["peers"].([]any)
	origPeer0 := origPeers[0].(map[string]any)
	if origPeer0["pre_shared_key"] != "WG_PSK_CANARY_SECRET" {
		t.Fatalf("Redacted() mutated original peers slice in place: %+v", origPeer0)
	}
	origHeaders := nestedCfg.Nodes[0].Outbound["transport"].(map[string]any)["headers"].(map[string]any)
	if origHeaders["Authorization"] != "Bearer BEARER_CANARY_SECRET" {
		t.Fatalf("Redacted() mutated original headers map in place: %+v", origHeaders)
	}
}

func TestLocalStoreRepairAndConcurrency(t *testing.T) {
	dir := t.TempDir()
	corruptEnums := `{
		"mixedPort": 0,
		"takeoverMethod": "invalid-method",
		"mode": "broken-mode",
		"mainOutbound": "   ",
		"splitTunnelMode": "bad",
		"splitTunnelApps": [" com.tencent.mm ", "", "com.tencent.mm"],
		"tailscale": {"hostname": ""},
		"theme": "neon"
	}`
	if err := os.WriteFile(filepath.Join(dir, config.LocalFileName), []byte(corruptEnums), 0o600); err != nil {
		t.Fatalf("seed local.json: %v", err)
	}

	store, err := config.NewLocalStore(dir, buildinfo.DevMixedPort)
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	got := store.Get()
	if got.MixedPort != buildinfo.DevMixedPort {
		t.Fatalf("MixedPort = %d, want %d", got.MixedPort, buildinfo.DevMixedPort)
	}
	if got.TakeoverMethod != config.TakeoverSystemProxy || got.Mode != config.ModeRule ||
		got.MainOutbound != "auto" || got.SplitTunnelMode != config.SplitTunnelExclude ||
		got.Tailscale.Hostname != "vane-phone" || got.Theme != config.ThemeSystem {
		t.Fatalf("enum repair failed: %+v", got)
	}
	if !slices.Equal(got.SplitTunnelApps, []string{"com.tencent.mm"}) {
		t.Fatalf("SplitTunnelApps dedup failed: %v", got.SplitTunnelApps)
	}

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = store.Update(func(c *config.LocalConfig) error {
				c.Selected["auto"] = "main:HK-01"
				c.TakeoverMethod = "bogus-enum-repaired-on-save"
				return nil
			})
			_ = store.Get()
		}(i)
	}
	wg.Wait()

	after := store.Get()
	if after.TakeoverMethod != config.TakeoverSystemProxy || after.Selected["auto"] != "main:HK-01" {
		t.Fatalf("unexpected state after concurrent updates: %+v", after)
	}
}

func TestMigrateV1(t *testing.T) {
	v1Fixture := `{
		"schemaVersion": 1,
		"providers": [
			{
				"id": "main",
				"name": "主力专线机场",
				"kind": "subscription",
				"url": "https://sub1.example.com/clash?token=abc",
				"enabled": true,
				"updateHours": 24
			},
			{
				"id": "self",
				"name": "自建节点集",
				"kind": "inline",
				"links": [
					"vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?security=tls#US-Self\nhy2://pw@5.6.7.8:8443/?sni=example.com#%E9%A6%99%E6%B8%AF%E8%87%AA%E5%BB%BA"
				],
				"enabled": true
			},
			{
				"id": "oldfile",
				"name": "旧本地文件",
				"kind": "file",
				"fileName": "old.yaml",
				"enabled": false
			}
		],
		"routeGroups": [
			{
				"id": "block",
				"action": "reject",
				"services": ["ads"]
			},
			{
				"id": "ai",
				"action": "proxy",
				"rules": [
					{"id": "r1", "type": "DOMAIN-SUFFIX", "value": "anthropic.com"},
					{"id": "r2", "type": "DOMAIN", "value": "claude.ai"},
					{"id": "preset-ai-1", "type": "DOMAIN", "value": "openai-api.arkoselabs.com"},
					{"id": "preset-ai-2", "type": "IP-CIDR", "value": "160.79.104.0/21"}
				]
			},
			{
				"id": "direct",
				"action": "direct",
				"rules": [
					{"id": "r3", "type": "PROCESS-NAME", "value": "Weixin.exe"},
					{"id": "r4", "type": "IP-CIDR", "value": "192.168.50.0/24"},
					{"id": "preset-steam", "type": "DOMAIN-SUFFIX", "value": "steamcontent.com"},
					{"id": "preset-dl", "type": "PROCESS-NAME", "value": "qbittorrent.exe"}
				]
			}
		]
	}`

	yamlBytes, report, err := config.MigrateV1([]byte(v1Fixture))
	if err != nil {
		t.Fatalf("MigrateV1 failed: %v", err)
	}
	if report.ProvidersMigrated != 1 || report.InlineNodesAdded != 2 || report.RoutesMigrated != 4 || len(report.SkippedItems) != 1 {
		t.Fatalf("unexpected MigrateReport: %+v", report)
	}
	if !strings.Contains(string(yamlBytes), "# 1. 订阅节点源") {
		t.Fatalf("migrated YAML missing section comments:\n%s", string(yamlBytes))
	}

	cfg, err := config.ParseAndValidate(yamlBytes)
	if err != nil {
		t.Fatalf("ParseAndValidate migrated YAML failed: %v", err)
	}
	if len(cfg.Providers) != 1 || cfg.Providers[0].Update != "24h" || cfg.Providers[0].Badge != "主力专线" {
		t.Fatalf("unexpected migrated providers: %+v", cfg.Providers)
	}
	if len(cfg.Nodes) != 2 || cfg.Nodes[1].Name != "香港自建" {
		t.Fatalf("unexpected migrated inline nodes: %+v", cfg.Nodes)
	}
	if len(cfg.Routes) != 7 ||
		cfg.Routes[0].To != "block" || !slices.Equal([]string(cfg.Routes[0].Match), []string{"ruleset:ads"}) ||
		cfg.Routes[1].To != "proxy" || !slices.Equal([]string(cfg.Routes[1].Match), []string{"ruleset:ai"}) ||
		cfg.Routes[2].To != "direct" || !slices.Equal([]string(cfg.Routes[2].Match), []string{"ruleset:steam-cn"}) {
		t.Fatalf("unexpected migrated Golden 3 baseline routes: %+v", cfg.Routes)
	}
	if cfg.Routes[3].To != "proxy" || cfg.Routes[4].To != "proxy" {
		t.Fatalf("expected legacy v1 'proxy' custom routes to migrate to 'proxy', got: %+v", cfg.Routes)
	}
	if cfg.Routes[5].To != "direct" || cfg.Routes[6].To != "direct" {
		t.Fatalf("expected legacy v1 'direct' custom routes to migrate to 'direct', got: %+v", cfg.Routes)
	}
}
