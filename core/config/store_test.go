package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenStoreCreatesDefaults(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	shared := s.Shared()
	if len(shared.RouteGroups) != 6 {
		t.Fatalf("want 6 default groups, got %d", len(shared.RouteGroups))
	}
	wantOrder := []string{GroupBlock, GroupAI, GroupStreaming, GroupDev, GroupDirect, GroupDefault}
	for i, want := range wantOrder {
		if shared.RouteGroups[i].ID != want {
			t.Fatalf("group %d: want %q, got %q", i, want, shared.RouteGroups[i].ID)
		}
	}
	if shared.RouteGroups[len(shared.RouteGroups)-1].ID != GroupDefault {
		t.Fatal("default group must be last")
	}
	if shared.RouteGroups[0].Action != ActionReject {
		t.Fatalf("block group action: want reject, got %q", shared.RouteGroups[0].Action)
	}
	if shared.RouteGroups[5].Rules != nil || shared.RouteGroups[5].Services != nil {
		t.Fatal("the default group must hold no rules or services")
	}

	local := s.Local()
	if local.MixedPort != DefaultMixedPort {
		t.Fatalf("mixed port: want %d, got %d", DefaultMixedPort, local.MixedPort)
	}
	if DefaultMixedPort == 7890 || DefaultMixedPort == 7897 || DefaultMixedPort == 7899 {
		t.Fatal("default mixed port must not collide with another client's port")
	}

	// Both files exist on disk now, so a second open reads rather than creates.
	for _, name := range []string{SharedFileName, LocalFileName} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s not written: %v", name, err)
		}
	}
	if _, err := OpenStore(dir); err != nil {
		t.Fatalf("reopen: %v", err)
	}
}

func TestDefaultGroupIsPinnedLast(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	// Move the default group to the front and try to give it rules. Both must
	// be undone: it is last by definition and cannot change any outcome.
	err = s.UpdateShared(func(c *SharedConfig) error {
		def := c.RouteGroups[5]
		c.RouteGroups = append([]RouteGroupSpec{def}, c.RouteGroups[:5]...)
		def.Rules = []UserRule{{ID: "r1", Type: "DOMAIN", Value: "example.com"}}
		def.Services = []ServiceRef{"netflix"}
		c.RouteGroups[0] = def
		return nil
	})
	if err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	got := s.Shared()
	last := got.RouteGroups[len(got.RouteGroups)-1]
	if last.ID != GroupDefault {
		t.Fatalf("default group is not last: %+v", got.RouteGroups)
	}
	if last.Rules != nil || last.Services != nil {
		t.Fatalf("default group kept its rules/services: %+v", last)
	}
	if len(got.RouteGroups) != 6 {
		t.Fatalf("group count changed: %d", len(got.RouteGroups))
	}
}

func TestUpdateSharedRejectsBadEdit(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	before, err := s.SharedHash()
	if err != nil {
		t.Fatalf("SharedHash: %v", err)
	}

	// A duplicate group id must be refused, and the store left untouched.
	err = s.UpdateShared(func(c *SharedConfig) error {
		c.RouteGroups = append(c.RouteGroups, RouteGroupSpec{ID: GroupAI, Name: "dup"})
		return nil
	})
	if err == nil {
		t.Fatal("duplicate group id was accepted")
	}
	after, err := s.SharedHash()
	if err != nil {
		t.Fatalf("SharedHash: %v", err)
	}
	if before != after {
		t.Fatal("a rejected update changed the stored config")
	}
}

func TestUpdateSharedIsAtomicOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	err = s.UpdateShared(func(c *SharedConfig) error {
		c.Providers = append(c.Providers, ProviderSpec{
			ID: "p1", Name: "test", Kind: ProviderSubscription, URL: "https://example.com/sub", Enabled: true,
		})
		return nil
	})
	if err != nil {
		t.Fatalf("UpdateShared: %v", err)
	}

	// Reload from disk: the provider must be there, with a generated suffix.
	s2, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	providers := s2.Shared().Providers
	if len(providers) != 1 {
		t.Fatalf("want 1 provider, got %d", len(providers))
	}
	if providers[0].Suffix == "" {
		t.Fatal("provider suffix was not generated")
	}

	// No temporary files may be left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != SharedFileName && e.Name() != LocalFileName {
			t.Fatalf("stray file in data dir: %s", e.Name())
		}
	}
}

