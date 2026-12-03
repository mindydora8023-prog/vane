package routes

import (
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestParseRule(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		wantType  string
		wantValue string
		wantErr   bool
	}{
		{name: "typed", text: "DOMAIN-SUFFIX,openai.com", wantType: "DOMAIN-SUFFIX", wantValue: "openai.com"},
		{name: "lowercase type", text: "domain,api.example.com", wantType: "DOMAIN", wantValue: "api.example.com"},
		{name: "typed with target", text: "DOMAIN-SUFFIX,openai.com,Proxy", wantType: "DOMAIN-SUFFIX", wantValue: "openai.com"},
		{name: "bare domain", text: "example.com", wantType: "DOMAIN-SUFFIX", wantValue: "example.com"},
		{name: "leading dot", text: ".example.com", wantType: "DOMAIN-SUFFIX", wantValue: "example.com"},
		{name: "bare cidr v4", text: "10.0.0.0/8", wantType: "IP-CIDR", wantValue: "10.0.0.0/8"},
		{name: "bare cidr v6", text: "2001:db8::/32", wantType: "IP-CIDR6", wantValue: "2001:db8::/32"},
		{name: "bare ip v4", text: "1.2.3.4", wantType: "IP-CIDR", wantValue: "1.2.3.4/32"},
		{name: "keyword", text: "DOMAIN-KEYWORD,anthropic", wantType: "DOMAIN-KEYWORD", wantValue: "anthropic"},
		{name: "no value", text: "DOMAIN-SUFFIX,", wantErr: true},
		{name: "match refused", text: "MATCH,DIRECT", wantErr: true},
		{name: "unknown type", text: "NOT-A-TYPE,value", wantErr: true},
		{name: "empty", text: "   ", wantErr: true},
		{name: "prose", text: "make my internet faster", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			typ, value, err := ParseRule(c.text)
			if c.wantErr {
				if err == nil {
					t.Fatalf("want an error, got %q,%q", typ, value)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseRule: %v", err)
			}
			if typ != c.wantType || value != c.wantValue {
				t.Fatalf("got %q,%q, want %q,%q", typ, value, c.wantType, c.wantValue)
			}
		})
	}
}

func TestParseRuleDropsTargetAlways(t *testing.T) {
	// The target a pasted rule names is dropped on purpose. Where traffic goes is
	// the group the rule lives in, and honouring a second target would make route
	// selection invisible in two places.
	_, value, err := ParseRule("DOMAIN-SUFFIX,openai.com,Proxy")
	if err != nil {
		t.Fatalf("ParseRule: %v", err)
	}
	if value != "openai.com" {
		t.Fatalf("value: %q", value)
	}
}

func TestFindShadowed(t *testing.T) {
	rules := []config.UserRule{
		{ID: "a", Text: "DOMAIN-SUFFIX,example.com", Type: "DOMAIN-SUFFIX", Value: "example.com"},
		// Covered by "a": a subdomain suffix.
		{ID: "b", Text: "DOMAIN-SUFFIX,api.example.com", Type: "DOMAIN-SUFFIX", Value: "api.example.com"},
		// Covered by "a": an exact domain inside it.
		{ID: "c", Text: "DOMAIN,www.example.com", Type: "DOMAIN", Value: "www.example.com"},
		// Not covered: a different domain.
		{ID: "d", Text: "DOMAIN,other.com", Type: "DOMAIN", Value: "other.com"},
		// A parent suffix after a child is not shadowed, it is merely later.
		{ID: "e", Text: "DOMAIN-SUFFIX,example.com", Type: "DOMAIN-SUFFIX", Value: "example.com"},
		// Disabled rules are not counted and not shadows.
		{ID: "f", Text: "DOMAIN,x.example.com", Type: "DOMAIN", Value: "x.example.com", Disabled: true},
		// A CIDR inside an earlier one.
		{ID: "g", Text: "IP-CIDR,10.0.0.0/8", Type: "IP-CIDR", Value: "10.0.0.0/8"},
		{ID: "h", Text: "IP-CIDR,10.1.0.0/16", Type: "IP-CIDR", Value: "10.1.0.0/16"},
	}
	got := FindShadowed(rules)
	for _, id := range []string{"b", "c", "h"} {
		if _, ok := got[id]; !ok {
			t.Fatalf("rule %q should be reported shadowed: %+v", id, got)
		}
	}
	for _, id := range []string{"a", "d", "f"} {
		if reason, ok := got[id]; ok {
			t.Fatalf("rule %q should not be shadowed: %q", id, reason)
		}
	}
	if reason := got["b"]; reason == "" {
		t.Fatal("a shadowed rule must carry a reason")
	}
}

func TestFindShadowedIdenticalDuplicates(t *testing.T) {
	rules := []config.UserRule{
		{ID: "a", Type: "DOMAIN", Value: "same.com"},
		{ID: "b", Type: "DOMAIN", Value: "same.com"},
	}
	got := FindShadowed(rules)
	if _, ok := got["b"]; !ok {
		t.Fatal("an identical rule should be reported shadowed")
	}
}

