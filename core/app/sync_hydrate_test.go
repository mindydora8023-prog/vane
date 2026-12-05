package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/provider"
)

// The three properties hydration must have: it fills in what a pull named but did not
// carry, it leaves an existing local copy alone, and a blocked host costs one deadline
// rather than the whole sync.
func TestHydrateSyncedAssetsMaterializesMissingAndToleratesFailures(t *testing.T) {
	origTimeout := hydrateItemTimeout
	hydrateItemTimeout = 250 * time.Millisecond
	t.Cleanup(func() { hydrateItemTimeout = origTimeout })

	const sampleClash = "proxies:\n  - { name: HK-01, type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: x }\n"
	const sampleRuleSet = "DOMAIN-SUFFIX,example.com\nDOMAIN,test.invalid\n"

	var existingHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/existing":
			existingHits.Add(1)
			_, _ = w.Write([]byte(sampleClash))
		case "/slow":
			// A host that accepts the request and never answers: exactly the case the
			// per-item deadline exists for.
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
		case "/good":
			w.Header().Set("Subscription-Userinfo", "upload=10; download=20; total=100")
			_, _ = w.Write([]byte(sampleClash))
		case "/ruleset":
			_, _ = w.Write([]byte(sampleRuleSet))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a := androidApp(t)
	providersDir := filepath.Join(a.opts.DataDir, "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		t.Fatalf("mkdir providers: %v", err)
	}
	// One provider already has its payload on disk. Hydration must not re-download it.
	existingContent := []byte("proxies:\n  - { name: LOCAL-KEEP, type: ss, server: 5.6.7.8, port: 443, cipher: aes-128-gcm, password: y }\n")
	if err := os.WriteFile(filepath.Join(providersDir, "p-existing.yaml"), existingContent, 0o600); err != nil {
		t.Fatalf("write existing provider: %v", err)
	}

	incoming := config.DefaultShared()
	incoming.Providers = []config.ProviderSpec{
		{
			ID: "p-existing", Name: "Existing", Kind: config.ProviderSubscription,
			URL: srv.URL + "/existing", FileName: "p-existing.yaml", Enabled: true,
		},
		{
			ID: "p-slow", Name: "Slow", Kind: config.ProviderSubscription,
			URL: srv.URL + "/slow", FileName: "p-slow.yaml", Enabled: true,
		},
		{
			ID: "p-good", Name: "Good", Kind: config.ProviderSubscription,
			URL: srv.URL + "/good", FileName: "p-good.yaml", Enabled: true,
		},
		{
			ID: "p-inline", Name: "Inline", Kind: config.ProviderInline,
			Links:    []string{"ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#TestNode"},
			FileName: "p-inline.yaml", Enabled: true,
		},
	}
	incoming.RuleSets = []config.RuleSetSpec{
		{
			ID: "rs-test", Name: "TestRS", URL: srv.URL + "/ruleset",
			FileName: "rs-test.yaml", GroupID: config.GroupDev, Enabled: true,
		},
	}
	if err := a.store.ReplaceShared(incoming); err != nil {
		t.Fatalf("ReplaceShared: %v", err)
	}

	start := time.Now()
	a.hydrateSyncedAssets(context.Background())
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Fatalf("hydrateSyncedAssets took %v; the slow provider did not respect hydrateItemTimeout", elapsed)
	}

	// An existing file is the user's own copy: untouched, and never re-fetched.
	if got := existingHits.Load(); got != 0 {
		t.Errorf("existing provider was fetched %d times, want 0", got)
	}
	kept, err := os.ReadFile(filepath.Join(providersDir, "p-existing.yaml"))
	if err != nil || string(kept) != string(existingContent) {
		t.Errorf("existing provider file was altered: err=%v", err)
	}

	if _, err := os.Stat(filepath.Join(providersDir, "p-good.yaml")); err != nil {
		t.Errorf("missing subscription provider was not downloaded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(providersDir, "p-inline.yaml")); err != nil {
		t.Errorf("missing inline provider was not materialized: %v", err)
	}

	rsBody, err := os.ReadFile(filepath.Join(a.opts.DataDir, "rulesets", "rs-test.yaml"))
	if err != nil || !strings.Contains(string(rsBody), "DOMAIN-SUFFIX,example.com") {
		t.Errorf("missing rule set was not materialized: err=%v body=%q", err, rsBody)
	}

	// The failure is recorded where the row shows it, and the config the user chose
	// survives: a blocked subscription must not roll back shared.json.
	metas, err := provider.LoadMeta(a.opts.DataDir)
	if err != nil {
		t.Fatalf("LoadMeta: %v", err)
	}
	if metas["p-slow"].LastError == "" {
		t.Error("no LastError was recorded for the timed-out provider")
	}
	if metas["p-good"].NodeCount != 1 {
		t.Errorf("p-good nodeCount = %d, want 1", metas["p-good"].NodeCount)
	}
	if metas["p-inline"].NodeCount != 1 {
		t.Errorf("p-inline nodeCount = %d, want 1", metas["p-inline"].NodeCount)
	}
	if len(a.store.Shared().Providers) != 4 {
		t.Errorf("shared.json holds %d providers, want 4; hydration must not roll it back", len(a.store.Shared().Providers))
	}
}

