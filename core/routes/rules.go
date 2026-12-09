package routes

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/vane-proxy/vane/core/config"
)

// ruleType describes one mihomo rule type Vane understands: whether its value
// is a domain, a keyword, an address range or a GeoIP code, and whether it can
// be evaluated locally without a DNS lookup.
type ruleType struct {
	// Kind groups types that match the same sort of thing, for the local
	// address tester and for shadowing.
	Kind string
	// NeedsResolve marks types that only match once a name is resolved.
	NeedsResolve bool
}

var ruleTypes = map[string]ruleType{
	"DOMAIN":            {Kind: "domain"},
	"DOMAIN-SUFFIX":     {Kind: "domain"},
	"DOMAIN-KEYWORD":    {Kind: "keyword"},
	"DOMAIN-REGEX":      {Kind: "domain"},
	"GEOSITE":           {Kind: "domain"},
	"IP-CIDR":           {Kind: "cidr"},
	"IP-CIDR6":          {Kind: "cidr"},
	"IP-SUFFIX":         {Kind: "cidr"},
	"GEOIP":             {Kind: "geoip"},
	"SRC-IP-CIDR":       {Kind: "cidr"},
	"PROCESS-NAME":      {Kind: "process"},
	"PROCESS-PATH":      {Kind: "process"},
	"DST-PORT":          {Kind: "port"},
	"SRC-PORT":          {Kind: "port"},
	"NETWORK":           {Kind: "network"},
	"RULE-SET":          {Kind: "ruleset"},
	"MATCH":             {Kind: "match"},
}

// ValidRuleType reports whether Vane can compile this type.
func ValidRuleType(t string) bool {
	_, ok := ruleTypes[strings.ToUpper(t)]
	return ok
}

// ParseRule reads a rule the way the user typed it. Two forms are accepted:
//
//	DOMAIN-SUFFIX,openai.com       a rule with the target left off
//	openai.com                     a bare domain, read as DOMAIN-SUFFIX
//	DOMAIN-SUFFIX,openai.com,AI    a pasted mihomo line, whose target is dropped
//
// The target is always dropped: where a rule sends traffic is decided by the
// group it lives in, in Vane's model, so honouring a pasted target would create
// a second, invisible place a route is chosen. Refusing to silently reinterpret
// is why the parsed type and value come back separately from the text.
func ParseRule(text string) (ruleTypeName, value string, err error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", fmt.Errorf("rules: empty rule")
	}

	fields := strings.Split(text, ",")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}

	if len(fields) == 1 {
		// A bare domain. A bare IP or CIDR is read as an address rule, which is
		// what someone pasting one means.
		only := fields[0]
		if _, _, cidrErr := net.ParseCIDR(only); cidrErr == nil {
			if strings.Contains(only, ":") {
				return "IP-CIDR6", only, nil
			}
			return "IP-CIDR", only, nil
		}
		if net.ParseIP(only) != nil {
			if strings.Contains(only, ":") {
				return "IP-CIDR6", only + "/128", nil
			}
			return "IP-CIDR", only + "/32", nil
		}
		if looksLikeDomain(only) {
			return "DOMAIN-SUFFIX", strings.TrimPrefix(only, "."), nil
		}
		return "", "", fmt.Errorf("rules: %q is not a rule, a domain or an address", text)
	}

	name := strings.ToUpper(fields[0])
	if !ValidRuleType(name) {
		// Not a type Vane knows. If it looks like a domain it is a bare domain
		// with a comma in it, which is not a thing; refuse rather than guess.
		return "", "", fmt.Errorf("rules: %q is not a rule type Vane can compile", fields[0])
	}
	if name == "MATCH" {
		// MATCH belongs to the group that catches everything, which Vane always
		// writes itself. A user's MATCH would silently swallow the rest.
		return "", "", fmt.Errorf("rules: MATCH cannot be added by hand")
	}
	if len(fields) < 2 || fields[1] == "" {
		return "", "", fmt.Errorf("rules: %q has no value", text)
	}
	return name, fields[1], nil
}

