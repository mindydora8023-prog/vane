package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/provider"
)

func TestProviderAutoDueBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 6, 19, 30, 0, 0, time.UTC)
	base := config.ProviderSpec{
		ID:          "p-1",
		Name:        "Sub",
		Kind:        config.ProviderSubscription,
		URL:         "https://example.com/sub",
		FileName:    "p-1.yaml",
		Enabled:     true,
		UpdateHours: 24,
	}

	if !providerAutoDue(base, time.Time{}, time.Time{}, now) {
		t.Fatal("zero lastFetched with UpdateHours=24 should be due")
	}
	if !providerAutoDue(base, now.Add(-24*time.Hour), time.Time{}, now) {
		t.Fatal("exact 24h elapsed should be due")
	}
	if providerAutoDue(base, now.Add(-23*time.Hour), time.Time{}, now) {
		t.Fatal("23h elapsed with UpdateHours=24 should not be due")
	}
	if providerAutoDue(base, time.Time{}, now.Add(-30*time.Minute), now) {
		t.Fatal("retry within 1h backoff should not be due")
	}
	if !providerAutoDue(base, time.Time{}, now.Add(-61*time.Minute), now) {
		t.Fatal("retry after 1h backoff should be due")
	}

	disabled := base
	disabled.Enabled = false
	if providerAutoDue(disabled, time.Time{}, time.Time{}, now) {
		t.Fatal("disabled provider must not be due")
	}

	manualOnly := base
	manualOnly.UpdateHours = 0
	if providerAutoDue(manualOnly, time.Time{}, time.Time{}, now) {
		t.Fatal("UpdateHours=0 must not be due")
	}

	inline := base
	inline.Kind = config.ProviderInline
	inline.URL = ""
	if providerAutoDue(inline, time.Time{}, time.Time{}, now) {
		t.Fatal("inline provider must not be due")
	}
}

func TestMaybeAutoUpdateProvidersRefreshesDueAndRespectsBackoff(t *testing.T) {
	a, _, _, _ := testApp(t)
	now := time.Date(2026, 12, 6, 19, 30, 0, 0, time.UTC)
	a.nowFn = func() time.Time { return now }

	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = []config.ProviderSpec{
			{
				ID:          "p-due",
				Name:        "DueSub",
				Kind:        config.ProviderSubscription,
				URL:         "https://sub.example/due",
				FileName:    "p-due.yaml",
				Enabled:     true,
				UpdateHours: 12,
			},
			{
				ID:          "p-fresh",
				Name:        "FreshSub",
				Kind:        config.ProviderSubscription,
				URL:         "https://sub.example/fresh",
				FileName:    "p-fresh.yaml",
				Enabled:     true,
				UpdateHours: 24,
			},
			{
				ID:          "p-manual",
				Name:        "ManualSub",
				Kind:        config.ProviderSubscription,
				URL:         "https://sub.example/manual",
				FileName:    "p-manual.yaml",
				Enabled:     true,
				UpdateHours: 0,
			},
			{
				ID:          "p-fail",
				Name:        "FailSub",
				Kind:        config.ProviderSubscription,
				URL:         "https://sub.example/fail",
				FileName:    "p-fail.yaml",
				Enabled:     true,
				UpdateHours: 6,
			},
		}
		return nil
	}); err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	// Seed existing YAML files and metadata.
	providersDir := filepath.Join(a.opts.DataDir, "providers")
	oldKeep := []byte("proxies:\n  - {name: KeepNode, type: ss, server: 1.1.1.1, port: 443, cipher: aes-128-gcm, password: p}\n")
	if err := provider.Save(providersDir, "p-fail.yaml", oldKeep); err != nil {
		t.Fatalf("seed p-fail.yaml: %v", err)
	}
	if err := provider.SaveMeta(a.opts.DataDir, map[string]provider.Meta{
		"p-due":    {ID: "p-due", NodeCount: 1, Fetched: now.Add(-13 * time.Hour)},
		"p-fresh":  {ID: "p-fresh", NodeCount: 1, Fetched: now.Add(-2 * time.Hour)},
		"p-manual": {ID: "p-manual", NodeCount: 1, Fetched: now.Add(-48 * time.Hour)},
		"p-fail":   {ID: "p-fail", NodeCount: 1, Fetched: now.Add(-10 * time.Hour)},
	}); err != nil {
		t.Fatalf("SaveMeta: %v", err)
	}

	var calls []string
	a.providerFetchFn = func(_ context.Context, rawURL, _ string) ([]byte, provider.Usage, error) {
		calls = append(calls, rawURL)
		if rawURL == "https://sub.example/due" {
			body := []byte("proxies:\n  - {name: New-01, type: ss, server: 2.2.2.2, port: 443, cipher: aes-128-gcm, password: p}\n  - {name: New-02, type: ss, server: 3.3.3.3, port: 443, cipher: aes-128-gcm, password: p}\n")
			return body, provider.Usage{Upload: 10, Download: 20, Total: 1000}, nil
		}
		return nil, provider.Usage{}, errors.New("upstream 502")
	}

	a.maybeAutoUpdateProviders(context.Background())

	if len(calls) != 2 || calls[0] != "https://sub.example/due" || calls[1] != "https://sub.example/fail" {
		t.Fatalf("fetched URLs = %v, want [due fail]", calls)
	}

	// Verify p-due updated both file and metadata.
	gotBody, err := os.ReadFile(filepath.Join(providersDir, "p-due.yaml"))
	if err != nil || len(gotBody) == 0 {
		t.Fatalf("p-due.yaml missing after auto-update: %v", err)
	}
	metas, err := provider.LoadMeta(a.opts.DataDir)
	if err != nil {
		t.Fatalf("LoadMeta: %v", err)
	}
	if m := metas["p-due"]; m.NodeCount != 2 || m.LastError != "" || !m.Fetched.Equal(now) {
		t.Fatalf("p-due meta = %+v, want 2 nodes, empty error, Fetched=%v", m, now)
	}

	// Verify p-fail preserved its last good file and recorded LastError.
	failBody, err := os.ReadFile(filepath.Join(providersDir, "p-fail.yaml"))
	if err != nil || string(failBody) != string(oldKeep) {
		t.Fatalf("p-fail.yaml overwritten on error: err=%v body=%q", err, string(failBody))
	}
	if m := metas["p-fail"]; m.LastError == "" {
		t.Fatalf("p-fail meta should record LastError: %+v", m)
	}

	// Immediate second run 10 minutes later must respect 1h backoff on p-fail and skip p-due.
	now = now.Add(10 * time.Minute)
	calls = nil
	a.maybeAutoUpdateProviders(context.Background())
	if len(calls) != 0 {
		t.Fatalf("second run within backoff fetched %v, want none", calls)
	}

	// After >1h backoff, p-fail is retried.
	now = now.Add(55 * time.Minute)
	a.maybeAutoUpdateProviders(context.Background())
	if len(calls) != 1 || calls[0] != "https://sub.example/fail" {
		t.Fatalf("run after backoff fetched %v, want [fail]", calls)
	}
}
