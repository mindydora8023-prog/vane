/**
 * Vane's local API contract — FROZEN for Phase 1B.
 *
 * This file is the Windows UI's view of the core. It is checked against
 * `core/api/types.go` by `core/api/contract_test.go`, which fails on any field
 * the two sides disagree about, in either direction: a field the UI reads and the
 * core does not send, or a field the core sends and the UI silently drops.
 *
 * Rules for changing it:
 *
 *   1. Change `core/api/types.go` first, then this file, then run
 *      `go test ./api/`.
 *   2. Adding a field is a change to both. Removing one is a change to both plus
 *      a migration note, because a UI build that predates the removal will read
 *      `undefined` where it expected a value.
 *   3. Never widen a union here that the core does not also produce. A string the
 *      core never sends is a case the UI will never exercise, which means it is
 *      dead code that looks live.
 */

/** The one status light. */
export type HealthState = 'untaken' | 'ok' | 'degraded' | 'error'

/** A proxy entry's measured state, not its switch position. */
export type EntryStatus = 'unused' | 'active' | 'tampered' | 'error'

/** How traffic reaches Vane. */
export type TakeoverMethod = 'system-proxy' | 'tun'

/**
 * What the platform that reported this snapshot can do.
 *
 * The Android and Windows UIs render one document, so each hides the mechanisms the
 * other does not have. These flags are the only thing a client may key that on; guessing
 * from the platform name would go stale the moment a third platform appears.
 */
export interface PlatformCapabilities {
  platform: string
  systemProxy: boolean
  windowsService: boolean
  uwpLoopback: boolean
  mcp: boolean
  appSplitTunnel: boolean
  vpnConsent: boolean
}

/** The engine's own mode. */
export type ProxyMode = 'rule' | 'global' | 'direct'

/** What a route group does with the traffic its rules recognise. */
export type Action = 'proxy' | 'direct' | 'reject'

/** How a proxied route group picks its node. */
export type Policy = 'auto' | 'fallback' | 'fixed'

/** Where a provider's nodes come from. */
export type ProviderKind = 'subscription' | 'file' | 'inline'

/** One thing worth telling the user. */
export interface AlertView {
  code: string
  severity: 'info' | 'warning' | 'critical'
  message: string
  action: 'repair_sysproxy' | 'restart_engine' | 'open_providers' | 'pick_node' | ''
  groupId?: string
}

/** The takeover switch and what it is doing. */
export interface TakeoverView {
  enabled: boolean
  method: TakeoverMethod
  engineRunning: boolean
  engineError: string
  mixedPort: number
  proxyBackend: string
  noSystemProxy: boolean
}

/** One way traffic can reach Vane, with its measured state. */
export interface EntryView {
  kind: string
  label: string
  status: EntryStatus
  detail: string
  server?: string
}

/** A subscription's quota. */
export interface UsageView {
  used: number
  total: number
  remaining: number
  expireAt: number
}

/** One node source. */
export interface ProviderView {
  id: string
  name: string
  kind: ProviderKind
  enabled: boolean
  url?: string
  links?: string[]
  nodeCount: number
  usage: UsageView
  fetchedAt: number
  lastError?: string
  hasImportedRouting: boolean
  updateHours: number
  dialerProxy?: string
}

/** One node as a route group sees it. */
export interface NodeView {
  name: string
  provider?: string
  delay: number
  failed: boolean
  selected: boolean
  /** True when the site answered 401/403: the node works, the site refuses it. */
  refused?: boolean
  /** The answer the last probe got, 0 when there was none. */
  httpStatus?: number
  exitCountry?: string
  exitColo?: string
  exitIp?: string
  exitWarp?: boolean
  /** "probe", "name" or "unknown": measured or guessed. */
  exitSource?: string
  /** True while an exit verification for this node is in flight. */
  exitProbing?: boolean
  bandwidthBps?: number
  bandwidthAt?: number
  bandwidthError?: string
  bandwidthProbing?: boolean
}