// looksLikeDomain is a cheap check: a label, a dot, and no spaces.
func looksLikeDomain(s string) bool {
	if !strings.Contains(s, ".") || strings.ContainsAny(s, " \t") {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// NewUserRule builds a stored rule from what the user typed.
func NewUserRule(id, text string) (config.UserRule, error) {
	typ, value, err := ParseRule(text)
	if err != nil {
		return config.UserRule{}, err
	}
	rule := config.UserRule{ID: id, Text: strings.TrimSpace(text), Type: typ, Value: value}
	// Address rules only match a name once it is resolved, and resolving costs
	// a lookup on every connection. Off unless the rule is an address rule and
	// the user asked for it, which the caller can set.
	if rt := ruleTypes[typ]; rt.NeedsResolve {
		rule.Resolve = true
	}
	return rule, nil
}

// normalizeRule returns the stored rule with its type and value filled in, for
// rules that arrived from an older config or a hand edit.
func normalizeRule(r config.UserRule) config.UserRule {
	if r.Type != "" && r.Value != "" {
		return r
	}
	typ, value, err := ParseRule(r.Text)
	if err != nil {
		// Unparseable rules are kept but never compiled; Validate marks them.
		return r
	}
	r.Type, r.Value = typ, value
	return r
}

// ruleLine is one compiled rule, before it becomes YAML.
type ruleLine struct {
	// Type is the mihomo rule type.
	Type string
	// Value is the pattern.
	Value string
	// Target is the outbound name the rule sends to.
	Target string
	// NoResolve adds `no-resolve`, so matching a name does not trigger a lookup.
	NoResolve bool
	// Source describes where the rule came from, for the shadowing report and
	// the UI's "this rule came from a rule set" note.
	Source string
}

// String renders the rule as mihomo writes it, which is also what the API shows.
func (r ruleLine) String() string {
	parts := []string{r.Type, r.Value, r.Target}
	if r.NoResolve {
		parts = append(parts, "no-resolve")
	}
	return strings.Join(parts, ",")
}

// addressMatches evaluates one rule against an address, without a network or a
// DNS lookup. It is what "test an address" uses: it can answer for address,
// GeoIP and domain rules whose value is already an address, and honestly says
// it does not know for rules that need a name.
func addressMatches(r ruleLine, host string) (matched bool, decided bool) {
	value := strings.TrimSuffix(strings.TrimPrefix(r.Value, "+"), ".")
	isIPv6 := strings.Contains(host, ":")

	switch r.Type {
	case "IP-CIDR":
		if isIPv6 {
			return false, true
		}
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return false, true
		}
		ip := net.ParseIP(host)
		if ip == nil {
			return false, true
		}
		return network.Contains(ip), true

	case "IP-CIDR6":
		if !isIPv6 {
			return false, true
		}
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return false, true
		}
		ip := net.ParseIP(host)
		if ip == nil {
			return false, true
		}
		return network.Contains(ip), true

	case "IP-SUFFIX":
		// An IP-SUFFIX matches the least-significant N bits (e.g. 0.0.0.1/8 matches *.1).
		ip := net.ParseIP(host)
		if ip == nil {
			return false, true
		}
		return ipSuffixContains(value, ip), true

	case "GEOIP":
		// Country lookups need the metadb, which mihomo owns. Vane says it does
		// not know rather than pretending.
		return false, false

	case "DOMAIN", "DOMAIN-SUFFIX":
		// An address is not a domain, so a domain rule cannot match it.
		if net.ParseIP(host) != nil {
			return false, true
		}
		h := strings.ToLower(strings.TrimSuffix(host, "."))
		v := strings.ToLower(value)
		if r.Type == "DOMAIN" {
			return h == v, true
		}
		return h == v || strings.HasSuffix(h, "."+v), true

	case "DOMAIN-KEYWORD":
		if net.ParseIP(host) != nil {
			return false, true
		}
		return strings.Contains(strings.ToLower(host), strings.ToLower(value)), true

	case "DOMAIN-REGEX":
		if net.ParseIP(host) != nil {
			return false, true
		}
		re, err := regexp.Compile(r.Value)
		if err != nil {
			return false, true
		}
		return re.MatchString(strings.ToLower(strings.TrimSuffix(host, "."))), true
	}
	return false, false
}

