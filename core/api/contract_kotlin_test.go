package api

// Go <-> Android Kotlin wire-contract verification.
//
// `contract_test.go` guards `desktop/src/api/types.ts`; this file closes the
// same gap for `android/app/src/main/kotlin/dev/vane/data/VaneModels.kt`.
//
// Because Android parses JSON with org.json (`optString`, `optBoolean`, ...),
// a typo or renamed Go field silently evaluates to a default value instead of
// failing to compile. Parsing every `data class ... fun from(...)` block here
// guarantees two things:
//  1. Every JSON key Kotlin reads actually exists on the Go wire struct(s).
//  2. Every Go wire field is either read by Kotlin or explicitly listed as
//     desktop-only/unused on Android.

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/monitor"
)

type kotlinModelSpec struct {
	// goTypes are the Go wire struct(s) whose JSON fields are read inside this
	// Kotlin class's `from(...)` parser (primary struct first, followed by any
	// inline-parsed nested structs such as UsageView inside Provider.from).
	goTypes []reflect.Type
	// delegateClasses names sibling Kotlin models whose `from(json)` is called
	// directly on the same JSONObject (e.g. TailnetStatus delegates embedded
	// TailnetSummary fields to Tailnet.from(json)).
	delegateClasses []string
	// ignoreGoFields lists Go JSON fields intentionally ignored by Android
	// (e.g. Windows-only features or metadata not rendered on mobile).
	ignoreGoFields []string
	// legacyKotlinKeys lists legacy fallback keys that Kotlin still reads for
	// backwards compatibility even though Go no longer emits them.
	legacyKotlinKeys []string
}

