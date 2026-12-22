package compiler

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/srs"
	"github.com/sagernet/sing-box/option"
	R "github.com/sagernet/sing-box/route/rule"
	"github.com/vane-proxy/vane/core/config"
)

// RulesetSourceSummary summarizes one logical or binary rule-set source inside a route.
type RulesetSourceSummary struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// BuiltinRuleItem represents a single unpacked human-readable rule token (e.g.
// "suffix:chatgpt.com" or "cidr:160.79.104.0/21") inside a route's rule-sets.
type BuiltinRuleItem struct {
	Token    string `json:"token"`
	Source   string `json:"source"`
	Excluded bool   `json:"excluded,omitempty"`
}

// RouteProbeVerdict reports whether a user-entered domain, IP, CIDR, or app
// package/process currently matches or is exempted from a specific route rule.
type RouteProbeVerdict struct {
	Status         string `json:"status"`                   // "matched" | "excluded" | "unmatched"
	MatchedToken   string `json:"matchedToken,omitempty"`   // rule token that matched or exempted the query
	SuggestedToken string `json:"suggestedToken,omitempty"` // canonical <kind>:<value> token for +add / -exempt
}

// RouteInspectView provides a white-box view of a single route rule, unpacking
// binary .srs files + built-in supplements alongside user-added and exempted tokens.
type RouteInspectView struct {
	Index         int                    `json:"index"`
	Match         []string               `json:"match"`
	BaseRulesets  []string               `json:"baseRulesets,omitempty"`
	AddedRules    []string               `json:"addedRules,omitempty"`
	ExcludedRules []string               `json:"excludedRules,omitempty"`
	BuiltinTotal  int                    `json:"builtinTotal"`
	FilteredTotal int                    `json:"filteredTotal"`
	Sources       []RulesetSourceSummary `json:"sources,omitempty"`
	Query         string                 `json:"query,omitempty"`
	Probe         *RouteProbeVerdict     `json:"probe,omitempty"`
	BuiltinItems  []BuiltinRuleItem      `json:"builtinItems,omitempty"`
}

type cachedSRSUnpack struct {
	tokens []string
	rules  []adapter.HeadlessRule
}

var srsUnpackCache sync.Map // map[string]*cachedSRSUnpack (keyed by absPath)

func loadAndUnpackSRS(absPath string) *cachedSRSUnpack {
	if absPath == "" {
		return &cachedSRSUnpack{}
	}
	if cached, ok := srsUnpackCache.Load(absPath); ok {
		return cached.(*cachedSRSUnpack)
	}
	f, err := os.Open(absPath)
	if err != nil {
		return &cachedSRSUnpack{}
	}
	compat, rerr := srs.Read(f, false)
	_ = f.Close()
	if rerr != nil {
		return &cachedSRSUnpack{}
	}

	seen := make(map[string]struct{})
	var tokens []string
	addTok := func(tok string) {
		if _, dup := seen[tok]; !dup {
			seen[tok] = struct{}{}
			tokens = append(tokens, tok)
		}
	}
	for _, hrOpt := range compat.Options.Rules {
		extractHeadlessRuleTokens(hrOpt, addTok)
	}

	var headless []adapter.HeadlessRule
	if plain, uerr := compat.Upgrade(); uerr == nil {
		ctx := context.Background()
		for _, hrOpt := range plain.Rules {
			if hr, herr := R.NewHeadlessRule(ctx, hrOpt); herr == nil {
				headless = append(headless, hr)
			}
		}
	}

	entry := &cachedSRSUnpack{
		tokens: tokens,
		rules:  headless,
	}
	srsUnpackCache.Store(absPath, entry)
	return entry
}