/** One built-in rule set a group uses. */
export interface ServiceView {
  id: string
  name: string
}

/** One of the user's rules. */
export interface RuleView {
  id: string
  text: string
  type: string
  value: string
  resolve: boolean
  disabled: boolean
  drop?: boolean
  shadowedReason?: string
}

/** One external rule list. */
export interface RuleSetView {
  id: string
  name: string
  groupId: string
  enabled: boolean
  url?: string
  ruleCount: number
  skipped: number
  updatedAt: number
  lastError?: string
}

/** One route group: what it recognises and where it sends it. */
export interface RouteView {
  id: string
  name: string
  action: Action
  policy: Policy
  targetUrl: string
  expectedStatus?: string
  /**
   * The status that means the site refused this node's location. Empty means 403 only.
   *
   * Separate from expectedStatus because the two are not opposites: an API answers 401
   * to a request with no key, so 401 is expected and a healthy answer, not a refusal.
   */
  refusedStatus?: string
  outbound: string
  ruleCount: number
  nodes: NodeView[]
  currentNode: string
  currentDelay: number
  locked: boolean
  lockEffective: boolean
  lockWarning?: string
  services: ServiceView[]
  rules: RuleView[]
  ruleSets: RuleSetView[]
  builtin: boolean
  rejectDrop?: boolean
  failedNodes: number
  /** "all" | "include" | "exclude": the primary node-picking model. */
  selectionMode: string
  /** Exact node names picked in include/exclude mode. */
  selectedNodes: string[]
  /** Every node the group's providers hold, before selection narrows it. */
  poolNodes: NodeView[]
  /** The advanced selectors; filterRegex makes them raw expressions. */
  includeFilter: string
  excludeFilter: string
  filterRegex: boolean
  /** Limits which providers the group draws nodes from; empty means all. */
  providerFilter: string[]
  /** How many of the group's pooled nodes the filter passes right now. */
  matchedNodes: number
}

/** One second of throughput. */
export interface SpeedSample {
  ts: number
  upBps: number
  downBps: number
}

/** Today's and this run's totals. */
export interface Counters {
  upToday: number
  downToday: number
  upRun: number
  downRun: number
  activeConns: number
}

/** The choice a conflict asks for. */
export interface SyncConflictView {
  remoteDevice: string
  remoteTime: number
  localHash: string
  remoteHash: string
}

/** The machine's own network: the LAN and any overlay, kept direct. */
export interface DevNetView {
  enabled: boolean
  tailscaleRunning: boolean
  /** The MagicDNS suffix, "" when MagicDNS is off or absent. */
  tailscaleSuffix?: string
  peerCount: number
  /** How many LAN entries are kept out of the tunnel. */
  lanBypassCount: number
  /** How many DIRECT rules the overlay contributes. */
  ruleCount: number
  /** LAN/overlay entries excluded from proxying. */
  bypass?: string[]
  /** DIRECT rule lines contributed by the overlay. */
  rules?: string[]
}

/** The UWP loopback exemption state. */
export interface UWPLoopbackView {
  supported: boolean
  total: number
  exempted: number
  error?: string
}

/**
 * The phone's own Tailscale client, as the snapshot carries it.
 *
 * There is no credential field on purpose: what a page needs to know is whether one is
 * stored, and that is a boolean. The key itself never crosses the API in either
 * direction.
 */
export interface TailnetSummary {
  /** False on every platform without the client, so a page can hide the section. */
  supported: boolean
  enabled: boolean
  /** The node name this phone registers as. */
  hostname: string
  /** The tailnet's MagicDNS suffix, "" until the user records it. */
  suffix: string
  credentialStored: boolean
  /** True when the compiled config actually carries the tailnet outbound. */
  active: boolean
  error?: string
}

