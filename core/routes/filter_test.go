package routes

// Node filtering: the keyword-to-regex conversion, the include/exclude combination,
// the provider scope, and the zero-hit guard that keeps an empty group from ever
// reaching the engine. The last assertion is a real `mihomo -t`, because the whole
// point of the guard is that the engine still accepts the config.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestKeywordFilterEscapesAndIgnoresCase(t *testing.T) {
	f, err := BuildNodeFilter(nil, "香港 hk, HK", "剩余流量 到期", false)
	if err != nil {
		t.Fatalf("BuildNodeFilter: %v", err)
	}
	if !strings.HasPrefix(f.Include, "(?i)(") {
		t.Errorf("include filter is not a case-insensitive group: %q", f.Include)
	}
	// A keyword is matched literally: the dot in a node name is a dot, not "any".
	dot, err := BuildNodeFilter(nil, "1.2", "", false)
	if err != nil {
		t.Fatalf("BuildNodeFilter dot: %v", err)
	}
	if !strings.Contains(dot.Include, `1\.2`) {
		t.Errorf("a dot in a keyword was not escaped: %q", dot.Include)
	}

	for _, name := range []string{"🇭🇰 香港-01", "HK-02", "hk-03"} {
		if !f.Matches(name) {
			t.Errorf("include filter dropped %q", name)
		}
	}
	if f.Matches("🇺🇸 美国-01") {
		t.Error("include filter kept a node it does not name")
	}
	for _, banner := range []string{"剩余流量：120 GB", "套餐到期：2026-12-31"} {
		if f.Matches(banner) {
			t.Errorf("exclude filter kept the banner %q", banner)
		}
	}
	if !f.Matches("HK-01 · sub") {
		t.Error("exclude filter dropped a real node")
	}
}

func TestFilterRegexModeUsesRawExpression(t *testing.T) {
	f, err := BuildNodeFilter(nil, `^HK-\d+$`, "", true)
	if err != nil {
		t.Fatalf("BuildNodeFilter: %v", err)
	}
	if f.Include != `^HK-\d+$` {
		t.Errorf("regex mode altered the expression: %q", f.Include)
	}
	if !f.Matches("HK-01") || f.Matches("JP-01") {
		t.Error("regex mode did not apply the expression as written")
	}

	if _, err := BuildNodeFilter(nil, "(", "", true); err == nil {
		t.Fatal("an invalid regex was accepted")
	}
}

func TestRegionAndIncludeMergeIntoFilter(t *testing.T) {
	// A stored group may carry the legacy region list plus the newer include text;
	// both are positive name filters and merge into the one include expression.
	f, err := BuildNodeFilter([]string{"us"}, "GPT", "", false)
	if err != nil {
		t.Fatalf("BuildNodeFilter: %v", err)
	}
	for _, name := range []string{"美国-洛杉矶", "US-Seattle", "GPT-4-Node"} {
		if !f.Matches(name) {
			t.Errorf("merged filter dropped %q", name)
		}
	}
	if f.Matches("日本-东京") {
		t.Error("merged filter kept a node matching neither list")
	}
}

// providerInputWithNodes builds a compile input whose one provider has a staged
// file and a reported node list, so the compiler can measure a filter against it.
func providerInputWithNodes(t *testing.T, names []string) CompileInput {
	t.Helper()
	in := baseInput(t)
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var body strings.Builder
	body.WriteString("proxies:\n")
	for i, name := range names {
		body.WriteString("  - name: \"" + name + "\"\n")
		body.WriteString("    type: ss\n")
		body.WriteString("    server: 192.0.2." + string(rune('1'+i)) + "\n")
		body.WriteString("    port: 443\n")
		body.WriteString("    cipher: aes-128-gcm\n")
		body.WriteString("    password: secret\n")
	}
	if err := os.WriteFile(filepath.Join(provDir, "p-filt.yaml"), []byte(body.String()), 0o600); err != nil {
		t.Fatalf("write provider: %v", err)
	}
	in.Shared.Providers = []config.ProviderSpec{{
		ID: "filt", Name: "filtered", Kind: config.ProviderSubscription,
		FileName: "p-filt.yaml", Enabled: true, Suffix: " · filt",
	}}
	// The engine reports node names with the provider's additional-suffix applied, so
	// the explicit fallback list and the filter both see the suffixed names.
	suffixed := make([]string, 0, len(names))
	for _, name := range names {
		suffixed = append(suffixed, name+" · filt")
	}
	in.ProviderNodes = map[string][]string{"filt": suffixed}
	return in
}

