export type TabKey = 'proxy' | 'connections' | 'config';
export type TakeoverMethod = 'system-proxy' | 'tun';
export type RoutingMode = 'rule' | 'global' | 'direct';
export type ThemePref = 'system' | 'light' | 'dark';
export type EffectiveTheme = 'light' | 'dark';

export interface UsageInfo {
  upload: number;
  download: number;
  total: number;
  expire: number;
}

export interface ProviderView {
  id: string;
  name: string;
  badge: string;
  url: string;
  redactedUrl?: string;
  enabled: boolean;
  update?: string;
  nodeCount: number;
  skippedCount?: number;
  updatedAt?: string;
  lastAttemptAt?: string;
  lastError?: string;
  usage: UsageInfo;
}

export interface ExitInfo {
  nodeTag: string;
  ip: string;
  country: string;
  colo?: string;
  warp?: string;
  checkedAt: number;
}

export interface NodeStatusView {
  tag: string;
  id: string;
  name: string;
  sourceId: string;
  sourceBadge: string;
  protocol: string;
  region: string;
  latencyMs?: number;
  exit?: ExitInfo;
}

export interface GroupView {
  id: string;
  name: string;
  type: 'selector' | 'urltest' | 'detour' | 'chain' | string;
  builtin?: boolean;
  mode?: 'include' | 'exclude' | string;
  configuredNodes?: string[];
  members?: string[];
  selected?: string;
  node?: string;
  via?: string;
}

export interface RouteView {
  index: number;
  group?: string;
  ruleCount?: number;
  match?: string[];
  exclude?: string[];
  configuredTarget: string;
  effectiveTarget: string;
  action: 'route' | 'reject' | 'skipped' | string;
  degraded?: boolean;
  disabled?: boolean;
  skipped?: boolean;
  skipReason?: string;
}

export interface RouteRulesPage {
  index: number;
  target: string;
  total: number;
  matched: number;
  offset: number;
  limit: number;
  query?: string;
  rules: string[];
  truncated: boolean;
}

export interface RuleSummaryTarget {
  target: string;
  count: number;
}

export interface RuleTableSummary {
  total: number;
  enabled: number;
  targets?: RuleSummaryTarget[];
}

export interface RuleRow {
  index: number;
  value: string;
  to: string;
  disabled?: boolean;
}

export interface RuleTablePage {
  total: number;
  matched: number;
  offset: number;
  limit: number;
  query?: string;
  target?: string;
  rules: RuleRow[];
  truncated: boolean;
}

export interface RulesetSourceSummary {
  name: string;
  count: number;
}

export interface BuiltinRuleItem {
  token: string;
  source: string;
  excluded?: boolean;
}

export interface RouteProbeVerdict {
  status: 'matched' | 'excluded' | 'unmatched' | string;
  matchedToken?: string;
  suggestedToken?: string;
}

export interface RouteInspectView {
  index: number;
  match: string[];
  baseRulesets?: string[];
  addedRules?: string[];
  excludedRules?: string[];
  builtinTotal: number;
  filteredTotal: number;
  sources?: RulesetSourceSummary[];
  query?: string;
  probe?: RouteProbeVerdict;
  builtinItems?: BuiltinRuleItem[];
}

export interface InlineNodeConfig {
  id: string;
  name?: string;
  badge?: string;
  uri?: string;
  enabled?: boolean;
}

export interface OutboundGroupConfig {
  id: string;
  name?: string;
  type: string;
  mode?: 'include' | 'exclude' | string;
  nodes?: string[];
  providers?: string[];
  regions?: string[];
  filter?: string;
  exclude?: string;
  node?: string;
  via?: string;
}

export interface OutboundGroupInput {
  id: string;
  name?: string;
  type: 'auto' | 'select' | 'detour' | 'chain' | string;
  mode?: 'include' | 'exclude' | string;
  nodes?: string[];
  providers?: string[];
  regions?: string[];
  filter?: string;
  exclude?: string;
  node?: string;
  via?: string;
}

export interface ProviderConfig {
  id: string;
  name?: string;
  badge?: string;
  url: string;
  enabled?: boolean;
  update?: string;
}

export interface DeclarativeConfig {
  providers?: ProviderConfig[];
  nodes?: InlineNodeConfig[];
  outbounds?: OutboundGroupConfig[];
  routes?: Array<{ match: string[]; exclude?: string[]; to: string; disabled?: boolean }>;
}

export interface WebDAVLocal {
  url?: string;
  username?: string;
  autoSync: boolean;
  lastETag?: string;
  lastBaseSha256?: string;
}

