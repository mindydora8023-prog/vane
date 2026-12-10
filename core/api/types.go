// Package api is Vane's local API: one HTTP server with a WebSocket stream, on a
// loopback port chosen at startup.
//
// Both front ends use it and nothing else. The Windows UI speaks it over HTTP
// from Tauri's webview; the Android UI speaks the same API from Kotlin, reaching
// it through the VPN service's binder. That is the reason the contract is frozen
// before either UI is written: the two apps are different renderers of one
// document, and the document is this package.
//
// Two rules the types follow:
//
//   - No pointer fields in responses unless absence means something the UI must
//     distinguish. A missing value the UI must render is a lie waiting to happen.
//   - Every field the UI needs is present in one snapshot, so first paint does not
//     require five round trips.
package api

import (
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
	"github.com/vane-proxy/vane/core/monitor"
	"github.com/vane-proxy/vane/core/platform"
)

// HealthState is the one status light.
type HealthState = monitor.Health

// Health values, re-exported so a client can be read against one package.
const (
	HealthUntaken  = monitor.HealthUntaken
	HealthOK       = monitor.HealthOK
	HealthDegraded = monitor.HealthDegraded
	HealthError    = monitor.HealthError
)

// EntryStatus is a proxy entry's measured state.
type EntryStatus = platform.EntryStatus

// Entry status values.
const (
	EntryUnused   = platform.EntryUnused
	EntryActive   = platform.EntryActive
	EntryTampered = platform.EntryTampered
	EntryError    = platform.EntryError
)

// TakeoverMethod is how traffic reaches Vane.
type TakeoverMethod = config.TakeoverMethod

// Takeover methods.
const (
	TakeoverSystemProxy = config.TakeoverSystemProxy
	TakeoverTUN         = config.TakeoverTUN
)

// ProxyMode is the engine's mode.
type ProxyMode = engine.ProxyMode

// Proxy modes.
const (
	ProxyModeRule   = engine.ProxyModeRule
	ProxyModeGlobal = engine.ProxyModeGlobal
	ProxyModeDirect = engine.ProxyModeDirect
)

// PlatformCapabilities says which of Vane's mechanisms exist on the platform that
// reported this snapshot.
//
// It exists because the two front ends render one document: without it the Android UI
// would have to hard-code "no WinINet here" and the desktop UI would have to hard-code
// the reverse, and either would be wrong the moment a third platform appeared. The UI
// reads these flags and hides what it cannot do; it must never guess.
type PlatformCapabilities struct {
	// Platform is "windows" or "android".
	Platform string `json:"platform"`
	// SystemProxy says a machine-wide proxy setting can be written (WinINet).
	SystemProxy bool `json:"systemProxy"`
	// WindowsService says the elevated TUN service is available.
	WindowsService bool `json:"windowsService"`
	// UWPLoopback says UWP loopback exemption can be managed.
	UWPLoopback bool `json:"uwpLoopback"`
	// MCP says an agent-facing MCP endpoint may be served.
	MCP bool `json:"mcp"`
	// AppSplitTunnel says per-app routing is enforced by the platform.
	AppSplitTunnel bool `json:"appSplitTunnel"`
	// VpnConsent says starting interception needs a one-time platform consent.
	VpnConsent bool `json:"vpnConsent"`
}

