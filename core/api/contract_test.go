package api

// This test is the reason the contract is "frozen": it fails when the Go types and
// the TypeScript types disagree, in either direction.
//
// It parses desktop/src/api/types.ts itself rather than searching it for field
// names. A search would pass on a name that appears in a comment and, more
// importantly, would never notice a field the UI declares and the core does not
// send, which is the failure that produces `undefined` in a running UI.

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/monitor"
)

// contractTypes maps each TypeScript interface name to the Go type behind it.
//
// The map is explicit rather than discovered by reflection because several names
// differ on purpose: AlertView is monitor.Alert, SpeedSample is monitor.Sample, and
// the settings types come from config. Deriving names automatically would either
// miss those or require renaming the Go types to match the UI, which is backwards.
var contractTypes = map[string]reflect.Type{
	"AlertView":            reflect.TypeOf(monitor.Alert{}),
	"PlatformCapabilities": reflect.TypeOf(PlatformCapabilities{}),
	"TakeoverView":         reflect.TypeOf(TakeoverView{}),
	"EntryView":            reflect.TypeOf(EntryView{}),
	"UsageView":            reflect.TypeOf(UsageView{}),
	"ProviderView":         reflect.TypeOf(ProviderView{}),
	"NodeView":             reflect.TypeOf(NodeView{}),
	"ServiceView":          reflect.TypeOf(ServiceView{}),
	"RuleView":             reflect.TypeOf(RuleView{}),
	"RuleSetView":          reflect.TypeOf(RuleSetView{}),
	"RouteView":            reflect.TypeOf(RouteView{}),
	"SpeedSample":          reflect.TypeOf(monitor.Sample{}),
	"Counters":             reflect.TypeOf(monitor.Counters{}),
	"SyncConflictView":     reflect.TypeOf(SyncConflictView{}),
	"SyncView":             reflect.TypeOf(SyncView{}),
	"DevNetView":           reflect.TypeOf(DevNetView{}),
	"UWPLoopbackView":      reflect.TypeOf(UWPLoopbackView{}),
	"ServiceStatusView":    reflect.TypeOf(ServiceStatusView{}),
	"ExitProbeResult":       reflect.TypeOf(ExitProbeResult{}),
	"SpeedProbeRequest":     reflect.TypeOf(SpeedProbeRequest{}),
	"ExitProbeRequest":      reflect.TypeOf(ExitProbeRequest{}),
	"ExitBatchRequest":      reflect.TypeOf(ExitBatchRequest{}),
	"ExitBatchResult":       reflect.TypeOf(ExitBatchResult{}),
	"AppRuleRequest":        reflect.TypeOf(AppRuleRequest{}),
	"ConnectionHistoryItem": reflect.TypeOf(monitor.ConnRecord{}),
	"ConnectionHistoryView": reflect.TypeOf(ConnectionHistoryView{}),

	// Phase 2B: the sync setup, the MCP policy table and the approval gate.
	"SyncConfigView":              reflect.TypeOf(SyncConfigView{}),
	"SyncConfigRequest":           reflect.TypeOf(SyncConfigRequest{}),
	"SyncResolveRequest":          reflect.TypeOf(SyncResolveRequest{}),
	"SyncDiffItem":                reflect.TypeOf(SyncDiffItem{}),
	"SyncDiffSummary":             reflect.TypeOf(SyncDiffSummary{}),
	"SyncRestorePreview":          reflect.TypeOf(SyncRestorePreview{}),
	"SyncRestoreRequest":          reflect.TypeOf(SyncRestoreRequest{}),
	"SyncRunResponse":             reflect.TypeOf(SyncRunResponse{}),
	"SyncRestoreResponse":         reflect.TypeOf(SyncRestoreResponse{}),
	"MCPApprovalView":             reflect.TypeOf(MCPApprovalView{}),
	"MCPToolPolicyView":           reflect.TypeOf(MCPToolPolicyView{}),
	"MCPPolicyView":               reflect.TypeOf(MCPPolicyView{}),
	"MCPPolicyUpdateRequest":      reflect.TypeOf(MCPPolicyUpdateRequest{}),
	"MCPCallRequest":              reflect.TypeOf(MCPCallRequest{}),
	"MCPCallResponse":             reflect.TypeOf(MCPCallResponse{}),
	"MCPApprovalDecisionRequest":  reflect.TypeOf(MCPApprovalDecisionRequest{}),

	"Snapshot":             reflect.TypeOf(Snapshot{}),
	"TickRoute":            reflect.TypeOf(TickRoute{}),
	"Tick":                 reflect.TypeOf(Tick{}),
	"Event":                reflect.TypeOf(Event{}),
	"NoticeEvent":          reflect.TypeOf(NoticeEvent{}),
	"ConnectionItem":       reflect.TypeOf(ConnectionItem{}),
	"ConnectionsView":      reflect.TypeOf(ConnectionsView{}),
	"LogEntry":             reflect.TypeOf(monitor.LogEntry{}),
	"LogsView":             reflect.TypeOf(LogsView{}),
	"RuleTestHit":          reflect.TypeOf(RuleTestHit{}),
	"RuleTestResult":       reflect.TypeOf(RuleTestResult{}),
	"LocalSettingsView":    reflect.TypeOf(LocalSettingsView{}),
	"AppRule":              reflect.TypeOf(config.AppRule{}),
	"GeneralPrefs":         reflect.TypeOf(config.GeneralPrefs{}),
	"SettingsView":         reflect.TypeOf(SettingsView{}),
	"TakeoverRequest":      reflect.TypeOf(TakeoverRequest{}),
	"ModeRequest":          reflect.TypeOf(ModeRequest{}),
	"ProviderRequest":         reflect.TypeOf(ProviderRequest{}),
	"ProviderPatch":           reflect.TypeOf(ProviderPatch{}),
	"ProviderImportRequest":   reflect.TypeOf(ProviderImportRequest{}),
	"RouteFilterRequest":      reflect.TypeOf(RouteFilterRequest{}),
	"RouteFilterPreviewRequest": reflect.TypeOf(RouteFilterPreviewRequest{}),
	"RouteFilterPreview":      reflect.TypeOf(RouteFilterPreview{}),
	"SelectNodeRequest":    reflect.TypeOf(SelectNodeRequest{}),
	"PolicyRequest":        reflect.TypeOf(PolicyRequest{}),
	"LockRequest":          reflect.TypeOf(LockRequest{}),
	"ReorderRequest":       reflect.TypeOf(ReorderRequest{}),
	"RuleRequest":              reflect.TypeOf(RuleRequest{}),
	"RulePatchRequest":         reflect.TypeOf(RulePatchRequest{}),
	"RejectDropRequest":        reflect.TypeOf(RejectDropRequest{}),
	"RouteServicesRequest":     reflect.TypeOf(RouteServicesRequest{}),
	"RuleAssetsView":           reflect.TypeOf(RuleAssetsView{}),
	"RuleAssetsUpdateResult":   reflect.TypeOf(RuleAssetsUpdateResult{}),
	"BandwidthProbeStatus":     reflect.TypeOf(BandwidthProbeStatus{}),
	"BandwidthProbeRequest":    reflect.TypeOf(BandwidthProbeRequest{}),
	"BandwidthProbeItem":       reflect.TypeOf(BandwidthProbeItem{}),
	"BandwidthProbeResult":     reflect.TypeOf(BandwidthProbeResult{}),
	"RuleTestRequest":      reflect.TypeOf(RuleTestRequest{}),
	"RuleSetRequest":       reflect.TypeOf(RuleSetRequest{}),
	"RuleSetPatch":         reflect.TypeOf(RuleSetPatch{}),
	"DNSQueryRecord":       reflect.TypeOf(DNSQueryRecord{}),
	"DNSQueryResult":       reflect.TypeOf(DNSQueryResult{}),
	"LocalSettingsPatch":   reflect.TypeOf(LocalSettingsPatch{}),
	"SharedSettingsPatch":  reflect.TypeOf(SharedSettingsPatch{}),
	"ErrorResponse":        reflect.TypeOf(ErrorResponse{}),
	"OKResponse":           reflect.TypeOf(OKResponse{}),
	"WarningResponse":      reflect.TypeOf(WarningResponse{}),

	// Phase 5C: the phone's built-in Tailscale client. The summary is what the
	// snapshot carries, the view adds the MagicDNS probe, and the two request types
	// are the only way in - neither is ever answered with a credential.
	"TailnetSummary":      reflect.TypeOf(TailnetSummary{}),
	"TailnetView":         reflect.TypeOf(TailnetView{}),
	"TailnetPrefsRequest": reflect.TypeOf(TailnetPrefsRequest{}),
	"TailnetKeyRequest":   reflect.TypeOf(TailnetKeyRequest{}),
}

