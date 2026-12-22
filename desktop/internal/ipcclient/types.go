// Package ipcclient implements a zero-sing-box Windows Named Pipe NDJSON RPC
// and 1Hz event stream client compatible with Vane 2.0 core/ipc.
package ipcclient

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/redact"
	"github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/sysproxy"
)

// ErrDaemonUnavailable indicates vaned is not listening on the target Named Pipe.
var ErrDaemonUnavailable = errors.New("ipc: vaned daemon unavailable")

// Event type discriminators pushed on Subscribe().
const (
	EventSnapshot = "snapshot"
	EventTick     = "tick"
	EventWarnings = "warnings"
	EventError    = "error"
)

// RPC method names matching core/ipc/protocol.go.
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

// UsageInfo holds parsed Subscription-Userinfo traffic and expiration counters.
type UsageInfo struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	Expire   int64 `json:"expire"`
}

// ProviderView merges declarative vane.yaml provider fields with local cache stats.
type ProviderView struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Badge         string    `json:"badge"`
	URL           string    `json:"url"`
	RedactedURL   string    `json:"redactedUrl,omitempty"`
	Enabled       bool      `json:"enabled"`
	Update        string    `json:"update,omitempty"`
	NodeCount     int       `json:"nodeCount"`
	SkippedCount  int       `json:"skippedCount,omitempty"`
	UpdatedAt     time.Time `json:"updatedAt,omitempty"`
	LastAttemptAt time.Time `json:"lastAttemptAt,omitempty"`
	LastError     string    `json:"lastError,omitempty"`
	Usage         UsageInfo `json:"usage"`
}

// ExitInfo holds on-demand outbound exit IP and location metadata.
type ExitInfo struct {
	NodeTag   string `json:"nodeTag"`
	IP        string `json:"ip"`
	Country   string `json:"country"`
	Colo      string `json:"colo,omitempty"`
	Warp      string `json:"warp,omitempty"`
	CheckedAt int64  `json:"checkedAt"`
}

// NodeStatusView combines a compiled pool node with live latency and exit probe info.
type NodeStatusView struct {
	Tag         string    `json:"tag"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	SourceID    string    `json:"sourceId"`
	SourceBadge string    `json:"sourceBadge"`
	Protocol    string    `json:"protocol"`
	Region      string    `json:"region"`
	LatencyMs   uint16    `json:"latencyMs,omitempty"`
	Exit        *ExitInfo `json:"exit,omitempty"`
}

// GroupView exposes a compiled outbound group or chained detour outbound.
type GroupView struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Type            string   `json:"type"` // "selector" | "urltest" | "detour"
	Builtin         bool     `json:"builtin,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	ConfiguredNodes []string `json:"configuredNodes,omitempty"`
	Members         []string `json:"members,omitempty"`
	Selected        string   `json:"selected,omitempty"`
	Node            string   `json:"node,omitempty"`
	Via             string   `json:"via,omitempty"`
}

// RouteView exposes the compiled status of a user route rule in vane.yaml.
type RouteView struct {
	Index            int              `json:"index"`
	Group            string           `json:"group,omitempty"`
	RuleCount        int              `json:"ruleCount,omitempty"`
	Match            config.MatchList `json:"match,omitempty"`
	Exclude          []string         `json:"exclude,omitempty"`
	ConfiguredTarget string           `json:"configuredTarget"`
	EffectiveTarget  string           `json:"effectiveTarget"`
	Action           string           `json:"action"` // "route" | "reject" | "skipped"
	Degraded         bool             `json:"degraded,omitempty"`
	Disabled         bool             `json:"disabled,omitempty"`
	Skipped          bool             `json:"skipped,omitempty"`
	SkipReason       string           `json:"skipReason,omitempty"`
}

// RouteRulesPage is a bounded page of individually stored rules.
type RouteRulesPage struct {
	Index     int      `json:"index"`
	Target    string   `json:"target"`
	Total     int      `json:"total"`
	Matched   int      `json:"matched"`
	Offset    int      `json:"offset"`
	Limit     int      `json:"limit"`
	Query     string   `json:"query,omitempty"`
	Rules     []string `json:"rules"`
	Truncated bool     `json:"truncated"`
}

type RuleSummaryTarget struct {
	Target string `json:"target"`
	Count  int    `json:"count"`
}

type RuleTableSummary struct {
	Total   int                 `json:"total"`
	Enabled int                 `json:"enabled"`
	Targets []RuleSummaryTarget `json:"targets,omitempty"`
}

type RuleRow struct {
	Index    int    `json:"index"`
	Value    string `json:"value"`
	To       string `json:"to"`
	Disabled bool   `json:"disabled,omitempty"`
}

type RuleTablePage struct {
	Total     int       `json:"total"`
	Matched   int       `json:"matched"`
	Offset    int       `json:"offset"`
	Limit     int       `json:"limit"`
	Query     string    `json:"query,omitempty"`
	Target    string    `json:"target,omitempty"`
	Rules     []RuleRow `json:"rules"`
	Truncated bool      `json:"truncated"`
}

// RulesetSourceSummary summarizes one logical or binary rule-set source inside a route.
type RulesetSourceSummary struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// BuiltinRuleItem represents a single unpacked human-readable rule token inside a route's rule-sets.
type BuiltinRuleItem struct {
	Token    string `json:"token"`
	Source   string `json:"source"`
	Excluded bool   `json:"excluded,omitempty"`
}