// Snapshot is everything the first screen needs. It is rebuilt whenever
// something changes and sent whole; the UI never assembles it from parts.
type Snapshot struct {
	// InstanceID identifies this core run. Every start has a new one, which is how a
	// client notices that the process it was talking to has been replaced: revision
	// begins again at zero, and a client that only compared revisions would keep
	// dropping the new core's snapshots as "old".
	InstanceID string `json:"instanceId"`
	// Revision increases with every change, so a client can drop an older
	// snapshot it received after a newer one.
	Revision int64 `json:"revision"`
	// GeneratedAt is Unix milliseconds.
	GeneratedAt int64 `json:"generatedAt"`

	// Version is the core's version.
	Version string `json:"version"`

	// Capabilities is what this platform can do, so a client hides what it cannot.
	Capabilities PlatformCapabilities `json:"capabilities"`

	Health  HealthState `json:"health"`
	Alerts  []AlertView `json:"alerts"`
	Takeover TakeoverView `json:"takeover"`
	Mode    ProxyMode `json:"mode"`

	// Entries are how traffic reaches Vane, each measured.
	Entries []EntryView `json:"entries"`

	Providers      []ProviderView `json:"providers"`
	Routes         []RouteView    `json:"routes"`
	// ServiceCatalog is the full list of built-in rule services Vane ships with,
	// so the UI can let the user attach or remove them per route group.
	ServiceCatalog []ServiceView  `json:"serviceCatalog"`

	// Counters are today's totals and the live connection count.
	Counters monitor.Counters `json:"counters"`
	// Speed is the last minute of throughput.
	Speed []monitor.Sample `json:"speed"`

	// Sync is the WebDAV state, filled in Phase 2. It is here from the start so
	// the UI's shape does not change when sync arrives.
	Sync SyncView `json:"sync"`

	// DevNet is the machine's own network: the LAN and any overlay, kept direct.
	DevNet DevNetView `json:"devnet"`
	// Tailnet is the phone's own Tailscale client, if it has one.
	Tailnet TailnetSummary `json:"tailnet"`
	// UWPLoopback is the UWP loopback exemption state.
	UWPLoopback UWPLoopbackView `json:"uwpLoopback"`
	// Service is vane-service's state, which is what makes TUN possible.
	Service ServiceStatusView `json:"service"`

	// MCPApprovals are the MCP tool calls waiting for a person to approve them.
	//
	// They are part of the snapshot rather than a separate poll so a client that already
	// holds the state also holds the request: a dialog that arrives one poll late is a
	// dialog a person has to be asked twice. The list is always present, empty when
	// nothing is waiting, so the UI never has to distinguish absent from empty.
	MCPApprovals []MCPApprovalView `json:"mcpApprovals"`

	// LockEffective reports whether exit locks are actually enforceable, which
	// depends on the takeover method. The UI must not claim otherwise.
	LockEffective bool   `json:"lockEffective"`
	LockWarning   string `json:"lockWarning"`

	// ImportedRouting names the provider whose routing is in use, or "".
	ImportedRouting string `json:"importedRouting"`

	// RuleAssets is the state of the online-refreshable rule data.
	RuleAssets RuleAssetsView `json:"ruleAssets"`
	// BandwidthProbe is the running download-bandwidth test, if any.
	BandwidthProbe BandwidthProbeStatus `json:"bandwidthProbe"`
}

// AlertView is one thing worth telling the user.
type AlertView = monitor.Alert

// TakeoverView is the takeover switch and what it is doing.
type TakeoverView struct {
	Enabled bool           `json:"enabled"`
	Method  TakeoverMethod `json:"method"`
	// EngineRunning and EngineError describe the engine, which is separate from
	// whether the machine's proxy points at it.
	EngineRunning bool   `json:"engineRunning"`
	EngineError   string `json:"engineError"`
	// MixedPort is the local proxy port, for a user configuring another program.
	MixedPort int `json:"mixedPort"`
	// ProxyBackend names the mechanism, e.g. "wininet" or "noop".
	ProxyBackend string `json:"proxyBackend"`
	// NoSystemProxy records that the core was told never to touch the system
	// proxy, as every development run is.
	NoSystemProxy bool `json:"noSystemProxy"`
}

// EntryView is one way traffic can reach Vane, with its measured state.
type EntryView struct {
	// Kind is "system-proxy", "tun" or "port".
	Kind   string      `json:"kind"`
	Label  string      `json:"label"`
	Status EntryStatus `json:"status"`
	// Detail explains the status in one line: the address it points at, or why
	// it is not working.
	Detail string `json:"detail"`
	// Server is the address the entry uses, when it has one.
	Server string `json:"server,omitempty"`
}

// ProviderView is one node source.
type ProviderView struct {
	ID      string               `json:"id"`
	Name    string               `json:"name"`
	Kind    config.ProviderKind  `json:"kind"`
	Enabled bool                 `json:"enabled"`
	// URL is the subscription address. It is shown so the user can tell two
	// subscriptions apart; the token inside it is theirs either way.
	URL string `json:"url,omitempty"`
	// Links holds the inline node URIs when Kind is "inline".
	Links []string `json:"links,omitempty"`
	// NodeCount is how many nodes the last download held.
	NodeCount int `json:"nodeCount"`
	// Usage is the subscription's quota, when the server reported one.
	Usage UsageView `json:"usage"`
	// FetchedAt is Unix milliseconds of the last successful download, 0 if never.
	FetchedAt int64 `json:"fetchedAt"`
	// LastError is why the last update failed, "" when it did not.
	LastError string `json:"lastError,omitempty"`
	// HasImportedRouting says whether "use its routing" is on offer.
	HasImportedRouting bool `json:"hasImportedRouting"`
	// UpdateHours is the automatic refresh interval, 0 for only by hand.
	UpdateHours int `json:"updateHours"`
	// DialerProxy optionally chains this provider's nodes through a group or node.
	DialerProxy string `json:"dialerProxy,omitempty"`
}

// UsageView is a subscription's quota.
type UsageView struct {
	Used  int64 `json:"used"`
	Total int64 `json:"total"`
	// Remaining is -1 when the server did not say.
	Remaining int64 `json:"remaining"`
	// ExpireAt is Unix milliseconds, 0 when unknown.
	ExpireAt int64 `json:"expireAt"`
}