// groupByName finds a compiled proxy-group map by name.
func groupByName(t *testing.T, cfg map[string]any, name string) map[string]any {
	t.Helper()
	groups, _ := cfg["proxy-groups"].([]any)
	for _, raw := range groups {
		group, _ := raw.(map[string]any)
		if group["name"] == name {
			return group
		}
	}
	t.Fatalf("no proxy-group %q", name)
	return nil
}

func TestCompileWritesIncludeAndExcludeFilter(t *testing.T) {
	in := providerInputWithNodes(t, []string{"香港-01", "HK-02", "美国-01"})
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].IncludeFilter = "香港 hk"
			in.Shared.RouteGroups[i].ExcludeFilter = "到期"
		}
	}

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	cfg := decodeConfig(t, res)

	auto := groupByName(t, cfg, OutboundAuto(config.GroupAI))
	filter, _ := auto["filter"].(string)
	exclude, _ := auto["exclude-filter"].(string)
	if !strings.Contains(filter, "香港") || !strings.Contains(filter, "hk") {
		t.Errorf("url-test group has no include filter: %q", filter)
	}
	if !strings.Contains(exclude, "到期") {
		t.Errorf("url-test group has no exclude filter: %q", exclude)
	}

	selector := groupByName(t, cfg, OutboundSelector(config.GroupAI))
	if got, _ := selector["filter"].(string); got != filter {
		t.Errorf("selector filter %q differs from the auto group's %q", got, filter)
	}
	runMihomoTest(t, in, res)
}

func TestCompileZeroHitFallsBackToUnfilteredPool(t *testing.T) {
	in := providerInputWithNodes(t, []string{"香港-01", "HK-02"})
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].IncludeFilter = "火星 不存在"
		}
	}

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "命中 0") {
			found = true
		}
	}
	if !found {
		t.Fatalf("a zero-hit filter did not produce a warning: %v", res.Warnings)
	}

	cfg := decodeConfig(t, res)
	auto := groupByName(t, cfg, OutboundAuto(config.GroupAI))
	if filter, ok := auto["filter"].(string); ok && filter != "" {
		t.Errorf("the zero-hit group kept a filter, so it would have no nodes: %q", filter)
	}
	// And the engine still accepts it: the point of the fallback.
	runMihomoTest(t, in, res)
}

// suffix names since the engine labels provider nodes with their suffix.
func TestCompileSelectionIncludeUsesAnchoredFilter(t *testing.T) {
	in := providerInputWithNodes(t, []string{"HK-01", "HK-02", "JP-01"})
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].SelectionMode = config.SelectionInclude
			in.Shared.RouteGroups[i].SelectedNodes = []string{"HK-01 · filt", "JP-01 · filt"}
		}
	}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	cfg := decodeConfig(t, res)
	auto := groupByName(t, cfg, OutboundAuto(config.GroupAI))
	filter, _ := auto["filter"].(string)
	if !strings.HasPrefix(filter, "^(") || !strings.HasSuffix(filter, ")$") {
		t.Errorf("include selection is not anchored: %q", filter)
	}
	if !strings.Contains(filter, "HK-01") || !strings.Contains(filter, "JP-01") || strings.Contains(filter, "HK-02") {
		t.Errorf("include selection has the wrong names: %q", filter)
	}
	// The exact node list must never land in a group's proxies: mihomo rejects it.
	if _, present := auto["proxies"]; present {
		t.Errorf("selection wrote proxies:, which mihomo rejects for provider nodes: %v", auto["proxies"])
	}
	runMihomoTest(t, in, res)
}

