/**
 * Overview: compact live telemetry cockpit + route group status cards +
 * region quick-filter pills + persistent exit verification + flagged node grid.
 *
 * Tick subscriptions remain strictly isolated inside `LiveTelemetryHero`,
 * `CountersPanel`, `RouteCardLive`, and `RouteActiveLine`.
 */

import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import {
  Activity,
  ArrowDown,
  ArrowDownUp,
  ArrowUp,
  Check,
  ChevronRight,
  Copy,
  Crosshair,
  EyeOff,
  Filter,
  Gauge,
  Globe,
  Layers,
  Lock,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Square,
  Unlock,
  Waypoints,
  Zap,
} from 'lucide-react'
import type { Action, ExitProbeResult, NodeView, Policy, RouteView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import {
  RegionFlag,
  cleanNodeDisplayName,
  countryName,
  resolveCountryCode,
} from '../components/RegionFlag'
import {
  Button,
  DelayBadge,
  EmptyState,
  Pill,
  SearchInput,
  SegmentedControl,
  Sparkline,
  SplitButton,
  formatBytes,
  formatExpiry,
  formatRate,
  hasOpenModal,
  quotaPercent,
} from '../components/primitives'

const POLICIES: { value: Policy; label: string }[] = [
  { value: 'auto', label: '自动' },
  { value: 'fallback', label: '故障转移' },
  { value: 'fixed', label: '固定' },
]

const ACTION_LABEL: Record<Action, string> = {
  proxy: '代理',
  direct: '直连',
  reject: '拒绝',
}

function formatBandwidth(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return ''
  const mb = bps / (1024 * 1024)
  if (mb >= 1) return `${mb.toFixed(mb >= 10 ? 1 : 2)} MB/s`
  return `${Math.round(bps / 1024)} KB/s`
}

function bandwidthColour(bps: number): string {
  const mb = bps / (1024 * 1024)
  if (mb >= 10) return 'var(--ok)'
  if (mb >= 2) return 'var(--warn)'
  return 'var(--danger)'
}

/** Leaf tick subscriber: throughput curve + real-time rates. */
const LiveTelemetryHero = memo(function LiveTelemetryHero({ paused }: { paused: boolean }) {
  const ring = useTickStore((state) => state.speedRing)
  const last = ring.length > 0 ? ring[ring.length - 1] : undefined

  return (
    <div
      className="v-surface"
      style={{
        padding: '14px 16px',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        gap: 10,
      }}
    >
      <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 12 }}>
        <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>实时吞吐</span>
        <div className="tnum" style={{ display: 'flex', alignItems: 'center', gap: 14, fontSize: 14, fontWeight: 650 }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: 'var(--accent)' }}>
            <ArrowDown size={13} />
            {formatRate(last?.downBps ?? 0)}
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: 'var(--ok)' }}>
            <ArrowUp size={13} />
            {formatRate(last?.upBps ?? 0)}
          </span>
        </div>
      </div>
      <Sparkline points={paused ? [] : ring} width={380} height={62} fullWidth />
    </div>
  )
})

/** Leaf tick subscriber: today's traffic totals + clickable active connections counter. */
const CountersPanel = memo(function CountersPanel({ onOpenActivity }: { onOpenActivity: () => void }) {
  const counters = useTickStore((state) => state.counters)

  return (
    <div
      className="v-surface"
      style={{
        padding: '14px 16px',
        display: 'grid',
        gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
        gap: 12,
      }}
    >
      <div style={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 6 }}>
        <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>今日下行</span>
        <span className="tnum" style={{ fontSize: 19, fontWeight: 700, letterSpacing: '-0.02em' }}>
          {formatBytes(counters?.downToday ?? 0)}
        </span>
        <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
          本次 {formatBytes(counters?.downRun ?? 0)}
        </span>
      </div>

      <div
        style={{
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          gap: 6,
          paddingLeft: 12,
          borderLeft: '1px solid var(--border)',
        }}
      >
        <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>今日上行</span>
        <span className="tnum" style={{ fontSize: 19, fontWeight: 700, letterSpacing: '-0.02em' }}>
          {formatBytes(counters?.upToday ?? 0)}
        </span>
        <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
          本次 {formatBytes(counters?.upRun ?? 0)}
        </span>
      </div>

      <button
        type="button"
        onClick={onOpenActivity}
        className="v-row v-hover-transparent"
        title="点击查看实时连接详情"
        style={{
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          gap: 6,
          padding: '2px 8px 2px 12px',
          margin: '-2px -8px -2px 0',
          borderRadius: 9,
          border: 'none',
          borderLeft: '1px solid var(--border)',
          textAlign: 'left',
          cursor: 'pointer',
        }}
      >
        <span style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 11.5, color: 'var(--text-faint)' }}>
          <span>活动连接</span>
          <Activity size={12} />
        </span>
        <span className="tnum" style={{ fontSize: 19, fontWeight: 700, letterSpacing: '-0.02em', color: 'var(--text)' }}>
          {counters?.activeConns ?? 0}
        </span>
        <span style={{ fontSize: 10.5, color: 'var(--accent)', display: 'inline-flex', alignItems: 'center', gap: 2 }}>
          查看详情 <ChevronRight size={11} />
        </span>
      </button>
    </div>
  )
})