// RouteView is one route group: what it recognises and where it sends it.
type RouteView struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Action config.Action `json:"action"`
	Policy config.Policy `json:"policy"`
	// TargetURL, ExpectedStatus and RefusedStatus are the group's probe.
	//
	// RefusedStatus is separate from ExpectedStatus because the two are not opposites:
	// an API answers 401 to a request with no key, so 401 is expected and a healthy
	// answer. An empty RefusedStatus means 403 only.
	TargetURL      string `json:"targetUrl"`
	ExpectedStatus string `json:"expectedStatus,omitempty"`
	RefusedStatus  string `json:"refusedStatus,omitempty"`

	// Outbound is the compiled target name, for the controller's proxy table.
	Outbound string `json:"outbound"`
	// RuleCount is how many rules the group contributes.
	RuleCount int `json:"ruleCount"`

	// Nodes are the node names the group can choose from, when the engine has
	// reported them.
	Nodes []NodeView `json:"nodes"`
	// CurrentNode is the node in use, "" when none.
	CurrentNode string `json:"currentNode"`
	// CurrentDelay is that node's delay in ms, 0 when not measured.
	CurrentDelay int `json:"currentDelay"`

	// Locked is what the user asked for; LockEffective is what can be kept.
	Locked        bool   `json:"locked"`
	LockEffective bool   `json:"lockEffective"`
	// LockWarning explains an unenforceable lock. It is the sentence the UI shows
	// instead of a lock badge it cannot back up.
	LockWarning string `json:"lockWarning,omitempty"`

	// Services are the built-in rule sets the group recognises.
	Services []ServiceView `json:"services"`
	// Rules are the user's own rules.
	Rules []RuleView `json:"rules"`
	// RuleSets are the external lists belonging to this group.
	RuleSets []RuleSetView `json:"ruleSets"`
	// Builtin marks the groups Vane ships with, which cannot be deleted.
	Builtin bool `json:"builtin"`
	// RejectDrop is true when a reject group discards silently (REJECT-DROP).
	RejectDrop bool `json:"rejectDrop,omitempty"`
	// FailedNodes is how many of its nodes are currently failing.
	FailedNodes int `json:"failedNodes"`

	// SelectionMode is "all"/"include"/"exclude"; SelectedNodes are exact names.
	SelectionMode string `json:"selectionMode"`
	SelectedNodes []string `json:"selectedNodes"`
	// PoolNodes is every node the group's providers currently hold, before the
	// group's selection narrows it. The editor renders its checkbox list from this
	// and marks a SelectedNodes entry not present here as stale.
	PoolNodes []NodeView `json:"poolNodes"`
	// IncludeFilter and ExcludeFilter are the advanced node selectors, as the user
	// typed them. FilterRegex says they are raw regular expressions rather than a
	// keyword list. ProviderFilter limits the participating providers.
	IncludeFilter  string   `json:"includeFilter"`
	ExcludeFilter  string   `json:"excludeFilter"`
	FilterRegex    bool     `json:"filterRegex"`
	ProviderFilter []string `json:"providerFilter"`
	// MatchedNodes is how many of the group's pooled nodes pass the filter right
	// now. 0 with a non-empty pool is the state the UI must not let a user save.
	MatchedNodes int `json:"matchedNodes"`
}

// NodeView is one node as a route group sees it.
type NodeView struct {
	Name     string `json:"name"`
	Provider string `json:"provider,omitempty"`
	// Delay is milliseconds, 0 when not measured.
	Delay int `json:"delay"`
	// Failed is true when the engine's last test failed.
	Failed bool `json:"failed"`
	// Selected is true for the node the group is using.
	Selected bool `json:"selected"`

	// Refused is true when the site answered 401 or 403 through this node. That is not
	// a failure - the node works and this site will not serve it from here - and
	// showing it as one would send a user replacing a node that is fine.
	Refused bool `json:"refused,omitempty"`
	// HTTPStatus is the answer the last probe got, 0 when there was none. It is what
	// distinguishes "403" from "401" and both from a timeout.
	HTTPStatus int `json:"httpStatus,omitempty"`

	// ExitCountry and ExitColo are where the node appears from, as the exit probe saw
	// it. ExitSource says whether that was measured or guessed from the name.
	ExitCountry string `json:"exitCountry,omitempty"`
	ExitColo    string `json:"exitColo,omitempty"`
	ExitIP      string `json:"exitIp,omitempty"`
	ExitWarp    bool   `json:"exitWarp,omitempty"`
	ExitSource  string `json:"exitSource,omitempty"`
	// ExitProbing is true while an exit verification for this node is in flight.
	ExitProbing bool `json:"exitProbing,omitempty"`

	// BandwidthBps is the last measured download rate in bytes per second, 0 when none.
	BandwidthBps int64 `json:"bandwidthBps,omitempty"`
	// BandwidthAt is Unix milliseconds of that measurement.
	BandwidthAt int64 `json:"bandwidthAt,omitempty"`
	// BandwidthError is why the last measurement failed.
	BandwidthError string `json:"bandwidthError,omitempty"`
	// BandwidthProbing is true while this node is being measured.
	BandwidthProbing bool `json:"bandwidthProbing,omitempty"`
}

