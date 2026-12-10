/**
 * Activity: live connections and engine logs.
 *
 * Polls only when visible, connected, and unpaused. Features quick action filters,
 * sorting, persistent connection inspector (stays open even if the connection ends),
 * and level-filtered log viewer with copy support.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Activity,
  Clock,
  Compass,
  Copy,
  Layers,
  List,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Terminal,
  Trash2,
  X,
} from 'lucide-react'
import type {
  AppRule,
  ConnectionHistoryItem,
  ConnectionItem,
  DNSQueryResult,
  LogEntry,
  RuleTestResult,
  RuleView,
} from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import {
  Button,
  ConfirmDialog,
  EmptyState,
  InlineCode,
  KeyValueRow,
  MiddleTruncate,
  Pill,
  SearchInput,
  SegmentedControl,
  Select,
  formatBytes,
  formatRelativeTime,
  hasOpenModal,
} from '../components/primitives'

type SubTab = 'connections' | 'history' | 'logs'
type ConnViewMode = 'list' | 'process'
type ConnFilter = 'all' | 'proxy' | 'direct' | 'reject'
type HistoryFilter = 'all' | 'proxy' | 'direct' | 'reject' | 'error'
type ConnSort = 'traffic' | 'recent' | 'host'

const LOG_LEVELS = ['all', 'debug', 'info', 'warning', 'error'] as const

type InspectableConn = ConnectionItem & {
  active?: boolean
  closedAt?: number
  durationMs?: number
  error?: string
  source?: string
}

function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '<1ms'
  if (ms < 1000) return `${Math.round(ms)}ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`
  const min = Math.floor(ms / 60_000)
  const sec = Math.round((ms % 60_000) / 1000)
  return `${min}m${sec}s`
}

function isIPAddress(host: string): boolean {
  return /^(\d{1,3}\.){3}\d{1,3}$/.test(host) || host.includes(':')
}

function matches(
  item: { host: string; destIp?: string; process?: string; routeGroup?: string; chains: string[]; rule: string; error?: string },
  query: string,
  routeNameMap: Map<string, string>,
): boolean {
  const trimmed = query.trim().toLowerCase()
  if (!trimmed) return true

  const routeLabel = item.routeGroup ? (routeNameMap.get(item.routeGroup) ?? item.routeGroup) : ''

  const field = /^(app|route|host):(.*)$/.exec(trimmed)
  if (field) {
    const [, scope, value] = field
    const needle = (value ?? '').trim()
    if (!needle) return true
    switch (scope) {
      case 'app':
        return (item.process ?? '').toLowerCase().includes(needle)
      case 'route':
        return (
          (item.routeGroup ?? '').toLowerCase().includes(needle) ||
          routeLabel.toLowerCase().includes(needle) ||
          item.chains.join(' ').toLowerCase().includes(needle)
        )
      case 'host':
        return item.host.toLowerCase().includes(needle) || (item.destIp ?? '').toLowerCase().includes(needle)
      default:
        return true
    }
  }

  return (
    item.host.toLowerCase().includes(trimmed) ||
    (item.destIp ?? '').toLowerCase().includes(trimmed) ||
    (item.process ?? '').toLowerCase().includes(trimmed) ||
    (item.routeGroup ?? '').toLowerCase().includes(trimmed) ||
    routeLabel.toLowerCase().includes(trimmed) ||
    item.chains.join(' ').toLowerCase().includes(trimmed) ||
    item.rule.toLowerCase().includes(trimmed) ||
    (item.error ?? '').toLowerCase().includes(trimmed)
  )
}

function classifyChain(item: { routeGroup?: string; chains: string[] }): 'direct' | 'reject' | 'proxy' {
  const joined = `${item.routeGroup ?? ''} ${item.chains.join(' ')}`.toUpperCase()
  if (joined.includes('REJECT')) return 'reject'
  if (joined.includes('DIRECT')) return 'direct'
  return 'proxy'
}

const MULTI_PART_TLDS = new Set([
  'co.uk', 'org.uk', 'ac.uk', 'gov.uk',
  'com.cn', 'net.cn', 'org.cn', 'gov.cn', 'edu.cn', 'ac.cn',
  'co.jp', 'ne.jp', 'or.jp', 'go.jp', 'ac.jp',
  'com.hk', 'org.hk', 'edu.hk', 'gov.hk',
  'com.tw', 'org.tw', 'edu.tw', 'gov.tw',
  'com.sg', 'com.au', 'org.au', 'co.kr', 'co.nz', 'com.br', 'com.mx', 'co.in',
])

/** Extracts root domain suffix for quick rule creation, respecting common multi-part ccSLDs. */
function suggestSuffix(host: string): string {
  const parts = host.toLowerCase().split('.').filter(Boolean)
  if (parts.length <= 2) return host
  const lastTwo = parts.slice(-2).join('.')
  if (MULTI_PART_TLDS.has(lastTwo) && parts.length >= 3) {
    return parts.slice(-3).join('.')
  }
  return lastTwo
}

