package routes

// The stability settings, and the proof that the engine accepts them.
//
// Every assertion here is about a setting whose wrong value is silent: a keep-alive that
// never fires, a fallback resolver that cannot be reached, a sniffer that rewrites a
// LAN connection, a url-test group that flips on measurement noise, an exclude-filter that
// drops a real node. None of them fails loudly at runtime, so `mihomo -t` runs on every
// config built here as well.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/devnet"
)

// tailnetInput is a compile input for a machine with a tailnet up.
func tailnetInput(t *testing.T) CompileInput {
	t.Helper()
	info, err := devnet.ParseTailscaleStatus([]byte(`{
	  "BackendState": "Running",
	  "TailscaleIPs": ["100.100.1.1", "fd7a:115c:a1e0::1"],
	  "CurrentTailnet": {"MagicDNSSuffix": "tail000000.ts.net", "MagicDNSEnabled": true},
	  "Peer": {}
	}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	in := baseInput(t)
	in.DevNet = devnet.Build(devnet.Env{Tailscale: info}, devnet.Options{})
	return in
}

func TestCompileDesktopKeepAliveAndTCPConcurrent(t *testing.T) {
	// A desktop wants a probe inside the NAT's idle window. Writing the interval without
	// the idle time is the trap this guards: mihomo leaves idle at its own default, so
	// the interval never gets a chance to fire early.
	in := baseInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	cfg := decodeConfig(t, res)
	if got, _ := cfg["tcp-concurrent"].(bool); !got {
		t.Error("tcp-concurrent is off, so one unreachable address family costs a full timeout")
	}
	if got, ok := cfg["disable-keep-alive"].(bool); !ok || got {
		t.Errorf("disable-keep-alive = %v, want an explicit false", cfg["disable-keep-alive"])
	}
	for _, key := range []string{"keep-alive-idle", "keep-alive-interval"} {
		if got, _ := cfg[key].(int); got != 15 {
			t.Errorf("%s = %v, want 15", key, cfg[key])
		}
	}
	runMihomoTest(t, in, res)
}

func TestCompileAndroidDisablesKeepAlive(t *testing.T) {
	// The opposite requirement: a phone must not wake its radio on a schedule, so the
	// interval is not tuned, it is turned off.
	for _, tc := range []struct {
		name        string
		descriptor  int
		engineTest  bool
		description string
	}{
		{name: "vpn descriptor", descriptor: 42, description: "the shape the VpnService produces"},
		{name: "platform only", descriptor: 0, engineTest: true, description: "a compile with no device open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := baseInput(t)
			in.Platform = "android"
			in.TUNFileDescriptor = tc.descriptor

			res, err := Compile(in)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			cfg := decodeConfig(t, res)
			if got, ok := cfg["disable-keep-alive"].(bool); !ok || !got {
				t.Errorf("disable-keep-alive = %v, want true on Android", cfg["disable-keep-alive"])
			}
			for _, key := range []string{"keep-alive-idle", "keep-alive-interval"} {
				if _, present := cfg[key]; present {
					t.Errorf("%s is written on Android, which would wake the radio", key)
				}
			}
			if tc.engineTest {
				runMihomoTest(t, in, res)
			}
		})
	}
}

func TestCompileDNSBootstrapAndMagicDNSIsolation(t *testing.T) {
	// Three properties at once, because they only work together:
	//   1. no foreign fallback, which cannot be reached on a machine that needs a proxy;
	//   2. a domestic DoH whose own names are pinned in hosts, so bootstrap never recurses;
	//   3. MagicDNS names answered by the tailnet's own resolver, not a domestic one.
	for _, tc := range []struct {
		name    string
		tun     bool
		android bool
		tailnet bool
	}{
		{name: "system proxy", tailnet: true},
		{name: "windows tun", tun: true, tailnet: true},
		{name: "windows without tailscale"},
		{name: "android ignores tailscale policy", tailnet: true, android: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := tailnetInput(t)
			if !tc.tailnet {
				// A machine with no tailnet: the LAN-only overlay.
				in.DevNet = devnet.Build(devnet.Env{}, devnet.Options{})
			}
			if tc.android {
				in.Platform = "android"
			}
			if tc.tun {
				in.Local.TakeoverEnabled = true
				in.Local.TakeoverMethod = config.TakeoverTUN
			}

			res, err := Compile(in)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			yamlText := string(res.ConfigYAML)

			// 1. The unreachable fallback is gone entirely.
			cfg := decodeConfig(t, res)
			dns, ok := cfg["dns"].(map[string]any)
			if !ok {
				t.Fatalf("no dns block:\n%s", yamlText)
			}
			// Keyed rather than searched as text: a group's "empty-fallback" is a
			// different field, and a substring search would confuse the two.
			if _, present := dns["fallback"]; present {
				t.Errorf("a dns fallback list is still written:\n%s", yamlText)
			}
			for _, unreachable := range []string{"1.1.1.1", "8.8.8.8"} {
				if strings.Contains(yamlText, unreachable) {
					t.Errorf("the config names the unreachable resolver %s:\n%s", unreachable, yamlText)
				}
			}

			// 2. The DoH endpoints' own names are answered locally, so bootstrap is not a
			//    recursive lookup through the resolver it is trying to reach.
			hosts, ok := cfg["hosts"].(map[string]any)
			if !ok {
				t.Fatalf("no hosts table, so a DoH endpoint's name needs a lookup:\n%s", yamlText)
			}
			for _, host := range []string{"dns.alidns.com", "doh.pub"} {
				if _, present := hosts[host]; !present {
					t.Errorf("hosts does not pin %s", host)
				}
			}
			if got, _ := dns["use-hosts"].(bool); !got {
				t.Error("use-hosts is off, so the hosts table is not consulted")
			}
			// The bootstrap list is pure IPs: nothing in it can need resolving.
			defaults := stringList(t, dns["default-nameserver"])
			if !contains(defaults, "223.5.5.5") || !contains(defaults, "119.29.29.29") {
				t.Errorf("default-nameserver = %v, want the pure-IP domestic resolvers", defaults)
			}
			proxyNS := stringList(t, dns["proxy-server-nameserver"])
			for _, want := range []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"} {
				if !contains(proxyNS, want) {
					t.Errorf("proxy-server-nameserver = %v, want it to include %s", proxyNS, want)
				}
			}

			// 3. MagicDNS goes to the tailnet's own resolver, and nowhere else - but only
			// when a tailnet is actually up. With none, 100.100.100.100 answers nothing and
			// a public Funnel name under *.ts.net would hang; on a phone the policy is not
			// this machine's business at all.
			policy, hasPolicy := dns["nameserver-policy"].(map[string]any)
			filters := stringList(t, dns["fake-ip-filter"])
			if tc.tailnet && !tc.android {
				if !hasPolicy {
					t.Fatalf("no nameserver-policy, so *.ts.net queries reach a domestic DoH:\n%s", yamlText)
				}
				magic, ok := policy["+.ts.net"]
				if !ok {
					t.Fatalf("nameserver-policy has no +.ts.net entry: %v", policy)
				}
				magicList := stringList(t, magic)
				if len(magicList) != 1 || magicList[0] != "100.100.100.100" {
					t.Errorf("+.ts.net resolves through %v, want only MagicDNS", magicList)
				}
				for _, domestic := range magicList {
					if strings.Contains(domestic, "alidns") || strings.Contains(domestic, "doh.pub") {
						t.Errorf("a domestic DoH answers MagicDNS: %v", magicList)
					}
				}
				// A tailnet name must not be handed a fake address either: the fake answer
				// outlives the read that could notice the tailnet went away.
				if !contains(filters, "+.ts.net") {
					t.Errorf("fake-ip-filter = %v, want it to keep the tailnet out of the fake pool", filters)
				}
			} else {
				// The inverse is the actual bug this guards: a policy pointing at an
				// address nothing answers on makes every *.ts.net lookup wait out a
				// timeout, which on a phone is the Funnel domain a user just opened.
				if hasPolicy {
					t.Errorf("a MagicDNS policy was written with no tailnet behind it: %v", policy)
				}
				if strings.Contains(yamlText, "100.100.100.100") {
					t.Errorf("the config still names the tailnet resolver:\n%s", yamlText)
				}
				if contains(filters, "+.ts.net") {
					t.Errorf("fake-ip-filter = %v, want no tailnet zone with no tailnet", filters)
				}
			}
			runMihomoTest(t, in, res)
		})
	}
}

func TestCompileSnifferSkipsTheMachinesOwnNetwork(t *testing.T) {
	// The sniffer rewrites a destination from an address to a hostname. That is exactly
	// what must not happen to a LAN address or a tailnet peer: the device on the other
	// end is not serving the name the SNI claims, and a rewrite sends the request
	// somewhere that does not exist.
	in := tailnetInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	cfg := decodeConfig(t, res)
	sniffer, ok := cfg["sniffer"].(map[string]any)
	if !ok {
		t.Fatalf("no sniffer block:\n%s", res.ConfigYAML)
	}
	if got, _ := sniffer["enable"].(bool); !got {
		t.Error("the sniffer is written but disabled")
	}
	// A destination rewrite is what breaks a working connection; the settings are only
	// safe because it stays off.
	if got, _ := sniffer["override-destination"].(bool); got {
		t.Error("override-destination is on, so a sniffed name replaces the real one")
	}

	domains := stringList(t, sniffer["skip-domain"])
	for _, want := range []string{"+.ts.net", "+.local", "+.lan", "localhost"} {
		if !contains(domains, want) {
			t.Errorf("skip-domain = %v, want it to include %q", domains, want)
		}
	}
	addrs := stringList(t, sniffer["skip-dst-address"])
	for _, want := range []string{
		"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10",
		"fd7a:115c:a1e0::/48",
	} {
		if !contains(addrs, want) {
			t.Errorf("skip-dst-address = %v, want it to include %q", addrs, want)
		}
	}

	// The protocol list stays narrow: only ports a handshake or a request line appears on.
	sniff, ok := sniffer["sniff"].(map[string]any)
	if !ok {
		t.Fatalf("no sniff protocol list: %v", sniffer)
	}
	for _, proto := range []string{"HTTP", "TLS", "QUIC"} {
		if _, present := sniff[proto]; !present {
			t.Errorf("the sniffer does not handle %s", proto)
		}
	}
	runMihomoTest(t, in, res)
}

func TestCompileURLTestToleranceAndSubscriptionOnlyExcludeFilter(t *testing.T) {
	in := baseInput(t)
	provDir := filepath.Join(in.WorkDir, "providers")
	if err := os.MkdirAll(provDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// A subscription as an operator ships it: real nodes plus the banner lines that are
	// not nodes at all.
	subscription := `proxies:
  - name: "🇺🇸 美国-洛杉矶 04丨1x US"
    type: ss
    server: 192.0.2.10
    port: 443
    cipher: aes-128-gcm
    password: secret
  - name: "剩余流量：120 GB"
    type: ss
    server: 192.0.2.11
    port: 443
    cipher: aes-128-gcm
    password: secret
  - name: "套餐到期：2026-12-31"
    type: ss
    server: 192.0.2.12
    port: 443
    cipher: aes-128-gcm
    password: secret
`
	if err := os.WriteFile(filepath.Join(provDir, "p-sub001.yaml"), []byte(subscription), 0o600); err != nil {
		t.Fatalf("write subscription: %v", err)
	}

	// A pasted node, and a local file. Neither carries banner lines: the text is the
	// user's own, so neither may be filtered.
	pasted := `proxies:
  - name: "Traffic-Optimized-US-01"
    type: ss
    server: 192.0.2.20
    port: 443
    cipher: aes-128-gcm
    password: secret
`
	if err := os.WriteFile(filepath.Join(provDir, "p-inl001.yaml"), []byte(pasted), 0o600); err != nil {
		t.Fatalf("write inline: %v", err)
	}
	if err := os.WriteFile(filepath.Join(provDir, "p-fil001.yaml"), []byte(pasted), 0o600); err != nil {
		t.Fatalf("write file provider: %v", err)
	}

	in.Shared.Providers = []config.ProviderSpec{
		{ID: "sub001", Name: "subscription", Kind: config.ProviderSubscription,
			FileName: "p-sub001.yaml", Enabled: true, Suffix: " · sub"},
		{ID: "inl001", Name: "pasted", Kind: config.ProviderInline,
			FileName: "p-inl001.yaml", Enabled: true, Suffix: " · inl"},
		{ID: "fil001", Name: "local file", Kind: config.ProviderFile,
			FileName: "p-fil001.yaml", Enabled: true, Suffix: " · fil"},
	}

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	cfg := decodeConfig(t, res)

	// The tolerance belongs on url-test groups and nowhere else: a selector measures
	// nothing, and a fallback group's order is the user's.
	groups, ok := cfg["proxy-groups"].([]any)
	if !ok {
		t.Fatalf("no proxy-groups:\n%s", res.ConfigYAML)
	}
	var sawURLTest bool
	for _, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := group["type"].(string)
		tolerance, hasTolerance := group["tolerance"].(int)
		switch kind {
		case "url-test":
			sawURLTest = true
			if !hasTolerance || tolerance != autoTolerance {
				t.Errorf("url-test group %v has tolerance %v, want %d", group["name"], group["tolerance"], autoTolerance)
			}
		default:
			if hasTolerance {
				t.Errorf("%s group %v carries a tolerance, which it never measures", kind, group["name"])
			}
		}
	}
	if !sawURLTest {
		t.Fatal("no url-test group was written, so the tolerance was never exercised")
	}

	// The filter is on the subscription and on nothing else.
	providers, ok := cfg["proxy-providers"].(map[string]any)
	if !ok {
		t.Fatalf("no proxy-providers:\n%s", res.ConfigYAML)
	}
	filterFor := func(name string) string {
		entry, _ := providers[name].(map[string]any)
		if entry == nil {
			t.Fatalf("provider %q is missing: %v", name, providers)
		}
		filter, _ := entry["exclude-filter"].(string)
		return filter
	}
	if filterFor("p-sub001") != subscriptionExcludeFilter {
		t.Error("the subscription has no exclude-filter, so banner lines become nodes")
	}
	for _, unfiltered := range []string{"p-inl001", "p-fil001"} {
		if got := filterFor(unfiltered); got != "" {
			t.Errorf("provider %s is filtered (%q); a pasted node or a local file is the user's own text", unfiltered, got)
		}
	}

	// And the filter is narrow enough to keep a real node: an operator's banner phrases
	// match, a node name does not. Asserting the pattern rather than a hard-coded string
	// is what makes this a test of the expression that ships.
	filter := regexp.MustCompile(subscriptionExcludeFilter)
	for _, banner := range []string{"剩余流量：120 GB", "套餐到期：2026-12-31", "Expire: 2026-12-31"} {
		if !filter.MatchString(banner) {
			t.Errorf("the exclude-filter does not match the banner line %q", banner)
		}
	}
	for _, node := range []string{"🇺🇸 美国-洛杉矶 04丨1x US", "Traffic-Optimized-US-01"} {
		if filter.MatchString(node) {
			t.Errorf("the exclude-filter drops the real node %q", node)
		}
	}

	runMihomoTest(t, in, res)
}

// decodeConfig unmarshals a compiled config for assertions on typed values.
func decodeConfig(t *testing.T, res *CompileResult) map[string]any {
	t.Helper()
	var cfg map[string]any
	if err := yaml.Unmarshal(res.ConfigYAML, &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	return cfg
}

// stringList reads a YAML list of scalars as strings.
func stringList(t *testing.T, value any) []string {
	t.Helper()
	raw, ok := value.([]any)
	if !ok {
		if list, ok := value.([]string); ok {
			return list
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