// ServiceView is one built-in rule set a group uses.
type ServiceView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RuleView is one of the user's rules.
type RuleView struct {
	ID string `json:"id"`
	// Text is the rule as the user wrote it.
	Text string `json:"text"`
	Type string `json:"type"`
	Value string `json:"value"`
	Resolve  bool `json:"resolve"`
	Disabled bool `json:"disabled"`
	// Drop is true when the rule compiles to REJECT-DROP.
	Drop bool `json:"drop,omitempty"`
	// ShadowedReason is set when an earlier rule makes this one unreachable. An
	// empty string means it can match.
	ShadowedReason string `json:"shadowedReason,omitempty"`
}

// RuleSetView is one external rule list.
type RuleSetView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	GroupID   string `json:"groupId"`
	Enabled   bool   `json:"enabled"`
	URL       string `json:"url,omitempty"`
	RuleCount int    `json:"ruleCount"`
	// Skipped is how many lines the last update dropped as unusable.
	Skipped int `json:"skipped"`
	// UpdatedAt is Unix milliseconds, 0 if never.
	UpdatedAt int64  `json:"updatedAt"`
	LastError string `json:"lastError,omitempty"`
}

// SyncView is the WebDAV state. Phase 1A fills only the "not configured" case;
// Phase 2 adds the rest without changing the shape.
type SyncView struct {
	Configured bool   `json:"configured"`
	Status     string `json:"status"`
	// LastSyncAt is Unix milliseconds, 0 if never.
	LastSyncAt int64 `json:"lastSyncAt"`
	// RemoteHash and BaseHash are what conflict detection compares.
	RemoteHash string `json:"remoteHash"`
	BaseHash   string `json:"baseHash"`
	// Conflict describes an unresolved conflict, when there is one.
	Conflict *SyncConflictView `json:"conflict,omitempty"`
	CanUndo  bool              `json:"canUndo"`
	Message  string            `json:"lastMessage,omitempty"`
}

// DevNetView is the machine's own network as the overlay compiler sees it.
type DevNetView struct {
	// Enabled is false when every scenario is switched off.
	Enabled bool `json:"enabled"`
	// TailscaleRunning is true when a tailnet is up and its peers are in the overlay.
	TailscaleRunning bool `json:"tailscaleRunning"`
	// TailscaleSuffix is the MagicDNS suffix, "" when MagicDNS is off or absent.
	TailscaleSuffix string `json:"tailscaleSuffix,omitempty"`
	PeerCount       int    `json:"peerCount"`
	// LanBypassCount is how many LAN entries are kept out of the tunnel.
	LanBypassCount int `json:"lanBypassCount"`
	// RuleCount is how many DIRECT rules the overlay contributes.
	RuleCount int `json:"ruleCount"`
	// Bypass lists the LAN/overlay entries excluded from proxying.
	Bypass []string `json:"bypass,omitempty"`
	// Rules lists the DIRECT rule lines contributed by the overlay.
	Rules []string `json:"rules,omitempty"`
}

// TailnetSummary is the built-in Tailscale client as the snapshot carries it.
//
// It deliberately has no credential field. What the settings page needs to know is
// whether one is stored, and that is a boolean; the key itself is a bearer credential
// that never crosses this boundary in either direction.
type TailnetSummary struct {
	// Supported is false on every platform without the client, so the page can hide the
	// section rather than offer a switch that does nothing.
	Supported bool `json:"supported"`
	Enabled   bool `json:"enabled"`
	// Hostname is the node name this phone registers as.
	Hostname string `json:"hostname"`
	// Suffix is the tailnet's MagicDNS suffix, "" until the user records it.
	Suffix string `json:"suffix"`
	// CredentialStored says a sealed auth key is on this device.
	CredentialStored bool `json:"credentialStored"`
	// Active is true when the compiled config actually carries the tailnet outbound,
	// which needs the switch, a hostname and a stored key together.
	Active bool `json:"active"`
	// Error is why the enrolment cannot be compiled, "" when it can or when there is
	// nothing to compile.
	Error string `json:"error,omitempty"`
}