// tsTypesPath is where the frozen contract lives, relative to this package.
func tsTypesPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "desktop", "src", "api", "types.ts")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no frozen contract at %s", path)
	}
	return path
}

// tsInterface is one parsed TypeScript interface.
type tsInterface struct {
	fields map[string]bool // field name -> optional
}

// parseTSInterfaces extracts every `export interface X { ... }` and its fields.
//
// The parser is deliberately simple, and strict about what it accepts, so an
// unexpected shape fails loudly rather than being skipped: an interface whose
// fields it could not read would otherwise pass the comparison with an empty set.
func parseTSInterfaces(t *testing.T, source string) map[string]tsInterface {
	t.Helper()

	out := map[string]tsInterface{}
	re := regexp.MustCompile(`(?ms)^export interface (\w+)\s*\{(.*?)^\}`)
	fieldRe := regexp.MustCompile(`(?m)^\s+(\w+)(\?)?:\s`)

	for _, match := range re.FindAllStringSubmatch(source, -1) {
		name, body := match[1], match[2]
		fields := map[string]bool{}
		for _, field := range fieldRe.FindAllStringSubmatch(body, -1) {
			fields[field[1]] = field[2] == "?"
		}
		out[name] = tsInterface{fields: fields}
	}
	if len(out) == 0 {
		t.Fatal("the contract file declares no interfaces; the parser or the file is wrong")
	}
	return out
}

