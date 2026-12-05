package routes

// The built-in Tailscale egress: Android only, and only when it can actually work.
//
// Three properties are load-bearing, and the tests below are written against the compiled
// YAML rather than the compiler's internal state, because the YAML is what mihomo reads:
//
//	Windows must never see it. The desktop's tailnet belongs to the official client, and a
//	tailscale outbound in a Windows config would either fail to load or - worse, on a
//	build with the tag - start a second node.
//
//	The tailnet rules must come before the LAN rules. 100.64.0.0/10 is Tailscale's range
//	and also the carrier-grade NAT range, so the machine's own network claims it too; if
//	the DIRECT rule won, every tailnet address would be sent around the tunnel.
//
//	The switch being on is not the credential being there. A config with an outbound and
//	no key is a config the engine refuses to start, so the compiler writes nothing until
//	both exist.

import (
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/devnet"
)

// tailnetPhoneInput is a compile input for a phone with the built-in client configured.
func tailnetPhoneInput(t *testing.T, platform string, authKey string) CompileInput {
	t.Helper()
	in := baseInput(t)
	in.Platform = platform
	// The LAN overlay is part of the input on purpose: its rules claim 100.64.0.0/10,
	// which is the tailnet's range too, so the ordering under test only exists when both
	// are actually present.
	in.DevNet = devnet.Build(devnet.Env{}, devnet.Options{})
	in.Local.Tailscale = config.TailscalePrefs{
		Enabled:          true,
		Hostname:         "xiao18-fold",
		Suffix:           "tail000000.ts.net",
		CredentialStored: authKey != "",
	}
	if authKey != "" {
		in.Tailscale = &TailscaleEgress{
			Hostname: "xiao18-fold",
			Suffix:   "tail000000.ts.net",
			AuthKey:  authKey,
			StateDir: "/data/user/0/dev.vane.android/files/data/tailscale",
		}
	}
	return in
}

// TestTailscaleEgressIsNeverWrittenForWindows is the desktop's guarantee.
//
// The input carries a complete egress on purpose: the compiler has to ignore it because
// of the platform, not because a caller remembered to leave it out.
func TestTailscaleEgressIsNeverWrittenForWindows(t *testing.T) {
	in := tailnetPhoneInput(t, "windows", "tskey-auth-kPROBEWINDOWS000000000")
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	for _, forbidden := range []string{
		"type: tailscale",
		"tskey-",
		"tailscale://",
		"DOMAIN-SUFFIX,ts.net",
		"100.64.0.0/10,vane-tailnet",
	} {
		if strings.Contains(yaml, forbidden) {
			t.Errorf("the Windows config carries %q:\n%s", forbidden, yaml)
		}
	}
	// And the real engine agrees: this is the binary that ships, and it has no
	// tailscale outbound compiled in, so a config that named one would fail here.
	runMihomoTest(t, in, res)
}

// TestTailscaleEgressIsCompiledForAndroid is the phone's half.
func TestTailscaleEgressIsCompiledForAndroid(t *testing.T) {
	const key = "tskey-auth-kPROBEANDROID0000000000"
	in := tailnetPhoneInput(t, "android", key)
	in.TUNFileDescriptor = 42
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)

	for _, want := range []string{
		"name: vane-tailnet",
		"type: tailscale",
		"hostname: xiao18-fold",
		"state-dir: /data/user/0/dev.vane.android/files/data/tailscale",
		"auth-key: " + key,
		"udp: true",
		"IP-CIDR,100.64.0.0/10,vane-tailnet,no-resolve",
		"IP-CIDR6,fd7a:115c:a1e0::/48,vane-tailnet,no-resolve",
		"DOMAIN-SUFFIX,ts.net,vane-tailnet",
		"+.ts.net:",
		"tailscale://vane-tailnet",
	} {
		if !strings.Contains(yaml, want) {
			t.Errorf("the Android config is missing %q:\n%s", want, yaml)
		}
	}

	// The fake-IP pool must not answer for a MagicDNS name: a fake address outlives a
	// restart, and a tailnet name pinned to 198.18.x.x is unreachable until the cache is
	// dropped. Counted rather than searched once, because the policy above also names the
	// zone: one occurrence means the filter is missing.
	if strings.Count(yaml, "+.ts.net") < 2 {
		t.Fatalf("no fake-ip filter for the tailnet zone:\n%s", yaml)
	}
}

