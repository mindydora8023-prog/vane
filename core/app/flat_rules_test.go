package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

func TestServiceSingleOrderedRuleTableCRUD(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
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

	if err := svc.AddRule(ctx, "suffix:first.example", "block"); err != nil {
		t.Fatalf("AddRule first: %v", err)
	}
	// Explicit import appends eight individual rows with their own target.
	if err := svc.AddRule(ctx, "ruleset:steam-cn", "direct"); err != nil {
		t.Fatalf("AddRule import: %v", err)
	}
	snap := svc.Snapshot()
	if snap.RuleTable == nil || snap.RuleTable.Total != 9 || snap.RuleTable.Enabled != 9 {
		t.Fatalf("rule table summary wrong: %+v", snap.RuleTable)
	}
	if len(snap.Routes) != 0 {
		t.Fatalf("flat policy must not expose target-group rows: %+v", snap.Routes)
	}
	if snap.Config.Rules != nil {
		t.Fatal("rule bodies must stay out of lightweight snapshots")
	}
	raw, err := svc.GetRawYAML()
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "routes:") || strings.Contains(text, "exclude:") || strings.Contains(text, "ruleset:") || strings.Contains(text, "match:") {
		t.Fatalf("persisted config still contains grouping/reference syntax:\n%s", text)
	}
	if !strings.Contains(text, "rules:\n  - value: suffix:first.example\n    to: block\n  - value: suffix:steamcontent.com\n    to: direct") {
		t.Fatalf("ordered rows not persisted as independent value/to mappings:\n%s", text)
	}

	page, err := svc.RuleTable("steamchina", "", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if page.Matched != 1 || page.Rules[0].Index != 4 || page.Rules[0].Value != "suffix:steamchina.com" || page.Rules[0].To != "direct" {
		t.Fatalf("imported row not an ordinary indexed row: %+v", page)
	}
	steamContentIdx := 0
	all, err := svc.RuleTable("", "", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all.Rules {
		if r.Value == "suffix:steamcontent.com" {
			steamContentIdx = r.Index
		}
	}
	if err := svc.SetRuleTarget(ctx, steamContentIdx, "proxy"); err != nil {
		t.Fatalf("SetRuleTarget: %v", err)
	}
	if err := svc.MoveRule(ctx, steamContentIdx, 1); err != nil {
		t.Fatalf("MoveRule: %v", err)
	}
	all, _ = svc.RuleTable("", "", 0, 20)
	moved := all.Rules[steamContentIdx+1]
	if moved.Value != "suffix:steamcontent.com" || moved.To != "proxy" {
		t.Fatalf("retarget/move did not follow the row: %+v", moved)
	}
	if err := svc.RemoveRule(ctx, moved.Index, "suffix:wrong.example"); err == nil {
		t.Fatal("stale row value should reject delete")
	}
	if err := svc.RemoveRule(ctx, moved.Index, moved.Value); err != nil {
		t.Fatalf("RemoveRule: %v", err)
	}
	if got := svc.Snapshot().RuleTable.Total; got != 8 {
		t.Fatalf("row count after delete = %d, want 8", got)
	}
	// Re-import is explicit only: removed row comes back as a new ordinary row.
	if err := svc.AddRule(ctx, "suffix:steamcontent.com", "direct"); err != nil {
		t.Fatalf("manual re-add: %v", err)
	}
	if got := svc.Snapshot().RuleTable.Total; got != 9 {
		t.Fatalf("row count after manual re-add = %d, want 9", got)
	}
	if _, err := config.ParseAndValidate(mustRaw(t, svc)); err != nil {
		t.Fatal(err)
	}
}
