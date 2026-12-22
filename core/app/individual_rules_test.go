package app_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

func TestServiceImportsRulesetAsUserOwnedIndividualRulesWithUnifiedCRUD(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	initial := `# user-owned policy
explicit_routing: true
providers: []
nodes: []
outbounds: []
routes: []
`
	if err := writeTestFile(filepath.Join(dataDir, config.YAMLFileName), initial); err != nil {
		t.Fatal(err)
	}
	profile := buildinfo.ResolveProfile(true, dataDir)
	profile.DataDir = dataDir
	profile.MixedPort = freeLoopbackPort(t)
	profile.NoSystemProxy = true
	svc, err := app.NewService(ctx, app.Options{
		Profile: profile, DataDir: dataDir, AssetsDir: repoAssetsDir(t), Platform: compiler.PlatformWindows,
		NoSystemProxy: true, SecretBox: sync.NewMemorySecretBox(), DisableEngineStart: true,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	// Explicit import: ruleset:ads is accepted as input, never persisted.
	if err := svc.UpsertRoute(ctx, config.MatchList{"ruleset:ads"}, "block"); err != nil {
		t.Fatalf("import ruleset:ads: %v", err)
	}
	raw, err := svc.GetRawYAML()
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "ruleset:ads") {
		t.Fatal("imported rule-set reference was persisted instead of its individual rule snapshot")
	}
	if !strings.Contains(text, "suffix:anythinktech.com") || !strings.Contains(text, "regex:^speed") || !strings.Contains(text, "# user-owned policy") {
		t.Fatal("materialized snapshot missing individual rules or lost user comment")
	}
	snap := svc.Snapshot()
	if len(snap.Routes) != 1 || snap.Routes[0].RuleCount != 1019 {
		t.Fatalf("snapshot route summary = %+v, want 1019 individual rules", snap.Routes)
	}
	if len(snap.Routes[0].Match) != 0 {
		t.Fatal("large materialized rule body should stay out of lightweight snapshots")
	}

	page, err := svc.RouteRules(0, "", 0, 5)
	if err != nil {
		t.Fatalf("RouteRules page: %v", err)
	}
	if page.Total != 1019 || len(page.Rules) != 5 || !page.Truncated {
		t.Fatalf("unexpected first page: total=%d rows=%d truncated=%v", page.Total, len(page.Rules), page.Truncated)
	}
	regexPage, err := svc.RouteRules(0, "domain_regex", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	// Token text uses the canonical regex: prefix, not the source field name.
	if regexPage.Matched != 0 {
		t.Fatalf("unexpected domain_regex token text: %+v", regexPage)
	}
	regexPage, err = svc.RouteRules(0, "ooklaserver", 0, 20)
	if err != nil || regexPage.Matched != 1 || !strings.HasPrefix(regexPage.Rules[0], "regex:") {
		t.Fatalf("materialized regex row not searchable: %+v err=%v", regexPage, err)
	}

	// A later manual addition is just another row in the exact same table.
	if err := svc.AddRouteRule(ctx, 0, "suffix:manual.example"); err != nil {
		t.Fatalf("AddRouteRule: %v", err)
	}
	if got := svc.Snapshot().Routes[0].RuleCount; got != 1020 {
		t.Fatalf("rule count after manual add = %d, want 1020", got)
	}
	// Same delete API removes manual and imported rows alike.
	if err := svc.RemoveRouteRule(ctx, 0, "suffix:manual.example"); err != nil {
		t.Fatalf("remove manual row: %v", err)
	}
	if err := svc.RemoveRouteRule(ctx, 0, regexPage.Rules[0]); err != nil {
		t.Fatalf("remove imported regex row: %v", err)
	}
	if got := svc.Snapshot().Routes[0].RuleCount; got != 1018 {
		t.Fatalf("rule count after removing one manual and one imported row = %d, want 1018", got)
	}

	// Importing the ruleset again is an explicit new snapshot request; existing
	// rows are not silently re-synced. Missing rows return to the table then.
	if err := svc.AddRouteRule(ctx, 0, "ruleset:steam-cn"); err != nil {
		t.Fatalf("explicit second import: %v", err)
	}
	page, err = svc.RouteRules(0, "steamchina", 0, 20)
	if err != nil || page.Matched != 1 {
		t.Fatalf("second explicit ruleset import missing its rows: %+v err=%v", page, err)
	}
	cfg, err := config.ParseAndValidate(mustRaw(t, svc))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range cfg.Routes {
		if compiler.ContainsRulesetReference(r.Match) || len(r.Exclude) > 0 {
			t.Fatalf("persisted policy still uses special reference/exclude logic: %+v", r)
		}
	}
}

func writeTestFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func mustRaw(t *testing.T, svc *app.Service) []byte {
	t.Helper()
	raw, err := svc.GetRawYAML()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