func TestCanonicalHashIsStableAndSensitive(t *testing.T) {
	a := DefaultShared()
	h1, err := a.CanonicalHash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	h2, err := a.CanonicalHash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if h1 != h2 {
		t.Fatal("canonical hash is not stable")
	}
	if len(h1) != 64 {
		t.Fatalf("want a 64-character sha256 hex, got %d characters", len(h1))
	}

	b := DefaultShared()
	b.General.LogLevel = "debug"
	h3, err := b.CanonicalHash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if h1 == h3 {
		t.Fatal("canonical hash ignored a change")
	}
}

func TestLocalConfigNeverSyncs(t *testing.T) {
	// local.json must not contain any field that shared.json also carries: the
	// two are separate so that a device's port, takeover and per-app rules can
	// never reach another device. Checked through the JSON, which is what sync
	// would see.
	local := NewLocal()
	// Populate every local-only field, since omitempty would otherwise keep an
	// empty one out of the JSON and hide a collision rather than show it.
	local.AppRules = []AppRule{{GroupID: GroupDev, Process: "chrome.exe"}}
	local.ExcludedApps = []string{"com.example.app"}
	local.FixedNodes = map[string]string{GroupAI: "HK-01"}
	local.TakeoverEnabled = true
	local.TakeoverMethod = TakeoverTUN
	body, err := json.Marshal(local)
	if err != nil {
		t.Fatalf("marshal local: %v", err)
	}
	var asMap map[string]any
	if err := json.Unmarshal(body, &asMap); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, forbidden := range []string{"mixedPort", "takeoverEnabled", "takeoverMethod", "appRules", "excludedApps", "fixedNodes"} {
		if _, ok := asMap[forbidden]; !ok {
			t.Fatalf("expected local.json to own %q", forbidden)
		}
	}

	sharedBody, err := json.Marshal(DefaultShared())
	if err != nil {
		t.Fatalf("marshal shared: %v", err)
	}
	var sharedMap map[string]any
	if err := json.Unmarshal(sharedBody, &sharedMap); err != nil {
		t.Fatalf("unmarshal shared: %v", err)
	}
	for key := range asMap {
		if _, collision := sharedMap[key]; collision {
			t.Fatalf("%q appears in both shared.json and local.json", key)
		}
	}
}

func TestLockBoundary(t *testing.T) {
	cases := []struct {
		name    string
		local   LocalConfig
		wantEff bool
	}{
		{
			name:    "tun and taken over",
			local:   LocalConfig{TakeoverEnabled: true, TakeoverMethod: TakeoverTUN},
			wantEff: true,
		},
		{
			name:    "system proxy",
			local:   LocalConfig{TakeoverEnabled: true, TakeoverMethod: TakeoverSystemProxy},
			wantEff: false,
		},
		{
			name:    "tun but not taken over",
			local:   LocalConfig{TakeoverEnabled: false, TakeoverMethod: TakeoverTUN},
			wantEff: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.local.LockEffective(); got != c.wantEff {
				t.Fatalf("LockEffective: want %v, got %v", c.wantEff, got)
			}
			warn := c.local.LockWarning()
			if c.wantEff && warn != "" {
				t.Fatalf("a working lock must not warn, got %q", warn)
			}
			if !c.wantEff && warn == "" {
				t.Fatal("a lock that cannot be honoured must warn")
			}
		})
	}
}

func TestValidateFixesRatherThanRefuses(t *testing.T) {
	c := LocalConfig{MixedPort: 99999, TakeoverMethod: "nonsense", Mode: "weird", ThemeOverride: "chartreuse"}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if c.MixedPort != DefaultMixedPort {
		t.Fatalf("bad port was not replaced: %d", c.MixedPort)
	}
	if c.TakeoverMethod != TakeoverSystemProxy {
		t.Fatalf("bad takeover method was not replaced: %q", c.TakeoverMethod)
	}
	if c.Mode != EngineModeRule {
		t.Fatalf("bad mode was not replaced: %q", c.Mode)
	}
	if c.ThemeOverride != "system" {
		t.Fatalf("bad theme was not replaced: %q", c.ThemeOverride)
	}
}

func TestNewerSchemaIsRefused(t *testing.T) {
	c := DefaultShared()
	c.SchemaVersion = SchemaVersion + 1
	if err := c.Validate(); err == nil {
		t.Fatal("a newer schema version must be refused, not guessed at")
	}
}

