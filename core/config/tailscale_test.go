package config

// The two strings a person types into the Tailscale section, and the repairs they get.
//
// The defaults matter as much as the repairs: an empty hostname on Android would be the
// device's os.Hostname, which is "localhost" on every phone, so the default is a name
// rather than a fallback to the platform.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormaliseHostname(t *testing.T) {
	cases := map[string]string{
		"":                       DefaultTailscaleHostname,
		"   ":                    DefaultTailscaleHostname,
		"Xiao18 Fold":            "xiao18-fold",
		"xiao18_fold":            "xiao18-fold",
		"--xiao18--":             "xiao18",
		"xiao18.android.phone":   "xiao18-android-phone",
		"好的":                     DefaultTailscaleHostname,
		strings.Repeat("a", 100): strings.Repeat("a", maxTailscaleHostname),
		"MiXeD-case-Host":        "mixed-case-host",
	}
	for in, want := range cases {
		if got := NormaliseHostname(in); got != want {
			t.Errorf("NormaliseHostname(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormaliseSuffix(t *testing.T) {
	cases := map[string]string{
		"tail000000.ts.net":          "tail000000.ts.net",
		"  tail000000.ts.net.  ":     "tail000000.ts.net",
		"https://tail000000.ts.net/": "tail000000.ts.net",
		".tail000000.ts.net":         "tail000000.ts.net",
		"tail000000.ts.net/admin":    "tail000000.ts.net",
		"":                           "",
		"localhost":                  "",
		"not a domain":               "",
		"tail afc.ts.net":            "",
		"tail000000.ts.net..evil":    "",
	}
	for in, want := range cases {
		if got := NormaliseSuffix(in); got != want {
			t.Errorf("NormaliseSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLocalTailscaleIsLocalAndRepaired(t *testing.T) {
	// local.json is the only file sync does not read, so this is the whole guarantee that
	// the tailnet settings never leave the phone: they are stored in the struct that is
	// never synced.
	local := NewLocal()
	local.Tailscale = TailscalePrefs{Enabled: true, Hostname: "Xiao18 Fold", Suffix: "https://tail000000.ts.net/"}
	if err := local.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if local.Tailscale.Hostname != "xiao18-fold" || local.Tailscale.Suffix != "tail000000.ts.net" {
		t.Errorf("the typed values were not repaired: %+v", local.Tailscale)
	}
	if !local.Tailscale.Armed() {
		t.Error("a normalised, enabled preference is not considered armed")
	}

	body, err := json.Marshal(local)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back LocalConfig
	if err := json.Unmarshal(body, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.Tailscale != local.Tailscale {
		t.Errorf("the tailnet block did not survive a round trip: %+v", back.Tailscale)
	}

	// Off is off, whatever else is stored.
	off := TailscalePrefs{Enabled: false, Hostname: "xiao18-fold", CredentialStored: true}
	if off.Armed() {
		t.Error("a switched-off client is armed")
	}
}
