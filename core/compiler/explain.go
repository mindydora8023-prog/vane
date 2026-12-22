package compiler

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"strings"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/srs"
	R "github.com/sagernet/sing-box/route/rule"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/vane-proxy/vane/core/config"
)

var (
	explainTailscaleV4 = netip.MustParsePrefix("100.64.0.0/10")
	explainTailscaleV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// ExplainQuery specifies a simulated connection's domain, destination IP, and/or
// desktop process / Android package name.
type ExplainQuery struct {
	Domain string `json:"domain,omitempty"`
	IP     string `json:"ip,omitempty"`
	App    string `json:"app,omitempty"`
}

// ExplainResult details which rule matched a simulated query and how its
// configured target resolved (including fallback degradation and group selection).
type ExplainResult struct {
	Mode             string   `json:"mode"`
	Source           string   `json:"source"`                 // e.g. "tailnet", "private", "mode:global", "mode:direct", "route#1", "cn-default", "final"
	RouteIndex       int      `json:"routeIndex"`             // 0-based index in vane.yaml routes, or -1 for built-in rules
	MatchedRule      string   `json:"matchedRule,omitempty"`  // human-readable match summary
	Action           string   `json:"action"`                 // "route" | "reject"
	ConfiguredTarget string   `json:"configuredTarget"`       // user-configured target before degradation
	EffectiveTarget  string   `json:"effectiveTarget"`        // actual sing-box outbound tag or "block"
	Degraded         bool     `json:"degraded,omitempty"`     // true if ConfiguredTarget fell back due to empty group/pool (may now be a reject fallback)
	SelectedNode     string   `json:"selectedNode,omitempty"` // resolved leaf node tag (or "direct" / "block" / "ep-tailnet")
	Chain            []string `json:"chain,omitempty"`        // full outbound resolution chain (e.g. ["proxy", "auto", "main:HK-01"])
}

// Explain simulates Vane's compiled routing pipeline in pure Go against plan
// (including binary .srs rule sets loaded on demand from plan.RuleSets).
func Explain(plan *CompilePlan, query ExplainQuery) ExplainResult {
	return ExplainWithSelections(plan, query, nil)
}

// ExplainWithSelections runs Explain with live runtime group selections overlaid
// on top of plan.Groups (for example, live Selector/URLTest active nodes from engine).
func ExplainWithSelections(plan *CompilePlan, query ExplainQuery, liveSelections map[string]string) ExplainResult {
	if plan == nil {
		return ExplainResult{
			Mode:             config.ModeDirect,
			Source:           "final",
			RouteIndex:       -1,
			Action:           "route",
			ConfiguredTarget: "direct",
			EffectiveTarget:  "direct",
			SelectedNode:     "direct",
			Chain:            []string{"direct"},
		}
	}

	domain := strings.ToLower(strings.Trim(strings.TrimSpace(query.Domain), "."))
	var (
		ip      netip.Addr
		hasIP   bool
		rawAddr = strings.TrimSpace(query.IP)
	)
	if rawAddr != "" {
		if parsed, err := netip.ParseAddr(rawAddr); err == nil {
			ip = parsed.Unmap()
			hasIP = true
		}
	}
	// If Domain was passed as an IP literal and IP was empty, treat it as IP.
	if !hasIP && domain != "" {
		if parsed, err := netip.ParseAddr(domain); err == nil {
			ip = parsed.Unmap()
			hasIP = true
			domain = ""
		}
	}

	appRaw := strings.TrimSpace(query.App)
	inboundCtx := buildExplainInboundContext(plan.Platform, domain, ip, hasIP, appRaw)
	srsMap := plan.loadSRSRules()

	resolveResult := func(source string, routeIdx int, matchedDesc string, action string, configured string, effective string, degraded bool) ExplainResult {
		if action == "reject" {
			return ExplainResult{
				Mode:             plan.Mode,
				Source:           source,
				RouteIndex:       routeIdx,
				MatchedRule:      matchedDesc,
				Action:           "reject",
				ConfiguredTarget: configured,
				EffectiveTarget:  "block",
				Degraded:         degraded,
				SelectedNode:     "block",
				Chain:            []string{"block"},
			}
		}
		chain, leaf := plan.resolveOutboundChain(effective, liveSelections)
		return ExplainResult{
			Mode:             plan.Mode,
			Source:           source,
			RouteIndex:       routeIdx,
			MatchedRule:      matchedDesc,
			Action:           "route",
			ConfiguredTarget: configured,
			EffectiveTarget:  effective,
			Degraded:         degraded,
			SelectedNode:     leaf,
			Chain:            chain,
		}
	}

	// 1. Tailnet priority (Windows host Tailscale -> direct; Android endpoint -> ep-tailnet).
	if plan.TailscaleMode != "" {
		if matchesTailnet(domain, ip, hasIP, plan.magicDNSSuffix) {
			target := "direct"
			if plan.TailscaleMode == "android-endpoint" {
				target = TailscaleEndpointTag
			}
			return resolveResult("tailnet", -1, "tailscale (.ts.net / 100.64.0.0/10)", "route", target, target, false)
		}
	}

	// 2. Legacy configs get the implicit private-network bypass. Explicit
	// configs evaluate only their declared routes for this classification.
	if !plan.ExplicitRouting && ((hasIP && isPrivateOrLoopbackAddr(ip)) || matchesAnySRS(plan.privateRuleSets, srsMap, &inboundCtx)) {
		return resolveResult("private", -1, "private/loopback", "route", "direct", "direct", false)
	}

	// 3. Mode check.
	switch plan.Mode {
	case config.ModeDirect:
		return resolveResult("mode:direct", -1, "mode=direct", "route", "direct", "direct", false)

	case config.ModeGlobal:
		if plan.ProxyFailClosed && plan.MainOutbound != "proxy" {
			return resolveResult("mode:global", -1, "mode=global", "reject", "proxy", "block", true)
		}
		degraded := plan.MainOutbound != "proxy"
		return resolveResult("mode:global", -1, "mode=global", "route", "proxy", plan.MainOutbound, degraded)
	}

	// 4. Rule mode: evaluate compiled user routes in order (respecting per-route exclude exemptions).
	for _, cr := range plan.compiledRoutes {
		if !cr.excludeCond.isEmpty() {
			if exMatched, _ := matchCompiledCondition(cr.excludeCond, plan.Platform, domain, ip, hasIP, appRaw, srsMap, &inboundCtx); exMatched {
				continue
			}
		}
		if matched, desc := matchCompiledCondition(cr.cond, plan.Platform, domain, ip, hasIP, appRaw, srsMap, &inboundCtx); matched {
			source := fmt.Sprintf("route#%d", cr.view.Index+1)
			ruleIndex := cr.view.Index
			if cr.flatIndexes != nil {
				if gi, ok := cr.flatIndexes[desc]; ok {
					source = fmt.Sprintf("rule#%d", gi+1)
					ruleIndex = gi
				}
			}
			return resolveResult(
				source,
				ruleIndex,
				desc,
				cr.view.Action,
				cr.view.ConfiguredTarget,
				cr.view.EffectiveTarget,
				cr.view.Degraded,
			)
		}
	}

	// 4b. Keep China-ROM GMS Google Play delivery domains (.googleapis.cn / .gstatic.cn)
	// aligned with proxy before built-in geosite-cn direct fallback unless overridden above.
	if !plan.ExplicitRouting && matchesGooglePlayCNDomain(domain) {
		if plan.MainOutbound == "proxy" {
			return resolveResult("google-play-cn", -1, "suffix:googleapis.cn/gstatic.cn", "route", "proxy", plan.MainOutbound, false)
		}
		if plan.ProxyFailClosed {
			return resolveResult("google-play-cn", -1, "suffix:googleapis.cn/gstatic.cn", "reject", "proxy", "block", true)
		}
	}

	// 5. Built-in CN direct fallback.
	if !plan.ExplicitRouting && matchesAnySRS(plan.cnRuleSets, srsMap, &inboundCtx) {
		return resolveResult("cn-default", -1, "ruleset:cn", "route", "direct", "direct", false)
	}

	// 6. Final fallback.
	if plan.ProxyFailClosed && plan.MainOutbound != "proxy" {
		return resolveResult("final", -1, "final", "reject", "proxy", "block", true)
	}
	degraded := plan.MainOutbound != "proxy"
	return resolveResult("final", -1, "final", "route", "proxy", plan.MainOutbound, degraded)
}

func (p *CompilePlan) resolveOutboundChain(startTag string, liveSelections map[string]string) ([]string, string) {
	if startTag == "" || strings.EqualFold(startTag, "direct") {
		return []string{"direct"}, "direct"
	}
	if startTag == TailscaleEndpointTag {
		return []string{TailscaleEndpointTag}, TailscaleEndpointTag
	}

	var chain []string
	seen := make(map[string]struct{})
	cur := startTag

	for step := 0; step < 16; step++ {
		lower := strings.ToLower(cur)
		if _, loop := seen[lower]; loop {
			break
		}
		seen[lower] = struct{}{}
		chain = append(chain, cur)

		gv, isGroup := p.groupMap[lower]
		if !isGroup {
			break
		}
		if gv.Type == "detour" {
			if gv.Via != "" {
				// Record underlying target node + via hop for detour clarity.
				if gv.Node != "" {
					chain = append(chain, fmt.Sprintf("%s(via:%s)", gv.Node, gv.Via))
					return chain, gv.Node
				}
			}
			break
		}

		var next string
		if liveSelections != nil {
			if live, ok := liveSelections[gv.ID]; ok && live != "" {
				next = live
			}
		}
		if next == "" {
			next = gv.Selected
		}
		if next == "" && len(gv.Members) > 0 {
			next = gv.Members[0]
		}
		if next == "" {
			break
		}
		cur = next
	}

	leaf := startTag
	if len(chain) > 0 {
		leaf = chain[len(chain)-1]
	}
	return chain, leaf
}

func (p *CompilePlan) loadSRSRules() map[string][]adapter.HeadlessRule {
	p.srsCacheOnce.Do(func() {
		loaded := make(map[string][]adapter.HeadlessRule, len(p.RuleSets))
		ctx := context.Background()
		for _, rs := range p.RuleSets {
			f, err := os.Open(rs.Path)
			if err != nil {
				continue
			}
			compat, rerr := srs.Read(f, false)
			_ = f.Close()
			if rerr != nil {
				continue
			}
			plain, uerr := compat.Upgrade()
			if uerr != nil {
				continue
			}
			var rules []adapter.HeadlessRule
			for _, hrOpt := range plain.Rules {
				if hr, herr := R.NewHeadlessRule(ctx, hrOpt); herr == nil {
					rules = append(rules, hr)
				}
			}
			if len(rules) > 0 {
				loaded[rs.Tag] = rules
			}
		}
		p.srsLoadedRuleSets = loaded
	})
	return p.srsLoadedRuleSets
}

func buildExplainInboundContext(platform, domain string, ip netip.Addr, hasIP bool, appRaw string) adapter.InboundContext {
	var meta adapter.InboundContext
	meta.Domain = domain
	if hasIP {
		meta.Destination = M.SocksaddrFrom(ip, 443)
		meta.DestinationAddresses = []netip.Addr{ip}
	} else if domain != "" {
		meta.Destination = M.ParseSocksaddrHostPort(domain, 443)
	}
	if appRaw != "" {
		field, norm, ok := ClassifyAppForPlatform(appRaw, platform)
		if ok {
			if field == "package_name" {
				meta.ProcessInfo = &adapter.ConnectionOwner{AndroidPackageNames: []string{norm}}
			} else {
				meta.ProcessInfo = &adapter.ConnectionOwner{ProcessPath: norm}
			}
		}
	}
	return meta
}

func matchCompiledCondition(
	cond compiledCondition,
	platform string,
	domain string,
	ip netip.Addr,
	hasIP bool,
	appRaw string,
	srsMap map[string][]adapter.HeadlessRule,
	inboundCtx *adapter.InboundContext,
) (bool, string) {
	if domain != "" {
		for _, d := range cond.Domains {
			if domain == d {
				return true, "domain:" + d
			}
		}
		for _, s := range cond.Suffixes {
			if domain == s || strings.HasSuffix(domain, "."+s) {
				return true, "suffix:" + s
			}
		}
		for _, kw := range cond.Keywords {
			if strings.Contains(domain, kw) {
				return true, "keyword:" + kw
			}
		}
		for _, expr := range cond.Regexes {
			if matched, err := regexp.MatchString(expr, domain); err == nil && matched {
				return true, "regex:" + expr
			}
		}
	}
	if hasIP {
		for _, c := range cond.CIDRs {
			if pfx, err := netip.ParsePrefix(c); err == nil && pfx.Contains(ip) {
				return true, "cidr:" + c
			}
		}
	}
	if appRaw != "" {
		field, norm, ok := ClassifyAppForPlatform(appRaw, platform)
		if ok {
			if field == "process_name" {
				for _, pn := range cond.ProcessNames {
					if strings.EqualFold(pn, norm) {
						return true, "app:" + pn
					}
				}
			} else if field == "package_name" {
				for _, pkg := range cond.PackageNames {
					if strings.EqualFold(pkg, norm) {
						return true, "app:" + pkg
					}
				}
			}
		}
	}
	for _, rsTag := range cond.RuleSets {
		if matchesSingleSRS(rsTag, srsMap, inboundCtx) {
			return true, "ruleset:" + rsTag
		}
	}
	return false, ""
}

func matchesAnySRS(tags []string, srsMap map[string][]adapter.HeadlessRule, meta *adapter.InboundContext) bool {
	for _, tag := range tags {
		if matchesSingleSRS(tag, srsMap, meta) {
			return true
		}
	}
	return false
}

func matchesSingleSRS(tag string, srsMap map[string][]adapter.HeadlessRule, meta *adapter.InboundContext) bool {
	if len(srsMap) == 0 || meta == nil {
		return false
	}
	rules := srsMap[tag]
	for _, r := range rules {
		meta.ResetRuleCache()
		if r.Match(meta) {
			return true
		}
	}
	return false
}

func matchesTailnet(domain string, ip netip.Addr, hasIP bool, magicSuffix string) bool {
	if domain != "" {
		if domain == "ts.net" || strings.HasSuffix(domain, ".ts.net") {
			return true
		}
		if magicSuffix != "" && (domain == magicSuffix || strings.HasSuffix(domain, "."+magicSuffix)) {
			return true
		}
	}
	if hasIP {
		if (ip.Is4() && explainTailscaleV4.Contains(ip)) || (ip.Is6() && explainTailscaleV6.Contains(ip)) {
			return true
		}
	}
	return false
}

func isPrivateOrLoopbackAddr(ip netip.Addr) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func matchesGooglePlayCNDomain(domain string) bool {
	if domain == "" {
		return false
	}
	for _, suffix := range googlePlayCNDomainSuffixes {
		if domain == suffix || strings.HasSuffix(domain, "."+suffix) {
			return true
		}
	}
	return false
}
