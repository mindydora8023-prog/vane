/**
 * The HTTP and WebSocket client for Vane's local API.
 *
 * Everything here is typed by `types.ts`, which is frozen and checked against the
 * Go side by `core/api/contract_test.go`. Nothing in this file invents a field.
 *
 * The connection is discovered at startup: the shell either finds a running core or
 * starts one, and hands this module `{ endpoint, token, managed }`. The token is
 * never logged, never put in a URL that is logged, and never stored outside memory.
 */

import { invoke } from '@tauri-apps/api/core'
import type {
  AppRule,
  BandwidthProbeRequest,
  BandwidthProbeResult,
  ConnectionHistoryView,
  ConnectionsView,
  DNSQueryResult,
  DevNetView,
  Event,
  ExitBatchRequest,
  ExitBatchResult,
  ExitProbeResult,
  LocalSettingsPatch,
  LogsView,
  MCPApprovalDecisionRequest,
  MCPPolicyUpdateRequest,
  MCPPolicyView,
  ModeRequest,
  OKResponse,
  PolicyRequest,
  ProviderImportRequest,
  ProviderPatch,
  ProviderRequest,
  ProviderView,
  RejectDropRequest,
  RouteServicesRequest,
  ReorderRequest,
  RouteFilterPreview,
  RouteFilterPreviewRequest,
  RouteFilterRequest,
  RuleAssetsUpdateResult,
  RulePatchRequest,
  RuleRequest,
  RuleSetPatch,
  RuleSetRequest,
  RuleSetView,
  RuleTestResult,
  RuleView,
  SelectNodeRequest,
  ServiceStatusView,
  SettingsView,
  SharedSettingsPatch,
  Snapshot,
  SyncConfigRequest,
  SyncConfigView,
  SyncResolveRequest,
  SyncRestoreMode,
  SyncRestorePreview,
  SyncRestoreRequest,
  SyncRestoreResponse,
  SyncRunResponse,
  WarningResponse,
} from './types'

/** What the shell tells us about the core it found or started. */
export interface CoreConnection {
  endpoint: string
  token: string
  /** True when this app started the core and is therefore responsible for it. */
  managed: boolean
}

let connection: CoreConnection | null = null
let inflightConnect: Promise<CoreConnection> | null = null

/** How long the webview waits for the shell to find or start a core. */
const CONNECT_TIMEOUT_MS = 22_000
const CONNECT_POLL_MS = 200

