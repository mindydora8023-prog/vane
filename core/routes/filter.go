package routes

// Node filtering: which nodes of a route group's provider pool a group may use.
//
// Two things are compiled here and they are deliberately the same code path:
//
//	the compiler, which writes mihomo's group-level `filter` (只选) and
//	`exclude-filter` (排除) so the engine enforces them; and
//
//	the preview, which the UI calls while a user types, so "this rule hits N
//	nodes" is measured the mihomo way rather than guessed.
//
// The default mode is a keyword list: the user types "香港 hk, 日本" and each term
// is escaped and joined into a case-insensitive alternation, so a term is matched
// literally and a '.' in a node name means a dot, not "any character". A regex
// mode is offered for the few people who want it; an invalid regex is a refusal
// here, never a config the engine rejects at load.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/vane-proxy/vane/core/config"
)

// NodeFilter is a compiled include/exclude filter. A nil filter matches every node.
type NodeFilter struct {
	// Include and Exclude are the regex strings written to mihomo.
	Include string
	Exclude string
	inc     *regexp.Regexp
	exc     *regexp.Regexp
}

// BuildNodeFilter compiles a group's filters. regions is the legacy region allow
// list and merges into the include side; include and exclude are the raw text the
// user typed; regexMode treats them as raw expressions rather than keywords.
//
// An invalid regular expression is returned as an error. The compiler turns that
// into a warning and no filter (a config that loads beats a config that is
// rejected), and the preview shows it to the user.
func BuildNodeFilter(regions []string, include, exclude string, regexMode bool) (*NodeFilter, error) {
	incText := buildIncludeRegex(regions, include, regexMode)
	excText := buildExcludeRegex(exclude, regexMode)
	f := &NodeFilter{Include: incText, Exclude: excText}
	if incText != "" {
		re, err := regexp.Compile(incText)
		if err != nil {
			return nil, fmt.Errorf("include filter %q: %w", incText, err)
		}
		f.inc = re
	}
	if excText != "" {
		re, err := regexp.Compile(excText)
		if err != nil {
			return nil, fmt.Errorf("exclude filter %q: %w", excText, err)
		}
		f.exc = re
	}
	return f, nil
}

// Matches reports whether a node name passes both the include and exclude side.
func (f *NodeFilter) Matches(name string) bool {
	if f == nil {
		return true
	}
	if f.inc != nil && !f.inc.MatchString(name) {
		return false
	}
	if f.exc != nil && f.exc.MatchString(name) {
		return false
	}
	return true
}

// IsEmpty reports whether the filter constrains nothing.
func (f *NodeFilter) IsEmpty() bool {
	return f == nil || (f.inc == nil && f.exc == nil)
}

// buildIncludeRegex assembles the positive side: the region aliases plus the
// include keywords, or the raw include expression in regex mode.
func buildIncludeRegex(regions []string, include string, regexMode bool) string {
	include = strings.TrimSpace(include)
	if regexMode && include != "" {
		return include
	}
	var alts []string
	for _, r := range regions {
		for _, alias := range regionAliases(r) {
			alts = append(alts, regexp.QuoteMeta(alias))
		}
	}
	alts = append(alts, keywordAlternation(include)...)
	if len(alts) == 0 {
		return ""
	}
	return "(?i)(" + strings.Join(alts, "|") + ")"
}

// buildExcludeRegex assembles the negative side.
func buildExcludeRegex(exclude string, regexMode bool) string {
	exclude = strings.TrimSpace(exclude)
	if exclude == "" {
		return ""
	}
	if regexMode {
		return exclude
	}
	alts := keywordAlternation(exclude)
	if len(alts) == 0 {
		return ""
	}
	return "(?i)(" + strings.Join(alts, "|") + ")"
}

// keywordAlternation splits a keyword list on spaces and commas (Latin and
// full-width) and escapes each term.
func keywordAlternation(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case ' ', ',', '，', '\t', '\n', '\r', ';', '；':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		out = append(out, regexp.QuoteMeta(field))
	}
	return out
}

// NodeFilterFor is the filter a stored group compiles to, or an error a caller
// must decide how to survive. It folds the primary node-selection mode and the
// advanced keyword/regex filters into one include/exclude pair.
func NodeFilterFor(g config.RouteGroupSpec) (*NodeFilter, error) {
	return BuildRouteFilter(g)
}

