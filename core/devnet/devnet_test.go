package devnet

// The fixtures here are real shapes: a running tailnet, a stopped one, and one with
// Funnel on. Nothing runs the tailscale binary; the runner is a stub, which is what
// keeps these tests independent of whether this machine has Tailscale installed.

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const runningSample = `{
  "BackendState": "Running",
  "TailscaleIPs": ["100.100.1.1", "fd7a:115c:a1e0::1"],
  "CurrentTailnet": {"Name": "me@example.com", "MagicDNSSuffix": "tail17b34.ts.net.", "MagicDNSEnabled": true},
  "Peer": {
    "a": {"HostName": "MyBox", "DNSName": "mybox.tail17b34.ts.net.", "TailscaleIPs": ["100.100.1.2"]},
    "b": {"HostName": "Friend", "DNSName": "friend.tail17b34.ts.net.", "TailscaleIPs": ["100.100.1.3"], "ShareeNode": true},
    "c": {"HostName": "Plain", "DNSName": "", "TailscaleIPs": ["100.100.1.4"]}
  }
}`

const stoppedSample = `{
  "BackendState": "Stopped",
  "TailscaleIPs": [],
  "CurrentTailnet": {"Name": "", "MagicDNSSuffix": "", "MagicDNSEnabled": false},
  "Peer": {
    "a": {"HostName": "MyBox", "DNSName": "mybox.tail17b34.ts.net.", "TailscaleIPs": ["100.100.1.2"]}
  }
}`

// funnelSample is what a tailnet with Funnel on answers: the ingress relays are
// shared into it without a name, each with only an IPv6.
const funnelSample = `{
  "BackendState": "Running",
  "TailscaleIPs": ["100.100.1.1"],
  "CurrentTailnet": {"Name": "me@example.com", "MagicDNSSuffix": "tail17b34.ts.net", "MagicDNSEnabled": true},
  "Peer": {
    "a": {"HostName": "funnel-ingress-node", "DNSName": "", "TailscaleIPs": ["fd7a:115c:a1e0::a801:26ab"], "Tags": ["tag:ingress"], "ShareeNode": true},
    "b": {"HostName": "funnel-ingress-node", "DNSName": "", "TailscaleIPs": ["fd7a:115c:a1e0::c201:1bea"], "Tags": ["tag:ingress"], "ShareeNode": true},
    "c": {"HostName": "funnel-ingress-node", "DNSName": "", "TailscaleIPs": ["fd7a:115c:a1e0::3901:8ebc"], "ShareeNode": true},
    "d": {"HostName": "MyBox", "DNSName": "mybox.tail17b34.ts.net.", "TailscaleIPs": ["100.100.1.2"]},
    "e": {"HostName": "Friend", "DNSName": "friend.tail17b34.ts.net.", "TailscaleIPs": ["100.100.1.3"], "ShareeNode": true}
  }
}`

// sameNameSample holds two machines with the same short name on different tailnets.
const sameNameSample = `{
  "BackendState": "Running",
  "TailscaleIPs": ["100.100.1.1"],
  "CurrentTailnet": {"Name": "me", "MagicDNSSuffix": "tailA.ts.net", "MagicDNSEnabled": true},
  "Peer": {
    "a": {"HostName": "laptop", "DNSName": "laptop.tailA.ts.net.", "TailscaleIPs": ["100.100.1.10"]},
    "b": {"HostName": "laptop", "DNSName": "laptop.tailB.ts.net.", "TailscaleIPs": ["100.100.2.10"]},
    "c": {"HostName": "laptop", "DNSName": "laptop.tailA.ts.net.", "TailscaleIPs": ["100.100.1.11"]}
  }
}`