var kotlinContractModels = map[string]kotlinModelSpec{
	"PlatformCapabilities": {goTypes: []reflect.Type{reflect.TypeOf(PlatformCapabilities{})}},
	"Takeover":             {goTypes: []reflect.Type{reflect.TypeOf(TakeoverView{})}},
	"Entry":                {goTypes: []reflect.Type{reflect.TypeOf(EntryView{})}},
	"Provider":             {goTypes: []reflect.Type{reflect.TypeOf(ProviderView{}), reflect.TypeOf(UsageView{})}},
	"Node":                 {goTypes: []reflect.Type{reflect.TypeOf(NodeView{})}},
	"ServiceItem":          {goTypes: []reflect.Type{reflect.TypeOf(ServiceView{})}},
	"RuleSetItem":          {goTypes: []reflect.Type{reflect.TypeOf(RuleSetView{})}},
	"Rule":                 {goTypes: []reflect.Type{reflect.TypeOf(RuleView{})}},
	"AppRule":              {goTypes: []reflect.Type{reflect.TypeOf(config.AppRule{})}},
	"Route":                {goTypes: []reflect.Type{reflect.TypeOf(RouteView{})}},
	"RouteFilterPreview":   {goTypes: []reflect.Type{reflect.TypeOf(RouteFilterPreview{})}},
	"Counters":             {goTypes: []reflect.Type{reflect.TypeOf(monitor.Counters{})}},
	"Alert":                {goTypes: []reflect.Type{reflect.TypeOf(monitor.Alert{})}},
	"SyncRunReply":         {goTypes: []reflect.Type{reflect.TypeOf(SyncRunResponse{})}},
	"SyncRestoreReply":     {goTypes: []reflect.Type{reflect.TypeOf(SyncRestoreResponse{})}},
	"SyncState": {
		goTypes:          []reflect.Type{reflect.TypeOf(SyncView{}), reflect.TypeOf(SyncConflictView{})},
		legacyKotlinKeys: []string{"message"},
	},
	"SyncConfig":         {goTypes: []reflect.Type{reflect.TypeOf(SyncConfigView{})}},
	"SyncDiffItem":       {goTypes: []reflect.Type{reflect.TypeOf(SyncDiffItem{})}},
	"SyncDiffSummary":    {goTypes: []reflect.Type{reflect.TypeOf(SyncDiffSummary{})}},
	"SyncRestorePreview": {goTypes: []reflect.Type{reflect.TypeOf(SyncRestorePreview{})}},
	"DevNet":  {goTypes: []reflect.Type{reflect.TypeOf(DevNetView{})}},
	"Tailnet": {goTypes: []reflect.Type{reflect.TypeOf(TailnetSummary{})}},
	"TailnetStatus": {
		goTypes:         []reflect.Type{reflect.TypeOf(TailnetView{})},
		delegateClasses: []string{"Tailnet"},
	},
	"LocalSettings": {goTypes: []reflect.Type{reflect.TypeOf(LocalSettingsView{})}},
	"GeneralPrefs":          {goTypes: []reflect.Type{reflect.TypeOf(config.GeneralPrefs{})}},
	"Settings":              {goTypes: []reflect.Type{reflect.TypeOf(SettingsView{})}},
	"Connection":            {goTypes: []reflect.Type{reflect.TypeOf(ConnectionItem{})}},
	"ConnectionHistoryItem": {goTypes: []reflect.Type{reflect.TypeOf(monitor.ConnRecord{})}},
	"Connections":           {goTypes: []reflect.Type{reflect.TypeOf(ConnectionsView{})}},
	"LogLine":               {goTypes: []reflect.Type{reflect.TypeOf(monitor.LogEntry{})}},
	"ExitProbeResult":       {goTypes: []reflect.Type{reflect.TypeOf(ExitProbeResult{})}},
	"ExitBatchResult":       {goTypes: []reflect.Type{reflect.TypeOf(ExitBatchResult{})}},
	"TickRoute":             {goTypes: []reflect.Type{reflect.TypeOf(TickRoute{})}},
	"RuleTest":              {goTypes: []reflect.Type{reflect.TypeOf(RuleTestResult{}), reflect.TypeOf(RuleTestHit{})}},
	"DNSQueryRecord":        {goTypes: []reflect.Type{reflect.TypeOf(DNSQueryRecord{})}},
	"DNSQueryResult":        {goTypes: []reflect.Type{reflect.TypeOf(DNSQueryResult{})}},
	"RuleAssets":            {goTypes: []reflect.Type{reflect.TypeOf(RuleAssetsView{})}},
	"RuleAssetsUpdateResult": {goTypes: []reflect.Type{reflect.TypeOf(RuleAssetsUpdateResult{})}},
	"BandwidthProbeStatus":  {goTypes: []reflect.Type{reflect.TypeOf(BandwidthProbeStatus{})}},
	"BandwidthProbeItem":    {goTypes: []reflect.Type{reflect.TypeOf(BandwidthProbeItem{})}},
	"BandwidthProbeResult":  {goTypes: []reflect.Type{reflect.TypeOf(BandwidthProbeResult{})}},
	"VaneSnapshot": {
		goTypes:        []reflect.Type{reflect.TypeOf(Snapshot{}), reflect.TypeOf(monitor.Sample{})},
		ignoreGoFields: []string{"uwpLoopback", "service", "mcpApprovals"},
	},
}

func kotlinModelsPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "android", "app", "src", "main", "kotlin", "dev", "vane", "data", "VaneModels.kt")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no Android models file at %s", path)
	}
	return path
}

type parsedKotlinClass struct {
	hasFrom bool
	keys    map[string]bool
}

// parseKotlinModels extracts every top-level `data class <Name>` from
// VaneModels.kt along with all JSON keys read inside its body via org.json
// accessors (`opt*`, `get*`, `has`, `isNull`).
func parseKotlinModels(t *testing.T, source string) map[string]parsedKotlinClass {
	t.Helper()
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	declRe := regexp.MustCompile(`^data class (\w+)`)
	keyRe := regexp.MustCompile(`\.(?:opt|get|has|isNull)(?:String|Boolean|Int|Long|Double|JSONObject|JSONArray)?\s*\(\s*"([^"]+)"`)

	out := map[string]parsedKotlinClass{}
	for i := 0; i < len(lines); i++ {
		m := declRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		name := m[1]
		parenDepth := 0
		braceDepth := 0
		seenBrace := false
		var body strings.Builder

		for j := i; j < len(lines); j++ {
			line := lines[j]
			body.WriteString(line)
			body.WriteByte('\n')
			for k := 0; k < len(line); k++ {
				switch line[k] {
				case '(':
					parenDepth++
				case ')':
					parenDepth--
				case '{':
					braceDepth++
					seenBrace = true
				case '}':
					braceDepth--
				}
			}
			if seenBrace && braceDepth == 0 {
				break
			}
			if !seenBrace && parenDepth == 0 && j >= i {
				nextTrim := ""
				if j+1 < len(lines) {
					nextTrim = strings.TrimSpace(lines[j+1])
				}
				if !strings.HasPrefix(nextTrim, "{") {
					break
				}
			}
		}

		text := body.String()
		keys := map[string]bool{}
		for _, km := range keyRe.FindAllStringSubmatch(text, -1) {
			keys[km[1]] = true
		}
		out[name] = parsedKotlinClass{
			hasFrom: strings.Contains(text, "fun from("),
			keys:    keys,
		}
	}

	if len(out) == 0 {
		t.Fatal("VaneModels.kt declared no data classes; parser or file is broken")
	}
	return out
}