// TailnetView is TailnetSummary plus the result of asking the tailnet where this phone is.
//
// The probe is a MagicDNS lookup, so it is a request of its own: the first one starts the
// client and can take several seconds, which is not something the snapshot can afford on
// every tick.
//
// The summary's fields are repeated rather than embedded on purpose. The wire contract is
// checked field by field against the TypeScript declarations, and an anonymous embedded
// struct does not appear in that check at all: a field added to the summary would then
// reach the page without the contract noticing.
type TailnetView struct {
	Supported        bool   `json:"supported"`
	Enabled          bool   `json:"enabled"`
	Hostname         string `json:"hostname"`
	Suffix           string `json:"suffix"`
	CredentialStored bool   `json:"credentialStored"`
	Active           bool   `json:"active"`
	Error            string `json:"error,omitempty"`

	// Status is one of off, waiting-credential, no-suffix, engine-stopped, running,
	// error, unsupported.
	Status string `json:"status"`
	// SelfIP is the address MagicDNS answered for this node, "" until it answers.
	SelfIP string `json:"selfIp,omitempty"`
	// NeedsTunnelRebuild tells the Android service to re-establish its device.
	//
	// A change to the tailnet while the VPN is up cannot restart the engine - stopping it
	// closes the TUN descriptor the service owns - so the service rebuilds the tunnel
	// instead, which gives the new engine a fresh device and closes the old one.
	NeedsTunnelRebuild bool `json:"needsTunnelRebuild,omitempty"`
}

// TailnetPrefsRequest sets the switch, the node name and the suffix.
type TailnetPrefsRequest struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname,omitempty"`
	Suffix   string `json:"suffix,omitempty"`
}

// TailnetKeyRequest carries an auth key in, and nothing ever carries one out.
type TailnetKeyRequest struct {
	AuthKey string `json:"authKey"`
}

// UWPLoopbackView is the UWP loopback exemption state.
type UWPLoopbackView struct {	Supported bool `json:"supported"`
	Total     int  `json:"total"`
	Exempted  int  `json:"exempted"`
	// Error is why the state could not be read, when it could not.
	Error string `json:"error,omitempty"`
}

// ServiceStatusView is vane-service's registration and pipe state.
type ServiceStatusView struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	PipeReady bool   `json:"pipeReady"`
	Version   string `json:"version,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ExitProbeResult is where a node appears from.
type ExitProbeResult struct {
	Node    string `json:"node"`
	Country string `json:"country,omitempty"`
	Colo    string `json:"colo,omitempty"`
	IP      string `json:"ip,omitempty"`
	WARP    bool   `json:"warp,omitempty"`
	// Source is "probe", "name" or "unknown".
	Source string `json:"source"`
	At     int64  `json:"at"`
}

// SpeedProbeRequest asks for a speed test.
type SpeedProbeRequest struct {
	// GroupID limits the test to one group's nodes; "" means every proxy group.
	GroupID string `json:"groupId,omitempty"`
}

// ExitProbeRequest asks where one node exits.
type ExitProbeRequest struct {
	Node string `json:"node"`
}

// ExitBatchRequest asks to verify exit info for many nodes concurrently.
type ExitBatchRequest struct {
	GroupID string   `json:"groupId,omitempty"`
	Nodes   []string `json:"nodes,omitempty"`
	Force   bool     `json:"force,omitempty"`
}

// ExitBatchResult returns the batch exit probe outcomes.
type ExitBatchResult struct {
	Results []ExitProbeResult `json:"results"`
	Failed  int               `json:"failed"`
}

// AppRuleRequest sends one program's traffic to one route group.
type AppRuleRequest struct {
	GroupID string `json:"groupId"`
	Process string `json:"process"`
}

// SyncConflictView is the choice a conflict asks for.
type SyncConflictView struct {
	RemoteDevice string `json:"remoteDevice"`
	RemoteTime   int64  `json:"remoteTime"`
	LocalHash    string `json:"localHash"`
	RemoteHash   string `json:"remoteHash"`
}

// Tick is the once-a-second update. It carries only what changes every second, so
// it stays small: the chart, the totals, the connection count and the current
// node of each route.
type Tick struct {
	TS       int64            `json:"ts"`
	Counters monitor.Counters `json:"counters"`
	// Sample is this second's throughput, appended to the snapshot's window.
	Sample monitor.Sample `json:"sample"`
	// RouteNodes maps a group id to the node it is using, so a node that fails
	// over is visible without a whole snapshot.
	RouteNodes map[string]TickRoute `json:"routeNodes"`
}

// TickRoute is one route's live state.
type TickRoute struct {
	Node         string `json:"node"`
	Delay        int    `json:"delay"`
	FailedNodes  int    `json:"failedNodes"`
}

// Event is one message on the WebSocket stream.
type Event struct {
	// Type is "snapshot", "tick" or "notice".
	Type string `json:"type"`
	// Notice is set when Type is "notice".
	Notice *NoticeEvent `json:"notice,omitempty"`
	// Snapshot is set when Type is "snapshot".
	Snapshot *Snapshot `json:"snapshot,omitempty"`
	// Tick is set when Type is "tick".
	Tick *Tick `json:"tick,omitempty"`
}

// Event type names.
const (
	EventSnapshot = "snapshot"
	EventTick     = "tick"
	EventNotice   = "notice"
)

// NoticeEvent is a transient message for the user, raised by the core itself.
type NoticeEvent struct {
	// Kind is "info" or "warn".
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// ConnectionItem is one live connection.
type ConnectionItem struct {
	ID       string `json:"id"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	// Started is Unix milliseconds.
	Started int64    `json:"started"`
	Chains  []string `json:"chains"`
	Rule    string   `json:"rule"`
	RulePayload string `json:"rulePayload"`
	// Network is "tcp" or "udp".
	Network string `json:"network"`
	Host    string `json:"host"`
	DestIP  string `json:"destIp,omitempty"`
	DestPort string `json:"destPort,omitempty"`
	// Process is the app that opened it, when the platform can say.
	Process string `json:"process,omitempty"`
	// RouteGroup is the group the connection's chain reaches, when Vane can map
	// it back from the outbound name.
	RouteGroup string `json:"routeGroup,omitempty"`
	// SourceIP is the client, which differs from the local machine in gateway
	// use.
	SourceIP string `json:"sourceIp,omitempty"`
}