/** The summary plus the answer to "where is this phone on the tailnet". */
export interface TailnetView {
  supported: boolean
  enabled: boolean
  hostname: string
  suffix: string
  credentialStored: boolean
  active: boolean
  error?: string
  /** One of off, waiting-credential, no-suffix, engine-stopped, running, error, unsupported. */
  status: string
  /** The address MagicDNS answered for this node. */
  selfIp?: string
  /** Set when the Android service has to re-establish its tunnel for the change to apply. */
  needsTunnelRebuild?: boolean
}

/** Sets the switch, the node name and the suffix. */
export interface TailnetPrefsRequest {
  enabled: boolean
  hostname?: string
  suffix?: string
}

/** Carries an auth key in; nothing carries one out. */
export interface TailnetKeyRequest {
  authKey: string
}

/** vane-service's registration and pipe state. */
export interface ServiceStatusView {
  installed: boolean
  running: boolean
  /** True when the pipe answered: the service is reachable now. */
  pipeReady: boolean
  version?: string
  error?: string
}

/** Where a node appears from. */
export interface ExitProbeResult {
  node: string
  country?: string
  colo?: string
  ip?: string
  warp?: boolean
  /** "probe", "name" or "unknown". */
  source: string
  at: number
}

/** Asks for a speed test. */
export interface SpeedProbeRequest {
  /** One group's nodes; "" means every proxy group. */
  groupId?: string
}

/** Asks where one node exits. */
export interface ExitProbeRequest {
  node: string
}

/** Asks to verify exit info for a route group or explicit list of nodes. */
export interface ExitBatchRequest {
  groupId?: string
  nodes?: string[]
  force?: boolean
}

/** Batch exit verification outcomes. */
export interface ExitBatchResult {
  results: ExitProbeResult[]
  failed: number
}

/** Sends one program's traffic to one route group. */
export interface AppRuleRequest {
  groupId: string
  process: string
}

/** The WebDAV state. */
export interface SyncView {  configured: boolean
  status: string
  lastSyncAt: number
  remoteHash: string
  baseHash: string
  conflict?: SyncConflictView
  canUndo: boolean
  lastMessage?: string
}

/** The WebDAV setup, without any secret. */
export interface SyncConfigView {
  configured: boolean
  url?: string
  remotePath?: string
  username?: string
  deviceName?: string
  autoSync: boolean
  /** Whether a password is stored. The value itself is never sent. */
  hasPassword: boolean
  /** Whether the snapshot passphrase is stored. */
  hasPassphrase: boolean
  /** How the secrets are protected, e.g. "dpapi". */
  backend: string
}

/**
 * Sets up sync. An empty password or passphrase keeps the stored one, so the page can save
 * an unrelated edit without the secret making a round trip.
 */
export interface SyncConfigRequest {
  url: string
  remotePath?: string
  username?: string
  /** Leave empty to keep the stored password. */
  password?: string
  /** Leave empty to keep the stored passphrase. */
  passphrase?: string
  deviceName?: string
  autoSync?: boolean
}

/** Settles a conflict by keeping one side. */
export interface SyncResolveRequest {
  /** "local" or "remote". */
  choice: string
}

/** One difference between the local config and the cloud backup. */
export interface SyncDiffItem {
  section: string
  kind: string
  name: string
  localSummary?: string
  remoteSummary?: string
}

/** Counts of diff items by change kind. */
export interface SyncDiffSummary {
  added: number
  changed: number
  removed: number
}

/** Remote backup metadata and diff against local shared configuration. */
export interface SyncRestorePreview {
  found: boolean
  same: boolean
  remoteDevice?: string
  remoteTime?: number
  localHash?: string
  remoteHash?: string
  summary: SyncDiffSummary
  items: SyncDiffItem[]
}

export type SyncRestoreMode = 'merge' | 'overwrite'

/** Chooses how to restore a remote backup ("merge" or "overwrite"). */
export interface SyncRestoreRequest {
  mode: string
}