func goStructFieldsRecursive(typ reflect.Type) map[string]bool {
	out := map[string]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.Anonymous && f.Tag.Get("json") == "" {
				ft := f.Type
				if ft.Kind() == reflect.Ptr {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					walk(ft)
					continue
				}
			}
			tag := f.Tag.Get("json")
			if tag == "" || tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]
			if name == "" {
				name = f.Name
			}
			out[name] = true
		}
	}
	walk(typ)
	return out
}

func TestContractMatchesKotlin(t *testing.T) {
	raw, err := os.ReadFile(kotlinModelsPath(t))
	if err != nil {
		t.Fatalf("read VaneModels.kt: %v", err)
	}
	ktClasses := parseKotlinModels(t, string(raw))

	for ktName, spec := range kotlinContractModels {
		cls, ok := ktClasses[ktName]
		if !ok {
			t.Errorf("VaneModels.kt has no data class %s", ktName)
			continue
		}
		if !cls.hasFrom {
			t.Errorf("VaneModels.kt data class %s has no fun from(...)", ktName)
			continue
		}

		goFields := map[string]bool{}
		for _, gt := range spec.goTypes {
			for k := range goStructFieldsRecursive(gt) {
				goFields[k] = true
			}
		}
		ignored := map[string]bool{}
		for _, f := range spec.ignoreGoFields {
			if !goFields[f] {
				t.Errorf("kotlinContractModels[%s].ignoreGoFields contains %q which is not a Go field", ktName, f)
			}
			ignored[f] = true
		}
		legacy := map[string]bool{}
		for _, k := range spec.legacyKotlinKeys {
			legacy[k] = true
		}

		consumed := map[string]bool{}
		for k := range cls.keys {
			consumed[k] = true
		}
		for _, dep := range spec.delegateClasses {
			dcls, ok := ktClasses[dep]
			if !ok {
				t.Errorf("kotlinContractModels[%s].delegateClasses names unknown class %q", ktName, dep)
				continue
			}
			for k := range dcls.keys {
				consumed[k] = true
			}
		}

		// 1. Every JSON key Kotlin reads must exist in Go (or be an explicit legacy fallback).
		var ktKeys []string
		for k := range consumed {
			ktKeys = append(ktKeys, k)
		}
		sort.Strings(ktKeys)
		for _, k := range ktKeys {
			if !goFields[k] && !legacy[k] {
				t.Errorf("Kotlin %s reads JSON key %q, which is not sent by Go %v", ktName, k, spec.goTypes)
			}
		}

		// 2. Every Go field must be consumed by Kotlin or explicitly ignored.
		var expected []string
		for k := range goFields {
			expected = append(expected, k)
		}
		sort.Strings(expected)
		for _, k := range expected {
			if !consumed[k] && !ignored[k] {
				t.Errorf("Go %v sends JSON key %q, which Kotlin %s neither reads nor ignores", spec.goTypes, k, ktName)
			}
		}
	}

	// 3. Every Kotlin data class with a `from(...)` parser must be covered.
	var names []string
	for name, cls := range ktClasses {
		if cls.hasFrom {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := kotlinContractModels[name]; !ok {
			t.Errorf("VaneModels.kt defines %s.from(...), which is not covered by kotlinContractModels", name)
		}
	}
}