// ConnectionsView is the connection list.
type ConnectionsView struct {
	UpTotal   int64            `json:"upTotal"`
	DownTotal int64            `json:"downTotal"`
	Items     []ConnectionItem `json:"items"`
}

// ConnectionHistoryView is the recent connection history ledger (including short-lived & closed).
type ConnectionHistoryView struct {
	Items []monitor.ConnRecord `json:"items"`
}

// LogsView is the log list.
type LogsView struct {
	Items []monitor.LogEntry `json:"items"`
}

// RuleTestResult answers "where would this address go".
type RuleTestResult struct {
	Host      string        `json:"host"`
	Matched   *RuleTestHit  `json:"matched,omitempty"`
	GroupID   string        `json:"groupId,omitempty"`
	GroupName string        `json:"groupName,omitempty"`
	Action    config.Action `json:"action"`
	Outbound  string        `json:"outbound,omitempty"`
	// Note explains a partial answer, such as an undecidable GEOIP rule.
	Note string `json:"note,omitempty"`
}

// RuleTestHit names the rule that matched.
type RuleTestHit struct {
	Rule   string `json:"rule"`
	Source string `json:"source"`
}

// SettingsView is the two settings files, as the settings page sees them.
type SettingsView struct {
	General config.GeneralPrefs `json:"general"`
	Local   LocalSettingsView   `json:"local"`
}

// LocalSettingsView is the device-only half, without secrets.
type LocalSettingsView struct {
	MixedPort      int            `json:"mixedPort"`
	AllowLan       bool           `json:"allowLan"`
	TakeoverMethod TakeoverMethod `json:"takeoverMethod"`
	Mode           ProxyMode      `json:"mode"`
	TUNStrictDNS   bool           `json:"tunStrictDns"`
	ThemeOverride  string         `json:"themeOverride"`
	AppRules       []config.AppRule `json:"appRules"`
	// SplitTunnelMode is "exclude" or "include"; the two lists below mean
	// different things depending on it.
	SplitTunnelMode string   `json:"splitTunnelMode"`
	ExcludedApps    []string `json:"excludedApps"`
	IncludedApps    []string `json:"includedApps"`
}

// --- requests ---------------------------------------------------------------

// TakeoverRequest turns takeover on or off.
type TakeoverRequest struct {
	Enabled bool `json:"enabled"`
	// Method may be empty to keep the current one.
	Method TakeoverMethod `json:"method,omitempty"`
}

// ModeRequest switches the engine's mode.
type ModeRequest struct {
	Mode ProxyMode `json:"mode"`
}

// ProviderRequest adds or updates a provider.
type ProviderRequest struct {
	Name        string              `json:"name"`
	Kind        config.ProviderKind `json:"kind"`
	URL         string              `json:"url,omitempty"`
	Links       []string            `json:"links,omitempty"`
	FileName    string              `json:"fileName,omitempty"`
	Enabled     bool                `json:"enabled"`
	UpdateHours int                 `json:"updateHours,omitempty"`
	DialerProxy string              `json:"dialerProxy,omitempty"`
}