// ipSuffixContains checks whether ip matches a mihomo IP-SUFFIX spec ("ip/bits").
func ipSuffixContains(spec string, ip net.IP) bool {
	addrStr, bitsStr, ok := strings.Cut(spec, "/")
	if !ok {
		target := net.ParseIP(spec)
		return target != nil && target.Equal(ip)
	}
	bits, err := strconv.Atoi(bitsStr)
	if err != nil || bits < 0 {
		return false
	}
	target := net.ParseIP(addrStr)
	if target == nil {
		return false
	}
	if t4, i4 := target.To4(), ip.To4(); t4 != nil && i4 != nil {
		if bits > 32 {
			return false
		}
		return suffixBitsEqual(t4, i4, bits)
	}
	if target.To4() == nil && ip.To4() == nil {
		if bits > 128 {
			return false
		}
		return suffixBitsEqual(target.To16(), ip.To16(), bits)
	}
	return false
}

func suffixBitsEqual(a, b []byte, bits int) bool {
	rem := bits
	for i := len(a) - 1; i >= 0 && rem > 0; i-- {
		if rem >= 8 {
			if a[i] != b[i] {
				return false
			}
			rem -= 8
		} else {
			mask := byte((1 << rem) - 1)
			if (a[i] & mask) != (b[i] & mask) {
				return false
			}
			rem = 0
		}
	}
	return true
}

// TestResult is the answer to "where would this address go".
type TestResult struct {
	// Host is what was tested.
	Host string `json:"host"`
	// Matched is the rule that decided it, or "" when nothing did.
	Matched *TestHit `json:"matched,omitempty"`
	// GroupID and GroupName are the route group the match belongs to.
	GroupID   string `json:"groupId,omitempty"`
	GroupName string `json:"groupName,omitempty"`
	// Action is what the group would do with the traffic.
	Action config.Action `json:"action"`
	// Outbound is the compiled target name, for the UI's detail line.
	Outbound string `json:"outbound,omitempty"`
	// Note explains a partial answer, such as a GEOIP rule Vane cannot
	// evaluate on its own.
	Note string `json:"note,omitempty"`
}

// TestHit names the rule that matched.
type TestHit struct {
	// Rule is the rule as mihomo writes it.
	Rule string `json:"rule"`
	// Source says where it came from: "builtin", "user" or a rule set name.
	Source string `json:"source"`
}

// RuleSetMatcher evaluates a RULE-SET provider name locally (used for user rule sets).
type RuleSetMatcher func(providerName, host string) (matched bool, by string, known bool)

// Test walks the compiled rules in order for one host and reports the first
// match. It is the local half of "test an address": GEOIP rules, which need
// mihomo's country database, are reported as undecided instead of guessed.
func Test(lines []ruleLine, groups map[string]config.RouteGroupSpec, target string) TestResult {
	return testWithMatcher(lines, groups, target, nil, nil)
}

func testWithMatcher(lines []ruleLine, groups map[string]config.RouteGroupSpec, target string, matchRS RuleSetMatcher, fallback *config.RouteGroupSpec) TestResult {
	res := TestResult{Host: target}
	var skippedBuiltin []string
	seenBuiltin := map[string]bool{}
	for _, line := range lines {
		if line.Type == "RULE-SET" {
			if matchRS != nil {
				if matched, by, known := matchRS(line.Value, target); known {
					if !matched {
						continue
					}
					hitRule := line.String()
					if by != "" {
						hitRule = fmt.Sprintf("%s (%s)", by, line.Source)
					}
					res.Matched = &TestHit{Rule: hitRule, Source: line.Source}
					fillTestTarget(&res, groups, line.Target)
					return res
				}
			}
			// Built-in binary .mrs rule sets are evaluated inside mihomo; record them so the
			// note stays honest if nothing explicit matches above them.
			if line.Source != "" && !seenBuiltin[line.Source] {
				seenBuiltin[line.Source] = true
				skippedBuiltin = append(skippedBuiltin, line.Source)
			}
			continue
		}
		matched, decided := addressMatches(line, target)
		if !decided {
			if line.Type == "GEOIP" && res.Note == "" {
				res.Note = "GEOIP 规则需要内核的国家库，Vane 自己无法判定；这一条之后的结果仅供参考。"
			}
			continue
		}
		if !matched {
			continue
		}
		res.Matched = &TestHit{Rule: line.String(), Source: line.Source}
		fillTestTarget(&res, groups, line.Target)
		return res
	}
	if fallback != nil {
		res.Matched = &TestHit{Rule: "MATCH," + outboundFor(*fallback), Source: "default"}
		res.GroupID = fallback.ID
		res.GroupName = fallback.Name
		res.Action = fallback.Action
		res.Outbound = outboundFor(*fallback)
		if res.Note == "" && len(skippedBuiltin) > 0 {
			res.Note = "未命中显式规则，按兜底路由组处理（内置二进制 .mrs 服务规则由内核实时判定）。"
		}
	}
	return res
}