func extractHeadlessRuleTokens(hr option.HeadlessRule, emit func(string)) {
	if len(hr.LogicalOptions.Rules) > 0 {
		for _, sub := range hr.LogicalOptions.Rules {
			extractHeadlessRuleTokens(sub, emit)
		}
		return
	}
	d := hr.DefaultOptions
	if d.Invert {
		return
	}
	if d.DomainMatcher != nil {
		domains, prefixes := d.DomainMatcher.Dump()
		for _, s := range prefixes {
			clean := strings.Trim(strings.TrimSpace(s), ".")
			if clean != "" {
				emit("suffix:" + clean)
			}
		}
		for _, dom := range domains {
			clean := strings.Trim(strings.TrimSpace(dom), ".")
			if clean != "" {
				emit("domain:" + clean)
			}
		}
	}
	for _, s := range d.DomainSuffix {
		clean := strings.Trim(strings.TrimPrefix(strings.TrimSpace(s), "+."), ".")
		if clean != "" {
			emit("suffix:" + clean)
		}
	}
	for _, dom := range d.Domain {
		clean := strings.Trim(strings.TrimSpace(dom), ".")
		if clean != "" {
			emit("domain:" + clean)
		}
	}
	for _, kw := range d.DomainKeyword {
		clean := strings.TrimSpace(kw)
		if clean != "" {
			emit("keyword:" + clean)
		}
	}
	for _, expr := range d.DomainRegex {
		clean := strings.TrimSpace(expr)
		if clean != "" {
			emit("regex:" + clean)
		}
	}
	if d.IPSet != nil {
		for _, pfx := range d.IPSet.Prefixes() {
			emit("cidr:" + pfx.String())
		}
	}
	for _, cidr := range d.IPCIDR {
		clean := strings.TrimSpace(cidr)
		if clean != "" {
			emit("cidr:" + clean)
		}
	}
}

func friendlySourceLabel(tagOrName string) string {
	key := strings.ToLower(strings.TrimSpace(tagOrName))
	key = strings.TrimPrefix(key, "geosite-")
	key = strings.TrimPrefix(key, "geoip-")
	switch key {
	case "ads", "category-ads-all":
		return "广告与追踪库"
	case "ads-supplement":
		return "国内联盟与 PCDN"
	case "ai", "category-ai-!cn":
		return "全球 AI 聚合"
	case "ai-supplement":
		return "补充域名与网段"
	case "openai", "openai-supplement":
		return "OpenAI"
	case "anthropic", "anthropic-supplement":
		return "Anthropic"
	case "gemini", "google-gemini":
		return "Google Gemini"
	case "steam-cn", "steam-cn-supplement":
		return "Steam 下载 CDN"
	case "steam":
		return "Steam"
	case "telegram":
		return "Telegram"
	case "youtube":
		return "YouTube"
	case "google":
		return "Google"
	case "github":
		return "GitHub"
	case "netflix":
		return "Netflix"
	case "disney":
		return "Disney+"
	case "spotify":
		return "Spotify"
	case "apple":
		return "Apple"
	case "microsoft":
		return "Microsoft"
	case "cn":
		return "中国大陆"
	case "private":
		return "局域网"
	default:
		return tagOrName
	}
}

