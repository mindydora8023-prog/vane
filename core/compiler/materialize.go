package compiler

import (
	"fmt"
	"strings"

	"github.com/vane-proxy/vane/core/config"
)

// ExpandRulesetSnapshot turns one logical or bundled rule-set name into the
// exact individual rules it contributes on this build. The result is a
// point-in-time snapshot: callers persist these tokens as user-owned rules, so
// later builds or upstream rule-set changes cannot alter an imported policy.
func ExpandRulesetSnapshot(assetsDir, name string) (config.MatchList, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return nil, fmt.Errorf("compiler: empty ruleset name")
	}
	files, err := LookupRulesetFiles(key)
	if err != nil {
		return nil, err
	}
	registry := newRulesetRegistry(assetsDir, new([]string))
	seen := make(map[string]struct{})
	var out config.MatchList
	emit := func(tok string) {
		kind, val, perr := config.ParseMatchToken(tok)
		if perr != nil {
			return
		}
		canon := kind + ":" + val
		dedupeKey := strings.ToLower(canon)
		if kind == config.MatchRegex {
			dedupeKey = canon
		}
		if _, dup := seen[dedupeKey]; dup {
			return
		}
		seen[dedupeKey] = struct{}{}
		out = append(out, canon)
	}
	if sup, ok := builtinRulesetSupplements[key]; ok {
		for _, v := range sup.Suffixes {
			emit("suffix:" + strings.ToLower(strings.TrimSpace(v)))
		}
		for _, v := range sup.Domains {
			emit("domain:" + strings.ToLower(strings.TrimSpace(v)))
		}
		for _, v := range sup.CIDRs {
			emit("cidr:" + strings.TrimSpace(v))
		}
	}
	for _, fileName := range files {
		abs, ok := registry.locateSRSFile(fileName)
		if !ok {
			return nil, fmt.Errorf("compiler: ruleset %q requires missing asset %s", key, fileName)
		}
		unpacked := loadAndUnpackSRS(abs)
		if len(unpacked.tokens) == 0 {
			return nil, fmt.Errorf("compiler: ruleset %q asset %s contains no readable rules", key, fileName)
		}
		for _, tok := range unpacked.tokens {
			emit(tok)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("compiler: ruleset %q expands to no rules", key)
	}
	return out, nil
}

// MaterializeMatchList replaces every ruleset:<name> reference with that
// rule-set's individual rules while leaving already-individual tokens intact.
// Ordering is deterministic: manual tokens stay in place and each reference is
// replaced in-line by its snapshot expansion.
func MaterializeMatchList(assetsDir string, list config.MatchList) (config.MatchList, error) {
	seen := make(map[string]struct{}, len(list))
	out := make(config.MatchList, 0, len(list))
	emit := func(tok string) {
		key := strings.ToLower(tok)
		if strings.HasPrefix(strings.ToLower(tok), config.MatchRegex+":") {
			key = tok
		}
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, tok)
	}
	for _, raw := range list {
		kind, val, err := config.ParseMatchToken(raw)
		if err != nil {
			return nil, err
		}
		if kind != config.MatchRuleset {
			emit(kind + ":" + val)
			continue
		}
		expanded, err := ExpandRulesetSnapshot(assetsDir, val)
		if err != nil {
			return nil, err
		}
		for _, tok := range expanded {
			emit(tok)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("compiler: materialized match list is empty")
	}
	return out, nil
}

// ContainsRulesetReference reports whether any token is still a template
// reference rather than an individual rule.
func ContainsRulesetReference(list config.MatchList) bool {
	for _, raw := range list {
		if kind, _, err := config.ParseMatchToken(raw); err == nil && kind == config.MatchRuleset {
			return true
		}
	}
	return false
}