func TestParseRunningTailnet(t *testing.T) {
	info, err := ParseTailscaleStatus([]byte(runningSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !info.Running {
		t.Fatal("a Running backend should be running")
	}
	if info.Suffix != "tail17b34.ts.net" {
		t.Errorf("suffix = %q, want the MagicDNS suffix without its trailing dot", info.Suffix)
	}
	if len(info.Peers) != 3 {
		t.Fatalf("peers = %+v, want 3", info.Peers)
	}
	// A peer with no DNS name is still a peer: it has an address and no name, which is
	// what a machine with MagicDNS off looks like.
	if info.Peers[0].Name != "friend" || info.Peers[1].Name != "mybox" || info.Peers[2].Name != "plain" {
		t.Errorf("peers are not sorted by name: %+v", info.Peers)
	}
	if !info.Peers[0].Shared {
		t.Error("a shared machine should be marked as such")
	}
}

func TestParseStoppedTailnetDropsItsPeers(t *testing.T) {
	info, err := ParseTailscaleStatus([]byte(stoppedSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if info.Running {
		t.Error("a Stopped backend should not be running")
	}
	if len(info.Peers) != 0 || len(info.SelfIPs) != 0 {
		t.Errorf("a stopped tailnet's state is stale and must not be used: %+v", info)
	}
}

func TestParseIgnoresFunnelIngressRelays(t *testing.T) {
	info, err := ParseTailscaleStatus([]byte(funnelSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(info.Peers) != 2 {
		t.Fatalf("peers = %+v, want 2 real machines", info.Peers)
	}
	for _, peer := range info.Peers {
		if peer.Name == "funnel-ingress-node" {
			t.Errorf("a Funnel ingress relay came in: %+v", peer)
		}
	}
	// Peer "c" is untagged but shared with no DNS name, which is the other shape of
	// the same relay.
	if info.Peers[0].Name != "friend" || info.Peers[1].Name != "mybox" {
		t.Errorf("a shared machine with a name must stay: %+v", info.Peers)
	}
}

func TestSameNamePeersAlwaysComeOutInTheSameOrder(t *testing.T) {
	// The peer map is unordered, so an unsorted parse would produce a different overlay
	// on each read and a reload on each poll.
	var first string
	for run := 0; run < 20; run++ {
		info, err := ParseTailscaleStatus([]byte(sameNameSample))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		names := make([]string, 0, len(info.Peers))
		for _, peer := range info.Peers {
			names = append(names, peer.FQDN+" "+strings.Join(peer.IPs, ","))
		}
		joined := strings.Join(names, "|")
		if run == 0 {
			first = joined
			continue
		}
		if joined != first {
			t.Fatalf("order changed between runs:\n first: %s\n now:   %s", first, joined)
		}
	}
}

func TestParseRejectsJunk(t *testing.T) {
	if _, err := ParseTailscaleStatus([]byte("not json")); err == nil {
		t.Error("junk should be an error, not an empty tailnet")
	}
}

// stubRunner returns canned output or an error, so no test runs tailscale.
type stubRunner struct {
	out []byte
	err error
}

func (s stubRunner) Run(name string, args ...string) ([]byte, error) {
	if name != "tailscale" {
		return nil, errors.New("unexpected command: " + name)
	}
	return s.out, s.err
}

func TestDetectorReportsMissingTailscale(t *testing.T) {
	var detector Detector
	if _, err := detector.Tailscale(); err == nil {
		t.Fatal("a detector with no runner should report that tailscale is missing")
	}

	failing := Detector{Runner: stubRunner{err: errors.New("exec: not found")}}
	if _, err := failing.Tailscale(); err == nil {
		t.Fatal("a failing command should be reported")
	}
}

func TestBuildKeepsTheLANDirect(t *testing.T) {
	overlay := Build(Env{}, Options{})

	if !containsRule(overlay.Rules, "DOMAIN-SUFFIX,localhost,DIRECT") {
		t.Error("localhost should be direct")
	}
	if !containsRule(overlay.Rules, "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve") {
		t.Errorf("the LAN range should be direct with no-resolve: %+v", overlay.Rules)
	}
	if !containsRule(overlay.Rules, "IP-CIDR,100.64.0.0/10,DIRECT,no-resolve") {
		t.Error("the CGNAT range should be direct")
	}
	if !contains(overlay.TunExclude, "10.0.0.0/8") {
		t.Errorf("the TUN device should leave the LAN alone: %+v", overlay.TunExclude)
	}
	// mihomo wants "+." for "this name and every subdomain". A bare entry matches only
	// the exact name, which would leave printer.local resolving to a fake address.
	if !contains(overlay.FakeIPFilter, "+.local") {
		t.Errorf(".local and its subdomains must not get a fake address: %+v", overlay.FakeIPFilter)
	}
	// localhost is the exception: it is one name, and "+.localhost" would capture
	// anything ending in it.
	if !contains(overlay.FakeIPFilter, "localhost") {
		t.Errorf("localhost should be filtered bare: %+v", overlay.FakeIPFilter)
	}
	for _, entry := range overlay.FakeIPFilter {
		if entry == "+.localhost" || entry == ".local" {
			t.Errorf("fake-ip-filter entry %q has the wrong form", entry)
		}
	}
}

func TestWindowBypassDropsIPv6(t *testing.T) {
	info, err := ParseTailscaleStatus([]byte(runningSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	overlay := Build(Env{Tailscale: info}, Options{})

	// The overlay itself keeps the v6 host prefix, because the TUN exclusion and the
	// IP-CIDR6 rule both need it.
	hasV6 := false
	for _, entry := range overlay.Bypass {
		if strings.Contains(entry, ":") {
			hasV6 = true
		}
	}
	if !hasV6 {
		t.Fatalf("the overlay should carry the tailnet's v6 address: %+v", overlay.Bypass)
	}

	// WinINet's list cannot: it is a 2000-character IPv4 surface.
	for _, entry := range overlay.WindowBypass() {
		if strings.Contains(entry, ":") {
			t.Errorf("an IPv6 entry reached the system proxy bypass list: %q", entry)
		}
	}
	if len(overlay.WindowBypass()) == 0 {
		t.Error("the IPv4 and domain entries should survive")
	}
}

func TestIPv6RulesUseTheV6Form(t *testing.T) {
	info, err := ParseTailscaleStatus([]byte(runningSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	overlay := Build(Env{Tailscale: info}, Options{})

	// mihomo refuses IP-CIDR with a v6 prefix, so writing the v6 form is required for
	// the config to load at all.
	foundV6 := false
	for _, rule := range overlay.Rules {
		if strings.HasPrefix(rule.Text, "IP-CIDR6,fd7a:115c:a1e0::1/128,DIRECT,no-resolve") {
			foundV6 = true
		}
		if strings.HasPrefix(rule.Text, "IP-CIDR,fd7a:") {
			t.Errorf("a v6 prefix was written as IP-CIDR: %q", rule.Text)
		}
	}
	if !foundV6 {
		t.Errorf("the tailnet's v6 address should have an IP-CIDR6 rule: %+v", overlay.Rules)
	}
}

func TestBuildAddsTheTailnet(t *testing.T) {
	info, err := ParseTailscaleStatus([]byte(runningSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	overlay := Build(Env{Tailscale: info}, Options{})
	if !containsRule(overlay.Rules, "DOMAIN-SUFFIX,tail17b34.ts.net,DIRECT") {
		t.Errorf("the MagicDNS suffix should be direct: %+v", overlay.Rules)
	}
	if !containsRule(overlay.Rules, "IP-CIDR,100.100.1.1/32,DIRECT,no-resolve") {
		t.Errorf("this machine's tailnet address should be direct: %+v", overlay.Rules)
	}
	// A peer under the suffix is covered by the suffix rule and needs no rule of its
	// own; an extra rule per peer would grow the file with the tailnet.
	if containsRule(overlay.Rules, "IP-CIDR,100.100.1.2/32,DIRECT,no-resolve") {
		t.Error("a peer already covered by the suffix rule should not get its own")
	}
	if !contains(overlay.TunExclude, "100.100.1.1/32") {
		t.Errorf("the tailnet address must stay out of the tunnel: %+v", overlay.TunExclude)
	}
}

func TestBuildSkipsAStoppedTailnet(t *testing.T) {
	info, err := ParseTailscaleStatus([]byte(stoppedSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	overlay := Build(Env{Tailscale: info}, Options{})
	for _, rule := range overlay.Rules {
		if strings.Contains(rule.Text, "tail17b34") {
			t.Errorf("a stopped tailnet should add nothing: %+v", rule)
		}
	}
}

func TestBuildHonoursDisabledScenarios(t *testing.T) {
	info, _ := ParseTailscaleStatus([]byte(runningSample))
	overlay := Build(Env{Tailscale: info}, Options{Disabled: []string{"lan", "tailscale"}})

	if len(overlay.Rules) != 0 {
		t.Fatalf("both scenarios off should mean no rules: %+v", overlay.Rules)
	}
	if !overlay.Empty() {
		t.Error("an overlay with no rules should report itself empty")
	}
}

func TestBuildAddsUserEntries(t *testing.T) {
	overlay := Build(Env{}, Options{Extra: []string{"example.internal", "203.0.113.0/24", ".corp.lan"}})

	if !containsRule(overlay.Rules, "DOMAIN-SUFFIX,example.internal,DIRECT") {
		t.Errorf("a bare name should become a suffix rule: %+v", overlay.Rules)
	}
	if !containsRule(overlay.Rules, "IP-CIDR,203.0.113.0/24,DIRECT,no-resolve") {
		t.Errorf("a CIDR should become an IP rule: %+v", overlay.Rules)
	}
	if !containsRule(overlay.Rules, "DOMAIN-SUFFIX,corp.lan,DIRECT") {
		t.Errorf("a leading dot should be accepted: %+v", overlay.Rules)
	}
	if !contains(overlay.TunExclude, "203.0.113.0/24") {
		t.Errorf("a user CIDR must also be excluded from TUN: %+v", overlay.TunExclude)
	}
}

func TestBuildFingerprintIsStable(t *testing.T) {
	info, _ := ParseTailscaleStatus([]byte(sameNameSample))

	first := Build(Env{Tailscale: info}, Options{}).Fingerprint()
	for run := 0; run < 10; run++ {
		again, err := ParseTailscaleStatus([]byte(sameNameSample))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if got := Build(Env{Tailscale: again}, Options{}).Fingerprint(); got != first {
			t.Fatalf("the fingerprint moved between identical reads:\n first: %s\n now:   %s", first, got)
		}
	}
}

func TestBuildFingerprintChangesWithTheOverlay(t *testing.T) {
	base := Build(Env{}, Options{}).Fingerprint()
	info, _ := ParseTailscaleStatus([]byte(runningSample))
	withTailnet := Build(Env{Tailscale: info}, Options{}).Fingerprint()

	if base == withTailnet {
		t.Fatal("adding a tailnet should change the fingerprint, or the engine would never reload")
	}
	if base != Build(Env{}, Options{}).Fingerprint() {
		t.Error("the same input should produce the same fingerprint")
	}
}

func TestBuildDoesNotDuplicateEntries(t *testing.T) {
	overlay := Build(Env{}, Options{Extra: []string{"local", "192.168.0.0/16"}})

	seen := map[string]int{}
	for _, rule := range overlay.Rules {
		seen[rule.Text]++
	}
	for text, count := range seen {
		if count > 1 {
			t.Errorf("rule %q appears %d times", text, count)
		}
	}
	seenBypass := map[string]int{}
	for _, entry := range overlay.Bypass {
		seenBypass[entry]++
	}
	for entry, count := range seenBypass {
		if count > 1 {
			t.Errorf("bypass entry %q appears %d times", entry, count)
		}
	}
}

func TestOverlayMarshalsToJSON(t *testing.T) {
	overlay := Build(Env{}, Options{})
	body, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Overlay
	if err := json.Unmarshal(body, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.Rules) != len(overlay.Rules) {
		t.Fatalf("round trip lost rules: %d vs %d", len(back.Rules), len(overlay.Rules))
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsRule(rules []Rule, want string) bool {
	for _, rule := range rules {
		if rule.Text == want {
			return true
		}
	}
	return false
}

func TestBuildBareExtraIPBecomesIPCIDR(t *testing.T) {
	overlay := Build(Env{}, Options{Extra: []string{"10.0.0.5"}})
	if !containsRule(overlay.Rules, "IP-CIDR,10.0.0.5/32,DIRECT,no-resolve") {
		t.Fatalf("bare IP did not produce IP-CIDR rule: %+v", overlay.Rules)
	}
	if containsRule(overlay.Rules, "DOMAIN-SUFFIX,10.0.0.5,DIRECT") {
		t.Fatalf("bare IP mistakenly produced DOMAIN-SUFFIX rule: %+v", overlay.Rules)
	}
}