export interface LocalConfig {
  mixedPort: number;
  allowLan: boolean;
  takeoverEnabled: boolean;
  takeoverMethod: TakeoverMethod;
  mode: RoutingMode;
  mainOutbound: string;
  selected?: Record<string, string>;
  mcpAllowWrite: boolean;
  theme: ThemePref;
  webdav: WebDAVLocal;
}

export interface SpeedSample {
  timestamp: number;
  upBps: number;
  downBps: number;
}

export interface TrafficSnapshot {
  upBps: number;
  downBps: number;
  sessionUp: number;
  sessionDown: number;
  todayDate: string;
  todayUp: number;
  todayDown: number;
  history: SpeedSample[];
  activeConns: number;
}

export interface SysProxyStatus {
  supported: boolean;
  noSystemProxy?: boolean;
  state: 'unused' | 'active' | 'tampered' | string;
  enabled: boolean;
  server?: string;
}

export interface HostNetwork {
  tailscaleActive: boolean;
  tailscaleInterface?: string;
  tailscaleIPv4?: string;
  magicDnsSuffix?: string;
  tunExcludePrefixes?: string[];
  lanCIDRs?: string[];
}

export interface SyncStateSnapshot {
  configured: boolean;
  hasSecrets: boolean;
  baseUrl?: string;
  remotePath?: string;
  username?: string;
  deviceName?: string;
  lastBaseSha256?: string;
  lastEtag?: string;
  lastSyncAt?: number;
  lastRemoteDevice?: string;
  localSha256?: string;
}

export interface SnapshotView {
  version: string;
  platform: string;
  dev: boolean;
  noSystemProxy: boolean;
  running: boolean;
  startedAt?: string;
  mainOutbound: string;
  tunEnabled: boolean;
  fakeIpEnabled: boolean;
  tailscaleMode?: string;
  local: LocalConfig;
  config: DeclarativeConfig;
  providers: ProviderView[];
  groups: GroupView[];
  nodes: NodeStatusView[];
  routes: RouteView[];
  ruleTable?: RuleTableSummary;
  warnings?: string[];
  traffic: TrafficSnapshot;
  sysProxy: SysProxyStatus;
  hostNet: HostNetwork;
  sync: SyncStateSnapshot;
}

export interface TickView {
  running: boolean;
  timestamp: number;
  upBps: number;
  downBps: number;
  sessionUp: number;
  sessionDown: number;
  todayUp: number;
  todayDown: number;
  activeConns: number;
}

export interface ConnectionRecord {
  id: string;
  network: string;
  protocol: string;
  inbound: string;
  source: string;
  destination: string;
  domain?: string;
  ip?: string;
  port: number;
  app?: string;
  processPath?: string;
  rule: string;
  chains: string[];
  outbound: string;
  upload: number;
  download: number;
  startedAt: string;
  closedAt?: string;
  active: boolean;
}

export interface ConnectionsView {
  active: ConnectionRecord[];
  closed: ConnectionRecord[];
}

export interface UWPStatus {
  supported: boolean;
  total: number;
  exempted: number;
  error?: string;
}

export interface WindowsServiceStatus {
  serviceName: string;
  installed: boolean;
  running: boolean;
  legacyV1Running: boolean;
  installCommand: string;
}

export interface ConflictError {
  remoteDevice: string;
  remoteUpdatedAt: number;
  localSha256: string;
  remoteSha256: string;
  baseSha256?: string;
}

export interface SyncResult {
  action: 'none' | 'pushed' | 'pulled' | string;
  localSha256?: string;
  remoteSha256?: string;
  etag?: string;
  remoteDevice?: string;
  remoteUpdatedAt?: number;
  backupWritten?: boolean;
  backupPath?: string;
}

export interface SyncOutcome {
  result?: SyncResult;
  conflict?: ConflictError;
}

export interface YAMLCheckResult {
  valid: boolean;
  error?: string;
}

export interface DaemonStatePayload {
  connected: boolean;
  pipeName: string;
  dev: boolean;
  error?: string;
}

export interface BootstrapState {
  version: string;
  dev: boolean;
  pipeName: string;
  connected: boolean;
  daemonError?: string;
  themePref: ThemePref;
  effectiveTheme: EffectiveTheme;
  autoStart: boolean;
  snapshot?: SnapshotView;
  uwp: UWPStatus;
  service?: WindowsServiceStatus;
}

export interface ProviderInput {
  id: string;
  name: string;
  badge: string;
  url: string;
  enabled: boolean;
  update: string;
}

export interface SyncConfigInput {
  baseUrl: string;
  remotePath: string;
  username: string;
  deviceName: string;
  password: string;
  passphrase: string;
  autoSync: boolean;
}
