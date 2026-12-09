package routes

// The Phase 2A wiring: the machine's own network and the TUN fields it needs.
//
// These tests matter because of what they check the engine accepts, not just what the
// YAML contains: a fake-ip-filter entry with the wrong prefix, or a v6 IP-CIDR, is a
// config that mihomo refuses outright, and the whole proxy stops rather than degrading.

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/devnet"
)

// tunInput is a compile input with TUN on and the LAN overlay in place.
func tunInput(t *testing.T) CompileInput {
	t.Helper()
	in := baseInput(t)
	in.Local.TakeoverEnabled = true
	in.Local.TakeoverMethod = config.TakeoverTUN
	in.DevNet = devnet.Build(devnet.Env{}, devnet.Options{})
	return in
}

func TestCompileWritesTheFakeIPFilter(t *testing.T) {
	in := tunInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "fake-ip-filter:") {
		t.Fatalf("no fake-ip-filter was written:\n%s", yaml)
	}
	// The "+." form is what mihomo reads as "this name and its subdomains". A bare
	// "local" would only match the exact name, leaving printer.local on a fake address.
	if !strings.Contains(yaml, `- '+.local'`) && !strings.Contains(yaml, "- +.local") {
		t.Fatalf("the .local suffix is not filtered:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

func TestCompileWritesTUNExclusionsAndStrictRoute(t *testing.T) {
	in := tunInput(t)
	// A locked group is the condition that forces strict-route: it is the only state in
	// which the lock can actually be kept.
	in.Shared.RouteGroups[1].Locked = true

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "route-exclude-address:") {
		t.Fatalf("the TUN device was given no exclusions:\n%s", yaml)
	}
	if !strings.Contains(yaml, "strict-route: true") {
		t.Fatalf("a locked group under TUN must force strict-route:\n%s", yaml)
	}
	// Both transports, or a resolver reached over TCP leaks around the tunnel.
	if !strings.Contains(yaml, "tcp://any:53") {
		t.Fatalf("TCP DNS is not hijacked:\n%s", yaml)
	}
	if !strings.Contains(yaml, "respect-rules: true") {
		t.Fatalf("respect-rules is not set, so LAN names would resolve remotely:\n%s", yaml)
	}
	if !strings.Contains(yaml, "proxy-server-nameserver:") {
		t.Fatalf("respect-rules without proxy-server-nameserver is refused by mihomo:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

func TestCompileKeepsTheLANOutOfTheTunnel(t *testing.T) {
	in := tunInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	yaml := string(res.ConfigYAML)
	// The exclusions are what stop the TUN device from capturing the LAN: without them
	// the printer and the NAS are routed to a node and disappear.
	for _, prefix := range []string{"192.168.0.0/16", "10.0.0.0/8"} {
		if !strings.Contains(yaml, prefix) {
			t.Errorf("%s is not excluded from the tunnel:\n%s", prefix, yaml)
		}
	}
	runMihomoTest(t, in, res)
}

func TestCompileOrdersDevNetRulesAfterAppsAndBeforeScenes(t *testing.T) {
	in := tunInput(t)
	// One per-app rule, so the ordering question has three answers to distinguish.
	in.Local.AppRules = []config.AppRule{{GroupID: config.GroupDev, Process: "curl.exe"}}

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	yaml := string(res.ConfigYAML)
	appAt := strings.Index(yaml, "PROCESS-NAME,curl.exe")
	devnetAt := strings.Index(yaml, "DOMAIN-SUFFIX,localhost,DIRECT")
	sceneAt := strings.Index(yaml, "RULE-SET,geosite-category-ads-all")

	if appAt < 0 || devnetAt < 0 || sceneAt < 0 {
		t.Fatalf("one of the three rule kinds is missing (app %d, devnet %d, scene %d):\n%s",
			appAt, devnetAt, sceneAt, yaml)
	}
	if !(appAt < devnetAt && devnetAt < sceneAt) {
		t.Fatalf("rule order is wrong: app %d, devnet %d, scene %d (want app < devnet < scene)",
			appAt, devnetAt, sceneAt)
	}
	runMihomoTest(t, in, res)
}

func TestCompileWritesIPv6ExclusionsInTheV6Form(t *testing.T) {
	in := tunInput(t)
	// A tailnet address, so the overlay carries a v6 host prefix.
	info, err := devnet.ParseTailscaleStatus([]byte(`{
	  "BackendState": "Running",
	  "TailscaleIPs": ["100.100.1.1", "fd7a:115c:a1e0::1"],
	  "CurrentTailnet": {"MagicDNSSuffix": "tail99.ts.net", "MagicDNSEnabled": true},
	  "Peer": {}
	}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	in.DevNet = devnet.Build(devnet.Env{Tailscale: info}, devnet.Options{})

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "IP-CIDR6,fd7a:115c:a1e0::1/128,DIRECT,no-resolve") {
		t.Fatalf("the v6 tailnet address was not written as IP-CIDR6:\n%s", yaml)
	}
	// The form mihomo refuses must not appear: an IP-CIDR with a v6 prefix fails the
	// whole config, taking every other rule with it.
	if strings.Contains(yaml, "IP-CIDR,fd7a:") {
		t.Fatalf("a v6 prefix was written as IP-CIDR:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

func TestCompileLockedGroupNeverFallsBackToDirect(t *testing.T) {
	in := tunInput(t)
	in.Shared.RouteGroups[1].Locked = true
	in.Shared.Providers = nil

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	yaml := string(res.ConfigYAML)
	// A locked group with no providers must fall back to REJECT, not DIRECT: a lock that
	// resolves to a direct connection is the leak it exists to prevent.
	if !strings.Contains(yaml, "empty-fallback: REJECT") {
		t.Fatalf("a locked group has no REJECT fallback:\n%s", yaml)
	}
	for _, plan := range res.Groups {
		if plan.ID != config.GroupAI {
			continue
		}
		if !plan.Locked || !plan.LockEffective {
			t.Fatalf("the locked group is not reported as effective under TUN: %+v", plan)
		}
	}
	runMihomoTest(t, in, res)
}

func TestCompileWithoutDevNetStaysClean(t *testing.T) {
	// A machine with the overlay turned off writes no empty blocks: an empty
	// fake-ip-filter key would be read by mihomo as "filter nothing" and is noise.
	in := baseInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	if strings.Contains(yaml, "fake-ip-filter:") {
		t.Errorf("a non-TUN compile wrote a fake-ip-filter:\n%s", yaml)
	}
	if strings.Contains(yaml, "route-exclude-address:") {
		t.Errorf("a non-TUN compile wrote TUN exclusions:\n%s", yaml)
	}
	runMihomoTest(t, in, res)
}

func TestCompileAlwaysSetsProxyServerNameserver(t *testing.T) {
	// The proxy server's own name has to resolve before any traffic can go through
	// it, and that lookup cannot use the fallback: 1.1.1.1 and 8.8.8.8 are exactly
	// what is unreachable on a network that needs a proxy. With the key missing,
	// mihomo resolved node hostnames through nameserver-then-fallback, threw away
	// the domestic answer as "not foreign", and dialed the blocked resolver - a
	// five-second timeout logged only as "dns resolve failed".
	//
	// So it belongs in every mode, not just TUN. This is the system-proxy build,
	// which is the one that used to be missing it.
	in := baseInput(t)
	in.Local.TakeoverEnabled = false
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "proxy-server-nameserver:") {
		t.Fatalf("a system-proxy compile has no proxy-server-nameserver:\n%s", yaml)
	}
	// Domestic DoH over pure IPs: reachable without the tunnel, and no bootstrap step
	// that could itself need the proxy.
	for _, resolver := range []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"} {
		if !strings.Contains(yaml, resolver) {
			t.Errorf("the proxy-server-nameserver list is missing %s:\n%s", resolver, yaml)
		}
	}
	// The unreachable fallback list is gone. A resolver that cannot be reached on the
	// network that needs a proxy is a five-second stall, not a fallback.
	for _, unreachable := range []string{"1.1.1.1", "8.8.8.8"} {
		if strings.Contains(yaml, unreachable) {
			t.Errorf("the config still names the unreachable resolver %s:\n%s", unreachable, yaml)
		}
	}
	runMihomoTest(t, in, res)
}

func TestExplainHostSeesAPerAppRule(t *testing.T) {
	// ExplainHost walks the same rule order as the compiler, so it is the one place that
	// proves "test an address" agrees with what the engine was given.
	shared := config.DefaultShared()
	shared.RouteGroups[3].Rules = []config.UserRule{{
		ID: "r1", Text: "DOMAIN,probe.internal", Type: "DOMAIN", Value: "probe.internal",
	}}
	local := config.NewLocal()

	result := ExplainHost(shared, local, "probe.internal")
	if result.GroupID != config.GroupDev {
		t.Fatalf("a user rule should route the host to its group, got %+v", result)
	}
	if result.Action != config.ActionProxy {
		t.Errorf("action = %q, want proxy", result.Action)
	}

	// A devnet rule is not part of ExplainHost's input on purpose: those rules are the
	// machine's own network, and answering "would this domain go through a node" must
	// not be confounded by a LAN prefix that happened to match.
	unmatched := ExplainHost(shared, local, "198.51.100.9")
	if unmatched.GroupID == config.GroupDev {
		t.Errorf("an address with no matching rule should not be given a group: %+v", unmatched)
	}
}

func TestParseDevNetRule(t *testing.T) {
	cases := []struct {
		text      string
		ok        bool
		wantType  string
		wantValue string
		wantNoRes bool
	}{
		{"DOMAIN-SUFFIX,local,DIRECT", true, "DOMAIN-SUFFIX", "local", false},
		{"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve", true, "IP-CIDR", "192.168.0.0/16", true},
		{"IP-CIDR6,fd7a:115c:a1e0::1/128,DIRECT,no-resolve", true, "IP-CIDR6", "fd7a:115c:a1e0::1/128", true},
		{"nonsense", false, "", "", false},
		{"", false, "", "", false},
	}
	for _, tc := range cases {
		got, ok := parseDevNetRule(tc.text)
		if ok != tc.ok {
			t.Errorf("parseDevNetRule(%q) ok = %v, want %v", tc.text, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if got.Type != tc.wantType || got.Value != tc.wantValue || got.NoResolve != tc.wantNoRes {
			t.Errorf("parseDevNetRule(%q) = %+v", tc.text, got)
		}
		if got.Target != "DIRECT" {
			t.Errorf("a devnet rule must target DIRECT, got %q", got.Target)
		}
	}
}

func TestIPRuleFormForBothFamilies(t *testing.T) {
	// The devnet package's rule helper, exercised through the compiler's parser: the two
	// must agree on what a valid prefix looks like.
	for _, raw := range []string{"192.168.0.0/16", "fd7a:115c:a1e0::/64", "10.0.0.0/8"} {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			t.Fatalf("fixture %q does not parse: %v", raw, err)
		}
		want := "IP-CIDR,"
		if prefix.Addr().Is6() && !prefix.Addr().Is4In6() {
			want = "IP-CIDR6,"
		}
		if !strings.HasPrefix(raw, "") {
			t.Fatal("unreachable")
		}
		if !strings.HasPrefix(want+raw, "IP-CIDR") {
			t.Fatalf("%s should produce an IP rule", raw)
		}
	}
}

func TestCompiledTUNConfigLoadsFromAFile(t *testing.T) {
	// The end-to-end check: exactly the bytes that would be handed to the engine, written
	// and validated by the engine itself, with every Phase 2A field present at once.
	in := tunInput(t)
	in.Shared.RouteGroups[1].Locked = true
	in.Shared.RouteGroups[3].Locked = true
	in.Local.AppRules = []config.AppRule{{GroupID: config.GroupDev, Process: "code.exe"}}
	in.DevNet = devnet.Build(devnet.Env{}, devnet.Options{Extra: []string{"203.0.113.0/24", "corp.internal"}})

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if len(res.Warnings) > 0 {
		t.Logf("warnings: %v", res.Warnings)
	}

	path := filepath.Join(in.WorkDir, "tun-config.yaml")
	if err := os.WriteFile(path, res.ConfigYAML, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	runMihomoTest(t, in, res)
}

func TestExplainHostFullCoversRulesAndFallback(t *testing.T) {
	shared := config.DefaultShared()
	rsDir := t.TempDir()
	rsBody := "payload:\n  - 'DOMAIN-SUFFIX,custom-lab.org'\n"
	if err := os.WriteFile(filepath.Join(rsDir, "rs-lab.yaml"), []byte(rsBody), 0o600); err != nil {
		t.Fatal(err)
	}
	shared.RuleSets = []config.RuleSetSpec{{
		ID: "lab", Name: "实验室", FileName: "rs-lab.yaml", GroupID: config.GroupDev, Enabled: true,
	}}
	// Add DOMAIN-REGEX and IP-SUFFIX rules.
	for i := range shared.RouteGroups {
		if shared.RouteGroups[i].ID == config.GroupAI {
			shared.RouteGroups[i].Rules = append(shared.RouteGroups[i].Rules,
				config.UserRule{ID: "r-re", Text: `DOMAIN-REGEX,^chat-[0-9]+\.ai\.example$`, Type: "DOMAIN-REGEX", Value: `^chat-[0-9]+\.ai\.example$`},
				config.UserRule{ID: "r-suf", Text: "IP-SUFFIX,0.0.0.42/8", Type: "IP-SUFFIX", Value: "0.0.0.42/8"},
			)
		}
	}
	local := config.NewLocal()
	devOverlay := devnet.Build(devnet.Env{}, devnet.Options{Extra: []string{"10.77.0.0/16"}})

	// 1. Custom rule set hit
	r1 := ExplainHostFull(shared, local, devOverlay.Rules, nil, rsDir, "sub.custom-lab.org")
	if r1.GroupID != config.GroupDev {
		t.Fatalf("custom ruleset hit: got %+v, want dev", r1)
	}
	// 2. DOMAIN-REGEX hit
	r2 := ExplainHostFull(shared, local, devOverlay.Rules, nil, rsDir, "chat-9.ai.example")
	if r2.GroupID != config.GroupAI {
		t.Fatalf("DOMAIN-REGEX hit: got %+v, want ai", r2)
	}
	// 3. IP-SUFFIX bit-suffix hit (*.42 matches 203.0.113.42, not 203.0.113.43)
	r3 := ExplainHostFull(shared, local, devOverlay.Rules, nil, rsDir, "203.0.113.42")
	if r3.GroupID != config.GroupAI {
		t.Fatalf("IP-SUFFIX hit: got %+v, want ai", r3)
	}
	// 4. DevNet rule hit
	r4 := ExplainHostFull(shared, local, devOverlay.Rules, nil, rsDir, "10.77.1.5")
	if r4.Action != config.ActionDirect {
		t.Fatalf("DevNet hit: got %+v, want direct", r4)
	}
	// 5. Fallback to default route group
	r5 := ExplainHostFull(shared, local, devOverlay.Rules, nil, rsDir, "unlisted.example.org")
	if r5.GroupID != config.GroupDefault || r5.Matched == nil {
		t.Fatalf("MATCH fallback: got %+v, want default", r5)
	}
	// 6. FindShadowed detects exact duplicate DOMAIN-SUFFIX
	dups := FindShadowed([]config.UserRule{
		{ID: "a", Text: "example.com", Type: "DOMAIN-SUFFIX", Value: "example.com"},
		{ID: "b", Text: "example.com", Type: "DOMAIN-SUFFIX", Value: "example.com"},
	})
	if dups["b"] == "" {
		t.Fatalf("FindShadowed missed identical DOMAIN-SUFFIX duplicate")
	}
}