// RouteProbeVerdict reports whether a user-entered domain, IP, CIDR, or app
// matches or is exempted from a specific route rule.
type RouteProbeVerdict struct {
	Status         string `json:"status"` // "matched" | "excluded" | "unmatched"
	MatchedToken   string `json:"matchedToken,omitempty"`
	SuggestedToken string `json:"suggestedToken,omitempty"`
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

// SpeedSample represents a 1-second bandwidth measurement in bytes/sec.
type SpeedSample struct {
	Timestamp int64 `json:"timestamp"`
	UpBps     int64 `json:"upBps"`
	DownBps   int64 `json:"downBps"`
}

// TrafficSnapshot summarizes live bandwidth, 60s history, session totals, and daily totals.
type TrafficSnapshot struct {
	UpBps       int64         `json:"upBps"`
	DownBps     int64         `json:"downBps"`
	SessionUp   int64         `json:"sessionUp"`
	SessionDown int64         `json:"sessionDown"`
	TodayDate   string        `json:"todayDate"`
	TodayUp     int64         `json:"todayUp"`
	TodayDown   int64         `json:"todayDown"`
	History     []SpeedSample `json:"history"`
	ActiveConns int           `json:"activeConns"`
}

// SnapshotView is the complete UI state projection pushed by vaned.
type SnapshotView struct {
	Version       string               `json:"version"`
	Platform      string               `json:"platform"`
	Dev           bool                 `json:"dev"`
	NoSystemProxy bool                 `json:"noSystemProxy"`
	Running       bool                 `json:"running"`
	StartedAt     *time.Time           `json:"startedAt,omitempty"`
	MainOutbound  string               `json:"mainOutbound"`
	TUNEnabled    bool                 `json:"tunEnabled"`
	FakeIPEnabled bool                 `json:"fakeIpEnabled"`
	TailscaleMode string               `json:"tailscaleMode,omitempty"`
	Local         config.LocalConfig   `json:"local"`
	Config        config.Config        `json:"config"`
	Providers     []ProviderView       `json:"providers"`
	Groups        []GroupView          `json:"groups"`
	Nodes         []NodeStatusView     `json:"nodes"`
	Routes        []RouteView          `json:"routes"`
	RuleTable     *RuleTableSummary    `json:"ruleTable,omitempty"`
	Warnings      []string             `json:"warnings,omitempty"`
	Traffic       TrafficSnapshot      `json:"traffic"`
	SysProxy      sysproxy.Status      `json:"sysProxy"`
	HostNet       sysproxy.HostNetwork `json:"hostNet"`
	Sync          sync.StateSnapshot   `json:"sync"`
}

// DecorateRedacted populates display-safe RedactedURL fields and scrubs any
// provider error messages so raw credential tokens never leak into visible UI text.
func (s *SnapshotView) DecorateRedacted() {
	if s == nil {
		return
	}
	for i := range s.Providers {
		s.Providers[i].RedactedURL = redact.RedactURL(s.Providers[i].URL)
		if s.Providers[i].LastError != "" {
			s.Providers[i].LastError = redact.RedactText(s.Providers[i].LastError)
		}
	}
	for i := range s.Warnings {
		s.Warnings[i] = redact.RedactText(s.Warnings[i])
	}
	if s.Sync.LastError != "" {
		s.Sync.LastError = redact.RedactText(s.Sync.LastError)
	}
}

// TickView is the lightweight 1Hz telemetry payload for leaf speed widgets.
type TickView struct {
	Running     bool  `json:"running"`
	Timestamp   int64 `json:"timestamp"`
	UpBps       int64 `json:"upBps"`
	DownBps     int64 `json:"downBps"`
	SessionUp   int64 `json:"sessionUp"`
	SessionDown int64 `json:"sessionDown"`
	TodayUp     int64 `json:"todayUp"`
	TodayDown   int64 `json:"todayDown"`
	ActiveConns int   `json:"activeConns"`
}

// StreamEvent is pushed over an upgraded Subscribe() NDJSON connection.
type StreamEvent struct {
	Type      string        `json:"type"`
	Timestamp int64         `json:"timestamp"`
	Tick      *TickView     `json:"tick,omitempty"`
	Snapshot  *SnapshotView `json:"snapshot,omitempty"`
	Message   string        `json:"message,omitempty"`
}

// ConnectionRecord summarizes an active or recently closed routed connection.
type ConnectionRecord struct {
	ID          string    `json:"id"`
	Network     string    `json:"network"`
	Protocol    string    `json:"protocol"`
	Inbound     string    `json:"inbound"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	Domain      string    `json:"domain,omitempty"`
	IP          string    `json:"ip,omitempty"`
	Port        uint16    `json:"port"`
	App         string    `json:"app,omitempty"`
	ProcessPath string    `json:"processPath,omitempty"`
	Rule        string    `json:"rule"`
	Chains      []string  `json:"chains"`
	Outbound    string    `json:"outbound"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	StartedAt   time.Time `json:"startedAt"`
	ClosedAt    time.Time `json:"closedAt,omitempty"`
	Active      bool      `json:"active"`
}

// ConnectionsView groups active and recently closed connections.
type ConnectionsView struct {
	Active []ConnectionRecord `json:"active"`
	Closed []ConnectionRecord `json:"closed"`
}

// SyncOutcome wraps either a normal SyncResult or a recoverable 3-way ConflictError
// so Wails frontend methods receive structured conflict metadata cleanly.
type SyncOutcome struct {
	Result   *sync.SyncResult    `json:"result,omitempty"`
	Conflict *sync.ConflictError `json:"conflict,omitempty"`
}