// InferSuggestedMatchToken converts a user search/input string (such as
// "new-ai.com", "api.foo.com", "160.79.104.10", "160.79.104.0/21",
// "com.openai.chatgpt", or "suffix:foo.com") into a valid "<kind>:<value>" token.
func InferSuggestedMatchToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if kind, val, err := config.ParseMatchToken(trimmed); err == nil {
		return kind + ":" + val
	}
	// Strip URL scheme/path if user pasted https://example.com/foo
	cleaned := trimmed
	if idx := strings.Index(cleaned, "://"); idx >= 0 {
		cleaned = cleaned[idx+3:]
	}
	if idx := strings.IndexAny(cleaned, "/?#"); idx >= 0 {
		// Preserve CIDR slash if cleaned is an IP prefix!
		if _, err := netip.ParsePrefix(cleaned); err != nil {
			cleaned = cleaned[:idx]
		}
	}
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return ""
	}
	if pfx, err := netip.ParsePrefix(cleaned); err == nil {
		return "cidr:" + pfx.Masked().String()
	}
	if addr, err := netip.ParseAddr(cleaned); err == nil {
		ua := addr.Unmap()
		if ua.Is4() {
			return "cidr:" + ua.String() + "/32"
		}
		return "cidr:" + ua.String() + "/128"
	}
	lower := strings.ToLower(cleaned)
	if strings.HasSuffix(lower, ".exe") {
		return "app:" + cleaned
	}
	if strings.HasPrefix(lower, "+.") || strings.HasPrefix(lower, ".") {
		dom := strings.Trim(strings.TrimPrefix(lower, "+."), ".")
		if dom != "" {
			return "suffix:" + dom
		}
	}
	// Recognize reverse-DNS Android package names (e.g. com.openai.chatgpt) when >=2 dots
	parts := strings.Split(lower, ".")
	if len(parts) >= 3 && !strings.ContainsAny(lower, " /:\\") {
		switch parts[0] {
		case "com", "org", "net", "io", "dev", "cn", "tv", "me", "app":
			// Only treat as Android package if the last label is NOT a common web TLD
			last := parts[len(parts)-1]
			switch last {
			case "com", "net", "org", "io", "ai", "dev", "cn", "gg", "co", "app", "goog", "google", "cloud", "tv", "me", "sh", "us", "uk", "jp", "hk", "tw", "de":
				// e.g. dev.google.com or app.claude.ai -> domain!
			default:
				return "app:" + lower
			}
		}
	}
	dom := strings.Trim(lower, ".")
	if dom == "" || strings.ContainsAny(dom, " \t") {
		return ""
	}
	// Root 2-label domains (e.g. grok.com, v0.dev) default to suffix so www/api subdomains are covered;
	// specific 3+-label subdomains (e.g. openai-api.arkoselabs.com) default to exact domain.
	if strings.Count(dom, ".") == 1 {
		return "suffix:" + dom
	}
	if strings.Count(dom, ".") >= 2 {
		return "domain:" + dom
	}
	return "keyword:" + dom
}