// TestTailnetRulesComeBeforeTheLanRange is the ordering guarantee.
func TestTailnetRulesComeBeforeTheLanRange(t *testing.T) {
	in := tailnetPhoneInput(t, "android", "tskey-auth-kPROBEORDER00000000000")
	in.TUNFileDescriptor = 42
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)

	tailnetAt := strings.Index(yaml, "100.64.0.0/10,vane-tailnet")
	if tailnetAt < 0 {
		t.Fatalf("no tailnet rule for the range:\n%s", yaml)
	}
	if lanAt := strings.Index(yaml, "IP-CIDR,100.64.0.0/10,DIRECT"); lanAt >= 0 {
		t.Errorf("the LAN rules still claim the tailnet's range (at %d, after the "+
			"tailnet rule at %d):\n%s", lanAt, tailnetAt, yaml)
	}
	// The zone rule goes first: a name is what a person types, and the rules after it
	// answer for the addresses a name resolves to.
	zoneAt := strings.Index(yaml, "DOMAIN-SUFFIX,ts.net,vane-tailnet")
	if zoneAt < 0 || zoneAt > tailnetAt {
		t.Errorf("the zone rule is missing or not first (zone %d, range %d):\n%s",
			zoneAt, tailnetAt, yaml)
	}

	// A LAN address that is not in the tailnet's range is still direct.
	if !strings.Contains(yaml, "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve") {
		t.Errorf("the LAN rules were lost:\n%s", yaml)
	}
	// And the catch-all is still last. The rules block is cut out of the document
	// because the sections after it - rule providers - are not rules, and a naive
	// "the document ends with MATCH" check would fail on them rather than on a real
	// ordering bug.
	rulesBlock := yaml
	if i := strings.Index(rulesBlock, "\nrules:\n"); i >= 0 {
		rulesBlock = rulesBlock[i:]
	}
	if i := strings.Index(rulesBlock, "\nrule-providers:"); i >= 0 {
		rulesBlock = rulesBlock[:i]
	}
	ruleLines := strings.Split(strings.TrimSpace(rulesBlock), "\n")
	if last := strings.TrimSpace(ruleLines[len(ruleLines)-1]); last != "- MATCH,vane-default" {
		t.Errorf("the last rule is %q, want the catch-all:\n%s", last, rulesBlock)
	}
}

// TestTailscaleEgressNeedsAKey keeps "the switch is on" from becoming "the engine will
// not start".
func TestTailscaleEgressNeedsAKey(t *testing.T) {
	in := tailnetPhoneInput(t, "android", "")
	in.TUNFileDescriptor = 42
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	if strings.Contains(yaml, "type: tailscale") || strings.Contains(yaml, "tailscale://") {
		t.Errorf("a tailnet with no credential was compiled anyway:\n%s", yaml)
	}
	// Nothing may be routed to a proxy that does not exist.
	if strings.Contains(yaml, "vane-tailnet") {
		t.Errorf("a rule points at an outbound that was not written:\n%s", yaml)
	}
}

// TestExplainHostSendsTheTailnetRangeToTheTailnet keeps "test an address" honest.
func TestExplainHostSendsTheTailnetRangeToTheTailnet(t *testing.T) {
	shared := config.DefaultShared()
	local := config.NewLocal()
	local.Tailscale = config.TailscalePrefs{Enabled: true, Hostname: "xiao18-fold"}
	egress := &TailscaleEgress{Hostname: "xiao18-fold", AuthKey: "tskey-auth-kPROBETESTS000000000"}

	result := ExplainHostWith(shared, local, egress, "100.101.102.103")
	if result.Outbound != TailscaleOutbound {
		t.Fatalf("a tailnet address went to %q, want %q: %+v",
			result.Outbound, TailscaleOutbound, result)
	}

	// Without the egress the same address is ordinary traffic, which is what a desktop
	// or a phone with the switch off must answer.
	plain := ExplainHostWith(shared, local, nil, "100.101.102.103")
	if plain.Outbound == TailscaleOutbound {
		t.Errorf("the tailnet answered with the client switched off: %+v", plain)
	}

	// A tailnet name goes there too, and no DNS lookup is needed to decide it.
	name := ExplainHostWith(shared, local, egress, "server-a.tail000000.ts.net")
	if name.Matched == nil || !strings.Contains(name.Matched.Rule, "DOMAIN-SUFFIX,ts.net") {
		t.Fatalf("a MagicDNS name was not matched by the zone rule: %+v", name)
	}
}
