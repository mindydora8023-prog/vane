package api

// The split-tunnel settings, through the real HTTP surface.
//
// The interesting part is not that a PATCH is stored - it is what the patch means. The
// two lists are the opposite of each other depending on the mode, an empty list is a real
// edit rather than "leave it", and a duplicate or a blank package name is a mistake the
// settings page can make by accident. All three are decided here, once, so the Android
// service and the settings page cannot disagree about what a saved list contains.

import (
	"net/http"
	"reflect"
	"testing"
)

func TestSplitTunnelDefaultsToExcludeWithEmptyLists(t *testing.T) {
	_, _, url := newTestServer(t)

	settings := readSettings(t, url)
	if settings.Local.SplitTunnelMode != "exclude" {
		t.Errorf("splitTunnelMode = %q, want exclude", settings.Local.SplitTunnelMode)
	}
	// Empty, not nil: the page reads these as arrays on every paint.
	if settings.Local.ExcludedApps == nil || settings.Local.IncludedApps == nil {
		t.Errorf("an unset list serialised as null: %+v", settings.Local)
	}
}

func TestSplitTunnelPatchStoresBothListsAndTheMode(t *testing.T) {
	_, _, url := newTestServer(t)

	body := `{
	  "splitTunnelMode": "include",
	  "includedApps": ["com.android.chrome"],
	  "excludedApps": ["com.tencent.mm"]
	}`
	resp := do(t, "PATCH", url+"/v1/settings/local", "test-token", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH = %d", resp.StatusCode)
	}
	resp.Body.Close()

	settings := readSettings(t, url)
	if settings.Local.SplitTunnelMode != "include" {
		t.Errorf("splitTunnelMode = %q, want include", settings.Local.SplitTunnelMode)
	}
	if !reflect.DeepEqual(settings.Local.IncludedApps, []string{"com.android.chrome"}) {
		t.Errorf("includedApps = %v", settings.Local.IncludedApps)
	}
	if !reflect.DeepEqual(settings.Local.ExcludedApps, []string{"com.tencent.mm"}) {
		t.Errorf("excludedApps = %v", settings.Local.ExcludedApps)
	}
}

// TestSplitTunnelPatchClearsWithAnEmptyList is the case a pointer field exists for: saving
// an empty list must clear it, not be mistaken for an absent field.
func TestSplitTunnelPatchClearsWithAnEmptyList(t *testing.T) {
	_, _, url := newTestServer(t)

	resp := do(t, "PATCH", url+"/v1/settings/local", "test-token",
		`{"excludedApps": ["com.tencent.mm", "com.taobao.taobao"]}`)
	resp.Body.Close()

	resp = do(t, "PATCH", url+"/v1/settings/local", "test-token", `{"excludedApps": []}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH = %d", resp.StatusCode)
	}
	resp.Body.Close()

	if got := readSettings(t, url).Local.ExcludedApps; len(got) != 0 {
		t.Errorf("excludedApps = %v, want empty", got)
	}
}

// TestSplitTunnelPatchNormalisesTheList checks the mistakes a text field makes.
func TestSplitTunnelPatchNormalisesTheList(t *testing.T) {
	_, _, url := newTestServer(t)

	body := `{"excludedApps": ["  com.tencent.mm  ", "com.tencent.mm", "", "   ", "com.taobao.taobao"]}`
	resp := do(t, "PATCH", url+"/v1/settings/local", "test-token", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH = %d", resp.StatusCode)
	}
	resp.Body.Close()

	want := []string{"com.tencent.mm", "com.taobao.taobao"}
	if got := readSettings(t, url).Local.ExcludedApps; !reflect.DeepEqual(got, want) {
		t.Errorf("excludedApps = %v, want %v", got, want)
	}
}

// TestSplitTunnelModeFallsBackToExclude keeps an unknown mode from being stored.
func TestSplitTunnelModeFallsBackToExclude(t *testing.T) {
	_, _, url := newTestServer(t)

	resp := do(t, "PATCH", url+"/v1/settings/local", "test-token", `{"splitTunnelMode": "both"}`)
	resp.Body.Close()

	if got := readSettings(t, url).Local.SplitTunnelMode; got != "exclude" {
		t.Errorf("splitTunnelMode = %q, want exclude", got)
	}
}

// TestSplitTunnelPatchLeavesOtherFieldsAlone checks that adding the fields did not turn the
// patch into a whole-object replace.
func TestSplitTunnelPatchLeavesOtherFieldsAlone(t *testing.T) {
	_, _, url := newTestServer(t)

	before := readSettings(t, url)
	resp := do(t, "PATCH", url+"/v1/settings/local", "test-token", `{"splitTunnelMode": "include"}`)
	resp.Body.Close()

	after := readSettings(t, url)
	if after.Local.MixedPort != before.Local.MixedPort || after.Local.ThemeOverride != before.Local.ThemeOverride {
		t.Errorf("an unrelated field changed: %+v -> %+v", before.Local, after.Local)
	}
}

func TestSettingsPatchReloadsEngineAndBroadcastsSnapshot(t *testing.T) {
	_, app, url := newTestServer(t)

	// Engine-affecting local setting triggers both Reload and BroadcastSnapshot.
	resp := do(t, "PATCH", url+"/v1/settings/local", "test-token", `{"mixedPort": 17899}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH local mixedPort = %d", resp.StatusCode)
	}
	reloadedAndBroadcast(t, app)

	// UI-only local setting triggers BroadcastSnapshot without Reload.
	app.calls = nil
	resp = do(t, "PATCH", url+"/v1/settings/local", "test-token", `{"themeOverride": "dark"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH local themeOverride = %d", resp.StatusCode)
	}
	if hasCall(app.calls, "reload") || !hasCall(app.calls, "broadcast") {
		t.Fatalf("UI-only local patch calls = %v, want broadcast only", app.calls)
	}

	// Engine-affecting shared setting triggers both Reload and BroadcastSnapshot.
	app.calls = nil
	resp = do(t, "PATCH", url+"/v1/settings/shared", "test-token", `{"logLevel": "debug"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH shared logLevel = %d", resp.StatusCode)
	}
	reloadedAndBroadcast(t, app)

	// UI-only shared setting triggers BroadcastSnapshot without Reload.
	app.calls = nil
	resp = do(t, "PATCH", url+"/v1/settings/shared", "test-token", `{"theme": "light"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH shared theme = %d", resp.StatusCode)
	}
	if hasCall(app.calls, "reload") || !hasCall(app.calls, "broadcast") {
		t.Fatalf("UI-only shared patch calls = %v, want broadcast only", app.calls)
	}
}

func hasCall(calls []string, target string) bool {
	for _, c := range calls {
		if c == target {
			return true
		}
	}
	return false
}

// readSettings fetches and decodes the settings document.
func readSettings(t *testing.T, url string) SettingsView {
	t.Helper()
	resp := do(t, "GET", url+"/v1/settings", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/settings = %d", resp.StatusCode)
	}
	var view SettingsView
	if err := decodeBody(resp, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return view
}