/** One MCP tool call waiting for a person. */
export interface MCPApprovalView {
  id: string
  tool: string
  summary: string
  /** The redacted call, so the dialog can show what would happen. */
  arguments?: unknown
  /** Unix milliseconds. */
  createdAt: number
  /** Unix milliseconds. A request past this has been refused. */
  expiresAt: number
}

/** One MCP tool and the policy in force. */
export interface MCPToolPolicyView {
  name: string
  default: string
  effective: string
  summary?: string
  description: string
}

/** The whole MCP policy table. */
export interface MCPPolicyView {
  tools: MCPToolPolicyView[]
  /** Whether a window is open to approve a request. */
  activeUi: boolean
}

/** Changes one tool's policy. */
export interface MCPPolicyUpdateRequest {
  tool: string
  /** "allow", "ask" or "deny". */
  policy: string
}

/** Asks the core to run one tool. */
export interface MCPCallRequest {
  tool: string
  arguments?: Record<string, unknown>
}

/** A tool's result, already redacted. */
export interface MCPCallResponse {
  result?: unknown
  error?: string
}

/** Answers a pending approval request. */
export interface MCPApprovalDecisionRequest {
  approve: boolean
}

/** Everything the first screen needs. */
export interface Snapshot {
  /** Identifies this core run; a change means the process was replaced. */
  instanceId: string
  revision: number
  generatedAt: number
  version: string
  /** What this platform can do, so a client hides what it cannot. */
  capabilities: PlatformCapabilities
  health: HealthState
  alerts: AlertView[]
  takeover: TakeoverView
  mode: ProxyMode
  entries: EntryView[]
  providers: ProviderView[]
  routes: RouteView[]
  serviceCatalog: ServiceView[]
  counters: Counters
  speed: SpeedSample[]
  sync: SyncView
  /** The machine's own network, kept direct. */
  devnet: DevNetView
  /** The phone's own Tailscale client; unsupported everywhere else. */
  tailnet: TailnetSummary
  /** The UWP loopback exemption state. */
  uwpLoopback: UWPLoopbackView
  /** vane-service's state, which is what makes TUN possible. */
  service: ServiceStatusView
  /**
   * MCP tool calls waiting for a person to approve them.
   *
   * They arrive in the snapshot rather than in a separate poll, so a client that holds the
   * state also holds the request: a dialog that arrived one poll late would be a dialog a
   * person has to be asked twice.
   */
  mcpApprovals: MCPApprovalView[]
  lockEffective: boolean
  lockWarning: string
  importedRouting: string
  ruleAssets: RuleAssetsView
  bandwidthProbe: BandwidthProbeStatus
}

/** One route's live state, in a tick. */
export interface TickRoute {
  node: string
  delay: number
  failedNodes: number
}

/** The once-a-second update. */
export interface Tick {
  ts: number
  counters: Counters
  sample: SpeedSample
  routeNodes: Record<string, TickRoute>
}

/** One message on the WebSocket stream. */
export interface Event {
  type: 'snapshot' | 'tick' | 'notice'
  notice?: NoticeEvent
  snapshot?: Snapshot
  tick?: Tick
}

/** A transient message raised by the core. */
export interface NoticeEvent {
  kind: 'info' | 'warn'
  text: string
}

/** One live connection. */
export interface ConnectionItem {
  id: string
  upload: number
  download: number
  started: number
  chains: string[]
  rule: string
  rulePayload: string
  network: string
  host: string
  destIp?: string
  destPort?: string
  process?: string
  routeGroup?: string
  sourceIp?: string
}

/** The connection list. */
export interface ConnectionsView {
  upTotal: number
  downTotal: number
  items: ConnectionItem[]
}

