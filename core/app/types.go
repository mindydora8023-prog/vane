// Package app coordinates Vane 2.0 configuration (vane.yaml + local.json),
// multi-provider node caches, fault-tolerant compilation, embedded sing-box
// lifecycle management, WinINet system proxy alignment, and E2EE WebDAV sync
// behind a single thread-safe service facade shared by Windows vaned and
// Android gomobile bind.
package app

import (
	"time"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/redact"
	"github.com/vane-proxy/vane/core/sub"
	"github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/core/sysproxy"
)

const (
	EventSnapshot = "snapshot"
	EventTick     = "tick"
	EventWarnings = "warnings"
	EventError    = "error"
)

// ProviderView merges declarative vane.yaml provider fields with local on-disk
// cache statistics and latest refresh status.
type ProviderView struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Badge         string        `json:"badge"`
	URL           string        `json:"url"`
	Enabled       bool          `json:"enabled"`
	Update        string        `json:"update,omitempty"`
	NodeCount     int           `json:"nodeCount"`
	SkippedCount  int           `json:"skippedCount,omitempty"`
	UpdatedAt     time.Time     `json:"updatedAt,omitempty"`
	LastAttemptAt time.Time     `json:"lastAttemptAt,omitempty"`
	LastError     string        `json:"lastError,omitempty"`
	Usage         sub.UsageInfo `json:"usage"`
}

// NodeStatusView combines a compiled pool node with live latency and on-demand
// exit IP probe metadata.
type NodeStatusView struct {
	Tag         string           `json:"tag"`
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	SourceID    string           `json:"sourceId"`
	SourceBadge string           `json:"sourceBadge"`
	Protocol    string           `json:"protocol"`
	Region      string           `json:"region"`
	LatencyMs   uint16           `json:"latencyMs,omitempty"`
	Exit        *engine.ExitInfo `json:"exit,omitempty"`
}

// SnapshotView is the complete UI / CLI / MCP state projection of Vane 2.0.
type SnapshotView struct {
	Version       string                 `json:"version"`
	Platform      string                 `json:"platform"`
	Dev           bool                   `json:"dev"`
	NoSystemProxy bool                   `json:"noSystemProxy"`
	Running       bool                   `json:"running"`
	StartedAt     *time.Time             `json:"startedAt,omitempty"`
	MainOutbound  string                 `json:"mainOutbound"`
	TUNEnabled    bool                   `json:"tunEnabled"`
	FakeIPEnabled bool                   `json:"fakeIpEnabled"`
	TailscaleMode string                 `json:"tailscaleMode,omitempty"`
	Local         config.LocalConfig     `json:"local"`
	Config        config.Config          `json:"config"`
	Providers     []ProviderView         `json:"providers"`
	Groups        []compiler.GroupView   `json:"groups"`
	Nodes         []NodeStatusView       `json:"nodes"`
	Routes        []compiler.RouteView   `json:"routes"`
	RuleTable     *RuleTableSummary      `json:"ruleTable,omitempty"`
	Warnings      []string               `json:"warnings,omitempty"`
	Traffic       engine.TrafficSnapshot `json:"traffic"`
	SysProxy      sysproxy.Status        `json:"sysProxy"`
	HostNet       sysproxy.HostNetwork   `json:"hostNet"`
	Sync          sync.StateSnapshot     `json:"sync"`
}

// Redacted returns a deep-scrubbed copy of SnapshotView safe for MCP tools and
// external diagnostics: subscription URLs and WebDAV URLs retain only scheme://host,
// inline node credentials become <redacted>, and all error/warning texts pass
// through redact.RedactText.
func (s SnapshotView) Redacted() SnapshotView {
	out := s
	out.Config = s.Config.Redacted()
	out.Local.WebDAV.URL = redact.RedactURL(s.Local.WebDAV.URL)
	out.Sync.BaseURL = redact.RedactURL(s.Sync.BaseURL)
	out.Sync.LastError = redact.RedactText(s.Sync.LastError)

	if len(s.Providers) > 0 {
		out.Providers = make([]ProviderView, len(s.Providers))
		for i, p := range s.Providers {
			p.URL = redact.RedactURL(p.URL)
			p.LastError = redact.RedactText(p.LastError)
			out.Providers[i] = p
		}
	}
	if len(s.Groups) > 0 {
		out.Groups = make([]compiler.GroupView, len(s.Groups))
		for i, g := range s.Groups {
			g.Members = append([]string(nil), g.Members...)
			g.ConfiguredNodes = append([]string(nil), g.ConfiguredNodes...)
			out.Groups[i] = g
		}
	}
	if len(s.Nodes) > 0 {
		out.Nodes = make([]NodeStatusView, len(s.Nodes))
		for i, n := range s.Nodes {
			if n.Exit != nil {
				ex := *n.Exit
				n.Exit = &ex
			}
			out.Nodes[i] = n
		}
	}
	if len(s.Routes) > 0 {
		out.Routes = make([]compiler.RouteView, len(s.Routes))
		for i, r := range s.Routes {
			r.Match = append(config.MatchList(nil), r.Match...)
			out.Routes[i] = r
		}
	}
	if len(s.Warnings) > 0 {
		out.Warnings = make([]string, len(s.Warnings))
		for i, w := range s.Warnings {
			out.Warnings[i] = redact.RedactText(w)
		}
	}
	return out
}

// TickView is the lightweight 1Hz telemetry payload isolated for leaf UI speed
// widgets without triggering full tree re-renders.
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

// RouteRulesPage is one bounded page of an individual-rule route. Imported
// snapshots and manually added rules are returned from the same user-owned list.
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

// RuleTableSummary is the lightweight status projection of the single ordered
// rule table. No rule bodies or route groups are pushed in snapshots.
type RuleTableSummary struct {
	Total   int                        `json:"total"`
	Enabled int                        `json:"enabled"`
	Targets []compiler.RuleTargetCount `json:"targets,omitempty"`
}

// RuleRow is one ordered user-owned rule carrying its own target.
type RuleRow struct {
	Index    int    `json:"index"`
	Value    string `json:"value"`
	To       string `json:"to"`
	Disabled bool   `json:"disabled,omitempty"`
}

// RuleTablePage is one bounded page of the global ordered rule table.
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

// Event represents a server-pushed state or 1Hz telemetry notification on Subscribe().
type Event struct {
	Type      string    `json:"type"` // "snapshot" | "tick" | "warnings" | "error"
	Timestamp int64     `json:"timestamp"`
	Tick      *TickView `json:"tick,omitempty"`
	Message   string    `json:"message,omitempty"`
}
