package main

// The built-in tailnet, checked against the engine that actually ships.
//
// This is the only module allowed to import mihomo, so it is the only place where "the
// config Vane writes" and "the config mihomo accepts" can be compared. `executor
// .ParseWithBytes` is the same loader `mihomo -t` runs, which makes this test the
// in-process form of that check: the compiler's YAML is handed to the real parser, and a
// field mihomo does not know - or a build without tailscale support - fails here instead
// of on the phone.

import (
	"strings"
	"testing"

	"github.com/metacubex/mihomo/constant/features"
	"github.com/metacubex/mihomo/hub/executor"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/routes"
)

// tailscaleTestKey is shaped like a real pre-auth key. It is never sent anywhere: the
// parser builds the outbound and does not start it, so no control connection is opened.
const tailscaleTestKey = "tskey-auth-kBRIDGE5C000000000000000"

// tailnetConfig compiles a phone config with the built-in client switched on.
func tailnetConfig(t *testing.T, platform string) []byte {
	t.Helper()
	workDir := testTempDir(t)

	shared := config.DefaultShared()
	local := config.NewLocal()
	local.MixedPort = freePort(t)
	local.Tailscale = config.TailscalePrefs{
		Enabled:          true,
		Hostname:         "xiao18-fold",
		Suffix:           "tail000000.ts.net",
		CredentialStored: true,
	}

	in := routes.CompileInput{
		Shared:           shared,
		Local:            local,
		AssetsDir:        testAssets(t),
		WorkDir:          workDir,
		ControllerAddr:   "127.0.0.1:1",
		ControllerSecret: "test-secret",
		Platform:         platform,
	}
	// The egress is supplied for both platforms on purpose: the Windows assertion is that
	// the compiler ignores it, not that a caller remembered to leave it out.
	//
	// The state directory is the app's own persistent one, absolute, exactly as the
	// Android build passes it. mihomo resolves a relative state-dir against its home
	// directory and refuses one outside it unless the build allows that, so this also
	// proves the shipped build tags accept what Vane writes.
	in.Tailscale = &routes.TailscaleEgress{
		Hostname: local.Tailscale.Hostname,
		Suffix:   local.Tailscale.Suffix,
		AuthKey:  tailscaleTestKey,
		StateDir: workDir + "/tailscale",
	}

	res, err := routes.Compile(in)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return res.ConfigYAML
}

// requireTailscaleBuild skips when this binary has no tailscale outbound compiled in.
func requireTailscaleBuild(t *testing.T) {
	t.Helper()
	if !features.WithGVisor || features.NoTailscale {
		t.Skip("this build has no tailscale outbound; run with -tags with_gvisor,cmfa")
	}
	if !features.CMFA {
		// The Android build passes cmfa, which is what lets mihomo accept the app's own
		// data directory as a state directory. Without it the parse below would fail for a
		// reason that has nothing to do with this feature.
		t.Skip("the Android build tag cmfa is required for the app's state directory")
	}
}

func TestTailscaleOutboundParsesInTheRealEngine(t *testing.T) {
	requireTailscaleBuild(t)

	raw := tailnetConfig(t, "android")
	parsed, err := executor.ParseWithBytes(raw)
	if err != nil {
		t.Fatalf("the engine refused the compiled config: %v\n%s", err, raw)
	}

	proxy, ok := parsed.Proxies[routes.TailscaleOutbound]
	if !ok {
		t.Fatalf("the engine built no %q outbound from:\n%s", routes.TailscaleOutbound, raw)
	}
	if got := proxy.Type().String(); got != "Tailscale" {
		t.Errorf("%s is a %q outbound, want Tailscale", routes.TailscaleOutbound, got)
	}

	// The three rules the tailnet relies on, in the order they were written.
	var ruleText []string
	for _, rule := range parsed.Rules {
		ruleText = append(ruleText, rule.RuleType().String())
	}
	if len(ruleText) < 4 {
		t.Fatalf("the engine kept %d rules, which is fewer than the tailnet block plus "+
			"the catch-all:\n%s", len(ruleText), raw)
	}
	for _, want := range []string{
		"DOMAIN-SUFFIX,ts.net," + routes.TailscaleOutbound,
		"IP-CIDR,100.64.0.0/10," + routes.TailscaleOutbound,
		"IP-CIDR6,fd7a:115c:a1e0::/48," + routes.TailscaleOutbound,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the config is missing the rule %q", want)
		}
	}
}

// TestWindowsConfigHasNoTailnetOutbound is the other half, through the same parser.
//
// The parser still has tailscale support in this binary, so a Windows config that carried
// the outbound would parse here and fail only on a shipped build without the tag. The
// assertion is therefore about the document, and it is the compiler that has to have
// dropped it.
func TestWindowsConfigHasNoTailnetOutbound(t *testing.T) {
	raw := tailnetConfig(t, "windows")
	if strings.Contains(string(raw), "type: tailscale") {
		t.Fatalf("the Windows config carries a tailscale outbound:\n%s", raw)
	}
	if _, err := executor.ParseWithBytes(raw); err != nil {
		t.Fatalf("the Windows config no longer loads: %v\n%s", err, raw)
	}
}