/** One entry in the rolling connection history ledger. */
export interface ConnectionHistoryItem {
  id: string
  upload: number
  download: number
  started: number
  closedAt?: number
  durationMs: number
  active: boolean
  chains: string[]
  rule: string
  rulePayload: string
  network: string
  host: string
  destIp?: string
  destPort?: string
  process?: string
  routeGroup?: string
  sourceIp?: string
  error?: string
  source: string
}

/** The connection history ledger. */
export interface ConnectionHistoryView {
  items: ConnectionHistoryItem[]
}

/** One engine log line. */
export interface LogEntry {
  ts: number
  level: string
  payload: string
}

/** The log list. */
export interface LogsView {
  items: LogEntry[]
}

/** The rule that decided an address. */
export interface RuleTestHit {
  rule: string
  source: string
}

/** Where an address would go. */
export interface RuleTestResult {
  host: string
  matched?: RuleTestHit
  groupId?: string
  groupName?: string
  action: Action
  outbound?: string
  note?: string
}

/** The device-only half of the settings, without secrets. */
export interface LocalSettingsView {
  mixedPort: number
  allowLan: boolean
  takeoverMethod: TakeoverMethod
  mode: ProxyMode
  tunStrictDns: boolean
  themeOverride: string
  appRules: AppRule[]
  /** 'exclude' or 'include'; the two lists below mean different things depending on it. */
  splitTunnelMode: string
  excludedApps: string[]
  includedApps: string[]
}

/** Sends one program's traffic to one route group. Local only. */
export interface AppRule {
  groupId: string
  process: string
  disabled?: boolean
}

/** The preferences that follow the user between devices. */
export interface GeneralPrefs {
  speedTestIntervalSec: number
  speedTestConcurrency: number
  logLevel: string
  theme: string
  language: string
  autoUpdateAssets: boolean
  autoAvoidBadExit?: string
}

/** The two settings files, as the settings page sees them. */
export interface SettingsView {
  general: GeneralPrefs
  local: LocalSettingsView
}

/** Turns takeover on or off. */
export interface TakeoverRequest {
  enabled: boolean
  method?: TakeoverMethod
}

/** Switches the engine's mode. */
export interface ModeRequest {
  mode: ProxyMode
}

/** Adds or updates a provider. */
export interface ProviderRequest {
  name: string
  kind: ProviderKind
  url?: string
  links?: string[]
  fileName?: string
  enabled: boolean
  updateHours?: number
  dialerProxy?: string
}

/** Changes one provider. */
export interface ProviderPatch {
  name?: string
  url?: string
  links?: string[]
  enabled?: boolean
  updateHours?: number
  dialerProxy?: string
}

/** Imports a local file as a file provider. Content is the file's UTF-8 text. */
export interface ProviderImportRequest {
  name?: string
  fileName: string
  content: string
  dialerProxy?: string
}

/** Updates one group's node selection. */
export interface RouteFilterRequest {
  selectionMode?: string
  selectedNodes?: string[]
  includeFilter?: string
  excludeFilter?: string
  filterRegex?: boolean
  providerFilter?: string[]
}

/** Asks what a draft selection would pick, before saving it. */
export interface RouteFilterPreviewRequest {
  groupId?: string
  selectionMode?: string
  selectedNodes?: string[]
  includeFilter?: string
  excludeFilter?: string
  filterRegex?: boolean
  providerFilter?: string[]
}

/** How many nodes a draft selection matches, with a sample and stale names. */
export interface RouteFilterPreview {
  total: number
  matched: number
  /** Always present; empty when nothing matches. */
  sample: string[]
  /** False when the engine has reported no nodes yet. */
  known: boolean
  /** Selected names not in the current pool (stale). */
  missing: string[]
  error?: string
}

/** Points a route group at one node, or at its automatic group. */
export interface SelectNodeRequest {
  node: string
}

/** Changes how a group picks its node. */
export interface PolicyRequest {
  policy: Policy
}

/** Turns a group's exit lock on or off. */
export interface LockRequest {
  locked: boolean
}