// InspectRoute unpacks a compiled route's built-in .srs rule-sets, built-in
// supplements, user-added tokens, and user-excluded tokens, supporting instant
// substring filtering and live domain/IP/app probe verdicts.
func InspectRoute(plan *CompilePlan, routeIndex int, query string, limit int) (RouteInspectView, error) {
	if plan == nil {
		return RouteInspectView{}, fmt.Errorf("compiler: plan is nil")
	}
	if routeIndex < 0 || routeIndex >= len(plan.Routes) {
		return RouteInspectView{}, fmt.Errorf("%w: route index %d", config.ErrNotFound, routeIndex)
	}
	if limit <= 0 {
		limit = 80
	} else if limit > 300 {
		limit = 300
	}

	rv := plan.Routes[routeIndex]
	out := RouteInspectView{
		Index:         rv.Index,
		Match:         append([]string(nil), rv.Match...),
		ExcludedRules: append([]string(nil), rv.Exclude...),
		Query:         strings.TrimSpace(query),
	}

	rsByTag := make(map[string]string, len(plan.RuleSets))
	for _, rs := range plan.RuleSets {
		rsByTag[rs.Tag] = rs.Path
	}

	var warnings []string
	excludeCond, _ := compileMatchList(rv.Exclude, plan.Platform, newRulesetRegistry("", &warnings), &warnings, routeIndex)

	isTokenExcluded := func(tok string) bool {
		for _, ex := range rv.Exclude {
			if strings.EqualFold(ex, tok) {
				return true
			}
		}
		kind, val, err := config.ParseMatchToken(tok)
		if err != nil {
			return false
		}
		switch kind {
		case config.MatchDomain, config.MatchSuffix:
			d := strings.ToLower(strings.Trim(strings.TrimPrefix(val, "+."), "."))
			ctx := buildExplainInboundContext(plan.Platform, d, netip.Addr{}, false, "")
			matched, _ := matchCompiledCondition(excludeCond, plan.Platform, d, netip.Addr{}, false, "", nil, &ctx)
			return matched
		case config.MatchCIDR:
			if pfx, perr := netip.ParsePrefix(val); perr == nil {
				ip := pfx.Addr().Unmap()
				ctx := buildExplainInboundContext(plan.Platform, "", ip, true, "")
				matched, _ := matchCompiledCondition(excludeCond, plan.Platform, "", ip, true, "", nil, &ctx)
				return matched
			}
		}
		return false
	}

	// Partition rv.Match into base ruleset:* tokens and user-added custom tokens.
	var allBuiltin []BuiltinRuleItem
	seenBuiltin := make(map[string]struct{})
	sourceCounts := make(map[string]int)
	var sourceOrder []string

	recordBuiltin := func(tok, srcLabel string) {
		if _, dup := seenBuiltin[tok]; dup {
			return
		}
		seenBuiltin[tok] = struct{}{}
		if _, ok := sourceCounts[srcLabel]; !ok {
			sourceOrder = append(sourceOrder, srcLabel)
		}
		sourceCounts[srcLabel]++
		allBuiltin = append(allBuiltin, BuiltinRuleItem{
			Token:  tok,
			Source: srcLabel,
		})
	}

	// Put inline supplements FIRST in preview order so high-signal curated domains/CIDRs
	// appear prominently at the top when browsing without a query, followed by .srs entries.
	for _, rawTok := range rv.Match {
		kind, val, err := config.ParseMatchToken(rawTok)
		if err != nil {
			continue
		}
		if kind != config.MatchRuleset {
			out.AddedRules = append(out.AddedRules, kind+":"+val)
			continue
		}
		out.BaseRulesets = append(out.BaseRulesets, "ruleset:"+strings.ToLower(val))

		key := strings.ToLower(strings.TrimSpace(val))
		if sup, hasSup := builtinRulesetSupplements[key]; hasSup {
			supLabel := friendlySourceLabel(key + "-supplement")
			for _, s := range sup.Suffixes {
				recordBuiltin("suffix:"+s, supLabel)
			}
			for _, d := range sup.Domains {
				recordBuiltin("domain:"+d, supLabel)
			}
			for _, c := range sup.CIDRs {
				recordBuiltin("cidr:"+c, supLabel)
			}
		}

		files, ferr := LookupRulesetFiles(key)
		if ferr != nil {
			continue
		}
		for _, fileName := range files {
			tag := strings.TrimSuffix(fileName, ".srs")
			srcLabel := friendlySourceLabel(tag)
			unpacked := loadAndUnpackSRS(rsByTag[tag])
			for _, tok := range unpacked.tokens {
				recordBuiltin(tok, srcLabel)
			}
		}
	}

	out.BuiltinTotal = len(allBuiltin)
	for _, src := range sourceOrder {
		out.Sources = append(out.Sources, RulesetSourceSummary{
			Name:  src,
			Count: sourceCounts[src],
		})
	}

	qLower := strings.ToLower(out.Query)
	qNeedle := qLower
	if _, after, hasColon := strings.Cut(qLower, ":"); hasColon && after != "" {
		qNeedle = strings.TrimSpace(after)
	}

	var matchedItems []BuiltinRuleItem
	for _, item := range allBuiltin {
		if qNeedle == "" || strings.Contains(strings.ToLower(item.Token), qNeedle) {
			out.FilteredTotal++
			if len(matchedItems) < limit {
				item.Excluded = isTokenExcluded(item.Token)
				matchedItems = append(matchedItems, item)
			}
		}
	}
	out.BuiltinItems = matchedItems

	// Evaluate live probe verdict when query is non-empty!
	if out.Query != "" {
		out.Probe = evaluateRouteProbe(plan, routeIndex, out.Query)
	}

	return out, nil
}

