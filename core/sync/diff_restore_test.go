package sync

import (
	"context"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestDiffAndMergeShared(t *testing.T) {
	local := config.DefaultShared()
	local.Providers = []config.ProviderSpec{
		{ID: "p-local", Name: "本地订阅", Kind: config.ProviderSubscription, URL: "https://a.example/sub", Enabled: true},
	}
	for i := range local.RouteGroups {
		if local.RouteGroups[i].ID == config.GroupAI {
			local.RouteGroups[i].Rules = []config.UserRule{
				{ID: "r-local", Text: "DOMAIN-SUFFIX,claude.ai,ai", Type: "DOMAIN-SUFFIX", Value: "claude.ai"},
			}
		}
	}

	remote := config.DefaultShared()
	remote.Providers = []config.ProviderSpec{
		{ID: "p-local", Name: "本地订阅(改名)", Kind: config.ProviderSubscription, URL: "https://a.example/sub", Enabled: true, UpdateHours: 12},
		{ID: "p-cloud", Name: "云端机场", Kind: config.ProviderSubscription, URL: "https://b.example/sub", Enabled: true},
	}
	for i := range remote.RouteGroups {
		if remote.RouteGroups[i].ID == config.GroupAI {
			remote.RouteGroups[i].Rules = []config.UserRule{
				{ID: "r-dup", Text: "DOMAIN-SUFFIX,claude.ai,ai", Type: "DOMAIN-SUFFIX", Value: "claude.ai"},
				{ID: "r-cloud", Text: "DOMAIN-SUFFIX,openai.com,ai", Type: "DOMAIN-SUFFIX", Value: "openai.com"},
			}
		}
	}
	remote.RouteGroups = append(remote.RouteGroups, config.RouteGroupSpec{
		ID:     "custom-game",
		Name:   "游戏",
		Action: config.ActionProxy,
		Policy: config.PolicyAuto,
	})
	remote.RuleSets = []config.RuleSetSpec{
		{ID: "rs-cloud", Name: "游戏列表", URL: "https://rules.example/game.txt", GroupID: "custom-game", Enabled: true},
	}

	items, summary := DiffShared(local, remote)
	if summary.Added < 2 || summary.Changed < 2 || len(items) == 0 {
		t.Fatalf("unexpected diff summary=%+v items=%+v", summary, items)
	}

	merged, err := MergeShared(local, remote)
	if err != nil {
		t.Fatalf("MergeShared: %v", err)
	}
	if len(merged.Providers) != 2 {
		t.Fatalf("merged providers = %d, want 2", len(merged.Providers))
	}
	if merged.RouteGroups[len(merged.RouteGroups)-1].ID != config.GroupDefault {
		t.Fatalf("last group = %q, want %q", merged.RouteGroups[len(merged.RouteGroups)-1].ID, config.GroupDefault)
	}
	var aiRules []config.UserRule
	for _, g := range merged.RouteGroups {
		if g.ID == config.GroupAI {
			aiRules = g.Rules
			break
		}
	}
	if len(aiRules) != 2 {
		t.Fatalf("merged AI rules = %d (%+v), want 2 deduplicated rules", len(aiRules), aiRules)
	}
	if len(merged.RuleSets) != 1 || merged.RuleSets[0].ID != "rs-cloud" {
		t.Fatalf("merged rulesets = %+v", merged.RuleSets)
	}
}

func TestManagerBackupPreviewAndRestoreModes(t *testing.T) {
	ctx := context.Background()

	// Device A backs up a cloud provider + rule.
	devA, storeA, _, server := managerFor(t)
	if err := devA.Configure(ConfigureRequest{
		URL: server.URL, Username: "u", Password: "p", Passphrase: "secret", DeviceName: "Desktop",
	}); err != nil {
		t.Fatalf("Configure A: %v", err)
	}
	if err := storeA.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = append(c.Providers, config.ProviderSpec{
			ID: "p-cloud", Name: "CloudSub", Kind: config.ProviderSubscription, URL: "https://cloud.example/sub", Enabled: true,
		})
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared A: %v", err)
	}
	if err := devA.Backup(ctx); err != nil {
		t.Fatalf("Backup A: %v", err)
	}

	// Device B points to the same DAV server with its own local provider.
	dirB := t.TempDir()
	storeB, err := config.OpenStore(dirB)
	if err != nil {
		t.Fatalf("OpenStore B: %v", err)
	}
	devB := NewManager(dirB, storeB, testSecretBox())
	if err := devB.Configure(ConfigureRequest{
		URL: server.URL, Username: "u", Password: "p", Passphrase: "secret", DeviceName: "Phone",
	}); err != nil {
		t.Fatalf("Configure B: %v", err)
	}
	previewEmpty, err := devB.PreviewRestore(ctx)
	if err != nil {
		t.Fatalf("PreviewRestore B: %v", err)
	}
	if !previewEmpty.Found || previewEmpty.Same || previewEmpty.Summary.Added != 1 {
		t.Fatalf("preview = %+v, want Found=true Same=false Added=1", previewEmpty)
	}

	if err := storeB.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = append(c.Providers, config.ProviderSpec{
			ID: "p-phone", Name: "PhoneLocal", Kind: config.ProviderSubscription, URL: "https://phone.example/sub", Enabled: true,
		})
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared B: %v", err)
	}

	// Merge restore keeps both p-phone and p-cloud.
	applied, err := devB.Restore(ctx, "merge")
	if err != nil || !applied {
		t.Fatalf("Restore merge: applied=%v err=%v", applied, err)
	}
	if len(storeB.Shared().Providers) != 2 {
		t.Fatalf("after merge providers = %d, want 2", len(storeB.Shared().Providers))
	}
	if !devB.View().CanUndo {
		t.Fatalf("expected CanUndo=true after merge restore")
	}

	// Overwrite restore replaces with cloud's single provider.
	applied, err = devB.Restore(ctx, "overwrite")
	if err != nil || !applied {
		t.Fatalf("Restore overwrite: applied=%v err=%v", applied, err)
	}
	if got := storeB.Shared().Providers; len(got) != 1 || got[0].ID != "p-cloud" {
		t.Fatalf("after overwrite providers = %+v, want [p-cloud]", got)
	}

	// Undo restores the pre-overwrite merged state (2 providers).
	if err := devB.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if len(storeB.Shared().Providers) != 2 {
		t.Fatalf("after Undo providers = %d, want 2", len(storeB.Shared().Providers))
	}
}