// ProviderPatch changes one provider.
type ProviderPatch struct {
	Name        *string   `json:"name,omitempty"`
	URL         *string   `json:"url,omitempty"`
	Links       *[]string `json:"links,omitempty"`
	Enabled     *bool     `json:"enabled,omitempty"`
	UpdateHours *int      `json:"updateHours,omitempty"`
	DialerProxy *string   `json:"dialerProxy,omitempty"`
}

// ProviderImportRequest imports a local file as a file provider.
//
// Content is the file's UTF-8 text, as the picker read it. The core validates it
// (size, encoding, node structure) and answers with the rejected reason rather
// than saving a broken provider; on Android the picker never persists the
// content:// URI, it reads once and sends this.
type ProviderImportRequest struct {
	Name        string `json:"name,omitempty"`
	FileName    string `json:"fileName"`
	Content     string `json:"content"`
	DialerProxy string `json:"dialerProxy,omitempty"`
}

// RouteFilterRequest updates one group's node selection scope and filters.
type RouteFilterRequest struct {
	SelectionMode  string   `json:"selectionMode,omitempty"`
	SelectedNodes  []string `json:"selectedNodes,omitempty"`
	IncludeFilter  string   `json:"includeFilter,omitempty"`
	ExcludeFilter  string   `json:"excludeFilter,omitempty"`
	FilterRegex    bool     `json:"filterRegex,omitempty"`
	ProviderFilter []string `json:"providerFilter,omitempty"`
}

// RouteFilterPreviewRequest asks what a filter would select, before saving it.
//
// GroupID scopes the pool to that group's current providers; the filter fields
// are the draft the user is editing, not necessarily what is saved.
type RouteFilterPreviewRequest struct {
	GroupID        string   `json:"groupId,omitempty"`
	SelectionMode  string   `json:"selectionMode,omitempty"`
	SelectedNodes  []string `json:"selectedNodes,omitempty"`
	IncludeFilter  string   `json:"includeFilter,omitempty"`
	ExcludeFilter  string   `json:"excludeFilter,omitempty"`
	FilterRegex    bool     `json:"filterRegex,omitempty"`
	ProviderFilter []string `json:"providerFilter,omitempty"`
}

// RouteFilterPreview is the answer: how many nodes match, and a sample.
//
// Known is false when the engine has reported no node names yet, in which case
// Matched is not evidence of a zero-hit filter.
type RouteFilterPreview struct {
	Total   int      `json:"total"`
	Matched int      `json:"matched"`
	Sample  []string `json:"sample"`
	Known   bool     `json:"known"`
	// Missing lists selected node names that are not in the current pool, so the
	// editor can grey them and offer to clear them.
	Missing []string `json:"missing"`
	Error   string   `json:"error,omitempty"`
}

// SelectNodeRequest points a route group at one node, or at its automatic group.
type SelectNodeRequest struct {
	// Node is a node name, or one of the automatic targets below.
	Node string `json:"node"`
}

// The automatic targets a selector can be moved to.
const (
	TargetAuto     = "auto"
	TargetFallback = "fallback"
)

// PolicyRequest changes how a group picks its node.
type PolicyRequest struct {
	Policy config.Policy `json:"policy"`
}

// LockRequest turns a group's exit lock on or off.
type LockRequest struct {
	Locked bool `json:"locked"`
}

// ReorderRequest sets the route group order. The list must name every group.
type ReorderRequest struct {
	IDs []string `json:"ids"`
}

// RuleRequest adds a rule to a group.
type RuleRequest struct {
	GroupID string `json:"groupId"`
	Text    string `json:"text"`
	// Drop asks for REJECT-DROP; honoured only in a reject group.
	Drop bool `json:"drop,omitempty"`
}

// RulePatchRequest changes one rule. Only the fields present are applied.
type RulePatchRequest struct {
	Drop *bool `json:"drop,omitempty"`
}

// RejectDropRequest sets a reject group's silent-discard switch.
type RejectDropRequest struct {
	RejectDrop bool `json:"rejectDrop"`
}

// RouteServicesRequest sets the built-in rule services attached to a route group.
type RouteServicesRequest struct {
	Services []string `json:"services"`
}

// RuleAssetsView is the rule data's update state, as the snapshot carries it.
type RuleAssetsView struct {
	// TotalCount is how many files can be refreshed; OverrideCount how many have been.
	TotalCount    int `json:"totalCount"`
	OverrideCount int `json:"overrideCount"`
	Updating      bool `json:"updating"`
	// LastCheckedAt and LastUpdatedAt are Unix milliseconds, 0 if never.
	LastCheckedAt int64  `json:"lastCheckedAt"`
	LastUpdatedAt int64  `json:"lastUpdatedAt"`
	LastError     string `json:"lastError,omitempty"`
}