/** inTauri is true when this page is running inside the Tauri webview. */
function inTauri(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

const sleep = (ms: number) => new Promise<void>((resolve) => window.setTimeout(resolve, ms))

/** asMessage turns whatever `invoke` rejected with into a readable line. */
function asMessage(error: unknown): string {
  if (typeof error === 'string' && error.trim()) return error
  if (error instanceof Error && error.message) return error.message
  return '无法连接本地核心'
}

/**
 * connect discovers the core through the Tauri shell.
 *
 * The shell starts the engine on a background thread, so the first few polls answer
 * "not yet". Polling instead of reading once is what makes a cold start orderly: the
 * window paints immediately, and the UI switches to live data when the core is up
 * rather than failing on the first call and staying failed.
 *
 * A backend error is rethrown, not swallowed: silently falling back to a tokenless
 * endpoint would produce a UI that looks connected and can never load anything.
 *
 * In a plain browser (`pnpm dev` without Tauri) there is no shell to ask, so the
 * fixed dev endpoint without a token is returned. That path exists only to work on
 * layout, and it cannot drive a real core because it has no token.
 */
export async function connect(): Promise<CoreConnection> {
  if (connection) return connection
  if (inflightConnect) return inflightConnect

  inflightConnect = (async () => {
    if (!inTauri()) {
      connection = { endpoint: '127.0.0.1:17890', token: '', managed: false }
      return connection
    }

    const deadline = Date.now() + CONNECT_TIMEOUT_MS
    while (Date.now() < deadline) {
      let found: CoreConnection | null
      try {
        found = await invoke<CoreConnection | null>('get_core_connection')
      } catch (error) {
        throw new Error(asMessage(error))
      }
      if (found) {
        connection = found
        return connection
      }
      await sleep(CONNECT_POLL_MS)
    }
    throw new Error('等待本地核心启动超时；请检查 vane-core 是否被拦截。')
  })()

  try {
    return await inflightConnect
  } finally {
    inflightConnect = null
  }
}

/** resetConnection clears cached connection details so the next connect() re-reads Tauri state. */
export function resetConnection(): void {
  connection = null
  inflightConnect = null
}

/** getConnection returns the resolved connection, or throws if connect was skipped. */
export function getConnection(): CoreConnection {
  if (!connection) throw new Error('client: connect() has not finished')
  return connection
}

/**
 * request performs one API call.
 *
 * The error message is the API's own `{"error": "..."}`, so a caller can show the
 * reason rather than a status code. A 401 is called out separately because it means
 * the token was rejected, which is a different problem from a bad request.
 */
async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const conn = connection ?? (await connect())
  const headers: Record<string, string> = {}
  if (conn.token) headers.Authorization = `Bearer ${conn.token}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'

  const response = await fetch(`http://${conn.endpoint}${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  })

  if (response.status === 401) {
    resetConnection()
    throw new Error('本地 API 拒绝了访问令牌；核心可能已重启。')
  }
  if (!response.ok) {
    let message = `HTTP ${response.status}`
    try {
      const parsed = (await response.json()) as { error?: string }
      if (parsed.error) message = parsed.error
    } catch {
      // A non-JSON error body is not worth more than the status.
    }
    throw new Error(message)
  }
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

const get = <T>(path: string) => request<T>('GET', path)
const post = <T>(path: string, body?: unknown) => request<T>('POST', path, body ?? {})
const put = <T>(path: string, body: unknown) => request<T>('PUT', path, body)
const patch = <T>(path: string, body: unknown) => request<T>('PATCH', path, body)
const del = <T>(path: string, body?: unknown) => request<T>('DELETE', path, body)

/** The read side. */
export const api = {
  snapshot: () => get<Snapshot>('/v1/snapshot'),
  routes: () => get<Snapshot['routes']>('/v1/routes'),
  providers: () => get<ProviderView[]>('/v1/providers'),
  connections: () => get<ConnectionsView>('/v1/connections'),
  logs: (level?: string) => get<LogsView>(level ? `/v1/logs?level=${encodeURIComponent(level)}` : '/v1/logs'),
  settings: () => get<SettingsView>('/v1/settings'),

  /** Takeover, mode, and repair. */
  setTakeover: (enabled: boolean, method?: string) =>
    post<OKResponse>('/v1/takeover', { enabled, ...(method ? { method } : {}) }),
  repair: () => post<OKResponse>('/v1/takeover/repair'),
  setMode: (mode: ModeRequest['mode']) => post<OKResponse>('/v1/mode', { mode }),

  /** Providers. */
  addProvider: (body: ProviderRequest) => post<ProviderView>('/v1/providers', body),
  importProvider: (body: ProviderImportRequest) => post<ProviderView>('/v1/providers/import', body),
  patchProvider: (id: string, body: ProviderPatch) =>
    patch<OKResponse>(`/v1/providers/${encodeURIComponent(id)}`, body),
  deleteProvider: (id: string) => del<OKResponse>(`/v1/providers/${encodeURIComponent(id)}`),
  refreshProvider: (id: string) => post<ProviderView>(`/v1/providers/${encodeURIComponent(id)}/refresh`),
  useImportedRouting: (id: string) => post<OKResponse>(`/v1/providers/${encodeURIComponent(id)}/use-imported`),

  /** Routes: order, node, policy, lock. */
  reorder: (ids: string[]) => post<OKResponse>('/v1/routes/reorder', { ids } satisfies ReorderRequest),
  selectNode: (groupId: string, node: string) =>
    post<OKResponse>(`/v1/routes/${encodeURIComponent(groupId)}/select`, { node } satisfies SelectNodeRequest),
  setPolicy: (groupId: string, policy: PolicyRequest['policy']) =>
    post<OKResponse>(`/v1/routes/${encodeURIComponent(groupId)}/policy`, { policy } satisfies PolicyRequest),
  setLock: (groupId: string, locked: boolean) =>
    post<WarningResponse>(`/v1/routes/${encodeURIComponent(groupId)}/lock`, { locked }),
  previewRouteFilter: (body: RouteFilterPreviewRequest) =>
    post<RouteFilterPreview>('/v1/routes/filter-preview', body),
  setRouteFilters: (groupId: string, body: RouteFilterRequest) =>
    post<OKResponse>(`/v1/routes/${encodeURIComponent(groupId)}/filters`, body),
  setRejectDrop: (groupId: string, rejectDrop: boolean) =>
    post<OKResponse>(`/v1/routes/${encodeURIComponent(groupId)}/reject-drop`, {
      rejectDrop,
    } satisfies RejectDropRequest),
  setRouteServices: (groupId: string, services: string[]) =>
    post<OKResponse>(`/v1/routes/${encodeURIComponent(groupId)}/services`, {
      services,
    } satisfies RouteServicesRequest),

  /** Rules and rule sets. */
  addRule: (groupId: string, text: string, drop = false) =>
    post<RuleView>('/v1/rules', { groupId, text, ...(drop ? { drop } : {}) } satisfies RuleRequest),
  patchRule: (groupId: string, ruleId: string, body: RulePatchRequest) =>
    patch<OKResponse>(`/v1/rules/${encodeURIComponent(groupId)}/${encodeURIComponent(ruleId)}`, body),
  deleteRule: (groupId: string, ruleId: string) =>
    del<OKResponse>(`/v1/rules/${encodeURIComponent(groupId)}/${encodeURIComponent(ruleId)}`),
  testAddress: (host: string) => post<RuleTestResult>('/v1/rules/test', { host }),
  addRuleSet: (body: RuleSetRequest) => post<RuleSetView>('/v1/rulesets', body),
  patchRuleSet: (id: string, body: RuleSetPatch) =>
    patch<OKResponse>(`/v1/rulesets/${encodeURIComponent(id)}`, body),
  deleteRuleSet: (id: string) => del<OKResponse>(`/v1/rulesets/${encodeURIComponent(id)}`),
  refreshRuleSet: (id: string) => post<RuleSetView>(`/v1/rulesets/${encodeURIComponent(id)}/refresh`),
  queryDns: (name: string, type = 'A') =>
    get<DNSQueryResult>(`/v1/dns/query?name=${encodeURIComponent(name)}&type=${encodeURIComponent(type)}`),

  /** Connections and logs. */
  connectionHistory: () => get<ConnectionHistoryView>('/v1/connections/history'),
  clearConnectionHistory: () => del<OKResponse>('/v1/connections/history'),
  closeConnection: (id: string) => del<OKResponse>(`/v1/connections/${encodeURIComponent(id)}`),
  closeAllConnections: () => del<OKResponse>('/v1/connections'),

  /**
   * Probing.
   *
   * The speed test is a POST because it is slow: it makes one request per node with a
   * bounded number in flight, and a GET that takes ten seconds is a GET some cache or
   * proxy will retry.
   */
  probeSpeed: (groupId?: string) =>
    post<OKResponse>('/v1/probe/speed', groupId ? { groupId } : {}),
  probeExit: (node: string) => post<ExitProbeResult>('/v1/probe/exit', { node }),
  probeExitBatch: (body: ExitBatchRequest) => post<ExitBatchResult>('/v1/probe/exit/batch', body),
  probeBandwidth: (body: BandwidthProbeRequest) => post<BandwidthProbeResult>('/v1/probe/bandwidth', body),
  cancelBandwidthProbe: () => del<OKResponse>('/v1/probe/bandwidth'),

  /** Cache & rule assets maintenance. */
  flushCache: () => post<OKResponse>('/v1/cache/flush'),
  updateRuleAssets: () => post<RuleAssetsUpdateResult>('/v1/assets/update'),

  /** The machine's own network. */
  devnet: () => get<DevNetView>('/v1/devnet'),
  refreshDevNet: () => post<DevNetView>('/v1/devnet/refresh'),

  /** Per-app routing, which lives in this device's local.json. */
  appRules: () => get<AppRule[]>('/v1/app-rules'),
  addAppRule: (groupId: string, process: string) => post<OKResponse>('/v1/app-rules', { groupId, process }),
  deleteAppRule: (process: string) => del<OKResponse>(`/v1/app-rules/${encodeURIComponent(process)}`),

  /** UWP loopback, and the elevated service. */
  exemptUWPLoopback: () => post<OKResponse>('/v1/uwp/loopback/exempt'),
  serviceStatus: () => get<ServiceStatusView>('/v1/service/status'),

  /** Settings. */
  patchLocal: (body: LocalSettingsPatch) => patch<SettingsView>('/v1/settings/local', body),
  patchShared: (body: SharedSettingsPatch) => patch<SettingsView>('/v1/settings/shared', body),

  /**
   * The encrypted snapshot on WebDAV.
   *
   * The password and the passphrase go in once and are never read back: the view reports
   * only whether one is stored. Saving an unrelated field with an empty secret keeps the
   * stored one, which is why a form does not have to resend it.
   */
  syncConfig: () => get<SyncConfigView>('/v1/sync/config'),
  saveSyncConfig: (body: SyncConfigRequest) => put<SyncConfigView>('/v1/sync/config', body),
  clearSyncConfig: () => del<OKResponse>('/v1/sync/config'),
  testSync: (body?: SyncConfigRequest) => post<OKResponse>('/v1/sync/test', body ?? {}),
  syncNow: () => post<SyncRunResponse>('/v1/sync/now'),
  syncBackup: () => post<OKResponse>('/v1/sync/backup'),
  syncPreview: () => get<SyncRestorePreview>('/v1/sync/preview'),
  syncRestore: (mode: SyncRestoreMode) =>
    post<SyncRestoreResponse>('/v1/sync/restore', { mode } satisfies SyncRestoreRequest),
  resolveSync: (choice: SyncResolveRequest['choice']) =>
    post<SyncRunResponse>('/v1/sync/resolve', { choice } satisfies SyncResolveRequest),
  undoSync: () => post<OKResponse>('/v1/sync/undo'),

  /** The MCP policy table, and answering one approval request. */
  mcpPolicy: () => get<MCPPolicyView>('/v1/mcp/policy'),
  updateMCPPolicy: (tool: string, policy: string) =>
    put<MCPPolicyView>('/v1/mcp/policy', { tool, policy } satisfies MCPPolicyUpdateRequest),
  decideMCPApproval: (id: string, approve: boolean) =>
    post<OKResponse>(`/v1/mcp/approvals/${encodeURIComponent(id)}/decide`, {
      approve,
    } satisfies MCPApprovalDecisionRequest),

  /** Shut the core down. Only the shell calls this, and only for a core it owns. */
  shutdown: () => post<OKResponse>('/v1/shutdown'),
}

/**
 * openEvents streams snapshots and ticks.
 *
 * A browser WebSocket cannot set an Authorization header, so the token goes in the
 * query string, which the API accepts for this endpoint alone. The URL is never
 * logged: the token is in it.
 */
export function openEvents(
  onEvent: (event: Event) => void,
  onStatus: (connected: boolean) => void,
  onConnection?: (conn: CoreConnection) => void,
): () => void {
  let socket: WebSocket | null = null
  let closed = false
  let attempt = 0
  let retryTimer: number | undefined

  const open = async () => {
    if (closed) return
    try {
      if (attempt > 0 && inTauri()) {
        resetConnection()
      }
      const conn = connection ?? (await connect())
      if (closed) return
      onConnection?.(conn)
      socket = new WebSocket(`ws://${conn.endpoint}/v1/events?token=${encodeURIComponent(conn.token)}`)
    } catch {
      scheduleRetry()
      return
    }

    socket.onopen = () => {
      attempt = 0
      onStatus(true)
    }
    socket.onmessage = (message) => {
      try {
        onEvent(JSON.parse(message.data as string) as Event)
      } catch {
        // A frame that is not JSON is not one of ours; ignore it rather than tear
        // down a working stream.
      }
    }
    socket.onclose = () => {
      onStatus(false)
      scheduleRetry()
    }
    socket.onerror = () => {
      // onclose follows, which is where the retry is scheduled.
    }
  }

  const scheduleRetry = () => {
    if (closed) return
    // Backoff up to 5s: a core that restarts should be picked up quickly, and a
    // core that is gone should not be hammered.
    const delay = Math.min(5000, 250 * 2 ** attempt)
    attempt += 1
    retryTimer = window.setTimeout(() => {
      void open()
    }, delay)
  }

  void open()
  return () => {
    closed = true
    if (retryTimer !== undefined) window.clearTimeout(retryTimer)
    socket?.close()
  }
}