// BuildRouteFilter compiles a group's full node selection.
//
// The primary control is SelectionMode over exact node names. In "include" mode
// those names become the include side, anchored and escaped (`^(A|B)$`), so a
// node called "HK.01" matches only itself and not "HKX01". In "exclude" mode they
// become an extra alternative on the exclude side. The advanced keyword/regex
// filters still apply: the exclude side always, and the include side in "all" and
// "exclude" modes (in "include" mode the exact list is the include side).
//
// An exact node list is deliberately NOT written into a group's `proxies:`. mihomo
// refuses to let a group name a provider's nodes there; it only filters them
// through `filter`/`exclude-filter` on a `use:` group, which is what this produces.
func BuildRouteFilter(g config.RouteGroupSpec) (*NodeFilter, error) {
	advInc := buildIncludeRegex(g.RegionFilter, g.IncludeFilter, g.FilterRegex)
	advExc := buildExcludeRegex(g.ExcludeFilter, g.FilterRegex)

	var include, exclude string
	switch g.SelectionMode {
	case config.SelectionInclude:
		include = anchoredNodeRegex(g.SelectedNodes)
		if include == "" {
			// "只选" with nothing ticked means "select nothing", not "select all".
			// Go's regexp has no lookahead, so this is the one expression that can
			// never match any node name: a word boundary followed by a non-boundary.
			include = neverMatchRegex
		}
		exclude = advExc
	case config.SelectionExclude:
		include = advInc
		exclude = joinAlternation(advExc, anchoredNodeRegex(g.SelectedNodes))
	default: // all / unset
		include = advInc
		exclude = advExc
	}

	f := &NodeFilter{Include: include, Exclude: exclude}
	if include != "" {
		re, err := regexp.Compile(include)
		if err != nil {
			return nil, fmt.Errorf("include filter %q: %w", include, err)
		}
		f.inc = re
	}
	if exclude != "" {
		re, err := regexp.Compile(exclude)
		if err != nil {
			return nil, fmt.Errorf("exclude filter %q: %w", exclude, err)
		}
		f.exc = re
	}
	return f, nil
}

// neverMatchRegex matches no input at all. RE2 (which Go and mihomo both use) has
// no lookahead, so a boundary immediately followed by a non-boundary is the reliable
// never-true expression.
const neverMatchRegex = `\b\B`

// anchoredNodeRegex turns exact node names into `^(A|B)$` with each name escaped,
// so a name is matched literally and only in full.
func anchoredNodeRegex(names []string) string {
	alts := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		alts = append(alts, regexp.QuoteMeta(name))
	}
	if len(alts) == 0 {
		return ""
	}
	return "^(" + strings.Join(alts, "|") + ")$"
}

// joinAlternation merges two regex fragments as alternatives, tolerating either
// being empty.
func joinAlternation(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	default:
		return "(" + a + ")|(" + b + ")"
	}
}

// ProviderNodePoolFromNames selects, from a flat list of proxy names (e.g. the
// engine's whole proxy table), the ones that belong to a participating provider.
//
// It exists because the engine's proxy table is the authoritative "what nodes are
// there" answer, and reading it directly avoids depending on a separate per-provider
// snapshot that can lag a reload. A node belongs to a provider when its name ends
// with that provider's additional-suffix, which is exactly how the engine labels it.
func ProviderNodePoolFromNames(shared config.SharedConfig, names []string, providerFilter []string) ([]string, bool) {
	if len(names) == 0 {
		return nil, false
	}
	var suffixes []string
	for _, p := range shared.Providers {
		if !p.Enabled || p.FileName == "" || p.Suffix == "" {
			continue
		}
		name := ProviderNameFor(p.FileName)
		if len(providerFilter) > 0 && !contains(providerFilter, p.ID) && !contains(providerFilter, name) {
			continue
		}
		suffixes = append(suffixes, p.Suffix)
	}
	if len(suffixes) == 0 {
		return nil, false
	}
	var out []string
	for _, n := range names {
		for _, s := range suffixes {
			if len(n) > len(s) && strings.HasSuffix(n, s) {
				out = append(out, n)
				break
			}
		}
	}
	return out, len(out) > 0
}

// ProviderNodePool returns every node name the enabled providers currently hold,
// optionally narrowed to the provider ids/names in providerFilter. The bool is
// false when the engine has reported no nodes yet, which is the "unknown" state
// a preview and the zero-hit guard must both respect rather than read as zero.
func ProviderNodePool(shared config.SharedConfig, nodes map[string][]string, providerFilter []string) ([]string, bool) {
	if len(nodes) == 0 {
		return nil, false
	}
	var out []string
	known := false
	for _, p := range shared.Providers {
		if !p.Enabled || p.FileName == "" {
			continue
		}
		name := ProviderNameFor(p.FileName)
		if len(providerFilter) > 0 && !contains(providerFilter, p.ID) && !contains(providerFilter, name) {
			continue
		}
		if ns, ok := nodes[p.ID]; ok {
			known = true
			out = append(out, ns...)
		}
	}
	return out, known
}