// goStructFields returns a struct's JSON field names mapped to whether each is
// omitted when empty.
func goStructFields(typ reflect.Type) map[string]bool {
	out := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := field.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		parts := strings.Split(tag, ",")
		name := parts[0]
		if name == "" {
			name = field.Name
		}
		omitempty := false
		for _, opt := range parts[1:] {
			if opt == "omitempty" {
				omitempty = true
			}
		}
		out[name] = omitempty
	}
	return out
}

// TestContractMatchesTypeScript checks every interface against its Go type.
func TestContractMatchesTypeScript(t *testing.T) {
	source, err := os.ReadFile(tsTypesPath(t))
	if err != nil {
		t.Fatalf("read contract: %v", err)
	}
	ts := parseTSInterfaces(t, string(source))

	for tsName, typ := range contractTypes {
		iface, ok := ts[tsName]
		if !ok {
			t.Errorf("types.ts has no interface %s, which the core sends", tsName)
			continue
		}
		goFields := goStructFields(typ)

		for field, omitempty := range goFields {
			tsOptional, present := iface.fields[field]
			if !present {
				t.Errorf("%s.%s is sent by the core but missing from types.ts", tsName, field)
				continue
			}
			// An omitempty field is absent from the JSON sometimes, so the UI must
			// treat it as possibly undefined. A field without it is always present,
			// so the UI must not: this is the check that catches a UI guarding
			// against a value that is always there.
			if omitempty && !tsOptional {
				t.Errorf("%s.%s is omitempty in Go, so it must be optional in types.ts", tsName, field)
			}
			if !omitempty && tsOptional {
				t.Errorf("%s.%s is always sent by Go, so it must not be optional in types.ts", tsName, field)
			}
		}
		for field := range iface.fields {
			if _, ok := goFields[field]; !ok {
				t.Errorf("%s.%s is declared in types.ts but the core never sends it", tsName, field)
			}
		}
	}

	// Every interface in the contract must be covered, so a new one cannot be added
	// without its Go side.
	known := map[string]bool{}
	for name := range contractTypes {
		known[name] = true
	}
	for _, union := range []string{
		"HealthState", "EntryStatus", "TakeoverMethod", "ProxyMode",
		"Action", "Policy", "ProviderKind",
	} {
		known[union] = true
	}
	for name := range ts {
		if !known[name] {
			t.Errorf("types.ts declares %s, which the contract test does not cover; "+
				"add it to contractTypes", name)
		}
	}
}

// TestContractCoversEveryStruct fails when a struct is added to this package's
// types.go and not added to contractTypes, which is the gap the field-by-field
// check cannot see.
func TestContractCoversEveryStruct(t *testing.T) {
	declared := parseGoStructNames(t)
	for name := range declared {
		if _, ok := contractTypes[name]; ok {
			continue
		}
		// Server and the YAML shapes are not part of the wire contract.
		switch name {
		case "Server":
			continue
		}
		t.Errorf("types.go declares struct %s, which the contract does not cover; "+
			"add it to contractTypes and to types.ts", name)
	}
}

// parseGoStructNames reads the exported struct names from this package's source,
// since reflection cannot enumerate a package's types at run time.
func parseGoStructNames(t *testing.T) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	// Structs only: the App interface is a boundary, not a wire type.
	re := regexp.MustCompile(`(?m)^type (\w+) struct\b`)
	out := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		body, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		for _, match := range re.FindAllStringSubmatch(string(body), -1) {
			if !regexp.MustCompile(`^[A-Z]`).MatchString(match[1]) {
				continue
			}
			out[match[1]] = true
		}
	}
	return out
}