/** Sets the route group order: the list is the priority. */
export interface ReorderRequest {
  ids: string[]
}

/** Adds a rule to a group. */
export interface RuleRequest {
  groupId: string
  text: string
  drop?: boolean
}

/** Changes one rule; only fields present are applied. */
export interface RulePatchRequest {
  drop?: boolean
}

/** Switches a reject group between REJECT and REJECT-DROP. */
export interface RejectDropRequest {
  rejectDrop: boolean
}

/** Replaces the built-in rule services attached to a route group. */
export interface RouteServicesRequest {
  services: string[]
}

/** Online rule-data refresh status. */
export interface RuleAssetsView {
  totalCount: number
  overrideCount: number
  updating: boolean
  lastCheckedAt: number
  lastUpdatedAt: number
  lastError?: string
}

/** Result of one rule-data refresh. */
export interface RuleAssetsUpdateResult {
  checked: number
  updated: number
  unchanged: number
  failed: number
  updatedAt: number
  error?: string
}

/** Progress of the active bandwidth test. */
export interface BandwidthProbeStatus {
  running: boolean
  groupId: string
  current: string
  completed: number
  total: number
}

/** Starts a bandwidth test on one node or one route group. */
export interface BandwidthProbeRequest {
  node?: string
  groupId?: string
}

/** One node's bandwidth measurement. */
export interface BandwidthProbeItem {
  node: string
  bytesPerSec: number
  bytes: number
  durationMs: number
  testedAt: number
  error?: string
}

/** Summary of a finished or cancelled bandwidth test. */
export interface BandwidthProbeResult {
  results: BandwidthProbeItem[]
  cancelled: boolean
  failed: number
}

/** Asks where an address would go. */
export interface RuleTestRequest {
  host: string
}

/** Adds an external rule list. */
export interface RuleSetRequest {
  name: string
  groupId: string
  url?: string
  content?: string
  enabled: boolean
}

/** Updates an external rule list's metadata or enabled flag. */
export interface RuleSetPatch {
  name?: string
  enabled?: boolean
}

/** One DNS answer record from the engine resolver. */
export interface DNSQueryRecord {
  name: string
  type: number
  ttl: number
  data: string
}

/** Result of GET /v1/dns/query. */
export interface DNSQueryResult {
  name: string
  type: string
  status: number
  answers: DNSQueryRecord[]
  isFakeIp: boolean
}

/** Changes the device-only settings, one field at a time. */
export interface LocalSettingsPatch {
  mixedPort?: number
  allowLan?: boolean
  tunStrictDns?: boolean
  themeOverride?: string
  splitTunnelMode?: string
  /** Pointers on the Go side: an empty array is a real edit, not "leave it". */
  excludedApps?: string[]
  includedApps?: string[]
}

/** Changes the synced preferences, one field at a time. */
export interface SharedSettingsPatch {
  speedTestIntervalSec?: number
  speedTestConcurrency?: number
  logLevel?: string
  theme?: string
  language?: string
  autoUpdateAssets?: boolean
  autoAvoidBadExit?: string
}

/** Reply from sync exchange / conflict resolution. */
export interface SyncRunResponse {
  ok: boolean
  pulled: boolean
}

/** Reply from restoring a WebDAV backup. */
export interface SyncRestoreResponse {
  ok: boolean
  applied: boolean
}

/** What a failed request returns. */
export interface ErrorResponse {
  error: string
}

/** Acknowledges a change with nothing else to say. */
export interface OKResponse {
  ok: boolean
  /** How many items a bulk action changed, for the one that reports it. */
  added?: number
}

/** Acknowledges a change that worked but has something to say. */
export interface WarningResponse {
  ok: boolean
  warning?: string
}

/** The automatic targets a selector can be moved to. */
export const TargetAuto = 'auto'
export const TargetFallback = 'fallback'