/** Snapshot-only subscriber: compact subscription quota summary card. */
const ProviderMiniCard = memo(function ProviderMiniCard({ onOpen }: { onOpen: () => void }) {
  const providers = useSnapshotStore((state) => state.snapshot?.providers ?? [])
  const enabled = providers.filter((provider) => provider.enabled)

  if (enabled.length === 0) {
    return (
      <div
        className="v-surface"
        style={{
          padding: '14px 16px',
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          gap: 10,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 7, fontSize: 12, color: 'var(--text-muted)' }}>
          <Layers size={14} />
          <span>订阅源</span>
        </div>
        <span style={{ fontSize: 12, color: 'var(--text-faint)' }}>尚未启用订阅，添加后即可选择节点。</span>
        <div>
          <Button small variant="primary" onClick={onOpen}>
            添加订阅
          </Button>
        </div>
      </div>
    )
  }

  const primary = enabled[0]!
  const percent = quotaPercent(primary.usage.used, primary.usage.total)
  const barColour = percent >= 90 ? 'var(--danger)' : percent >= 75 ? 'var(--warn)' : 'var(--ok)'

  return (
    <button
      type="button"
      onClick={onOpen}
      className="v-surface v-row"
      title={primary.lastError ?? primary.url ?? primary.name}
      style={{
        padding: '14px 16px',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        gap: 9,
        textAlign: 'left',
        cursor: 'pointer',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, width: '100%' }}>
        <span
          style={{
            fontSize: 12.5,
            fontWeight: 600,
            color: 'var(--text)',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
          }}
        >
          {primary.name}
          {enabled.length > 1 ? ` (+${enabled.length - 1})` : ''}
        </span>
        <span
          className="tnum"
          style={{ fontSize: 11, color: 'var(--text-faint)', flex: 'none' }}
          title={`已启用 ${enabled.length} 个订阅共 ${enabled.reduce((acc, item) => acc + item.nodeCount, 0)} 个节点`}
        >
          {enabled.length > 1 ? `总计 ` : ''}
          {enabled.reduce((acc, item) => acc + item.nodeCount, 0)} 节点
        </span>
      </div>

      <div style={{ width: '100%', height: 5, borderRadius: 999, background: 'var(--surface-raised)', overflow: 'hidden' }}>
        <div style={{ width: `${percent}%`, height: '100%', background: barColour, borderRadius: 999 }} />
      </div>

      <div
        className="tnum"
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
          width: '100%',
          fontSize: 11,
          color: 'var(--text-faint)',
        }}
      >
        <span>
          {primary.usage.total > 0
            ? `${formatBytes(primary.usage.used)} / ${formatBytes(primary.usage.total)}`
            : '未报告配额'}
        </span>
        <span>{formatExpiry(primary.usage.expireAt)}</span>
      </div>
    </button>
  )
})

/** Leaf tick subscriber inside a compact route status card. */
const RouteCardLive = memo(function RouteCardLive({
  route,
}: {
  route: RouteView
}) {
  const live = useTickStore((state) => state.routeNodes[route.id])
  const nodeName = live?.node ?? route.currentNode
  const delay = live?.delay ?? route.currentDelay
  const matchedNode = route.nodes.find((n) => n.name === nodeName)
  const code = matchedNode ? resolveCountryCode(matchedNode) : nodeName ? resolveCountryCode({ name: nodeName }) : ''

  return (
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, width: '100%' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0, flex: 1 }}>
        <RegionFlag code={code} size={15} />
        <span
          style={{
            fontSize: 11.5,
            color: nodeName ? 'var(--text-muted)' : 'var(--text-faint)',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
          }}
        >
          {nodeName ? cleanNodeDisplayName(nodeName) : '待选择'}
        </span>
      </div>
      <DelayBadge delay={delay} />
    </div>
  )
})