// RuleAssetsUpdateResult is one update run.
type RuleAssetsUpdateResult struct {
	Checked   int    `json:"checked"`
	Updated   int    `json:"updated"`
	Unchanged int    `json:"unchanged"`
	Failed    int    `json:"failed"`
	UpdatedAt int64  `json:"updatedAt"`
	Error     string `json:"error,omitempty"`
}

// BandwidthProbeStatus is the running bandwidth test.
type BandwidthProbeStatus struct {
	Running   bool   `json:"running"`
	GroupID   string `json:"groupId"`
	Current   string `json:"current"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
}

// BandwidthProbeRequest names one node or one group; exactly one is set.
type BandwidthProbeRequest struct {
	Node    string `json:"node,omitempty"`
	GroupID string `json:"groupId,omitempty"`
}

// BandwidthProbeItem is one node's measurement.
type BandwidthProbeItem struct {
	Node        string `json:"node"`
	BytesPerSec int64  `json:"bytesPerSec"`
	Bytes       int64  `json:"bytes"`
	DurationMs  int64  `json:"durationMs"`
	TestedAt    int64  `json:"testedAt"`
	Error       string `json:"error,omitempty"`
}

// BandwidthProbeResult is a finished (or cancelled) run.
type BandwidthProbeResult struct {
	Results   []BandwidthProbeItem `json:"results"`
	Cancelled bool                 `json:"cancelled"`
	Failed    int                  `json:"failed"`
}

// RuleTestRequest asks where an address would go.
type RuleTestRequest struct {
	Host string `json:"host"`
}

// RuleSetRequest adds an external rule list.
type RuleSetRequest struct {
	Name    string `json:"name"`
	GroupID string `json:"groupId"`
	URL     string `json:"url,omitempty"`
	// Content is a pasted list, for a set with no URL.
	Content string `json:"content,omitempty"`
	Enabled bool   `json:"enabled"`
}

// RuleSetPatch updates a rule set's metadata or enabled flag.
type RuleSetPatch struct {
	Name    *string `json:"name,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
}

// DNSQueryRecord is one answer returned by the engine's DNS resolver.
type DNSQueryRecord struct {
	Name string `json:"name"`
	Type int    `json:"type"`
	TTL  int    `json:"ttl"`
	Data string `json:"data"`
}

// DNSQueryResult is the response of GET /v1/dns/query.
type DNSQueryResult struct {
	Name     string           `json:"name"`
	Type     string           `json:"type"`
	Status   int              `json:"status"`
	Answers  []DNSQueryRecord `json:"answers"`
	IsFakeIP bool             `json:"isFakeIp"`
}

// LocalSettingsPatch changes the device-only settings. Only the fields present
// are applied, which is what lets a settings page save one field at a time.
type LocalSettingsPatch struct {
	MixedPort     *int    `json:"mixedPort,omitempty"`
	AllowLan      *bool   `json:"allowLan,omitempty"`
	TUNStrictDNS  *bool   `json:"tunStrictDns,omitempty"`
	ThemeOverride *string `json:"themeOverride,omitempty"`
	// The split-tunnel fields are pointers to distinguish "leave it" from
	// "set it to empty": clearing the list is a real edit a settings page makes.
	SplitTunnelMode *string   `json:"splitTunnelMode,omitempty"`
	ExcludedApps    *[]string `json:"excludedApps,omitempty"`
	IncludedApps    *[]string `json:"includedApps,omitempty"`
}

// SharedSettingsPatch changes the synced preferences.
type SharedSettingsPatch struct {
	SpeedTestIntervalSec *int    `json:"speedTestIntervalSec,omitempty"`
	SpeedTestConcurrency *int    `json:"speedTestConcurrency,omitempty"`
	LogLevel             *string `json:"logLevel,omitempty"`
	Theme                *string `json:"theme,omitempty"`
	Language             *string `json:"language,omitempty"`
	AutoUpdateAssets     *bool   `json:"autoUpdateAssets,omitempty"`
	AutoAvoidBadExit     *string `json:"autoAvoidBadExit,omitempty"`
}

// ErrorResponse is what a failed request returns, so the UI can show the reason
// rather than a status code.
type ErrorResponse struct {
	Error string `json:"error"`
}

// OKResponse acknowledges a change that has nothing else to say.
type OKResponse struct {
	OK bool `json:"ok"`
	// Added is how many items a bulk action changed, for the one that reports it
	// (the UWP loopback exemption). Zero is a normal answer: it means the machine was
	// already in the state the caller wanted.
	Added int `json:"added,omitempty"`
}

// WarningResponse acknowledges a change that worked but has something to say,
// such as a lock that cannot be enforced.
type WarningResponse struct {
	OK      bool   `json:"ok"`
	Warning string `json:"warning,omitempty"`
}