// An imported local file has no URL to re-fetch, so a pull must write the payload
// carried in shared.json to the providers directory or the provider has no nodes.
func TestHydrateSyncedAssetsMaterializesImportedFile(t *testing.T) {
	a := androidApp(t)
	providersDir := filepath.Join(a.opts.DataDir, "providers")
	payload := "proxies:\n  - { name: HK-01, type: ss, server: 192.0.2.1, port: 443, cipher: aes-128-gcm, password: x }\n"

	incoming := config.DefaultShared()
	incoming.Providers = []config.ProviderSpec{{
		ID: "p-local", Name: "本地文件", Kind: config.ProviderFile,
		FileName: "p-local.yaml", Enabled: true, LocalPayload: payload,
	}}
	if err := a.store.ReplaceShared(incoming); err != nil {
		t.Fatalf("ReplaceShared: %v", err)
	}

	a.hydrateSyncedAssets(context.Background())

	onDisk, err := os.ReadFile(filepath.Join(providersDir, "p-local.yaml"))
	if err != nil {
		t.Fatalf("imported file was not materialized: %v", err)
	}
	if string(onDisk) != payload {
		t.Errorf("materialized file differs from the payload:\n got: %q\nwant: %q", onDisk, payload)
	}
	metas, err := provider.LoadMeta(a.opts.DataDir)
	if err != nil {
		t.Fatalf("LoadMeta: %v", err)
	}
	if metas["p-local"].NodeCount != 1 {
		t.Errorf("meta node count = %d, want 1", metas["p-local"].NodeCount)
	}
}

// An imported file whose payload changed must be overwritten by bytes, not skipped
// because a file of that name already exists - otherwise a same-name update (or an
// Undo) leaves the staged file and shared.json disagreeing.
func TestHydrateOverwritesImportedFileWhenPayloadDiffers(t *testing.T) {
	a := androidApp(t)
	providersDir := filepath.Join(a.opts.DataDir, "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(providersDir, "p-local.yaml"), []byte("proxies:\n  - { name: OLD, type: ss }\n"), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	newPayload := "proxies:\n  - { name: NEW, type: ss, server: 192.0.2.9, port: 443 }\n"

	incoming := config.DefaultShared()
	incoming.Providers = []config.ProviderSpec{{
		ID: "p-local", Name: "本地文件", Kind: config.ProviderFile,
		FileName: "p-local.yaml", Enabled: true, LocalPayload: newPayload,
	}}
	if err := a.store.ReplaceShared(incoming); err != nil {
		t.Fatalf("ReplaceShared: %v", err)
	}

	a.hydrateSyncedAssets(context.Background())

	got, err := os.ReadFile(filepath.Join(providersDir, "p-local.yaml"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != newPayload {
		t.Errorf("staged file was not overwritten by the payload:\n got: %q\nwant: %q", got, newPayload)
	}
}

// syncProxyAddr must be empty whenever trying the proxy cannot work.
//
// Every request through a mixed port with no nodes costs a connect timeout and answers
// nothing, so the honest answer when the engine is stopped or has nothing to route through
// is "no fallback" rather than a slow failure.
func TestSyncProxyAddrSkipsWhenEngineStoppedOrNoUsableProviders(t *testing.T) {
	a := androidApp(t)

	if got := a.syncProxyAddr(); got != "" {
		t.Fatalf("stopped engine syncProxyAddr = %q, want empty", got)
	}

	a.mu.Lock()
	a.controller = engine.NewController("127.0.0.1:9090", "secret")
	a.mu.Unlock()
	if got := a.syncProxyAddr(); got != "" {
		t.Fatalf("no-provider syncProxyAddr = %q, want empty", got)
	}

	shared := a.store.Shared()
	shared.Providers = []config.ProviderSpec{
		{
			ID: "p-1", Name: "One", Kind: config.ProviderSubscription,
			URL: "https://example.invalid/sub", FileName: "p-1.yaml", Enabled: true,
		},
	}
	if err := a.store.ReplaceShared(shared); err != nil {
		t.Fatalf("ReplaceShared: %v", err)
	}
	if got := a.syncProxyAddr(); got != "" {
		t.Fatalf("missing-file provider syncProxyAddr = %q, want empty", got)
	}

	providersDir := filepath.Join(a.opts.DataDir, "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		t.Fatalf("mkdir providers: %v", err)
	}
	if err := os.WriteFile(filepath.Join(providersDir, "p-1.yaml"), []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatalf("write provider: %v", err)
	}
	if got := a.syncProxyAddr(); got != "127.0.0.1:17890" {
		t.Fatalf("usable-provider syncProxyAddr = %q, want 127.0.0.1:17890", got)
	}
}