function shortTime(ts: number): string {
  const date = new Date(ts)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

const LOG_COLOUR: Record<string, string> = {
  error: 'var(--danger)',
  warning: 'var(--warn)',
  warn: 'var(--warn)',
  info: 'var(--text-muted)',
  debug: 'var(--text-faint)',
}

export function ActivityPage() {
  const visible = useUIStore((state) => state.visible)
  const openRouteDrawer = useUIStore((state) => state.openRouteDrawer)
  const showToast = useUIStore((state) => state.showToast)
  const connected = useSnapshotStore((state) => state.connected)
  const routes = useSnapshotStore((state) => state.snapshot?.routes ?? [])

  const [diagHost, setDiagHost] = useState('')
  const [diagBusy, setDiagBusy] = useState(false)
  const [diagRule, setDiagRule] = useState<RuleTestResult | null>(null)
  const [diagDns, setDiagDns] = useState<DNSQueryResult | null>(null)
  const [diagOpen, setDiagOpen] = useState(false)

  const runDiagnostics = async () => {
    const target = diagHost.trim()
    if (!target) return
    setDiagBusy(true)
    setDiagOpen(true)
    try {
      const [ruleRes, dnsRes] = await Promise.all([
        api.testAddress(target).catch(() => null),
        api.queryDns(target, 'A').catch(() => null),
      ])
      setDiagRule(ruleRes)
      setDiagDns(dnsRes)
    } finally {
      setDiagBusy(false)
    }
  }

  const flushDnsCache = async () => {
    try {
      await api.flushCache()
      showToast('ok', '已清理 DNS 与 FakeIP 缓存')
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '清理缓存失败')
    }
  }

  const [subTab, setSubTab] = useState<SubTab>('connections')
  const [connView, setConnView] = useState<ConnViewMode>('list')
  const [paused, setPaused] = useState(false)
  const [query, setQuery] = useState('')
  const [connFilter, setConnFilter] = useState<ConnFilter>('all')
  const [histFilter, setHistFilter] = useState<HistoryFilter>('all')
  const [connSort, setConnSort] = useState<ConnSort>('traffic')
  const [connections, setConnections] = useState<ConnectionItem[]>([])
  const [history, setHistory] = useState<ConnectionHistoryItem[]>([])
  const [upTotal, setUpTotal] = useState(0)
  const [downTotal, setDownTotal] = useState(0)
  const [selected, setSelected] = useState<InspectableConn | null>(null)
  const [ruleKind, setRuleKind] = useState<'DOMAIN' | 'DOMAIN-SUFFIX'>('DOMAIN')
  const [targetGroup, setTargetGroup] = useState('')
  const [addingRule, setAddingRule] = useState(false)
  const [clearingHistory, setClearingHistory] = useState(false)
  const [appRules, setAppRules] = useState<AppRule[]>([])
  const [procTargets, setProcTargets] = useState<Record<string, string>>({})
  const [procBusy, setProcBusy] = useState<string | null>(null)
  const [confirmCloseAll, setConfirmCloseAll] = useState(false)

  const [logs, setLogs] = useState<LogEntry[]>([])
  const [level, setLevel] = useState<(typeof LOG_LEVELS)[number]>('all')
  const [autoScroll, setAutoScroll] = useState(true)
  const [listScrolled, setListScrolled] = useState(false)
  const [nowTick, setNowTick] = useState(() => Date.now())
  const [error, setError] = useState<string | null>(null)

  const listScrollRef = useRef<HTMLDivElement>(null)
  const activeSubTabRef = useRef<SubTab>(subTab)
  activeSubTabRef.current = subTab
  const connInFlightRef = useRef(false)
  const histInFlightRef = useRef(false)
  const logSeqRef = useRef(0)
  const polling = visible && !paused && connected

  const refreshConnections = useCallback(async () => {
    if (connInFlightRef.current) return
    connInFlightRef.current = true
    try {
      const view = await api.connections()
      if (activeSubTabRef.current !== 'connections') return
      setConnections(view.items)
      setUpTotal(view.upTotal)
      setDownTotal(view.downTotal)
      setNowTick(Date.now())
      setError(null)
    } catch (failure) {
      if (activeSubTabRef.current !== 'connections') return
      setError(failure instanceof Error ? failure.message : '读取连接失败')
    } finally {
      connInFlightRef.current = false
    }
  }, [])

  const refreshHistory = useCallback(async () => {
    if (histInFlightRef.current) return
    histInFlightRef.current = true
    try {
      const view = await api.connectionHistory()
      if (activeSubTabRef.current !== 'history') return
      setHistory(view.items)
      setNowTick(Date.now())
      setError(null)
    } catch (failure) {
      if (activeSubTabRef.current !== 'history') return
      setError(failure instanceof Error ? failure.message : '读取请求历史失败')
    } finally {
      histInFlightRef.current = false
    }
  }, [])

  const refreshLogs = useCallback(async () => {
    const seq = ++logSeqRef.current
    try {
      const view = await api.logs(level === 'all' ? undefined : level)
      if (seq !== logSeqRef.current || activeSubTabRef.current !== 'logs') return
      setLogs(view.items.slice(-500))
      setError(null)
    } catch (failure) {
      if (seq !== logSeqRef.current || activeSubTabRef.current !== 'logs') return
      setError(failure instanceof Error ? failure.message : '读取日志失败')
    }
  }, [level])

  const reloadAppRules = useCallback(async () => {
    try {
      setAppRules(await api.appRules())
    } catch {
      // Ignore transient read error.
    }
  }, [])

  useEffect(() => {
    void reloadAppRules()
  }, [reloadAppRules])

  useEffect(() => {
    if (!polling) return
    if (subTab === 'connections') {
      void refreshConnections()
      const timer = window.setInterval(() => void refreshConnections(), 1000)
      return () => window.clearInterval(timer)
    }
    if (subTab === 'history') {
      void refreshHistory()
      const timer = window.setInterval(() => void refreshHistory(), 1500)
      return () => window.clearInterval(timer)
    }
    void refreshLogs()
    const timer = window.setInterval(() => void refreshLogs(), 2000)
    return () => window.clearInterval(timer)
  }, [polling, subTab, refreshConnections, refreshHistory, refreshLogs])

  useEffect(() => {
    if (!visible || paused || subTab === 'logs') return
    setNowTick(Date.now())
    const timer = window.setInterval(() => setNowTick(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [visible, paused, subTab])

  useEffect(() => {
    setError(null)
    setListScrolled(false)
    if (listScrollRef.current) listScrollRef.current.scrollTop = 0
  }, [subTab, connView])

  useEffect(() => {
    if (!selected) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !useUIStore.getState().commandOpen && !hasOpenModal()) {
        event.stopPropagation()
        setSelected(null)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [selected])

  useEffect(() => {
    if (subTab === 'logs' && autoScroll && listScrollRef.current) {
      listScrollRef.current.scrollTop = listScrollRef.current.scrollHeight
    }
  }, [logs, subTab, autoScroll])

  const liveMatch = useMemo(
    () => (selected ? connections.find((item) => item.id === selected.id) ?? null : null),
    [selected, connections],
  )
  const histMatch = useMemo(
    () => (selected ? history.find((item) => item.id === selected.id) ?? null : null),
    [selected, history],
  )
  const inspectorItem: InspectableConn | null = liveMatch ?? histMatch ?? selected
  const inspectorClosed = Boolean(
    inspectorItem && (inspectorItem.active === false || (!liveMatch && subTab === 'connections')),
  )

  const routeNameMap = useMemo(() => new Map(routes.map((r) => [r.id, r.name])), [routes])
  const resolveRouteLabel = useCallback(
    (routeGroup?: string, chains?: string[]) => {
      if (routeGroup) return routeNameMap.get(routeGroup) ?? routeGroup
      const head = chains?.[0]?.toUpperCase()
      if (head === 'DIRECT') return '直连'
      if (head === 'REJECT' || head === 'REJECT-DROP') return '拦截'
      return chains?.slice(0, 2).join(' → ') || '—'
    },
    [routeNameMap],
  )

  const filtered = useMemo(() => {
    let list = connections.filter((item) => matches(item, query, routeNameMap))
    if (connFilter !== 'all') {
      list = list.filter((item) => classifyChain(item) === connFilter)
    }
    if (connSort === 'traffic') {
      list = [...list].sort((a, b) => b.upload + b.download - (a.upload + a.download))
    } else if (connSort === 'recent') {
      list = [...list].sort((a, b) => b.started - a.started)
    } else {
      list = [...list].sort((a, b) => a.host.localeCompare(b.host))
    }
    return list
  }, [connections, query, connFilter, connSort, routeNameMap])

  const filteredHistory = useMemo(() => {
    let list = history.filter((item) => matches(item, query, routeNameMap))
    if (histFilter === 'error') {
      list = list.filter((item) => Boolean(item.error))
    } else if (histFilter !== 'all') {
      list = list.filter((item) => classifyChain(item) === histFilter)
    }
    return list
  }, [history, query, histFilter, routeNameMap])

  const filteredLogs = useMemo(() => {
    const needle = query.trim().toLowerCase()
    if (!needle) return logs
    return logs.filter((entry) => entry.payload.toLowerCase().includes(needle))
  }, [logs, query])

  const processGroups = useMemo(() => {
    const map = new Map<
      string,
      { process: string; count: number; download: number; upload: number; routes: Set<string> }
    >()
    for (const item of filtered) {
      const key = item.process?.trim() || '未知进程'
      let acc = map.get(key)
      if (!acc) {
        acc = { process: key, count: 0, download: 0, upload: 0, routes: new Set<string>() }
        map.set(key, acc)
      }
      acc.count += 1
      acc.download += item.download
      acc.upload += item.upload
      const routeName = resolveRouteLabel(item.routeGroup, item.chains)
      if (routeName && routeName !== '—') acc.routes.add(routeName)
    }
    const ruleMap = new Map(appRules.map((r) => [r.process.toLowerCase(), r]))
    return Array.from(map.values())
      .map((entry) => ({
        process: entry.process,
        count: entry.count,
        download: entry.download,
        upload: entry.upload,
        routes: Array.from(entry.routes),
        existingRule: ruleMap.get(entry.process.toLowerCase()),
      }))
      .sort((a, b) => b.download + b.upload - (a.download + a.upload))
  }, [filtered, appRules, resolveRouteLabel])

  const bindProcessRoute = async (process: string, groupId: string) => {
    if (!groupId || process === '未知进程') return
    setProcBusy(process)
    try {
      await api.addAppRule(groupId, process)
      await reloadAppRules()
      const groupName = routes.find((r) => r.id === groupId)?.name ?? groupId
      showToast('ok', `已将 ${process} 分流至「${groupName}」`)
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '添加进程规则失败')
    } finally {
      setProcBusy(null)
    }
  }

  const closeOne = async (id: string) => {
    try {
      await api.closeConnection(id)
      setConnections((items) => items.filter((item) => item.id !== id))
      if (selected?.id === id) setSelected(null)
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '关闭连接失败')
    }
  }

  const closeAll = async () => {
    setConfirmCloseAll(false)
    try {
      await api.closeAllConnections()
      setConnections([])
      setSelected(null)
      showToast('ok', '已断开全部活动连接')
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '关闭全部连接失败')
    }
  }

  const copyText = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text)
      showToast('ok', `已复制${label}`)
    } catch {
      showToast('error', '复制失败')
    }
  }

  const clearHistory = async () => {
    if (clearingHistory) return
    setClearingHistory(true)
    try {
      await api.clearConnectionHistory()
      setHistory([])
      if (subTab === 'history') setSelected(null)
      showToast('ok', '已清空请求历史')
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '清空历史失败')
    } finally {
      setClearingHistory(false)
    }
  }

  const routeTo = async () => {
    if (!inspectorItem || addingRule) return
    const groupId = targetGroup || routes.find((route) => route.action === 'proxy')?.id || routes[0]?.id
    if (!groupId) {
      showToast('error', '没有可用的目标路由组')
      return
    }
    const rawHost = inspectorItem.host || inspectorItem.destIp
    if (!rawHost) {
      showToast('error', '这条连接没有可用的域名或 IP')
      return
    }
    const pureIP = isIPAddress(rawHost)
    const ruleText = pureIP
      ? `IP-CIDR,${rawHost.includes('/') ? rawHost : rawHost.includes(':') ? `${rawHost}/128` : `${rawHost}/32`}`
      : ruleKind === 'DOMAIN-SUFFIX'
        ? `DOMAIN-SUFFIX,${suggestSuffix(rawHost)}`
        : `DOMAIN,${rawHost}`
    setAddingRule(true)
    try {
      const rule: RuleView = await api.addRule(groupId, ruleText)
      showToast('ok', `已添加规则：${rule.text}`)
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '添加规则失败')
    } finally {
      setAddingRule(false)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12, height: '100%', minHeight: 0 }}>
      {error ? (
        <div
          className="selectable"
          style={{
            padding: '7px 12px',
            borderRadius: 7,
            background: 'var(--danger-soft)',
            color: 'var(--danger)',
            fontSize: 12,
            flex: 'none',
          }}
        >
          {error}
        </div>
      ) : null}

      {/* Signature Surge-Style Route & DNS / Fake-IP Diagnostics Bar */}
      <section
        className="v-surface"
        style={{
          padding: '12px 16px',
          display: 'flex',
          flexDirection: 'column',
          gap: 10,
          flex: 'none',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <Compass size={15} style={{ color: 'var(--accent)', flex: 'none' }} />
          <input
            type="text"
            className="v-input mono"
            value={diagHost}
            onChange={(e) => setDiagHost(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') void runDiagnostics()
            }}
            placeholder="输入域名或 IP，一键诊断路由命中与 DNS / Fake-IP 解析（如 api.openai.com）"
            style={{ flex: 1, minWidth: 0 }}
          />
          <Button variant="primary" loading={diagBusy} disabled={!diagHost.trim()} onClick={() => void runDiagnostics()}>
            诊断链路
          </Button>
          <Button variant="default" onClick={() => void flushDnsCache()} title="清理内核 DNS 与 Fake-IP 缓存">
            <RefreshCw size={12} />
            清理 DNS 缓存
          </Button>
        </div>

        {diagOpen && (diagRule || diagDns) ? (
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 12,
              flexWrap: 'wrap',
              padding: '9px 12px',
              borderRadius: 9,
              background: 'var(--surface-raised)',
              border: '1px solid var(--border-strong)',
              fontSize: 12,
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', minWidth: 0, flex: 1 }}>
              {diagRule ? (
                <>
                  <span style={{ color: 'var(--text-faint)' }}>路由</span>
                  <button
                    type="button"
                    className="v-btn v-btn-sm v-toggle-pill-active"
                    onClick={() => {
                      if (diagRule.groupId) openRouteDrawer(diagRule.groupId)
                    }}
                    title="点击编辑该路由组规则"
                  >
                    <span className="v-text-cap">{diagRule.groupName || diagRule.action.toUpperCase()}</span>
                  </button>
                  {diagRule.outbound ? (
                    <span className="tnum" style={{ color: 'var(--text)', fontWeight: 550 }}>
                      → {diagRule.outbound}
                    </span>
                  ) : null}
                  {diagRule.matched?.rule ? (
                    <span className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                      ({diagRule.matched.rule}
                      {diagRule.matched.source ? ` · ${diagRule.matched.source}` : ''})
                    </span>
                  ) : null}
                  {diagRule.note ? (
                    <span style={{ fontSize: 11.5, color: 'var(--warn)' }}>{diagRule.note}</span>
                  ) : null}
                </>
              ) : null}

              {diagDns ? (
                <>
                  <span style={{ color: 'var(--border-strong)' }}>|</span>
                  <span style={{ color: 'var(--text-faint)' }}>DNS</span>
                  {diagDns.isFakeIp ? <Pill colour="var(--warn)">Fake-IP</Pill> : null}
                  <span className="mono selectable" style={{ fontSize: 11.5, color: 'var(--text)' }}>
                    {diagDns.answers.length > 0
                      ? diagDns.answers
                          .slice(0, 3)
                          .map((a) => a.data)
                          .join(', ')
                      : `无 A 记录 (status=${diagDns.status})`}
                  </span>
                </>
              ) : null}
            </div>
            <button
              type="button"
              className="v-titlebar-btn"
              style={{ width: 24, height: 24 }}
              onClick={() => setDiagOpen(false)}
              title="收起诊断结果"
              aria-label="收起诊断结果"
            >
              <X size={13} />
            </button>
          </div>
        ) : null}
      </section>

      {/* Main Unified Card + Side Inspector Drawer */}
      <div style={{ flex: '1 1 auto', minHeight: 0, display: 'flex', gap: 12 }}>
        <div
          className="v-surface"
          style={{ flex: '1 1 auto', minWidth: 0, minHeight: 0, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        >
          {/* Tier 1: Underline Main Sub-Tabs + Pinned Top-Right Actions (never jumps across tabs) */}
          <div
            style={{
              height: 44,
              padding: '0 18px',
              borderBottom: '1px solid var(--border)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 12,
              flex: 'none',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 18, height: '100%' }}>
              {(
                [
                  { value: 'connections', label: '活动连接', icon: <Activity size={13} style={{ display: 'block' }} /> },
                  { value: 'history', label: '最近历史', icon: <Clock size={13} style={{ display: 'block' }} /> },
                  { value: 'logs', label: '运行日志', icon: <Terminal size={13} style={{ display: 'block' }} /> },
                ] as const
              ).map((t) => (
                <button
                  key={t.value}
                  type="button"
                  onClick={() => {
                    setSubTab(t.value)
                  }}
                  className={`v-tab-underline ${subTab === t.value ? 'v-tab-underline-active' : ''}`}
                  style={{ height: '100%' }}
                >
                  {t.icon}
                  <span className="v-text-cap">{t.label}</span>
                </button>
              ))}
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: 'none' }}>
              {subTab === 'connections' ? (
                <span className="tnum v-text-cap" style={{ fontSize: 11.5, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                  {filtered.length === connections.length
                    ? `${connections.length} 条`
                    : `${filtered.length} / ${connections.length} 条`}{' '}
                  · ↓ {formatBytes(downTotal)} ↑ {formatBytes(upTotal)}
                </span>
              ) : subTab === 'history' ? (
                <span className="tnum v-text-cap" style={{ fontSize: 11.5, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                  {filteredHistory.length === history.length
                    ? `近 ${history.length} 条`
                    : `近 ${filteredHistory.length} / ${history.length} 条`}
                </span>
              ) : (
                <span className="tnum v-text-cap" style={{ fontSize: 11.5, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                  共 {filteredLogs.length} 条
                </span>
              )}

              {!polling ? (
                <Pill colour="var(--warn)">
                  {!visible ? '窗口隐藏已暂停' : !connected ? '未连接核心' : '已暂停'}
                </Pill>
              ) : null}

              {subTab === 'logs' ? (
                <Button small onClick={() => void copyText(filteredLogs.map((l) => `[${shortTime(l.ts)}] ${l.level} ${l.payload}`).join('\n'), '日志')}>
                  <Copy size={12} />
                  复制日志
                </Button>
              ) : null}

              <Button
                small
                variant={paused ? 'primary' : 'default'}
                onClick={() => setPaused((v) => !v)}
                title={paused ? '继续刷新' : '暂停实时刷新'}
              >
                {paused ? <Play size={12} /> : <Pause size={12} />}
                {paused ? '继续' : '暂停'}
              </Button>

              {subTab === 'connections' ? (
                <Button
                  small
                  variant="danger"
                  disabled={connections.length === 0}
                  onClick={() => setConfirmCloseAll(true)}
                >
                  <Trash2 size={12} />
                  全部断开
                </Button>
              ) : subTab === 'history' ? (
                <Button
                  small
                  variant="danger"
                  loading={clearingHistory}
                  disabled={history.length === 0}
                  onClick={() => void clearHistory()}
                >
                  <Trash2 size={12} />
                  清空历史
                </Button>
              ) : (
                <Button
                  small
                  variant={autoScroll ? 'primary' : 'default'}
                  onClick={() => {
                    const next = !autoScroll
                    setAutoScroll(next)
                    if (next && listScrollRef.current) {
                      listScrollRef.current.scrollTop = listScrollRef.current.scrollHeight
                    }
                  }}
                >
                  {autoScroll ? '自动滚底' : '回到底部'}
                </Button>
              )}
            </div>
          </div>

          {/* Tier 2: Filter Bar (wraps gracefully when inspector drawer opens on 1020px) */}
          <div
            style={{
              padding: '10px 18px',
              borderBottom: '1px solid var(--border)',
              background: 'color-mix(in srgb, var(--bg) 55%, var(--surface))',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
              flexWrap: 'wrap',
              flex: 'none',
            }}
          >
            <SearchInput
              compact
              surface
              value={query}
              onChange={setQuery}
              placeholder={subTab === 'logs' ? '筛选日志关键词…' : '筛选 host: app: route: 或关键词'}
              style={{ flex: '1 1 180px', maxWidth: 270 }}
            />

            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: 'none' }}>
              {subTab === 'connections' ? (
                <>
                  <SegmentedControl
                    small
                    value={connView}
                    options={[
                      { value: 'list', label: '明细', icon: <List size={12} /> },
                      { value: 'process', label: '按进程', icon: <Layers size={12} /> },
                    ]}
                    onChange={setConnView}
                  />
                  <SegmentedControl
                    small
                    value={connFilter}
                    options={[
                      { value: 'all', label: '全部' },
                      { value: 'proxy', label: '代理' },
                      { value: 'direct', label: '直连' },
                      { value: 'reject', label: '拒绝' },
                    ]}
                    onChange={setConnFilter}
                  />
                  <Select small value={connSort} onChange={(e) => setConnSort(e.target.value as ConnSort)} style={{ width: 100 }}>
                    <option value="traffic">流量最高</option>
                    <option value="recent">最近建立</option>
                    <option value="host">按目标名</option>
                  </Select>
                </>
              ) : subTab === 'history' ? (
                <SegmentedControl
                  small
                  value={histFilter}
                  options={[
                    { value: 'all', label: '全部' },
                    { value: 'proxy', label: '代理' },
                    { value: 'direct', label: '直连' },
                    { value: 'reject', label: '拒绝' },
                    { value: 'error', label: '失败' },
                  ]}
                  onChange={setHistFilter}
                />
              ) : (
                <SegmentedControl
                  small
                  value={level}
                  options={LOG_LEVELS.map((l) => ({ value: l, label: l === 'all' ? '全部' : l }))}
                  onChange={setLevel}
                />
              )}
            </div>
          </div>

          <div
            ref={listScrollRef}
            onScroll={(event) => {
              const el = event.currentTarget
              const scrolled = el.scrollTop > 2
              setListScrolled((prev) => (prev === scrolled ? prev : scrolled))
              if (subTab === 'logs') {
                const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 28
                if (!atBottom && autoScroll) setAutoScroll(false)
              }
            }}
            style={{ flex: '1 1 auto', minHeight: 0, overflow: 'auto' }}
          >
        {subTab === 'connections' ? (
          filtered.length === 0 ? (
            <EmptyState
              icon={<Activity size={18} />}
              title={connections.length === 0 ? '当前没有活动连接' : '没有匹配的连接'}
              description="通过代理或 TUN 的实时会话会出现在这里，点击任意行可检查或快速添加分流规则。"
            />
          ) : connView === 'process' ? (
            <div style={{ minWidth: 580 }}>
              <div
                className="v-sticky-header"
                data-scrolled={listScrolled ? 'true' : undefined}
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'minmax(160px, 1.3fr) 58px minmax(110px, 1fr) 128px 206px',
                  gap: 10,
                  padding: '9px 18px',
                  borderBottom: '1px solid var(--border)',
                  fontSize: 11,
                  fontWeight: 500,
                  color: 'var(--text-faint)',
                }}
              >
                <span>进程名</span>
                <span style={{ textAlign: 'right' }}>连接数</span>
                <span>当前命中路由</span>
                <span style={{ textAlign: 'right' }}>汇总流量</span>
                <span style={{ textAlign: 'right' }}>一键进程分流</span>
              </div>
              {processGroups.map((pg) => {
                const defaultGroup =
                  procTargets[pg.process] ||
                  pg.existingRule?.groupId ||
                  routes.find((r) => r.action === 'proxy')?.id ||
                  routes[0]?.id ||
                  ''
                const existingGroupName = pg.existingRule
                  ? routes.find((r) => r.id === pg.existingRule!.groupId)?.name ?? pg.existingRule.groupId
                  : null
                return (
                  <div
                    key={pg.process}
                    title={pg.process !== '未知进程' ? '点击查看该进程的活动连接' : undefined}
                    onClick={() => {
                      if (pg.process !== '未知进程') {
                        setQuery(`app:${pg.process}`)
                        setConnView('list')
                      }
                    }}
                    className="v-row"
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'minmax(160px, 1.3fr) 58px minmax(110px, 1fr) 128px 206px',
                      gap: 10,
                      alignItems: 'center',
                      padding: '9px 18px',
                      borderBottom: '1px solid var(--border)',
                      cursor: pg.process !== '未知进程' ? 'pointer' : 'default',
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                      <span
                        className="mono selectable"
                        style={{ fontSize: 12.5, fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                      >
                        {pg.process}
                      </span>
                      {existingGroupName ? <Pill colour="var(--ok)">已绑定 {existingGroupName}</Pill> : null}
                    </div>
                    <span className="tnum" style={{ fontSize: 12, textAlign: 'right', color: 'var(--text-muted)' }}>
                      {pg.count} 条
                    </span>
                    <span
                      style={{
                        fontSize: 11.5,
                        color: 'var(--text-muted)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={pg.routes.join('、')}
                    >
                      {pg.routes.slice(0, 3).join(' · ') || '—'}
                    </span>
                    <span className="tnum" style={{ fontSize: 11.5, textAlign: 'right', color: 'var(--text-muted)' }}>
                      {formatBytes(pg.download)} ↓ / {formatBytes(pg.upload)} ↑
                    </span>
                    <div
                      style={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 6 }}
                      onClick={(event) => event.stopPropagation()}
                    >
                      {pg.process !== '未知进程' && routes.length > 0 ? (
                        <>
                          <Select
                            small
                            value={defaultGroup}
                            onChange={(e) =>
                              setProcTargets((prev) => ({ ...prev, [pg.process]: e.target.value }))
                            }
                            style={{ width: 118 }}
                          >
                            {routes.map((route) => (
                              <option key={route.id} value={route.id}>
                                {route.name}
                              </option>
                            ))}
                          </Select>
                          <Button
                            small
                            variant="primary"
                            loading={procBusy === pg.process}
                            onClick={() => void bindProcessRoute(pg.process, defaultGroup)}
                          >
                            <Plus size={12} />
                            分流
                          </Button>
                        </>
                      ) : (
                        <span style={{ fontSize: 11, color: 'var(--text-faint)' }}>—</span>
                      )}
                    </div>
                  </div>
                )
              })}
            </div>
          ) : (
            <div style={{ minWidth: 660 }}>
              <div
                className="v-sticky-header"
                data-scrolled={listScrolled ? 'true' : undefined}
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'minmax(184px, 1.65fr) minmax(124px, 1.05fr) minmax(60px, 0.48fr) minmax(144px, 1.2fr) 82px 66px 28px',
                  gap: 10,
                  padding: '8px 18px',
                  borderBottom: '1px solid var(--border)',
                  fontSize: 11,
                  fontWeight: 500,
                  color: 'var(--text-faint)',
                }}
              >
                <span>目标主机</span>
                <span>进程</span>
                <span>路由 / 链路</span>
                <span>命中规则</span>
                <span style={{ textAlign: 'right' }}>上下行流量</span>
                <span style={{ textAlign: 'right' }}>建立时间</span>
                <span />
              </div>

              {filtered.map((item) => {
                const isSelected = selected?.id === item.id
                const kind = classifyChain(item)
                const kindColor = kind === 'reject' ? 'var(--danger)' : kind === 'direct' ? 'var(--text-muted)' : 'var(--accent)'
                const targetHost = item.host || item.destIp || '未知目标'
                const hostWithPort = `${targetHost}${item.destPort ? `:${item.destPort}` : ''}`
                const ruleText = `${item.rule}${item.rulePayload ? `,${item.rulePayload}` : ''}`
                return (
                  <div
                    key={item.id}
                    onClick={() => setSelected(isSelected ? null : item)}
                    className={`v-row ${isSelected ? 'v-row-active' : ''}`}
                    style={{
                      display: 'grid',
                      gridTemplateColumns: 'minmax(184px, 1.65fr) minmax(124px, 1.05fr) minmax(60px, 0.48fr) minmax(144px, 1.2fr) 82px 66px 28px',
                      gap: 10,
                      alignItems: 'center',
                      padding: '8px 18px',
                      borderBottom: '1px solid var(--border)',
                      boxShadow: isSelected ? 'inset 3px 0 0 var(--accent)' : undefined,
                      cursor: 'pointer',
                    }}
                  >
                    <span
                      className="tnum selectable"
                      style={{
                        fontSize: 12,
                        fontWeight: 500,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={`${hostWithPort} (${item.network})`}
                    >
                      {hostWithPort}
                    </span>
                    <span
                      style={{
                        fontSize: 11.5,
                        color: 'var(--text-muted)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={item.process}
                    >
                      {item.process ?? '—'}
                    </span>
                    <span
                      style={{
                        fontSize: 11.5,
                        color: kindColor,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={item.chains.join(' → ')}
                    >
                      {resolveRouteLabel(item.routeGroup, item.chains)}
                    </span>
                    <span
                      className="selectable"
                      style={{
                        fontSize: 11,
                        color: 'var(--text-faint)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={`${item.rule} ${item.rulePayload}`.trim()}
                    >
                      {ruleText}
                    </span>
                    <span className="tnum" style={{ fontSize: 11, textAlign: 'right', color: 'var(--text-muted)', lineHeight: 1.35 }}>
                      ↓ {formatBytes(item.download)}
                      <br />
                      <span style={{ color: 'var(--text-faint)' }}>↑ {formatBytes(item.upload)}</span>
                    </span>
                    <span
                      className="tnum"
                      title={new Date(item.started).toLocaleString('zh-CN')}
                      style={{ fontSize: 11, textAlign: 'right', color: 'var(--text-faint)', whiteSpace: 'nowrap' }}
                    >
                      {formatRelativeTime(item.started, nowTick)}
                    </span>
                    <button
                      type="button"
                      title="断开这条连接"
                      onClick={(event) => {
                        event.stopPropagation()
                        void closeOne(item.id)
                      }}
                      className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                      style={{ width: 28, height: 28 }}
                    >
                      <X size={13} />
                    </button>
                  </div>
                )
              })}
            </div>
          )
        ) : subTab === 'history' ? (
          filteredHistory.length === 0 ? (
            <EmptyState
              icon={<Clock size={18} />}
              title={history.length === 0 ? '暂无最近请求历史' : '没有匹配的请求历史'}
              description="所有经由 Vane 的长连接、200ms 短连接及拨号失败记录都会保留在这里（最多 500 条），便于事后溯源与排错。"
            />
          ) : (
            <div style={{ minWidth: 680 }}>
              <div
                className="v-sticky-header"
                data-scrolled={listScrolled ? 'true' : undefined}
                style={{
                  display: 'grid',
                  gridTemplateColumns: '62px minmax(176px, 1.55fr) minmax(124px, 1.05fr) minmax(56px, 0.45fr) minmax(140px, 1.15fr) 74px 68px',
                  gap: 10,
                  padding: '8px 18px',
                  borderBottom: '1px solid var(--border)',
                  fontSize: 11,
                  fontWeight: 500,
                  color: 'var(--text-faint)',
                }}
              >
                <span>状态</span>
                <span>目标主机</span>
                <span>进程</span>
                <span>路由 / 链路</span>
                <span>命中规则</span>
                <span style={{ textAlign: 'right' }}>耗时 / 流量</span>
                <span style={{ textAlign: 'right' }}>发生时间</span>
              </div>
              {filteredHistory.map((item) => {
                const isSelected = selected?.id === item.id
                const kind = classifyChain(item)
                const kindColor = item.error
                  ? 'var(--danger)'
                  : kind === 'reject'
                    ? 'var(--danger)'
                    : kind === 'direct'
                      ? 'var(--text-muted)'
                      : 'var(--accent)'
                const targetHost = item.host || item.destIp || '未知目标'
                const hostWithPort = `${targetHost}${item.destPort ? `:${item.destPort}` : ''}`
                const ruleText = `${item.rule || '—'}${item.rulePayload ? `,${item.rulePayload}` : ''}`
                return (
                  <div
                    key={item.id}
                    onClick={() => setSelected(isSelected ? null : item)}
                    className={`v-row ${isSelected ? 'v-row-active' : ''}`}
                    style={{
                      display: 'grid',
                      gridTemplateColumns: '62px minmax(176px, 1.55fr) minmax(124px, 1.05fr) minmax(56px, 0.45fr) minmax(140px, 1.15fr) 74px 68px',
                      gap: 10,
                      alignItems: 'center',
                      padding: '8px 18px',
                      borderBottom: '1px solid var(--border)',
                      boxShadow: isSelected ? 'inset 3px 0 0 var(--accent)' : undefined,
                      cursor: 'pointer',
                    }}
                  >
                    <span>
                      {item.error ? (
                        <Pill colour="var(--danger)" title={item.error}>
                          失败
                        </Pill>
                      ) : item.active ? (
                        <Pill colour="var(--ok)">活动中</Pill>
                      ) : item.source === 'log' ? (
                        <Pill colour="var(--accent)" title="日志捕获的瞬时短连接">
                          短连接
                        </Pill>
                      ) : (
                        <Pill>已结束</Pill>
                      )}
                    </span>
                    <div style={{ display: 'flex', flexDirection: 'column', minWidth: 0 }}>
                      <span
                        className="tnum selectable"
                        style={{
                          fontSize: 12,
                          fontWeight: 500,
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                        title={`${hostWithPort} (${item.network})`}
                      >
                        {hostWithPort}
                      </span>
                      {item.destIp && item.host && item.destIp !== item.host ? (
                        <span className="mono" style={{ fontSize: 10.5, color: 'var(--text-faint)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          IP {item.destIp}
                        </span>
                      ) : item.error ? (
                        <span style={{ fontSize: 10.5, color: 'var(--danger)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={item.error}>
                          {item.error}
                        </span>
                      ) : null}
                    </div>
                    <span
                      style={{
                        fontSize: 11.5,
                        color: 'var(--text-muted)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={item.process}
                    >
                      {item.process ?? '—'}
                    </span>
                    <span
                      style={{
                        fontSize: 11.5,
                        color: kindColor,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={item.chains.join(' → ')}
                    >
                      {resolveRouteLabel(item.routeGroup, item.chains)}
                    </span>
                    <span
                      className="selectable"
                      style={{
                        fontSize: 11,
                        color: 'var(--text-faint)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={`${item.rule} ${item.rulePayload}`.trim()}
                    >
                      {ruleText}
                    </span>
                    <span className="tnum" style={{ fontSize: 11, textAlign: 'right', color: 'var(--text-muted)', lineHeight: 1.35 }}>
                      {item.durationMs > 0 ? formatDuration(item.durationMs) : item.source === 'log' ? '瞬时' : '—'}
                      {item.download + item.upload > 0 ? (
                        <>
                          <br />
                          <span style={{ color: 'var(--text-faint)' }}>{formatBytes(item.download + item.upload)}</span>
                        </>
                      ) : null}
                    </span>
                    <span
                      className="tnum"
                      title={new Date(item.started).toLocaleString('zh-CN')}
                      style={{ fontSize: 11, textAlign: 'right', color: 'var(--text-faint)', whiteSpace: 'nowrap' }}
                    >
                      {formatRelativeTime(item.started, nowTick)}
                    </span>
                  </div>
                )
              })}
            </div>
          )
        ) : filteredLogs.length === 0 ? (
          <EmptyState
            icon={<Terminal size={18} />}
            title={logs.length === 0 ? '暂无引擎日志' : '没有匹配的日志条目'}
          />
        ) : (
          <div style={{ padding: '6px 0' }}>
            {filteredLogs.map((entry, index) => (
              <div
                key={`${entry.ts}-${index}`}
                className="v-row"
                style={{
                  display: 'grid',
                  gridTemplateColumns: '64px 58px 1fr',
                  gap: 10,
                  padding: '3px 18px',
                  fontSize: 11.5,
                  lineHeight: 1.5,
                }}
              >
                <span className="tnum" style={{ color: 'var(--text-faint)' }}>
                  {shortTime(entry.ts)}
                </span>
                <span
                  className="mono"
                  style={{
                    color: LOG_COLOUR[entry.level.toLowerCase()] ?? 'var(--text-muted)',
                    fontSize: 11,
                    fontWeight: 600,
                  }}
                >
                  {entry.level.toLowerCase()}
                </span>
                <span className="mono selectable" style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                  {entry.payload}
                </span>
              </div>
            ))}
          </div>
        )}
          </div>
        </div>

        {/* Non-blocking Right-Side Connection Inspector Drawer */}
        {(subTab === 'connections' || subTab === 'history') && inspectorItem ? (
          <aside
            aria-label="连接详情"
            className="v-surface v-side-drawer"
            style={{
              width: 'clamp(288px, 31vw, 340px)',
              flex: 'none',
              display: 'flex',
              flexDirection: 'column',
              overflow: 'hidden',
            }}
          >
            <header
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                padding: '11px 14px',
                borderBottom: '1px solid var(--border)',
              }}
            >
              <div style={{ display: 'flex', flexDirection: 'column', gap: 3, minWidth: 0, flex: 1 }}>
                <MiddleTruncate
                  text={`${inspectorItem.host || inspectorItem.destIp}${inspectorItem.destPort ? `:${inspectorItem.destPort}` : ''}`}
                  tailChars={14}
                  className="mono selectable"
                  style={{ fontSize: 13, fontWeight: 650 }}
                />
                <div style={{ display: 'flex', alignItems: 'center', gap: 5, flexWrap: 'wrap' }}>
                  <Pill>{inspectorItem.network.toUpperCase()}</Pill>
                  {inspectorItem.error ? (
                    <Pill colour="var(--danger)">拨号失败</Pill>
                  ) : inspectorClosed ? (
                    <Pill colour="var(--text-faint)">
                      {inspectorItem.source === 'log' ? '瞬时短连接' : '连接已结束'}
                    </Pill>
                  ) : (
                    <Pill colour="var(--ok)">活动中</Pill>
                  )}
                </div>
              </div>
              <Button small iconOnly variant="ghost" onClick={() => setSelected(null)} title="关闭检查抽屉 (Esc)">
                <X size={14} />
              </Button>
            </header>

            <div style={{ flex: '1 1 auto', overflowY: 'auto', padding: '10px 14px', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div>
                <KeyValueRow
                  label="目标主机"
                  value={
                    <span className="mono selectable" style={{ wordBreak: 'break-all' }}>
                      {inspectorItem.host || '—'}
                      {inspectorItem.destPort ? `:${inspectorItem.destPort}` : ''}
                    </span>
                  }
                />
                <KeyValueRow
                  label="落地 IP"
                  value={<span className="mono selectable">{inspectorItem.destIp || '—'}</span>}
                />
                <KeyValueRow
                  label="所属进程"
                  value={<span className="mono selectable">{inspectorItem.process || '—'}</span>}
                />
                <KeyValueRow
                  label="路由链路"
                  value={<span className="mono selectable" style={{ wordBreak: 'break-word' }}>{inspectorItem.chains.join(' → ') || '—'}</span>}
                />
                <KeyValueRow
                  label="命中规则"
                  value={
                    inspectorItem.rule ? (
                      <InlineCode>
                        {inspectorItem.rule}
                        {inspectorItem.rulePayload ? `,${inspectorItem.rulePayload}` : ''}
                      </InlineCode>
                    ) : (
                      '—'
                    )
                  }
                />
                <KeyValueRow
                  label="流量统计"
                  value={
                    <span className="tnum">
                      ↓ {formatBytes(inspectorItem.download)} / ↑ {formatBytes(inspectorItem.upload)}
                    </span>
                  }
                />
                <KeyValueRow
                  label="耗时 / 发生"
                  value={
                    <span className="tnum" title={new Date(inspectorItem.started).toLocaleString('zh-CN')}>
                      {inspectorItem.durationMs ? `${formatDuration(inspectorItem.durationMs)} · ` : ''}
                      {formatRelativeTime(inspectorItem.started, nowTick)}
                    </span>
                  }
                />
              </div>

              {inspectorItem.error ? (
                <div
                  className="mono selectable"
                  style={{
                    padding: '7px 10px',
                    borderRadius: 8,
                    background: 'var(--danger-soft)',
                    border: '1px solid color-mix(in srgb, var(--danger) 28%, transparent)',
                    color: 'var(--danger)',
                    fontSize: 11.5,
                    lineHeight: 1.5,
                  }}
                >
                  {inspectorItem.error}
                </div>
              ) : null}

              <div style={{ display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 10, borderTop: '1px solid var(--border)' }}>
                <span style={{ fontSize: 11.5, fontWeight: 600, color: 'var(--text-muted)' }}>快速添加分流规则</span>
                {isIPAddress(inspectorItem.host || inspectorItem.destIp || '') ? (
                  <InlineCode>{`IP-CIDR,${inspectorItem.host || inspectorItem.destIp}`}</InlineCode>
                ) : (
                  <SegmentedControl
                    small
                    fullWidth
                    value={ruleKind}
                    options={[
                      {
                        value: 'DOMAIN',
                        label: `精确`,
                        title: inspectorItem.host || inspectorItem.destIp || '',
                      },
                      {
                        value: 'DOMAIN-SUFFIX',
                        label: `*.${suggestSuffix(inspectorItem.host || inspectorItem.destIp || '').slice(0, 18)}`,
                        title: `DOMAIN-SUFFIX,${suggestSuffix(inspectorItem.host || inspectorItem.destIp || '')}`,
                      },
                    ]}
                    onChange={setRuleKind}
                  />
                )}
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <Select
                    small
                    value={targetGroup || routes.find((r) => r.action === 'proxy')?.id || routes[0]?.id || ''}
                    onChange={(e) => setTargetGroup(e.target.value)}
                    style={{ flex: 1, minWidth: 0 }}
                  >
                    {routes.map((route) => (
                      <option key={route.id} value={route.id}>
                        {route.name}
                      </option>
                    ))}
                  </Select>
                  <Button small variant="primary" loading={addingRule} onClick={() => void routeTo()}>
                    <Plus size={12} />
                    添加
                  </Button>
                </div>
                {inspectorItem.process ? (
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, paddingTop: 4 }}>
                    <span style={{ fontSize: 11, color: 'var(--text-faint)' }}>
                      按进程绑定 <InlineCode>{inspectorItem.process}</InlineCode>
                    </span>
                    <Button
                      small
                      variant="default"
                      disabled={procBusy === inspectorItem.process}
                      onClick={() => {
                        const gid = targetGroup || routes.find((r) => r.action === 'proxy')?.id || routes[0]?.id || ''
                        if (gid && inspectorItem.process) void bindProcessRoute(inspectorItem.process, gid)
                      }}
                    >
                      绑定进程
                    </Button>
                  </div>
                ) : null}
              </div>
            </div>

            <footer
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                padding: '10px 14px',
                borderTop: '1px solid var(--border)',
                background: 'var(--bg)',
              }}
            >
              <Button small onClick={() => void copyText(inspectorItem.host || inspectorItem.destIp || '', '目标地址')}>
                <Copy size={12} />
                复制目标
              </Button>
              {!inspectorClosed ? (
                <Button small variant="danger" onClick={() => void closeOne(inspectorItem.id)}>
                  断开连接
                </Button>
              ) : null}
            </footer>
          </aside>
        ) : null}
      </div>

      <ConfirmDialog
        open={confirmCloseAll}
        title="断开全部连接"
        message={`确定要断开当前全部 ${connections.length} 条活动连接吗？正在进行的下载或长连接会中断并重新建立。`}
        confirmLabel="全部断开"
        onCancel={() => setConfirmCloseAll(false)}
        onConfirm={() => void closeAll()}
      />
    </div>
  )
}