func TestDefaultSharedProbesAndLegacyMigration(t *testing.T) {
	def := DefaultShared()
	want := map[string]struct{ url, expected string }{
		GroupAI:        {"http://www.gstatic.com/generate_204", "204"},
		GroupStreaming: {"http://www.gstatic.com/generate_204", "204"},
		GroupDev:       {"http://www.gstatic.com/generate_204", "204"},
		GroupDefault:   {"http://www.gstatic.com/generate_204", "204"},
	}
	for _, g := range def.RouteGroups {
		if w, ok := want[g.ID]; ok {
			if g.TargetURL != w.url || g.ExpectedStatus != w.expected {
				t.Fatalf("%s = (%q, %q), want (%q, %q)", g.ID, g.TargetURL, g.ExpectedStatus, w.url, w.expected)
			}
		}
	}

	// Unmodified legacy defaults (initial openai/youtube/github/empty and v0.3.0 https gstatic)
	// must all migrate cleanly to http://www.gstatic.com/generate_204 + 204.
	for _, tc := range []struct {
		name              string
		aiURL             string
		aiExpected        string
		streamingURL      string
		streamingExpected string
		devURL            string
		devExpected       string
		defaultURL        string
		defaultExpected   string
	}{
		{
			name:              "initial empty expectedStatus",
			aiURL:             "https://api.openai.com",
			aiExpected:        "",
			streamingURL:      "https://www.youtube.com/generate_204",
			streamingExpected: "",
			devURL:            "https://github.com",
			devExpected:       "",
			defaultURL:        "https://www.gstatic.com/generate_204",
			defaultExpected:   "",
		},
		{
			name:              "previous explicit defaults",
			aiURL:             "https://api.openai.com/v1/models",
			aiExpected:        "401",
			streamingURL:      "https://www.youtube.com/generate_204",
			streamingExpected: "204",
			devURL:            "https://github.com",
			devExpected:       "200",
			defaultURL:        "https://www.gstatic.com/generate_204",
			defaultExpected:   "204",
		},
		{
			name:              "v0.3.0 https gstatic defaults",
			aiURL:             "https://api.openai.com/v1/models",
			aiExpected:        "401",
			streamingURL:      "https://www.gstatic.com/generate_204",
			streamingExpected: "204",
			devURL:            "https://www.gstatic.com/generate_204",
			devExpected:       "204",
			defaultURL:        "https://www.gstatic.com/generate_204",
			defaultExpected:   "204",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			legacy := DefaultShared()
			for i := range legacy.RouteGroups {
				switch legacy.RouteGroups[i].ID {
				case GroupAI:
					legacy.RouteGroups[i].TargetURL = tc.aiURL
					legacy.RouteGroups[i].ExpectedStatus = tc.aiExpected
				case GroupStreaming:
					legacy.RouteGroups[i].TargetURL = tc.streamingURL
					legacy.RouteGroups[i].ExpectedStatus = tc.streamingExpected
				case GroupDev:
					legacy.RouteGroups[i].TargetURL = tc.devURL
					legacy.RouteGroups[i].ExpectedStatus = tc.devExpected
				case GroupDefault:
					legacy.RouteGroups[i].TargetURL = tc.defaultURL
					legacy.RouteGroups[i].ExpectedStatus = tc.defaultExpected
				}
			}
			if err := legacy.Validate(); err != nil {
				t.Fatalf("Validate legacy: %v", err)
			}
			for _, g := range legacy.RouteGroups {
				if w, ok := want[g.ID]; ok {
					if g.TargetURL != w.url || g.ExpectedStatus != w.expected {
						t.Fatalf("migrated %s = (%q, %q), want (%q, %q)", g.ID, g.TargetURL, g.ExpectedStatus, w.url, w.expected)
					}
				}
			}
		})
	}

	// Custom user URL/status must not be overwritten by migration.
	custom := DefaultShared()
	for i := range custom.RouteGroups {
		switch custom.RouteGroups[i].ID {
		case GroupAI:
			custom.RouteGroups[i].TargetURL = "https://custom.ai.example/health"
			custom.RouteGroups[i].ExpectedStatus = "200"
		case GroupDev:
			custom.RouteGroups[i].TargetURL = "https://github.com"
			custom.RouteGroups[i].ExpectedStatus = "200,302"
		}
	}
	if err := custom.Validate(); err != nil {
		t.Fatalf("Validate custom: %v", err)
	}
	if g, ok := custom.GroupByID(GroupAI); !ok || g.TargetURL != "https://custom.ai.example/health" || g.ExpectedStatus != "200" {
		t.Fatalf("custom AI probe overwritten: %+v", g)
	}
	if g, ok := custom.GroupByID(GroupDev); !ok || g.TargetURL != "https://github.com" || g.ExpectedStatus != "200,302" {
		t.Fatalf("custom Dev probe overwritten: %+v", g)
	}
}
