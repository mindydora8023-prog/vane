package ipc

import (
	"encoding/json"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/sync"
)

// RPC method names supported over the Named Pipe NDJSON transport.
const (
	MethodSnapshot            = "snapshot"
	MethodSnapshotRedacted    = "snapshot.redacted"
	MethodTick                = "tick"
	MethodTakeoverSet         = "takeover.set"
	MethodSysProxyAlign       = "sysproxy.align"
	MethodModeSet             = "mode.set"
	MethodOutboundSelect      = "outbound.select"
	MethodOutboundUpsert      = "outbound.upsert"
	MethodOutboundRemove      = "outbound.remove"
	MethodProviderRefresh     = "provider.refresh"
	MethodProviderSetEnabled  = "provider.set_enabled"
	MethodProviderUpsert      = "provider.upsert"
	MethodProviderRemove      = "provider.remove"
	MethodRouteSetTarget      = "route.set_target"
	MethodRouteUpsert         = "route.upsert"
	MethodRouteUpdateRules    = "route.update_rules"
	MethodRouteRuleAdd        = "route.rule_add"
	MethodRouteRuleRemove     = "route.rule_remove"
	MethodRouteRulesList      = "route.rules_list"
	MethodRuleList            = "rule.list"
	MethodRuleAdd             = "rule.add"
	MethodRuleRemove          = "rule.remove"
	MethodRuleSetTarget       = "rule.set_target"
	MethodRuleMove            = "rule.move"
	MethodRouteInspect        = "route.inspect"
	MethodRouteRemove         = "route.remove"
	MethodRouteExplain        = "route.explain"
	MethodYAMLGetRaw          = "yaml.get_raw"
	MethodYAMLValidate        = "yaml.validate"
	MethodYAMLSaveRaw         = "yaml.save_raw"
	MethodLocalSetPortLan     = "local.set_port_lan"
	MethodLocalSetMCPWrite    = "local.set_mcp_write"
	MethodLocalSetTheme       = "local.set_theme"
	MethodProbeLatency        = "probe.latency"
	MethodProbeExit           = "probe.exit"
	MethodDNSQuery            = "dns.query"
	MethodDNSFlush            = "dns.flush"
	MethodConnectionsList     = "connections.list"
	MethodConnectionsClose    = "connections.close"
	MethodConnectionsCloseAll = "connections.close_all"
	MethodSyncConfigure       = "sync.configure"
	MethodSyncTest            = "sync.test"
	MethodSyncRun             = "sync.run"
	MethodMigrateV1           = "migrate.v1"
	MethodUWPStatus           = "uwp.status"
	MethodUWPExemptAll        = "uwp.exempt_all"
	MethodSubscribe           = "subscribe"
)