func evaluateRouteProbe(plan *CompilePlan, routeIndex int, rawQuery string) *RouteProbeVerdict {
	suggested := InferSuggestedMatchToken(rawQuery)
	verdict := &RouteProbeVerdict{
		Status:         "unmatched",
		SuggestedToken: suggested,
	}

	// Find compiledUserRoute for routeIndex (if not skipped/disabled)
	var targetCR *compiledUserRoute
	for i := range plan.compiledRoutes {
		if plan.compiledRoutes[i].view.Index == routeIndex {
			targetCR = &plan.compiledRoutes[i]
			break
		}
	}
	if targetCR == nil {
		return verdict
	}

	// Parse query into domain / IP / app for real condition matching
	var (
		domain string
		ip     netip.Addr
		hasIP  bool
		appRaw string
	)
	if kind, val, err := config.ParseMatchToken(rawQuery); err == nil {
		switch kind {
		case config.MatchDomain, config.MatchSuffix, config.MatchKeyword:
			domain = strings.ToLower(strings.Trim(strings.TrimPrefix(val, "+."), "."))
		case config.MatchCIDR:
			if pfx, perr := netip.ParsePrefix(val); perr == nil {
				ip = pfx.Addr().Unmap()
				hasIP = true
			} else if a, aerr := netip.ParseAddr(val); aerr == nil {
				ip = a.Unmap()
				hasIP = true
			}
		case config.MatchApp:
			appRaw = val
		}
	} else if suggested != "" {
		sk, sv, _ := config.ParseMatchToken(suggested)
		switch sk {
		case config.MatchDomain, config.MatchSuffix, config.MatchKeyword:
			domain = strings.ToLower(strings.Trim(sv, "."))
		case config.MatchCIDR:
			if pfx, perr := netip.ParsePrefix(sv); perr == nil {
				ip = pfx.Addr().Unmap()
				hasIP = true
			}
		case config.MatchApp:
			appRaw = sv
		}
	}

	if domain == "" && !hasIP && appRaw == "" {
		return verdict
	}

	srsMap := plan.loadSRSRules()
	inboundCtx := buildExplainInboundContext(plan.Platform, domain, ip, hasIP, appRaw)

	if !targetCR.excludeCond.isEmpty() {
		if exMatched, exDesc := matchCompiledCondition(
			targetCR.excludeCond,
			plan.Platform,
			domain,
			ip,
			hasIP,
			appRaw,
			srsMap,
			&inboundCtx,
		); exMatched {
			verdict.Status = "excluded"
			verdict.MatchedToken = exDesc
			return verdict
		}
	}

	if matched, matchDesc := matchCompiledCondition(
		targetCR.cond,
		plan.Platform,
		domain,
		ip,
		hasIP,
		appRaw,
		srsMap,
		&inboundCtx,
	); matched {
		verdict.Status = "matched"
		// If matched via a binary .srs tag, find the exact narrowest token inside that .srs for transparency!
		if after, isRS := strings.CutPrefix(matchDesc, "ruleset:"); isRS {
			for _, rs := range plan.RuleSets {
				if rs.Tag == after {
					if exact := findMatchingUnpackedToken(loadAndUnpackSRS(rs.Path).tokens, domain, ip, hasIP); exact != "" {
						matchDesc = exact + " (" + friendlySourceLabel(after) + ")"
					} else {
						matchDesc = friendlySourceLabel(after)
					}
					break
				}
			}
		}
		verdict.MatchedToken = matchDesc
		// When matched by a broad suffix (e.g. suffix:arkoselabs.com) and user typed a specific
		// subdomain (e.g. client-api.arkoselabs.com), SuggestedToken is domain:client-api.arkoselabs.com
		// so 1-tap "豁免" exempts only what the user searched rather than nuking the whole ruleset!
		return verdict
	}

	return verdict
}

func findMatchingUnpackedToken(tokens []string, domain string, ip netip.Addr, hasIP bool) string {
	var bestSuffix string
	for _, tok := range tokens {
		kind, val, err := config.ParseMatchToken(tok)
		if err != nil {
			continue
		}
		switch kind {
		case config.MatchDomain:
			if domain != "" && domain == val {
				return tok
			}
		case config.MatchSuffix:
			if domain != "" && (domain == val || strings.HasSuffix(domain, "."+val)) {
				if len(val) > len(bestSuffix) {
					bestSuffix = val
				}
			}
		case config.MatchKeyword:
			if domain != "" && strings.Contains(domain, val) && bestSuffix == "" {
				bestSuffix = tok
			}
		case config.MatchCIDR:
			if hasIP {
				if pfx, perr := netip.ParsePrefix(val); perr == nil && pfx.Contains(ip) {
					return tok
				}
			}
		}
	}
	if bestSuffix != "" {
		if strings.HasPrefix(bestSuffix, "keyword:") {
			return bestSuffix
		}
		return "suffix:" + bestSuffix
	}
	return ""
}
