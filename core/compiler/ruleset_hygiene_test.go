package compiler

import (
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
)

// repoRulesetTokens unpacks a bundled .srs the same way InspectRoute and the
// compiler see it. These tests guard the small, hand-maintained supplements:
// unlike the pinned upstream assets, they are ours to keep free of dead entries.
func repoRulesetTokens(t *testing.T, fileName string) []string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "resources", "rules", fileName))
	if err != nil {
		t.Fatalf("resolve %s: %v", fileName, err)
	}
	unpacked := loadAndUnpackSRS(abs)
	if len(unpacked.tokens) == 0 {
		t.Fatalf("%s unpacked to zero tokens (missing asset?)", fileName)
	}
	return unpacked.tokens
}

type tokenCoverage struct {
	domains  map[string]struct{}
	suffixes map[string]struct{}
	keywords map[string]struct{}
	prefixes []netip.Prefix
}

func newTokenCoverage(tokens []string) *tokenCoverage {
	c := &tokenCoverage{
		domains:  make(map[string]struct{}),
		suffixes: make(map[string]struct{}),
		keywords: make(map[string]struct{}),
	}
	for _, tok := range tokens {
		kind, val, ok := strings.Cut(tok, ":")
		if !ok {
			continue
		}
		switch kind {
		case "domain":
			c.domains[val] = struct{}{}
		case "suffix":
			c.suffixes[val] = struct{}{}
		case "keyword":
			c.keywords[val] = struct{}{}
		case "cidr":
			if pfx, err := netip.ParsePrefix(val); err == nil {
				c.prefixes = append(c.prefixes, pfx.Masked())
			}
		}
	}
	return c
}

// coveringRule returns a bundled rule that already matches everything tok
// matches, ignoring tok itself when compareExact is false. An exact token match
// is reported as "duplicate:<token>" rather than as broader coverage.
func (c *tokenCoverage) coveringRule(tok string) string {
	kind, val, ok := strings.Cut(tok, ":")
	if !ok {
		return ""
	}
	val = strings.ToLower(val)
	switch kind {
	case "domain":
		if _, dup := c.domains[val]; dup {
			return "duplicate:domain:" + val
		}
		labels := strings.Split(val, ".")
		for i := 0; i < len(labels); i++ {
			parent := strings.Join(labels[i:], ".")
			if _, covered := c.suffixes[parent]; covered {
				return "suffix:" + parent
			}
		}
		for kw := range c.keywords {
			if strings.Contains(val, kw) {
				return "keyword:" + kw
			}
		}
	case "suffix":
		if _, dup := c.suffixes[val]; dup {
			return "duplicate:suffix:" + val
		}
		labels := strings.Split(val, ".")
		for i := 1; i < len(labels); i++ {
			parent := strings.Join(labels[i:], ".")
			if _, covered := c.suffixes[parent]; covered {
				return "suffix:" + parent
			}
		}
		for kw := range c.keywords {
			if strings.Contains(val, kw) {
				return "keyword:" + kw
			}
		}
	case "keyword":
		if _, dup := c.keywords[val]; dup {
			return "duplicate:keyword:" + val
		}
		for other := range c.keywords {
			if other != val && strings.Contains(val, other) {
				return "keyword:" + other
			}
		}
	case "cidr":
		pfx, err := netip.ParsePrefix(val)
		if err != nil {
			return ""
		}
		for _, ref := range c.prefixes {
			if ref.Addr().Is4() == pfx.Addr().Is4() && ref.Contains(pfx.Addr()) && ref.Bits() <= pfx.Bits() {
				if ref.Bits() == pfx.Bits() && ref.Addr() == pfx.Addr() {
					return "duplicate:cidr:" + ref.String()
				}
				return "cidr:" + ref.String()
			}
		}
	}
	return ""
}

func assertSupplementAddsCoverage(t *testing.T, label string, supplement rulesetSupplement, bundled []string) {
	t.Helper()
	reference := newTokenCoverage(bundled)
	check := func(tok string) {
		if covering := reference.coveringRule(tok); covering != "" {
			t.Errorf("%s token %s adds no coverage: already covered by bundled %s", label, tok, covering)
		}
	}
	for _, v := range supplement.Suffixes {
		check("suffix:" + strings.ToLower(v))
	}
	for _, v := range supplement.Domains {
		check("domain:" + strings.ToLower(v))
	}
	for _, v := range supplement.CIDRs {
		check("cidr:" + v)
	}
}

func TestAdsSupplementHasNoBundledDuplicatesOrShadowedRules(t *testing.T) {
	bundled := repoRulesetTokens(t, "geosite-category-ads-all.srs")
	assertSupplementAddsCoverage(t, "ads", adsSupplement, bundled)
}

func TestSteamCNSupplementHasNoRulesAlreadyCoveredByCN(t *testing.T) {
	bundled := append(repoRulesetTokens(t, "geosite-cn.srs"), repoRulesetTokens(t, "geoip-cn.srs")...)
	assertSupplementAddsCoverage(t, "steam-cn", steamCNSupplement, bundled)
}