func TestCompileSelectionExcludeUsesAnchoredExclude(t *testing.T) {
	in := providerInputWithNodes(t, []string{"HK-01", "HK-02", "剩余流量"})
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].SelectionMode = config.SelectionExclude
			in.Shared.RouteGroups[i].SelectedNodes = []string{"剩余流量 · filt"}
		}
	}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	cfg := decodeConfig(t, res)
	auto := groupByName(t, cfg, OutboundAuto(config.GroupAI))
	exclude, _ := auto["exclude-filter"].(string)
	if !strings.HasPrefix(exclude, "^(") || !strings.Contains(exclude, "剩余流量") {
		t.Errorf("exclude selection missing or unanchored: %q", exclude)
	}
	runMihomoTest(t, in, res)
}

func TestSelectionIncludeEmptyMatchesNothing(t *testing.T) {
	// "只选" with nothing ticked selects nothing - not everything. The expression has
	// to be one Go/mihomo's RE2 engine accepts and that never matches.
	f, err := BuildRouteFilter(config.RouteGroupSpec{
		SelectionMode: config.SelectionInclude,
	})
	if err != nil {
		t.Fatalf("BuildRouteFilter: %v", err)
	}
	if f.Include == "" {
		t.Fatal("an empty include selection produced no filter, so it would select every node")
	}
	for _, name := range []string{"HK-01 · filt", "", "x"} {
		if f.Matches(name) {
			t.Errorf("empty include selection matched %q", name)
		}
	}
}

func TestCompileEmptyIncludeSelectionStillLoads(t *testing.T) {
	// With the pool unknown the compiler cannot fall back by counting, so the
	// never-match filter reaches mihomo itself. It must still be a valid config.
	in := baseInput(t)
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].SelectionMode = config.SelectionInclude
		}
	}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	runMihomoTest(t, in, res)
}

func TestCompileSelectionAllStaleFallsBack(t *testing.T) {
	in := providerInputWithNodes(t, []string{"HK-01", "HK-02"})
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].SelectionMode = config.SelectionInclude
			in.Shared.RouteGroups[i].SelectedNodes = []string{"已删除 · filt"}
		}
	}
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	warned := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "失效") || strings.Contains(w, "命中 0") {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("an all-stale selection did not warn: %v", res.Warnings)
	}
	cfg := decodeConfig(t, res)
	auto := groupByName(t, cfg, OutboundAuto(config.GroupAI))
	if filter, ok := auto["filter"].(string); ok && filter != "" {
		t.Errorf("all-stale include kept a filter that would empty the group: %q", filter)
	}
	runMihomoTest(t, in, res)
}

func TestCompileProviderFilterScopesUse(t *testing.T) {
	in := baseInput(t)
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, name := range []string{"p-a.yaml", "p-b.yaml"} {
		body := "proxies:\n  - { name: N-" + name + ", type: ss, server: 192.0.2.9, port: 443, cipher: aes-128-gcm, password: x }\n"
		if err := os.WriteFile(filepath.Join(provDir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	in.Shared.Providers = []config.ProviderSpec{
		{ID: "a", Name: "A", Kind: config.ProviderSubscription, FileName: "p-a.yaml", Enabled: true, Suffix: " · a"},
		{ID: "b", Name: "B", Kind: config.ProviderSubscription, FileName: "p-b.yaml", Enabled: true, Suffix: " · b"},
	}
	for i := range in.Shared.RouteGroups {
		if in.Shared.RouteGroups[i].ID == config.GroupAI {
			in.Shared.RouteGroups[i].ProviderFilter = []string{"a"}
		}
	}

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	cfg := decodeConfig(t, res)
	auto := groupByName(t, cfg, OutboundAuto(config.GroupAI))
	use := stringList(t, auto["use"])
	if len(use) != 1 || use[0] != "p-a" {
		t.Errorf("provider scope use = %v, want only p-a", use)
	}
	runMihomoTest(t, in, res)
}
