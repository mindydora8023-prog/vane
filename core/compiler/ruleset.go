// Package compiler translates declarative vane.yaml, device-local local.json,
// cached subscription nodes, and host/platform network state into engine-verified
// sing-box v1.12.25 Options with fault-tolerant empty-group degradation and a
// pure-Go Explain route simulator.
package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// builtinRulesetCatalog maps logical ruleset:<name> aliases in vane.yaml to one
// or more binary .srs filenames under <assetsDir>/rules/.
var builtinRulesetCatalog = map[string][]string{
	"ads":       {"geosite-category-ads-all.srs"},
	"ai":        {"geosite-category-ai-!cn.srs", "geosite-openai.srs", "geosite-anthropic.srs", "geosite-google-gemini.srs"},
	"openai":    {"geosite-openai.srs"},
	"anthropic": {"geosite-anthropic.srs"},
	"gemini":    {"geosite-google-gemini.srs"},
	"telegram":  {"geosite-telegram.srs", "geoip-telegram.srs"},
	"youtube":   {"geosite-youtube.srs"},
	"netflix":   {"geosite-netflix.srs"},
	"disney":    {"geosite-disney.srs"},
	"spotify":   {"geosite-spotify.srs"},
	"github":    {"geosite-github.srs"},
	"google":    {"geosite-google.srs"},
	"steam":     {"geosite-steam.srs"},
	"apple":     {"geosite-apple.srs"},
	"microsoft": {"geosite-microsoft.srs"},
	"cn":        {"geosite-cn.srs", "geoip-cn.srs"},
	"private":   {"geosite-private.srs", "geoip-private.srs"},
}

// RuleSetView describes a local binary .srs rule-set actually referenced and
// verified on disk during compilation.
type RuleSetView struct {
	Tag  string `json:"tag"`
	Path string `json:"path"`
}

// LookupRulesetFiles resolves a logical ruleset name (e.g. "ai", "cn") or an
// exact .srs stem/filename (e.g. "geosite-openai", "geoip-cn.srs") into one or
// more .srs base filenames.
func LookupRulesetFiles(name string) ([]string, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return nil, fmt.Errorf("empty ruleset name")
	}
	if files, ok := builtinRulesetCatalog[key]; ok {
		out := make([]string, len(files))
		copy(out, files)
		return out, nil
	}
	if key == "." || key == ".." || strings.ContainsAny(key, `/\:`) || strings.Contains(key, "..") {
		return nil, fmt.Errorf("unsafe ruleset name %q", name)
	}
	fileName := key
	if !strings.HasSuffix(fileName, ".srs") {
		fileName += ".srs"
	}
	if !strings.HasPrefix(fileName, "geosite-") && !strings.HasPrefix(fileName, "geoip-") {
		return nil, fmt.Errorf("unknown ruleset %q", name)
	}
	return []string{fileName}, nil
}

type rulesetRegistry struct {
	assetsDir string
	ordered   []RuleSetView
	byTag     map[string]string
	warned    map[string]struct{}
	warnings  *[]string
}

func newRulesetRegistry(assetsDir string, warnings *[]string) *rulesetRegistry {
	return &rulesetRegistry{
		assetsDir: strings.TrimSpace(assetsDir),
		byTag:     make(map[string]string),
		warned:    make(map[string]struct{}),
		warnings:  warnings,
	}
}

// resolve resolves logicalName into existing on-disk rule_set tags (recording
// each verified .srs file for route.rule_set). Missing files or unknown names
// never abort compilation; when warnOnMissing is true they append a deduplicated
// warning to Plan.Warnings.
func (r *rulesetRegistry) resolve(logicalName string, warnOnMissing bool) []string {
	files, err := LookupRulesetFiles(logicalName)
	if err != nil {
		if warnOnMissing {
			r.warnOnce("invalid:"+strings.ToLower(strings.TrimSpace(logicalName)),
				fmt.Sprintf("ruleset:%s ignored (%v)", strings.TrimSpace(logicalName), err))
		}
		return nil
	}
	var tags []string
	for _, fileName := range files {
		tag := strings.TrimSuffix(fileName, ".srs")
		if _, ok := r.byTag[tag]; ok {
			tags = append(tags, tag)
			continue
		}
		absPath, ok := r.locateSRSFile(fileName)
		if !ok {
			if warnOnMissing {
				r.warnOnce("missing:"+fileName,
					fmt.Sprintf("ruleset %q missing file %s on disk; skipped", logicalName, fileName))
			}
			continue
		}
		r.byTag[tag] = absPath
		r.ordered = append(r.ordered, RuleSetView{
			Tag:  tag,
			Path: absPath,
		})
		tags = append(tags, tag)
	}
	return tags
}

// resolveDomainOnly returns only geosite-* tags for DNS rules (since geoip-*
// rule sets require IP resolution that would cause unnecessary upstream DNS
// lookups during DNS routing).
func (r *rulesetRegistry) resolveDomainOnly(logicalName string, warnOnMissing bool) []string {
	all := r.resolve(logicalName, warnOnMissing)
	var out []string
	for _, tag := range all {
		if strings.HasPrefix(tag, "geosite-") {
			out = append(out, tag)
		}
	}
	return out
}

func (r *rulesetRegistry) locateSRSFile(fileName string) (string, bool) {
	if r.assetsDir == "" {
		return "", false
	}
	candidates := []string{
		filepath.Join(r.assetsDir, "rules", fileName),
		filepath.Join(r.assetsDir, fileName),
	}
	for _, p := range candidates {
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			abs, aerr := filepath.Abs(p)
			if aerr == nil {
				return abs, true
			}
			return p, true
		}
	}
	return "", false
}

func (r *rulesetRegistry) warnOnce(key, msg string) {
	if _, seen := r.warned[key]; seen {
		return
	}
	r.warned[key] = struct{}{}
	*r.warnings = append(*r.warnings, msg)
}