func fillTestTarget(res *TestResult, groups map[string]config.RouteGroupSpec, target string) {
	if g, ok := groups[target]; ok {
		res.GroupID = g.ID
		res.GroupName = g.Name
		res.Action = g.Action
	} else {
		// A compiled target that is not a group id is an outbound name:
		// DIRECT, REJECT or a group Vane wrote for a built-in.
		res.Action = actionForTarget(target)
	}
	res.Outbound = target
}

// actionForTarget maps a bare outbound name back to an action.
func actionForTarget(target string) config.Action {
	switch strings.ToUpper(target) {
	case "DIRECT":
		return config.ActionDirect
	case "REJECT", "REJECT-DROP":
		return config.ActionReject
	}
	return config.ActionProxy
}

// FindShadowed reports user rules that can never match, because a rule earlier
// in the same group already catches everything they would.
//
// Only provable cases are reported: a DOMAIN rule hidden by an earlier
// DOMAIN-SUFFIX of a parent domain, or by an identical DOMAIN-SUFFIX; a
// DOMAIN-SUFFIX hidden by a parent suffix; a CIDR contained in an earlier CIDR.
// Reporting a maybe would train the user to ignore the mark.
func FindShadowed(rules []config.UserRule) map[string]string {
	type compiled struct {
		id    string
		typ   string
		value string
	}
	var seen []compiled
	out := map[string]string{}

	for _, raw := range rules {
		if raw.Disabled {
			continue
		}
		r := normalizeRule(raw)
		if r.Type == "" {
			continue
		}
		value := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(r.Value, "+"), "."))

		for _, s := range seen {
			reason := ""
			switch {
			case s.typ == "DOMAIN" && r.Type == "DOMAIN" && s.value == value:
				reason = "与上一条规则完全相同"
			case s.typ == "DOMAIN-SUFFIX" && r.Type == "DOMAIN" &&
				(value == s.value || strings.HasSuffix(value, "."+s.value)):
				reason = fmt.Sprintf("已被上一条 DOMAIN-SUFFIX,%s 覆盖", s.value)
			case s.typ == "DOMAIN-SUFFIX" && r.Type == "DOMAIN-SUFFIX" && value == s.value:
				reason = "与上一条规则完全相同"
			case s.typ == "DOMAIN-SUFFIX" && r.Type == "DOMAIN-SUFFIX" &&
				value != s.value && strings.HasSuffix(value, "."+s.value):
				reason = fmt.Sprintf("已被上一条 DOMAIN-SUFFIX,%s 覆盖", s.value)
			case (s.typ == "IP-CIDR" || s.typ == "IP-CIDR6") &&
				(s.typ == r.Type) && cidrContains(s.value, value):
				reason = fmt.Sprintf("已被上一条 %s,%s 覆盖", s.typ, s.value)
			}
			if reason != "" {
				out[r.ID] = reason
				break
			}
		}
		seen = append(seen, compiled{id: r.ID, typ: r.Type, value: value})
	}
	return out
}

// cidrContains reports whether the outer CIDR provably contains the inner one.
func cidrContains(outer, inner string) bool {
	_, outerNet, err := net.ParseCIDR(outer)
	if err != nil {
		return false
	}
	_, innerNet, err := net.ParseCIDR(inner)
	if err != nil {
		return false
	}
	if outerNet.IP.To4() == nil && innerNet.IP.To4() != nil {
		return false
	}
	if outerNet.IP.To4() != nil && innerNet.IP.To4() == nil {
		return false
	}
	outerOnes, outerBits := outerNet.Mask.Size()
	innerOnes, innerBits := innerNet.Mask.Size()
	if outerBits != innerBits || outerOnes > innerOnes {
		return false
	}
	return outerNet.Contains(innerNet.IP)
}