func TestAddressMatches(t *testing.T) {
	cases := []struct {
		name    string
		rule    ruleLine
		host    string
		matched bool
		decided bool
	}{
		{"domain exact", ruleLine{Type: "DOMAIN", Value: "a.com"}, "a.com", true, true},
		{"domain other", ruleLine{Type: "DOMAIN", Value: "a.com"}, "b.com", false, true},
		{"suffix", ruleLine{Type: "DOMAIN-SUFFIX", Value: "a.com"}, "x.a.com", true, true},
		{"suffix not partial label", ruleLine{Type: "DOMAIN-SUFFIX", Value: "a.com"}, "xa.com", false, true},
		{"keyword", ruleLine{Type: "DOMAIN-KEYWORD", Value: "openai"}, "api.openai.com", true, true},
		{"cidr in", ruleLine{Type: "IP-CIDR", Value: "10.0.0.0/8"}, "10.1.2.3", true, true},
		{"cidr out", ruleLine{Type: "IP-CIDR", Value: "10.0.0.0/8"}, "11.1.2.3", false, true},
		{"cidr6 in", ruleLine{Type: "IP-CIDR6", Value: "2001:db8::/32"}, "2001:db8::1", true, true},
		{"geoip unknown", ruleLine{Type: "GEOIP", Value: "CN"}, "1.2.3.4", false, false},
		{"domain rule against ip", ruleLine{Type: "DOMAIN", Value: "1.2.3.4"}, "1.2.3.4", false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			matched, decided := addressMatches(c.rule, c.host)
			if matched != c.matched || decided != c.decided {
				t.Fatalf("got matched=%v decided=%v, want %v/%v", matched, decided, c.matched, c.decided)
			}
		})
	}
}

func TestTestWalksRulesInOrder(t *testing.T) {
	groups := map[string]config.RouteGroupSpec{
		"vane-ai":  {ID: "ai", Name: "AI 服务", Action: config.ActionProxy},
		"vane-dev": {ID: "dev", Name: "开发", Action: config.ActionProxy},
	}
	lines := []ruleLine{
		{Type: "DOMAIN-SUFFIX", Value: "example.com", Target: "vane-dev", Source: "user"},
		{Type: "DOMAIN-SUFFIX", Value: "api.example.com", Target: "vane-ai", Source: "user"},
	}

	// The first match wins, even though the second rule is more specific. That
	// is the whole point of "the list order is the priority".
	res := Test(lines, groups, "api.example.com")
	if res.GroupID != "dev" {
		t.Fatalf("want the first matching rule to win (dev), got %q", res.GroupID)
	}
	if res.Matched == nil || res.Matched.Rule != "DOMAIN-SUFFIX,example.com,vane-dev" {
		t.Fatalf("unexpected match: %+v", res.Matched)
	}
	if res.Action != config.ActionProxy {
		t.Fatalf("action: %q", res.Action)
	}
}

func TestTestReportsNoMatch(t *testing.T) {
	res := Test(nil, nil, "nothing.com")
	if res.Matched != nil {
		t.Fatalf("unexpected match: %+v", res.Matched)
	}
}

func TestTestNotesUndecidableGeoIP(t *testing.T) {
	lines := []ruleLine{{Type: "GEOIP", Value: "CN", Target: "DIRECT", Source: "builtin"}}
	res := Test(lines, nil, "1.2.3.4")
	// A country lookup needs the engine's database, so Vane says it does not
	// know rather than guessing.
	if res.Matched != nil {
		t.Fatal("a GEOIP rule should not be decided locally")
	}
	if res.Note == "" {
		t.Fatal("an undecided GEOIP rule should be explained")
	}
}

func TestTestMapsBareOutbounds(t *testing.T) {
	lines := []ruleLine{{Type: "DOMAIN", Value: "a.com", Target: "REJECT"}}
	res := Test(lines, nil, "a.com")
	if res.Action != config.ActionReject {
		t.Fatalf("want reject, got %q", res.Action)
	}
}

func TestValidRuleType(t *testing.T) {
	for _, typ := range []string{"DOMAIN", "domain-suffix", "IP-CIDR", "GEOIP", "PROCESS-NAME"} {
		if !ValidRuleType(typ) {
			t.Fatalf("%q should be valid", typ)
		}
	}
	if ValidRuleType("NOPE") {
		t.Fatal("NOPE should not be valid")
	}
}

func TestCatalogAssetsExist(t *testing.T) {
	// Every service the catalog names must have a file in the manifest, or the
	// compiler would fail at run time on a config the UI let the user build.
	manifest := readManifest(t)
	for _, svc := range Catalog() {
		for _, asset := range svc.Assets {
			if !manifest[asset.File] {
				t.Fatalf("service %q names asset %q, which is not in resources/manifest.json",
					svc.ID, asset.File)
			}
		}
	}
}