// Request is a single NDJSON RPC request line sent from client to vaned.
type Request struct {
	ID     string          `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Response is a single NDJSON RPC response line sent from vaned to client.
type Response struct {
	ID       string              `json:"id,omitempty"`
	OK       bool                `json:"ok"`
	Result   json.RawMessage     `json:"result,omitempty"`
	Error    string              `json:"error,omitempty"`
	Conflict *sync.ConflictError `json:"conflict,omitempty"`
}

// StreamEvent is pushed over an upgraded Subscribe() NDJSON connection.
// On initial upgrade and whenever Type == app.EventSnapshot, Snapshot carries
// the latest SnapshotView so desktop Wails UI needs zero extra polling RPCs.
type StreamEvent struct {
	Type      string            `json:"type"` // "snapshot" | "tick" | "warnings" | "error"
	Timestamp int64             `json:"timestamp"`
	Tick      *app.TickView     `json:"tick,omitempty"`
	Snapshot  *app.SnapshotView `json:"snapshot,omitempty"`
	Message   string            `json:"message,omitempty"`
}

// --- Typed RPC parameter & result envelopes ---

type TakeoverSetParams struct {
	Enabled bool   `json:"enabled"`
	Method  string `json:"method,omitempty"`
}

type ModeSetParams struct {
	Mode string `json:"mode"`
}

type OutboundSelectParams struct {
	GroupID  string `json:"groupId,omitempty"`
	TargetID string `json:"targetId"`
}

type OutboundUpsertParams = config.OutboundGroupConfig

type OutboundRemoveParams struct {
	ID string `json:"id"`
}

type ProviderRefreshParams struct {
	IDs []string `json:"ids,omitempty"`
}

type ProviderRefreshResult struct {
	Providers    []app.ProviderView `json:"providers"`
	RefreshError string             `json:"refreshError,omitempty"`
}

type ProviderSetEnabledParams struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

type ProviderUpsertParams struct {
	Provider config.ProviderConfig `json:"provider"`
}

type RouteUpdateRulesParams struct {
	Index   int      `json:"index"`
	Match   []string `json:"match"`
	Exclude []string `json:"exclude,omitempty"`
}

// RouteRuleParams addresses one individual rule inside a route.
type RouteRuleParams struct {
	Index int    `json:"index"`
	Token string `json:"token"`
}

// RouteRulesListParams pages/filter the individual rules of one route.
type RouteRulesListParams struct {
	Index  int    `json:"index"`
	Query  string `json:"query,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type RuleListParams struct {
	Query  string `json:"query,omitempty"`
	Target string `json:"target,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type RuleAddParams struct {
	Value string `json:"value"`
	To    string `json:"to"`
}

type RuleRemoveParams struct {
	Index int    `json:"index"`
	Value string `json:"value,omitempty"`
}

type RuleSetTargetParams struct {
	Index int    `json:"index"`
	To    string `json:"to"`
}

type RuleMoveParams struct {
	Index int `json:"index"`
	Delta int `json:"delta"`
}

type RouteInspectParams struct {
	Index int    `json:"index"`
	Query string `json:"query,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

type ProviderRemoveParams struct {
	ID string `json:"id"`
}

type RouteSetTargetParams struct {
	Index int    `json:"index"`
	To    string `json:"to"`
}

type RouteUpsertParams struct {
	Match config.MatchList `json:"match"`
	To    string           `json:"to"`
}

type RouteRemoveParams struct {
	Index int `json:"index"`
}

type RouteExplainParams = compiler.ExplainQuery

type YAMLPayload struct {
	YAML string `json:"yaml"`
}

type YAMLValidateResult struct {
	Valid bool `json:"valid"`
}

type LocalSetPortLanParams struct {
	MixedPort uint16 `json:"mixedPort"`
	AllowLan  bool   `json:"allowLan"`
}

type LocalSetMCPWriteParams struct {
	Allow bool `json:"allow"`
}

type LocalSetThemeParams struct {
	Theme string `json:"theme"`
}

type ProbeLatencyParams struct {
	Target string `json:"target,omitempty"`
}

type ProbeLatencyResult struct {
	Latencies map[string]uint16 `json:"latencies"`
}

type ProbeExitParams struct {
	NodeID string `json:"nodeId"`
}

type DNSQueryParams struct {
	Domain string `json:"domain"`
}

type ConnectionCloseParams struct {
	ID string `json:"id"`
}

type ConnectionCloseResult struct {
	Closed bool `json:"closed"`
}

type ConnectionCloseAllResult struct {
	ClosedCount int `json:"closedCount"`
}

type SyncConfigureParams struct {
	Config   sync.Config  `json:"config"`
	Secrets  sync.Secrets `json:"secrets"`
	AutoSync bool         `json:"autoSync"`
}

type SyncRunParams struct {
	Action string `json:"action"`
	Force  bool   `json:"force,omitempty"`
}

type MigrateV1Params struct {
	FromDir string `json:"fromDir"`
	Apply   bool   `json:"apply"`
}

type MigrateV1Result struct {
	Report config.MigrateReport `json:"report"`
	YAML   string               `json:"yaml"`
}

type UWPExemptAllResult struct {
	Exempted int `json:"exempted"`
}