/** Leaf tick subscriber for the auto/fallback live status strip. */
const RouteActiveLine = memo(function RouteActiveLine({
  routeId,
  fallbackNode,
  fallbackDelay,
  policy,
}: {
  routeId: string
  fallbackNode: string
  fallbackDelay: number
  policy: Policy
}) {
  const live = useTickStore((state) => state.routeNodes[routeId])
  const node = live?.node ?? fallbackNode
  const delay = live?.delay ?? fallbackDelay

  return (
    <div
      style={{
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 12,
        padding: '7px 12px',
        borderRadius: 9,
        background: 'color-mix(in srgb, var(--accent) 7%, var(--surface))',
        border: '1px solid color-mix(in srgb, var(--accent) 18%, var(--border))',
        fontSize: 12,
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
        {policy === 'auto' ? (
          <Zap size={13} style={{ color: 'var(--accent)', flex: 'none' }} />
        ) : (
          <ShieldCheck size={13} style={{ color: 'var(--accent)', flex: 'none' }} />
        )}
        <span style={{ color: 'var(--text-muted)' }}>
          {policy === 'auto' ? '自动测速托管' : '故障转移托管'} · 当前出口：
        </span>
        <span style={{ fontWeight: 600, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
          {node ? cleanNodeDisplayName(node) : '待选择'}
        </span>
        <DelayBadge delay={delay} />
      </div>
      <span style={{ fontSize: 11, color: 'var(--text-faint)', whiteSpace: 'nowrap' }}>
        点击任意节点卡片即固定切换
      </span>
    </div>
  )
})

export function OverviewPage() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const visible = useUIStore((state) => state.visible)
  const tab = useUIStore((state) => state.tab)
  const setTab = useUIStore((state) => state.setTab)
  const focusRouteId = useUIStore((state) => state.focusRouteId)
  const setFocusRouteId = useUIStore((state) => state.setFocusRouteId)
  const setSelectedRouteId = useUIStore((state) => state.setSelectedRouteId)
  const exitProbes = useUIStore((state) => state.exitProbes)
  const recordExitProbe = useUIStore((state) => state.recordExitProbe)
  const recordExitProbes = useUIStore((state) => state.recordExitProbes)
  const showToast = useUIStore((state) => state.showToast)

  const [filter, setFilter] = useState('')
  const [regionFilter, setRegionFilter] = useState<string>('all')
  const [sortByDelay, setSortByDelay] = useState(false)
  const [hideFailed, setHideFailed] = useState(false)
  const [onlyNonCn, setOnlyNonCn] = useState(false)
  const [probingGroup, setProbingGroup] = useState(false)
  const [probingAll, setProbingAll] = useState(false)
  const [batchProbing, setBatchProbing] = useState(false)
  const [probingNodes, setProbingNodes] = useState<Set<string>>(() => new Set())
  const bwStatus = snapshot?.bandwidthProbe
  const bwRunning = Boolean(bwStatus?.running)
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [locatedNode, setLocatedNode] = useState<string | null>(null)
  const [regionsExpanded, setRegionsExpanded] = useState(false)
  const [stripFade, setStripFade] = useState<{ left: boolean; right: boolean }>({ left: false, right: false })
  const [ctxMenu, setCtxMenu] = useState<{ clientX: number; clientY: number; node: NodeView } | null>(null)
  const [ctxPos, setCtxPos] = useState<{ left: number; top: number; origin: string }>({
    left: 0,
    top: 0,
    origin: 'top left',
  })

  const nodeRefs = useRef<Map<string, HTMLDivElement>>(new Map())
  const stripRef = useRef<HTMLDivElement>(null)
  const ctxMenuRef = useRef<HTMLDivElement>(null)
  const paused = !visible || tab !== 'overview'

  // A node is being verified by this window, or by the core on its own.
  const isNodeProbing = (node: NodeView) => Boolean(node.exitProbing) || probingNodes.has(node.name)

  const effectiveExit = (node: NodeView) => {
    const cached: ExitProbeResult | undefined = exitProbes[node.name]
    const country = cached?.country ?? node.exitCountry
    const colo = cached?.colo ?? node.exitColo
    const ip = cached?.ip ?? node.exitIp
    const warp = cached?.warp ?? node.exitWarp
    const verified = cached?.source === 'probe' || node.exitSource === 'probe'
    const resolved = resolveCountryCode({ name: node.name, exitCountry: country })
    const nameGuess = resolveCountryCode({ name: node.name })
    const isCN = (country ?? resolved).toUpperCase() === 'CN'
    const isSpoofed = Boolean(verified && nameGuess && country && nameGuess !== country.toUpperCase())
    return { country, colo, ip, warp, verified, resolved, nameGuess, isCN, isSpoofed }
  }

  const proxyRoutes = useMemo<RouteView[]>(
    () => (snapshot?.routes ?? []).filter((route) => route.action === 'proxy'),
    [snapshot?.routes],
  )

  const otherRoutes = useMemo<RouteView[]>(
    () => (snapshot?.routes ?? []).filter((route) => route.action !== 'proxy'),
    [snapshot?.routes],
  )

  const activeRoute = useMemo<RouteView | null>(() => {
    if (proxyRoutes.length === 0) return null
    if (focusRouteId) {
      const hit = proxyRoutes.find((route) => route.id === focusRouteId)
      if (hit) return hit
    }
    return proxyRoutes.find((route) => route.id === 'default') ?? proxyRoutes[0] ?? null
  }, [proxyRoutes, focusRouteId])

  // Derive region chips dynamically from effective (measured + guessed) countries.
  const regionChips = useMemo(() => {
    if (!activeRoute) return []
    const counts = new Map<string, number>()
    for (const node of activeRoute.nodes) {
      const cached = exitProbes[node.name]
      const code = resolveCountryCode({ name: node.name, exitCountry: cached?.country ?? node.exitCountry }) || 'OTHER'
      counts.set(code, (counts.get(code) ?? 0) + 1)
    }
    return Array.from(counts.entries())
      .sort((a, b) => b[1] - a[1])
      .map(([code, count]) => ({ code, count }))
  }, [activeRoute, exitProbes])

  const effectiveRegion =
    regionFilter !== 'all' && !regionChips.some((c) => c.code === regionFilter) ? 'all' : regionFilter

  const visibleRegionChips = useMemo(() => {
    const LIMIT = 8
    if (regionsExpanded || regionChips.length <= LIMIT) {
      return { shown: regionChips, hidden: [] as typeof regionChips }
    }
    const base = regionChips.slice(0, LIMIT)
    const rest = regionChips.slice(LIMIT)
    if (effectiveRegion !== 'all' && !base.some((c) => c.code === effectiveRegion)) {
      const activeChip = rest.find((c) => c.code === effectiveRegion)
      if (activeChip) {
        const swapped = [...base.slice(0, LIMIT - 1), activeChip]
        const remaining = regionChips.filter((c) => !swapped.some((s) => s.code === c.code))
        return { shown: swapped, hidden: remaining }
      }
    }
    return { shown: base, hidden: rest }
  }, [regionChips, regionsExpanded, effectiveRegion])

  useEffect(() => {
    setRegionsExpanded(false)
  }, [activeRoute?.id])

  const updateStripFade = useCallback(() => {
    const el = stripRef.current
    if (!el) return
    const left = el.scrollLeft > 4
    const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 4
    setStripFade((prev) => (prev.left === left && prev.right === right ? prev : { left, right }))
  }, [])

  useEffect(() => {
    updateStripFade()
    const el = stripRef.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const obs = new ResizeObserver(updateStripFade)
    obs.observe(el)
    return () => obs.disconnect()
  }, [updateStripFade, proxyRoutes.length])

  useLayoutEffect(() => {
    if (!ctxMenu || !ctxMenuRef.current) return
    const menuW = ctxMenuRef.current.offsetWidth || 196
    const menuH = ctxMenuRef.current.offsetHeight || 120
    const flipX = ctxMenu.clientX + menuW + 8 > window.innerWidth
    const flipY = ctxMenu.clientY + menuH + 8 > window.innerHeight
    const left = flipX
      ? Math.max(8, ctxMenu.clientX - menuW)
      : Math.min(window.innerWidth - menuW - 8, Math.max(8, ctxMenu.clientX))
    const top = flipY
      ? Math.max(8, ctxMenu.clientY - menuH)
      : Math.min(window.innerHeight - menuH - 8, Math.max(8, ctxMenu.clientY))
    setCtxPos({
      left,
      top,
      origin: `${flipY ? 'bottom' : 'top'} ${flipX ? 'right' : 'left'}`,
    })
  }, [ctxMenu])

  const filteredNodes = useMemo(() => {
    if (!activeRoute) return []
    const needle = filter.trim().toLowerCase()
    let list = activeRoute.nodes
    if (effectiveRegion !== 'all') {
      list = list.filter((node) => {
        const cached = exitProbes[node.name]
        const code = resolveCountryCode({ name: node.name, exitCountry: cached?.country ?? node.exitCountry }) || 'OTHER'
        return code === effectiveRegion
      })
    }
    if (hideFailed) list = list.filter((node) => !node.failed)
    if (onlyNonCn) {
      list = list.filter((node) => {
        const cached = exitProbes[node.name]
        const country = (cached?.country ?? node.exitCountry ?? '').toUpperCase()
        const resolved = resolveCountryCode({ name: node.name, exitCountry: country })
        return (country || resolved).toUpperCase() !== 'CN'
      })
    }
    if (needle) {
      list = list.filter((node) => {
        const cached = exitProbes[node.name]
        const exitCountry = cached?.country ?? node.exitCountry ?? ''
        return (
          node.name.toLowerCase().includes(needle) ||
          (node.provider ?? '').toLowerCase().includes(needle) ||
          exitCountry.toLowerCase().includes(needle)
        )
      })
    }
    if (sortByDelay) {
      list = [...list].sort((a, b) => {
        const aRank = a.failed ? 2 : a.delay > 0 ? 0 : 1
        const bRank = b.failed ? 2 : b.delay > 0 ? 0 : 1
        if (aRank !== bRank) return aRank - bRank
        if (aRank === 0) return a.delay - b.delay
        return a.name.localeCompare(b.name)
      })
    }
    return list
  }, [activeRoute, effectiveRegion, filter, hideFailed, onlyNonCn, sortByDelay, exitProbes])

  // Close context menu on click-away, scroll, blur, or Escape.
  useEffect(() => {
    if (!ctxMenu) return
    const close = () => setCtxMenu(null)
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !useUIStore.getState().commandOpen && !hasOpenModal()) {
        e.stopPropagation()
        setCtxMenu(null)
      }
    }
    window.addEventListener('click', close)
    window.addEventListener('blur', close)
    window.addEventListener('scroll', close, true)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('click', close)
      window.removeEventListener('blur', close)
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('keydown', onKey)
    }
  }, [ctxMenu])

  // Clear located pulse after animation finishes.
  useEffect(() => {
    if (!locatedNode) return
    const t = window.setTimeout(() => setLocatedNode(null), 1150)
    return () => window.clearTimeout(t)
  }, [locatedNode])

  if (!snapshot) {
    return (
      <EmptyState
        icon={<Waypoints size={18} />}
        title="正在读取核心状态…"
        description="如果长时间未响应，请检查 vane-core 是否正常运行。"
      />
    )
  }

  const selectNode = async (routeId: string, nodeName: string) => {
    setBusyAction(`node:${nodeName}`)
    try {
      await api.selectNode(routeId, nodeName)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换节点失败')
    } finally {
      setBusyAction(null)
    }
  }

  const setPolicy = async (route: RouteView, policy: Policy) => {
    setBusyAction(`policy:${route.id}`)
    try {
      await api.setPolicy(route.id, policy)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换策略失败')
    } finally {
      setBusyAction(null)
    }
  }

  const toggleLock = async (route: RouteView) => {
    setBusyAction(`lock:${route.id}`)
    try {
      const response = await api.setLock(route.id, !route.locked)
      if (response.warning) showToast('error', response.warning)
      else showToast('ok', !route.locked ? '已锁定出口' : '已解除出口锁定')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修改锁定失败')
    } finally {
      setBusyAction(null)
    }
  }

  const probeCurrent = async () => {
    if (!activeRoute || probingGroup) return
    setProbingGroup(true)
    try {
      await api.probeSpeed(activeRoute.id)
      showToast('ok', `${activeRoute.name} 测速完成`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '测速失败')
    } finally {
      setProbingGroup(false)
    }
  }

  const probeAll = async () => {
    if (probingAll) return
    setProbingAll(true)
    try {
      await api.probeSpeed()
      showToast('ok', '全部路由组测速完成')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '全部测速失败')
    } finally {
      setProbingAll(false)
    }
  }

  const probeExit = async (nodeName: string) => {
    setProbingNodes((prev) => new Set(prev).add(nodeName))
    try {
      const res = await api.probeExit(nodeName)
      recordExitProbe(res)
      const where = res.country
        ? `${res.country}${res.colo ? ` · ${res.colo}` : ''}${res.ip ? ` · ${res.ip}` : ''}${res.warp ? ' · WARP' : ''}`
        : '未知'
      showToast('ok', res.source === 'probe' ? `实测出口：${where}` : `名称推测出口：${where}`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '出口探测失败')
    } finally {
      setProbingNodes((prev) => {
        const next = new Set(prev)
        next.delete(nodeName)
        return next
      })
    }
  }

  const probeBatchVisible = async () => {
    if (!activeRoute || batchProbing || filteredNodes.length === 0) return
    const targetNames = filteredNodes.map((n) => n.name)
    setBatchProbing(true)
    try {
      const res = await api.probeExitBatch({
        groupId: effectiveRegion === 'all' && !filter && !hideFailed && !onlyNonCn ? activeRoute.id : undefined,
        nodes: effectiveRegion === 'all' && !filter && !hideFailed && !onlyNonCn ? undefined : targetNames,
      })
      recordExitProbes(res.results)
      const verified = res.results.filter((r) => r.source === 'probe')
      const cnCount = verified.filter((r) => (r.country ?? '').toUpperCase() === 'CN').length
      if (res.failed > 0 && verified.length === 0) {
        showToast('error', `批量验真失败（${res.failed} 个超时或不可达）`)
      } else {
        showToast(
          cnCount > 0 ? 'error' : 'ok',
          `已验真 ${verified.length} 个节点${cnCount > 0 ? `，发现 ${cnCount} 个疑送中 (CN)` : ''}${res.failed > 0 ? `，${res.failed} 个超时` : ''}`,
        )
      }
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '批量出口验真失败')
    } finally {
      setBatchProbing(false)
    }
  }

  const probeBandwidthNode = async (nodeName: string) => {
    if (bwRunning) return
    try {
      const res = await api.probeBandwidth({ node: nodeName })
      const item = res.results[0]
      if (res.cancelled) {
        showToast('ok', `已停止测速 ${nodeName}`)
      } else if (item && !item.error && item.bytesPerSec > 0) {
        showToast('ok', `${nodeName} 下载速度：${formatBandwidth(item.bytesPerSec)}`)
      } else {
        showToast('error', `${nodeName} 测带宽失败${item?.error ? `：${item.error}` : ''}`)
      }
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '带宽测速失败')
    }
  }

  const probeBandwidthGroup = async () => {
    if (!activeRoute || bwRunning) return
    try {
      const res = await api.probeBandwidth({ groupId: activeRoute.id })
      const okCount = res.results.filter((item) => !item.error && item.bytesPerSec > 0).length
      if (res.cancelled) {
        showToast('ok', `已停止测带宽，完成 ${okCount} 个节点`)
      } else {
        showToast(
          okCount > 0 ? 'ok' : 'error',
          `${activeRoute.name} 测带宽完成：${okCount} 个成功${res.failed > 0 ? `，${res.failed} 个失败` : ''}`,
        )
      }
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '分组带宽测速失败')
    }
  }

  const stopBandwidthProbe = async () => {
    try {
      await api.cancelBandwidthProbe()
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '停止测速失败')
    }
  }

  const copyNodeName = async (name: string) => {
    try {
      await navigator.clipboard.writeText(name)
      showToast('ok', '已复制节点名称')
    } catch {
      showToast('error', '复制失败')
    }
  }

  const liveActiveNode = useTickStore((state) =>
    activeRoute ? (state.routeNodes[activeRoute.id]?.node ?? '') : '',
  )
  const effectiveCurrentNode = liveActiveNode || activeRoute?.currentNode || ''

  const locateCurrentNode = () => {
    if (!activeRoute) return
    const target =
      activeRoute.nodes.find((n) => (effectiveCurrentNode ? n.name === effectiveCurrentNode : n.selected))?.name ??
      effectiveCurrentNode
    if (!target) return
    if (effectiveRegion !== 'all' || filter || hideFailed || onlyNonCn) {
      setRegionFilter('all')
      setFilter('')
      setHideFailed(false)
      setOnlyNonCn(false)
    }
    window.setTimeout(() => {
      const el = nodeRefs.current.get(target)
      if (el) {
        el.scrollIntoView({ behavior: 'smooth', block: 'center' })
        setLocatedNode(target)
      }
    }, 30)
  }

  // Resolve persistent exit verification info for the currently active node.
  const activeNodeObj = activeRoute?.nodes.find((n) =>
    effectiveCurrentNode ? n.name === effectiveCurrentNode : n.selected,
  )
  const activeExit = activeNodeObj ? effectiveExit(activeNodeObj) : null
  const activeExitCountry = activeExit?.country
  const activeExitColo = activeExit?.colo
  const activeExitIp = activeExit?.ip
  const activeExitWarp = activeExit?.warp
  const activeExitVerified = activeExit?.verified ?? false
  const activeExitProbing = Boolean(activeNodeObj && isNodeProbing(activeNodeObj))

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Top Cockpit: Smooth Telemetry + Counters + Provider Quota */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'minmax(260px, 1.45fr) minmax(240px, 1.05fr) minmax(200px, 0.85fr)',
          gap: 12,
        }}
      >
        <LiveTelemetryHero paused={paused} />
        <CountersPanel onOpenActivity={() => setTab('activity')} />
        <ProviderMiniCard onOpen={() => setTab('providers')} />
      </div>

      {/* Main Hero Section: Compact Route Group Status Cards + Region Pills + Flagged Node Grid */}
      {activeRoute ? (
        <section style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {/* Route Group Compact Status Card Strip */}
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
            <div
              ref={stripRef}
              onScroll={updateStripFade}
              className="v-edge-fade"
              data-fade-left={stripFade.left ? 'true' : undefined}
              data-fade-right={stripFade.right ? 'true' : undefined}
              style={{
                display: 'flex',
                alignItems: 'stretch',
                gap: 8,
                overflowX: 'auto',
                paddingBottom: 2,
                flex: '1 1 auto',
              }}
            >
              {proxyRoutes.map((route) => {
                const active = route.id === activeRoute.id
                return (
                  <button
                    key={route.id}
                    type="button"
                    onClick={() => {
                      setFocusRouteId(route.id)
                      setFilter('')
                      setRegionFilter('all')
                    }}
                    className={`v-route-card ${active ? 'v-route-card-active' : ''}`}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, width: '100%' }}>
                      <span
                        style={{
                          fontSize: 12.5,
                          fontWeight: active ? 650 : 550,
                          color: active ? 'var(--text)' : 'var(--text-muted)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {route.name}
                      </span>
                      {route.locked ? (
                        <Lock
                          size={10}
                          style={{ color: route.lockEffective ? 'var(--ok)' : 'var(--warn)', flex: 'none' }}
                        />
                      ) : null}
                    </div>
                    <RouteCardLive route={route} />
                  </button>
                )
              })}
            </div>

            <Button small variant="ghost" onClick={() => setTab('routes')}>
              配置规则
              <ChevronRight size={13} />
            </Button>
          </div>

          {/* Policy + Lock + Persistent Exit Verification + Tools Toolbar */}
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
              flexWrap: 'wrap',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <SegmentedControl
                small
                value={activeRoute.policy}
                options={POLICIES}
                disabled={busyAction === `policy:${activeRoute.id}`}
                onChange={(next) => void setPolicy(activeRoute, next)}
              />

              <button
                type="button"
                disabled={busyAction === `lock:${activeRoute.id}`}
                onClick={() => void toggleLock(activeRoute)}
                title={
                  !activeRoute.locked
                    ? '锁定该组出口，不回退直连'
                    : activeRoute.lockEffective
                      ? 'TUN 模式下出口锁定全量生效（点击解除）'
                      : activeRoute.lockWarning || '锁定未生效：系统代理模式下浏览器仍可能直连'
                }
                className={`v-btn v-btn-sm ${
                  !activeRoute.locked
                    ? 'v-btn-default'
                    : activeRoute.lockEffective
                      ? 'v-btn-ok'
                      : 'v-btn-danger'
                }`}
              >
                {!activeRoute.locked ? (
                  <Unlock size={12} />
                ) : activeRoute.lockEffective ? (
                  <Lock size={12} />
                ) : (
                  <ShieldAlert size={12} />
                )}
                {!activeRoute.locked ? '未锁出口' : activeRoute.lockEffective ? '已锁出口' : '锁定告警'}
              </button>

              {/* Persistent Exit Verification Pill */}
              {activeNodeObj ? (
                <button
                  type="button"
                  disabled={activeExitProbing}
                  onClick={() => void probeExit(activeNodeObj.name)}
                  title={
                    activeExitIp
                      ? `点击重新实测出口 · 出口 IP：${activeExitIp}`
                      : '点击通过 Cloudflare 实测当前节点真实出口国家、机房与 IP'
                  }
                  className="v-btn v-btn-default v-btn-sm"
                  style={{
                    gap: 6,
                    maxWidth: 320,
                    borderColor: activeExitVerified
                      ? activeExitCountry?.toUpperCase() === 'CN'
                        ? 'color-mix(in srgb, var(--danger) 42%, var(--border))'
                        : 'color-mix(in srgb, var(--ok) 36%, var(--border))'
                      : undefined,
                    background: activeExitVerified
                      ? activeExitCountry?.toUpperCase() === 'CN'
                        ? 'var(--danger-soft)'
                        : 'color-mix(in srgb, var(--ok) 10%, var(--surface))'
                      : undefined,
                  }}
                >
                  {activeExitCountry && !activeExitProbing ? (
                    <RegionFlag code={activeExitCountry} size={15} />
                  ) : (
                    <Globe size={12} className={activeExitProbing ? 'v-spin' : undefined} />
                  )}
                  <span
                    className="tnum"
                    style={{
                      fontSize: 11.5,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {activeExitProbing
                      ? '验真中…'
                      : activeExitVerified && activeExitCountry
                      ? `${activeExitCountry}${activeExitColo ? `·${activeExitColo}` : ''}${activeExitIp ? ` · ${activeExitIp}` : ''}`
                      : activeExitCountry
                        ? `推测 ${activeExitCountry} · 点击验真`
                        : '验真当前出口'}
                  </span>
                  {activeExitWarp ? <Pill colour="var(--accent)">WARP</Pill> : null}
                </button>
              ) : null}
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <SearchInput
                compact
                value={filter}
                onChange={setFilter}
                placeholder="筛选当前组节点 ( / )…"
                style={{ width: 186 }}
              />
              {activeNodeObj ? (
                <Button
                  small
                  onClick={locateCurrentNode}
                  title="滚动并高亮当前选中的节点"
                >
                  <Crosshair size={12} />
                  定位
                </Button>
              ) : null}
              <button
                type="button"
                onClick={() => setSortByDelay((v) => !v)}
                title="按延迟从低到高排序"
                className={`v-btn v-btn-sm v-toggle-pill ${sortByDelay ? 'v-toggle-pill-active' : ''}`}
              >
                <ArrowDownUp size={12} />
                延迟排序
              </button>
              <button
                type="button"
                onClick={() => setHideFailed((v) => !v)}
                title="隐藏测速失败或超时的节点"
                className={`v-btn v-btn-sm v-toggle-pill ${hideFailed ? 'v-toggle-pill-active' : ''}`}
              >
                <EyeOff size={12} />
                隐藏超时
              </button>
              <button
                type="button"
                onClick={() => setOnlyNonCn((v) => !v)}
                title="过滤掉实测或识别为中国大陆 (CN) 出口的节点"
                className={`v-btn v-btn-sm v-toggle-pill ${onlyNonCn ? 'v-toggle-pill-ok' : ''}`}
              >
                <Filter size={12} />
                仅看非送中
              </button>
              <SplitButton
                small
                variant="primary"
                label="测速"
                icon={<RefreshCw size={12} />}
                loading={probingGroup}
                disabled={activeRoute.nodes.length === 0}
                title="测速当前路由组节点（展开可全部测速或批量验真）"
                onClick={() => void probeCurrent()}
                items={[
                  ...(proxyRoutes.length > 1
                    ? [
                        {
                          id: 'probe-all',
                          label: '全部路由组测速',
                          icon: <RefreshCw size={13} />,
                          loading: probingAll,
                          onClick: () => void probeAll(),
                        },
                      ]
                    : []),
                  {
                    id: 'probe-exit-batch',
                    label: '批量验真当前可见',
                    icon: <Globe size={13} />,
                    disabled: filteredNodes.length === 0,
                    loading: batchProbing,
                    onClick: () => void probeBatchVisible(),
                  },
                ]}
              />
              {bwRunning ? (
                <button
                  type="button"
                  onClick={() => void stopBandwidthProbe()}
                  title={bwStatus?.current ? `正在测：${bwStatus.current}` : '点击停止带宽测速'}
                  className="v-btn v-btn-sm v-btn-danger"
                  style={{ gap: 5 }}
                >
                  <Square size={10} fill="currentColor" />
                  <span className="tnum">
                    停止 {bwStatus?.completed ?? 0}/{bwStatus?.total ?? 0}
                  </span>
                </button>
              ) : (
                <button
                  type="button"
                  disabled={activeRoute.nodes.length === 0}
                  onClick={() => void probeBandwidthGroup()}
                  title="顺序测速该组可用节点的真实下载带宽（单节点最多 10MB / 5 秒）"
                  className="v-btn v-btn-sm v-btn-default"
                  style={{ gap: 5 }}
                >
                  <Gauge size={12} />
                  测带宽
                </button>
              )}
            </div>
          </div>

          {/* Automatic Region Quick-Filter Pills */}
          {regionChips.length >= 2 ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <button
                type="button"
                onClick={() => setRegionFilter('all')}
                className={`v-route-pill ${effectiveRegion === 'all' ? 'v-route-pill-active' : ''}`}
                style={{ height: 27, padding: '0 10px', fontSize: 11.5 }}
              >
                <span>全部</span>
                <span className="tnum" style={{ color: 'var(--text-faint)', fontSize: 10.5 }}>
                  {activeRoute.nodes.length}
                </span>
              </button>
              {visibleRegionChips.shown.map((chip) => {
                const active = effectiveRegion === chip.code
                const flagCode = chip.code === 'OTHER' ? '' : chip.code
                return (
                  <button
                    key={chip.code}
                    type="button"
                    onClick={() => setRegionFilter(active ? 'all' : chip.code)}
                    className={`v-route-pill ${active ? 'v-route-pill-active' : ''}`}
                    style={{ height: 27, padding: '0 10px', fontSize: 11.5, gap: 6 }}
                  >
                    <RegionFlag code={flagCode} size={14} />
                    <span>{chip.code === 'OTHER' ? '其他' : countryName(chip.code)}</span>
                    <span className="tnum" style={{ color: 'var(--text-faint)', fontSize: 10.5 }}>
                      {chip.count}
                    </span>
                  </button>
                )
              })}
              {regionChips.length > 8 ? (
                <button
                  type="button"
                  onClick={() => setRegionsExpanded((v) => !v)}
                  title={
                    regionsExpanded
                      ? '收起地区列表'
                      : visibleRegionChips.hidden
                          .map((c) => `${c.code === 'OTHER' ? '其他' : countryName(c.code)} (${c.count})`)
                          .join(' · ')
                  }
                  className="v-route-pill"
                  style={{ height: 27, padding: '0 10px', fontSize: 11.5 }}
                >
                  {regionsExpanded ? '收起' : `+${visibleRegionChips.hidden.length} 个地区`}
                </button>
              ) : null}
            </div>
          ) : null}

          {/* Active Auto/Fallback Banner */}
          {activeRoute.policy !== 'fixed' ? (
            <RouteActiveLine
              routeId={activeRoute.id}
              fallbackNode={activeRoute.currentNode}
              fallbackDelay={activeRoute.currentDelay}
              policy={activeRoute.policy}
            />
          ) : null}

          {/* Node Card Grid */}
          {filteredNodes.length === 0 ? (
            <div className="v-surface">
              <EmptyState
                icon={<Waypoints size={18} />}
                title={activeRoute.nodes.length === 0 ? '该路由组还没有可用节点' : '没有匹配的节点'}
                description={
                  activeRoute.nodes.length === 0
                    ? '请先在「订阅源」添加节点，或到「路由规则 → 节点池筛选」调整过滤条件。'
                    : '尝试清空地区/关键词筛选，或关闭「隐藏超时」查看全部节点。'
                }
                action={
                  activeRoute.nodes.length === 0 ? (
                    <>
                      <Button small variant="primary" onClick={() => setTab('providers')}>
                        前往订阅源
                      </Button>
                      <Button small onClick={() => setTab('routes')}>
                        检查节点池筛选
                      </Button>
                    </>
                  ) : (
                    <Button
                      small
                      onClick={() => {
                        setFilter('')
                        setRegionFilter('all')
                        setHideFailed(false)
                        setOnlyNonCn(false)
                      }}
                    >
                      重置筛选
                    </Button>
                  )
                }
              />
            </div>
          ) : (
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(auto-fill, minmax(228px, 1fr))',
                gap: 10,
              }}
            >
              {filteredNodes.map((node) => {
                const selected = effectiveCurrentNode ? effectiveCurrentNode === node.name : node.selected
                const exit = effectiveExit(node)
                const code = exit.resolved
                const cleanName = cleanNodeDisplayName(node.name)
                const probingExit = isNodeProbing(node)
                const switching = busyAction === `node:${node.name}`
                const exitCountry = exit.country
                const exitColo = exit.colo
                const exitVerified = exit.verified

                return (
                  <div
                    key={node.name}
                    ref={(el) => {
                      if (el) nodeRefs.current.set(node.name, el)
                      else nodeRefs.current.delete(node.name)
                    }}
                    role="button"
                    tabIndex={0}
                    onClick={() => void selectNode(activeRoute.id, node.name)}
                    onContextMenu={(event) => {
                      event.preventDefault()
                      setCtxMenu({ clientX: event.clientX, clientY: event.clientY, node })
                    }}
                    onKeyDown={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault()
                        void selectNode(activeRoute.id, node.name)
                      }
                    }}
                    title={
                      exit.ip
                        ? `${node.name}\n实测出口：${exitCountry ?? ''} ${exitColo ?? ''} · ${exit.ip}${exit.warp ? ' · WARP' : ''}`
                        : node.name
                    }
                    className={[
                      'v-node-card',
                      selected ? 'v-node-card-active' : '',
                      node.failed && !selected ? 'v-node-card-dim' : '',
                      locatedNode === node.name ? 'v-node-located' : '',
                    ]
                      .filter(Boolean)
                      .join(' ')}
                  >
                    {/* Card Top Row: Flag + Clean Node Name + Active Check */}
                    <div style={{ display: 'flex', alignItems: 'center', gap: 9, minWidth: 0 }}>
                      <RegionFlag code={code} size={20} />
                      <span
                        style={{
                          flex: 1,
                          minWidth: 0,
                          fontSize: 13,
                          fontWeight: selected ? 650 : 500,
                          color: 'var(--text)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {cleanName}
                      </span>
                      {switching ? (
                        <RefreshCw size={13} className="v-spin" style={{ color: 'var(--accent)', flex: 'none' }} />
                      ) : selected ? (
                        <span
                          aria-label="当前节点"
                          style={{
                            width: 18,
                            height: 18,
                            borderRadius: '50%',
                            background: 'var(--ok)',
                            color: '#ffffff',
                            display: 'inline-flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            flex: 'none',
                          }}
                        >
                          <Check size={11} strokeWidth={3} />
                        </span>
                      ) : null}
                    </div>

                    {/* Card Bottom Row: Exit/Spoof/WARP/Provider tag + Hover Probe + Delay */}
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, minWidth: 0 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 5, minWidth: 0, flex: 1, overflow: 'hidden' }}>
                        {exitVerified && exit.isCN ? (
                          <span
                            className="tnum"
                            title="实测 Cloudflare 出口位于中国大陆 (CN)，可能触发 AI 服务拒连"
                            style={{
                              fontSize: 10.5,
                              fontWeight: 600,
                              color: 'var(--danger)',
                              background: 'var(--danger-soft)',
                              padding: '1px 5px',
                              borderRadius: 4,
                              whiteSpace: 'nowrap',
                            }}
                          >
                            送中 CN{exitColo ? `·${exitColo}` : ''}
                          </span>
                        ) : exit.isSpoofed ? (
                          <span
                            className="mono"
                            title={`节点名称标称 ${exit.nameGuess}，但实测出口为 ${exitCountry}${exitColo ? `·${exitColo}` : ''}`}
                            style={{
                              fontSize: 10.5,
                              fontWeight: 600,
                              color: 'var(--warn)',
                              background: 'var(--warn-soft)',
                              padding: '1px 5px',
                              borderRadius: 4,
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            伪装→{exitCountry}
                          </span>
                        ) : exitCountry ? (
                          <span
                            className="mono"
                            title={exitVerified ? 'Cloudflare 实测出口' : '按节点名称推测'}
                            style={{
                              display: 'inline-flex',
                              alignItems: 'center',
                              gap: 4,
                              fontSize: 10.5,
                              color: exitVerified ? 'var(--ok)' : 'var(--text-faint)',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            {exitVerified ? (
                              <span
                                style={{
                                  width: 5,
                                  height: 5,
                                  borderRadius: '50%',
                                  background: 'var(--ok)',
                                  flex: 'none',
                                }}
                              />
                            ) : null}
                            <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                              {exitCountry}
                              {exitColo ? `·${exitColo}` : ''}
                            </span>
                          </span>
                        ) : node.provider ? (
                          <span
                            style={{
                              fontSize: 10.5,
                              color: 'var(--text-faint)',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            {node.provider}
                          </span>
                        ) : (
                          <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>节点</span>
                        )}
                        {exit.warp ? (
                          <span
                            className="mono"
                            style={{
                              fontSize: 9.5,
                              fontWeight: 600,
                              color: 'var(--accent)',
                              background: 'var(--accent-soft)',
                              padding: '0 4px',
                              borderRadius: 4,
                              flex: 'none',
                            }}
                          >
                            WARP
                          </span>
                        ) : null}
                      </div>

                      <div style={{ display: 'flex', alignItems: 'center', gap: 4, flex: 'none' }}>
                        {node.bandwidthProbing ? (
                          <span className="mono" style={{ fontSize: 10, color: 'var(--accent)' }}>
                            测速中…
                          </span>
                        ) : node.bandwidthBps && node.bandwidthBps > 0 ? (
                          <span
                            className="mono tnum"
                            title={`实测下载速度 ${formatBandwidth(node.bandwidthBps)}`}
                            style={{
                              fontSize: 10,
                              fontWeight: 600,
                              color: bandwidthColour(node.bandwidthBps),
                            }}
                          >
                            {formatBandwidth(node.bandwidthBps)}
                          </span>
                        ) : null}
                        <button
                          type="button"
                          data-busy={node.bandwidthProbing ? 'true' : undefined}
                          title="测试该节点真实下载带宽（上限 10MB / 5 秒）"
                          disabled={bwRunning}
                          onClick={(event) => {
                            event.stopPropagation()
                            void probeBandwidthNode(node.name)
                          }}
                          className="v-btn v-btn-ghost v-btn-sm v-btn-icon v-node-hover-action"
                          style={{ width: 20, height: 20, color: 'var(--text-muted)' }}
                        >
                          <Gauge size={11} className={node.bandwidthProbing ? 'v-spin' : undefined} />
                        </button>
                        <button
                          type="button"
                          data-busy={probingExit ? 'true' : undefined}
                          title="通过 Cloudflare 实测该节点出口地区与机房"
                          disabled={probingExit}
                          onClick={(event) => {
                            event.stopPropagation()
                            void probeExit(node.name)
                          }}
                          className="v-btn v-btn-ghost v-btn-sm v-btn-icon v-node-hover-action"
                          style={{ width: 20, height: 20, color: 'var(--text-muted)' }}
                        >
                          <Globe size={11} className={probingExit ? 'v-spin' : undefined} />
                        </button>
                        <DelayBadge
                          delay={node.delay}
                          failed={node.failed}
                          refused={node.refused}
                          httpStatus={node.httpStatus}
                        />
                      </div>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </section>
      ) : (
        <div className="v-surface">
          <EmptyState
            icon={<Waypoints size={18} />}
            title="还没有代理路由组"
            description="请前往「订阅源」添加订阅，或检查核心路由配置。"
            action={
              <Button small variant="primary" onClick={() => setTab('providers')}>
                前往订阅源
              </Button>
            }
          />
        </div>
      )}

      {/* Quiet Non-Proxy Summary Strip */}
      {otherRoutes.length > 0 ? (
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 8,
            flexWrap: 'wrap',
            paddingTop: 4,
          }}
        >
          <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>其他分流动作：</span>
          {otherRoutes.map((route) => (
            <button
              key={route.id}
              type="button"
              onClick={() => {
                setSelectedRouteId(route.id)
                setTab('routes')
              }}
              className="v-route-pill"
              style={{ height: 26, padding: '0 10px', fontSize: 11.5 }}
            >
              <span style={{ color: route.action === 'reject' ? 'var(--danger)' : 'var(--text-muted)' }}>
                {ACTION_LABEL[route.action]}
              </span>
              <span>{route.name}</span>
              <span className="tnum" style={{ color: 'var(--text-faint)', fontSize: 10.5 }}>
                {route.ruleCount} 规则
              </span>
            </button>
          ))}
        </div>
      ) : null}

      {/* Right-Click Context Menu for Node Cards */}
      {ctxMenu && activeRoute ? (
        <div
          ref={ctxMenuRef}
          className="v-context-menu"
          style={{ left: ctxPos.left, top: ctxPos.top, transformOrigin: ctxPos.origin }}
          onClick={(event) => event.stopPropagation()}
        >
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const target = ctxMenu.node
              setCtxMenu(null)
              void selectNode(activeRoute.id, target.name)
            }}
          >
            <Check size={13} style={{ color: 'var(--ok)' }} />
            设为当前固定节点
          </button>
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const target = ctxMenu.node
              setCtxMenu(null)
              void probeExit(target.name)
            }}
          >
            <Globe size={13} style={{ color: 'var(--accent)' }} />
            实测 Cloudflare 出口
          </button>
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const target = ctxMenu.node
              setCtxMenu(null)
              void copyNodeName(target.name)
            }}
          >
            <Copy size={13} style={{ color: 'var(--text-muted)' }} />
            复制节点名称
          </button>
        </div>
      ) : null}
    </div>
  )
}
