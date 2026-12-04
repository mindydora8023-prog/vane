package api

// A provider change has two effects outside the store, and a missing one is invisible
// from the response: the handler returns 200 either way. The engine keeps running the
// previous config if it is not reloaded, and every open window keeps drawing the
// previous list if no snapshot is broadcast - so a user who just added a subscription
// sees nothing happen.
//
// These tests assert on both calls through fakeApp, which records them.

import (
	"net/http"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

// providerSpecForTest is a stored provider with nothing that reaches the network.
func providerSpecForTest(id, name string) config.ProviderSpec {
	return config.ProviderSpec{ID: id, Name: name, Kind: config.ProviderInline, Enabled: true}
}

func TestAddProviderReloadsAndBroadcasts(t *testing.T) {
	feed := directFeed(t)
	_, app, url := newTestServer(t)

	resp := do(t, http.MethodPost, url+"/v1/providers", "test-token",
		`{"name":"one","kind":"subscription","url":"`+feed.URL+`/feed.yaml","enabled":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add provider: %d", resp.StatusCode)
	}
	resp.Body.Close()

	reloadedAndBroadcast(t, app)
}

func TestPatchProviderReloadsAndBroadcasts(t *testing.T) {
	srv, app, url := newTestServer(t)
	_ = srv

	// The provider is written straight into the store: this test is about the PATCH
	// path, not about how the row got there.
	if err := app.store.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = append(c.Providers, providerSpecForTest("p-1", "one"))
		return nil
	}); err != nil {
		t.Fatalf("seed store: %v", err)
	}

	resp := do(t, http.MethodPatch, url+"/v1/providers/p-1", "test-token", `{"enabled":false}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch provider: %d", resp.StatusCode)
	}
	resp.Body.Close()

	reloadedAndBroadcast(t, app)
}

func TestDeleteProviderReloadsAndBroadcasts(t *testing.T) {
	srv, app, url := newTestServer(t)
	_ = srv

	if err := app.store.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = append(c.Providers, providerSpecForTest("p-1", "one"))
		return nil
	}); err != nil {
		t.Fatalf("seed store: %v", err)
	}

	resp := do(t, http.MethodDelete, url+"/v1/providers/p-1", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete provider: %d", resp.StatusCode)
	}
	resp.Body.Close()

	reloadedAndBroadcast(t, app)
}

func TestRefreshProviderReloadsAndBroadcasts(t *testing.T) {
	feed := directFeed(t)
	srv, app, url := newTestServer(t)
	_ = srv

	spec := providerSpecForTest("p-1", "one")
	spec.Kind = "subscription"
	spec.URL = feed.URL + "/feed.yaml"
	spec.FileName = "p-1.yaml"
	if err := app.store.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = append(c.Providers, spec)
		return nil
	}); err != nil {
		t.Fatalf("seed store: %v", err)
	}

	resp := do(t, http.MethodPost, url+"/v1/providers/p-1/refresh", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refresh provider: %d", resp.StatusCode)
	}
	resp.Body.Close()

	reloadedAndBroadcast(t, app)
}
