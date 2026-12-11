/**
 * Proxies — Scheme A (Vercel Geist) Master-Detail Workspace with Linear-grade interactions:
 *
 *  - Direct drag-to-reorder route priority in the left Master Pane (0ms optimistic).
 *  - In-place Detail sub-tabs (`节点` | `分流规则` | `节点池筛选` | `进程与规则集`) — zero nested drawer.
 *  - 0ms optimistic updates on node selection, policy switch, lock toggle, and reorder with rollback.
 *  - Keyboard-first flow: `[` / `]` (or Alt+↑/↓) switch group, ↑/↓/J/K navigate nodes, Enter selects,
 *    T speed-tests, R toggles rules, L locates current node, / searches, Esc clears.
 *  - Tick subscriptions remain strictly isolated inside `GroupRowLive` and `MasterTelemetryFooter`.
 */

import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowDown,
  ArrowDownUp,
  ArrowUp,
  ArrowUpRight,
  Check,
  Copy,
  Crosshair,
  EyeOff,
  Filter,
  Gauge,
  Globe,
  GripVertical,
  Layers,
  ListChecks,
  Lock,
  MoreHorizontal,
  RefreshCw,
  Server,
  ShieldCheck,
  Sliders,
  Square,
  Unlock,
  Waypoints,
  Zap,
} from 'lucide-react'
import type { ExitProbeResult, NodeView, Policy, RouteView } from '../api/types'
import { api } from '../api/client'
import {
  useSnapshotStore,
  useTickStore,
  useUIStore,
  type ProxyDetailTab,
  type ProxySortMode,
} from '../store/stores'
import { RegionFlag, cleanNodeDisplayName, countryName, resolveCountryCode } from '../components/RegionFlag'
import {
  Button,
  DelayBadge,
  EmptyState,
  Pill,
  SearchInput,
  SegmentedControl,
  Sparkline,
  formatBytes,
  formatRate,
  hasOpenModal,
} from '../components/primitives'
import { RoutesPage } from './RoutesPage'

const POLICY_LABEL: Record<Policy, string> = {
  auto: '自动优选',
  fallback: '故障转移',
  fixed: '固定节点',
}

const POLICIES: { value: Policy; label: string }[] = [
  { value: 'auto', label: '自动优选' },
  { value: 'fallback', label: '故障转移' },
  { value: 'fixed', label: '固定节点' },
]

const SORT_OPTIONS: { value: ProxySortMode; label: string }[] = [
  { value: 'default', label: '默认' },
  { value: 'delay', label: '延迟' },
  { value: 'bandwidth', label: '带宽' },
]

function formatBandwidth(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return ''
  const mb = bps / (1024 * 1024)
  if (mb >= 1) return `${mb.toFixed(mb >= 10 ? 1 : 2)} MB/s`
  return `${Math.round(bps / 1024)} KB/s`
}

interface EffectiveExit {
  country?: string
  colo?: string
  ip?: string
  warp?: boolean
  verified: boolean
  resolved: string
  nameGuess: string
  isCN: boolean
  isSpoofed: boolean
}

function resolveEffectiveExit(node: NodeView, exitProbes: Record<string, ExitProbeResult>): EffectiveExit {
  const cached = exitProbes[node.name]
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

/** Leaf tick subscriber for each master-pane proxy route group row's live node & latency. */
const GroupRowLive = memo(function GroupRowLive({ route }: { route: RouteView }) {
  const live = useTickStore((state) => state.routeNodes[route.id])
  const nodeName = live?.node || route.currentNode
  const delay = live?.delay ?? route.currentDelay
  const matched = route.nodes.find((n) => n.name === nodeName)
  const flagCode = resolveCountryCode({ name: nodeName, exitCountry: matched?.exitCountry })

  return (
    <>
      <GripVertical size={11} className="v-master-grip" aria-hidden="true" />
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 5, minWidth: 0 }}>
          <span className="v-text-cap-ellipsis" style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.2, color: 'var(--text)' }}>
            {route.name}
          </span>
          {route.locked ? (
            <Lock
              size={11}
              style={{ color: route.lockEffective ? 'var(--ok)' : 'var(--warn)', flex: 'none', display: 'block' }}
              aria-label="已锁定出口"
            />
          ) : null}
        </div>
        <DelayBadge delay={delay} />
      </div>
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
          fontSize: 11.5,
          color: 'var(--text-muted)',
        }}
      >
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 0, flex: 1 }}>
          {nodeName ? (
            <>
              <RegionFlag code={flagCode} size={14} />
              <span className="v-text-cap-ellipsis" style={{ lineHeight: 1.2 }} title={nodeName}>
                {cleanNodeDisplayName(nodeName)}
              </span>
            </>
          ) : (
            <span className="v-text-cap" style={{ color: 'var(--text-faint)', lineHeight: 1.2 }}>
              待选择节点
            </span>
          )}
        </span>
        <span className="v-text-cap" style={{ fontSize: 10.5, lineHeight: 1.2, color: 'var(--text-faint)', flex: 'none' }}>
          {POLICY_LABEL[route.policy]}
        </span>
      </div>
    </>
  )
})

/** Leaf tick subscriber for the master-pane live throughput, 60s sparkline & traffic stats panel. */
const MasterTelemetryFooter = memo(function MasterTelemetryFooter({ onOpenInspect }: { onOpenInspect: () => void }) {
  const counters = useTickStore((state) => state.counters)
  const speedRing = useTickStore((state) => state.speedRing)
  const last = speedRing[speedRing.length - 1]
  const downBps = last?.downBps ?? 0
  const upBps = last?.upBps ?? 0
  const downToday = counters?.downToday ?? 0
  const upToday = counters?.upToday ?? 0
  const downRun = counters?.downRun ?? 0
  const upRun = counters?.upRun ?? 0
  const activeConns = counters?.activeConns ?? 0

  return (
    <div
      style={{
        flex: 'none',
        borderTop: '1px solid var(--border)',
        padding: '12px 16px 14px',
        display: 'flex',
        flexDirection: 'column',
        gap: 10,
        background: 'var(--bg-subtle)',
      }}
    >
      {/* Panel Header */}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <span
          className="v-text-cap"
          style={{
            fontSize: 11,
            fontWeight: 600,
            lineHeight: 1.2,
            letterSpacing: '0.04em',
            color: 'var(--text-faint)',
          }}
        >
          实时流量
        </span>
        <button
          type="button"
          onClick={onOpenInspect}
          className="v-btn v-btn-ghost v-btn-sm tnum"
          style={{ height: 24, padding: '0 6px', marginRight: -6, fontSize: 11, gap: 3, color: 'var(--text-muted)' }}
          title="查看连接明细与诊断"
        >
          <span className="v-text-cap">{activeConns} 连接</span>
          <ArrowUpRight size={11} style={{ display: 'block', flex: 'none' }} />
        </button>
      </div>

      {/* Live Down / Up Speed Readout */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
          gap: 8,
        }}
      >
        <div
          style={{
            padding: '10px 10px',
            borderRadius: 7,
            background: 'var(--surface)',
            border: '1px solid var(--border)',
            display: 'flex',
            flexDirection: 'column',
            gap: 6,
            minWidth: 0,
          }}
        >
          <span
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 4,
              fontSize: 10.5,
              lineHeight: 1.2,
              color: 'var(--text-faint)',
            }}
          >
            <ArrowDown size={10.5} style={{ color: 'var(--ok)', flex: 'none', display: 'block' }} />
            <span className="v-text-cap">实时下行</span>
          </span>
          <span
            className="mono tnum v-text-cap-ellipsis"
            style={{ fontSize: 13.5, fontWeight: 650, lineHeight: 1.2, color: 'var(--text)', letterSpacing: '-0.02em' }}
          >
            {formatRate(downBps)}
          </span>
        </div>

        <div
          style={{
            padding: '10px 10px',
            borderRadius: 7,
            background: 'var(--surface)',
            border: '1px solid var(--border)',
            display: 'flex',
            flexDirection: 'column',
            gap: 6,
            minWidth: 0,
          }}
        >
          <span
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 4,
              fontSize: 10.5,
              lineHeight: 1.2,
              color: 'var(--text-faint)',
            }}
          >
            <ArrowUp size={10.5} style={{ color: 'var(--info)', flex: 'none', display: 'block' }} />
            <span className="v-text-cap">实时上行</span>
          </span>
          <span
            className="mono tnum v-text-cap-ellipsis"
            style={{ fontSize: 13.5, fontWeight: 650, lineHeight: 1.2, color: 'var(--text)', letterSpacing: '-0.02em' }}
          >
            {formatRate(upBps)}
          </span>
        </div>
      </div>

      {/* 60s Live Sparkline */}
      <div
        onClick={onOpenInspect}
        role="button"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            onOpenInspect()
          }
        }}
        title="点击查看实时连接与流量诊断"
        style={{
          padding: '8px 10px',
          borderRadius: 7,
          background: 'var(--surface)',
          border: '1px solid var(--border)',
          cursor: 'pointer',
        }}
      >
        <Sparkline points={speedRing} fullWidth height={52} />
      </div>

      {/* Today & Session Cumulative Totals (strict 2-column numeric alignment) */}
      <div
        className="tnum"
        style={{
          display: 'flex',
          flexDirection: 'column',
          gap: 7,
          paddingTop: 2,
          fontSize: 11.5,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
          <span className="v-text-cap" style={{ color: 'var(--text-faint)', lineHeight: 1.2 }}>
            今日统计
          </span>
          <span
            className="mono"
            style={{
              display: 'grid',
              gridTemplateColumns: '68px 68px',
              gap: 6,
              color: 'var(--text)',
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', justifyContent: 'flex-end', gap: 3 }}>
              <ArrowDown size={10} style={{ color: 'var(--ok)', display: 'block', flex: 'none' }} />
              <span className="v-text-cap">{formatBytes(downToday)}</span>
            </span>
            <span
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'flex-end',
                gap: 3,
                color: 'var(--text-muted)',
              }}
            >
              <ArrowUp size={10} style={{ color: 'var(--info)', display: 'block', flex: 'none' }} />
              <span className="v-text-cap">{formatBytes(upToday)}</span>
            </span>
          </span>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
          <span className="v-text-cap" style={{ color: 'var(--text-faint)', lineHeight: 1.2 }}>
            本次运行
          </span>
          <span
            className="mono"
            style={{
              display: 'grid',
              gridTemplateColumns: '68px 68px',
              gap: 6,
              color: 'var(--text-muted)',
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', justifyContent: 'flex-end', gap: 3 }}>
              <ArrowDown size={10} style={{ color: 'var(--ok)', opacity: 0.78, display: 'block', flex: 'none' }} />
              <span className="v-text-cap">{formatBytes(downRun)}</span>
            </span>
            <span style={{ display: 'inline-flex', alignItems: 'center', justifyContent: 'flex-end', gap: 3 }}>
              <ArrowUp size={10} style={{ color: 'var(--info)', opacity: 0.78, display: 'block', flex: 'none' }} />
              <span className="v-text-cap">{formatBytes(upRun)}</span>
            </span>
          </span>
        </div>
      </div>
    </div>
  )
})

export function ProxiesPage() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const setTab = useUIStore((state) => state.setTab)
  const focusRouteId = useUIStore((state) => state.focusRouteId)
  const setFocusRouteId = useUIStore((state) => state.setFocusRouteId)
  const detailTab = useUIStore((state) => state.proxyDetailTab)
  const setDetailTab = useUIStore((state) => state.setProxyDetailTab)
  const exitProbes = useUIStore((state) => state.exitProbes)
  const recordExitProbe = useUIStore((state) => state.recordExitProbe)
  const recordExitProbes = useUIStore((state) => state.recordExitProbes)
  const showToast = useUIStore((state) => state.showToast)

  const filter = useUIStore((state) => state.proxyFilter)
  const setFilter = useUIStore((state) => state.setProxyFilter)
  const regionFilter = useUIStore((state) => state.proxyRegionFilter)
  const setRegionFilter = useUIStore((state) => state.setProxyRegionFilter)
  const sortMode = useUIStore((state) => state.proxySortMode)
  const setSortMode = useUIStore((state) => state.setProxySortMode)
  const hideFailed = useUIStore((state) => state.proxyHideFailed)
  const setHideFailed = useUIStore((state) => state.setProxyHideFailed)
  const onlyNonCn = useUIStore((state) => state.proxyOnlyNonCn)
  const setOnlyNonCn = useUIStore((state) => state.setProxyOnlyNonCn)

  const [activeGroupId, setActiveGroupId] = useState<string | null>(null)
  const [kbNodeIdx, setKbNodeIdx] = useState<number>(-1)
  const [probingAll, setProbingAll] = useState(false)
  const [probingGroupId, setProbingGroupId] = useState<string | null>(null)
  const [batchProbing, setBatchProbing] = useState(false)
  const [probingNodes, setProbingNodes] = useState<Set<string>>(() => new Set())
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [locatedNode, setLocatedNode] = useState<string | null>(null)
  const [toolsMenuOpen, setToolsMenuOpen] = useState(false)
  const toolsMenuRef = useRef<HTMLDivElement>(null)

  const [dragIdx, setDragIdx] = useState<number | null>(null)
  const [dropPos, setDropPos] = useState<{ index: number; after: boolean } | null>(null)

  const [ctxMenu, setCtxMenu] = useState<{ clientX: number; clientY: number; routeId: string; node: NodeView } | null>(
    null,
  )
  const [ctxPos, setCtxPos] = useState<{ left: number; top: number; origin: string }>({
    left: 0,
    top: 0,
    origin: 'top left',
  })
  const ctxMenuRef = useRef<HTMLDivElement>(null)
  const nodeRefs = useRef<Map<string, HTMLDivElement>>(new Map())

  const routeNodesTick = useTickStore((state) => state.routeNodes)

  const allRoutes = snapshot?.routes ?? []
  const proxyRouteCount = useMemo(
    () => allRoutes.filter((route) => route.action === 'proxy').length,
    [allRoutes],
  )

  const defaultRouteId = useMemo(
    () => allRoutes.find((r) => r.action === 'proxy')?.id ?? allRoutes[0]?.id ?? null,
    [allRoutes],
  )

  const selectedRoute = useMemo<RouteView | null>(() => {
    const id = activeGroupId ?? defaultRouteId
    if (!id) return null
    return allRoutes.find((r) => r.id === id) ?? allRoutes[0] ?? null
  }, [activeGroupId, defaultRouteId, allRoutes])

  // Ensure non-proxy groups automatically display their inline Rules editor instead of an empty Nodes tab.
  const effectiveDetailTab: ProxyDetailTab = useMemo(() => {
    if (!selectedRoute) return 'nodes'
    if (selectedRoute.action !== 'proxy' && (detailTab === 'nodes' || detailTab === 'pool')) {
      return 'rules'
    }
    return detailTab
  }, [selectedRoute, detailTab])

  // Honor external focusRouteId jumps (Alerts, CommandPalette, Activity).
  useEffect(() => {
    if (!focusRouteId || allRoutes.length === 0) return
    const target = allRoutes.find((r) => r.id === focusRouteId)
    if (target) {
      setActiveGroupId(target.id)
      setKbNodeIdx(-1)
    }
    setFocusRouteId(null)
  }, [focusRouteId, allRoutes, setFocusRouteId])

  useEffect(() => {
    if (!locatedNode) return
    const t = window.setTimeout(() => setLocatedNode(null), 1150)
    return () => window.clearTimeout(t)
  }, [locatedNode])

  useEffect(() => {
    if (!ctxMenu && !toolsMenuOpen) return
    const closeAll = () => {
      setCtxMenu(null)
      setToolsMenuOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !useUIStore.getState().commandOpen && !hasOpenModal()) {
        e.stopPropagation()
        closeAll()
      }
    }
    window.addEventListener('click', closeAll)
    window.addEventListener('blur', closeAll)
    window.addEventListener('scroll', closeAll, true)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('click', closeAll)
      window.removeEventListener('blur', closeAll)
      window.removeEventListener('scroll', closeAll, true)
      window.removeEventListener('keydown', onKey)
    }
  }, [ctxMenu, toolsMenuOpen])

  useLayoutEffect(() => {
    if (!ctxMenu || !ctxMenuRef.current) return
    const menuW = ctxMenuRef.current.offsetWidth || 200
    const menuH = ctxMenuRef.current.offsetHeight || 160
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

  const regionChips = useMemo(() => {
    if (!selectedRoute || selectedRoute.action !== 'proxy') return []
    const counts = new Map<string, number>()
    for (const node of selectedRoute.nodes) {
      const cached = exitProbes[node.name]
      const code = resolveCountryCode({ name: node.name, exitCountry: cached?.country ?? node.exitCountry }) || 'OTHER'
      counts.set(code, (counts.get(code) ?? 0) + 1)
    }
    return Array.from(counts.entries())
      .sort((a, b) => b[1] - a[1])
      .map(([code, count]) => ({ code, count }))
  }, [selectedRoute, exitProbes])

  const effectiveRegion =
    regionFilter !== 'all' && !regionChips.some((c) => c.code === regionFilter) ? 'all' : regionFilter

  const visibleNodes = useMemo(() => {
    if (!selectedRoute || selectedRoute.action !== 'proxy') return []
    const needle = filter.trim().toLowerCase()
    let list = selectedRoute.nodes
    if (effectiveRegion !== 'all') {
      list = list.filter((node) => {
        const cached = exitProbes[node.name]
        const code =
          resolveCountryCode({ name: node.name, exitCountry: cached?.country ?? node.exitCountry }) || 'OTHER'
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
        const colo = cached?.colo ?? node.exitColo ?? ''
        return (
          node.name.toLowerCase().includes(needle) ||
          (node.provider ?? '').toLowerCase().includes(needle) ||
          exitCountry.toLowerCase().includes(needle) ||
          colo.toLowerCase().includes(needle)
        )
      })
    }
    if (sortMode === 'delay') {
      list = [...list].sort((a, b) => {
        const aRank = a.failed ? 2 : a.delay > 0 ? 0 : 1
        const bRank = b.failed ? 2 : b.delay > 0 ? 0 : 1
        if (aRank !== bRank) return aRank - bRank
        if (aRank === 0) return a.delay - b.delay
        return a.name.localeCompare(b.name)
      })
    } else if (sortMode === 'bandwidth') {
      list = [...list].sort((a, b) => {
        const ab = a.bandwidthBps ?? 0
        const bb = b.bandwidthBps ?? 0
        if (ab !== bb) return bb - ab
        return a.name.localeCompare(b.name)
      })
    }
    return list
  }, [selectedRoute, filter, effectiveRegion, hideFailed, onlyNonCn, sortMode, exitProbes])

  // Keep keyboard cursor in bounds when filter/group changes.
  useEffect(() => {
    setKbNodeIdx((prev) => (prev >= visibleNodes.length ? visibleNodes.length - 1 : prev))
  }, [visibleNodes.length])

  // Scroll keyboard-focused node smoothly into view.
  useEffect(() => {
    if (kbNodeIdx < 0 || !selectedRoute) return
    const target = visibleNodes[kbNodeIdx]
    if (!target) return
    nodeRefs.current.get(`${selectedRoute.id}:${target.name}`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  }, [kbNodeIdx, selectedRoute, visibleNodes])

  const bwStatus = snapshot?.bandwidthProbe
  const bwRunning = Boolean(bwStatus?.running)
  const isNodeProbing = (node: NodeView) => Boolean(node.exitProbing) || probingNodes.has(node.name)

  // 0ms optimistic node selection (updates both Detail card & Master live row immediately).
  const selectNode = async (route: RouteView, node: NodeView) => {
    const prevNode = route.currentNode
    const prevDelay = route.currentDelay
    const prevNodes = route.nodes
    useSnapshotStore.getState().patchRoute(route.id, {
      currentNode: node.name,
      currentDelay: node.delay,
      nodes: route.nodes.map((n) => ({ ...n, selected: n.name === node.name })),
    })
    useTickStore.getState().patchTickRoute(route.id, {
      node: node.name,
      delay: node.delay,
    })
    setBusyAction(`node:${route.id}:${node.name}`)
    try {
      await api.selectNode(route.id, node.name)
    } catch (error) {
      useSnapshotStore.getState().patchRoute(route.id, {
        currentNode: prevNode,
        currentDelay: prevDelay,
        nodes: prevNodes,
      })
      useTickStore.getState().patchTickRoute(route.id, {
        node: prevNode,
        delay: prevDelay,
      })
      showToast('error', error instanceof Error ? error.message : '切换节点失败')
    } finally {
      setBusyAction(null)
    }
  }

  // 0ms optimistic policy change.
  const setPolicy = async (route: RouteView, policy: Policy) => {
    if (route.policy === policy) return
    const prevPolicy = route.policy
    useSnapshotStore.getState().patchRoute(route.id, { policy })
    setBusyAction(`policy:${route.id}`)
    try {
      await api.setPolicy(route.id, policy)
    } catch (error) {
      useSnapshotStore.getState().patchRoute(route.id, { policy: prevPolicy })
      showToast('error', error instanceof Error ? error.message : '切换策略失败')
    } finally {
      setBusyAction(null)
    }
  }

  // 0ms optimistic lock toggle.
  const toggleLock = async (route: RouteView) => {
    const prevLocked = route.locked
    const nextLocked = !prevLocked
    useSnapshotStore.getState().patchRoute(route.id, { locked: nextLocked })
    setBusyAction(`lock:${route.id}`)
    try {
      const response = await api.setLock(route.id, nextLocked)
      if (response.warning) showToast('error', response.warning)
      else showToast('ok', nextLocked ? '已锁定出口（TUN 防泄漏）' : '已解除出口锁定')
    } catch (error) {
      useSnapshotStore.getState().patchRoute(route.id, { locked: prevLocked })
      showToast('error', error instanceof Error ? error.message : '修改锁定失败')
    } finally {
      setBusyAction(null)
    }
  }

  // 0ms optimistic drag-and-drop priority reorder in the Left Master Pane.
  const reorderRoute = async (fromIdx: number, toIdx: number) => {
    if (fromIdx === toIdx || fromIdx < 0 || toIdx < 0 || toIdx >= allRoutes.length) return
    const prevRoutes = allRoutes
    const nextRoutes = [...allRoutes]
    const [moved] = nextRoutes.splice(fromIdx, 1)
    if (!moved) return
    nextRoutes.splice(toIdx, 0, moved)
    useSnapshotStore.getState().patchSnapshot((s) => ({ ...s, routes: nextRoutes }))
    setBusyAction('reorder')
    try {
      await api.reorder(nextRoutes.map((r) => r.id))
      showToast('ok', `已调整「${moved.name}」匹配优先级`)
    } catch (error) {
      useSnapshotStore.getState().patchSnapshot((s) => ({ ...s, routes: prevRoutes }))
      showToast('error', error instanceof Error ? error.message : '调整优先级失败')
    } finally {
      setBusyAction(null)
    }
  }

  const probeAll = async () => {
    if (probingAll) return
    setProbingAll(true)
    try {
      await api.probeSpeed()
      showToast('ok', '全部策略组测速完成')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '全部测速失败')
    } finally {
      setProbingAll(false)
    }
  }

  const probeGroup = async (route: RouteView) => {
    if (probingGroupId) return
    setProbingGroupId(route.id)
    try {
      await api.probeSpeed(route.id)
      showToast('ok', `${route.name} 测速完成`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '测速失败')
    } finally {
      setProbingGroupId(null)
    }
  }

  const probeExit = async (nodeName: string) => {
    setProbingNodes((prev) => new Set(prev).add(nodeName))
    try {
      const res = await api.probeExit(nodeName)
      recordExitProbe(res)
      const where = res.country
        ? `${res.country}${res.colo ? `·${res.colo}` : ''}${res.ip ? ` · ${res.ip}` : ''}${res.warp ? ' · WARP' : ''}`
        : '未知'
      showToast('ok', res.source === 'probe' ? `实测出口：${where}` : `名称推测：${where}`)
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

  const probeBatchGroup = async (route: RouteView) => {
    if (batchProbing || route.nodes.length === 0) return
    setBatchProbing(true)
    try {
      const res = await api.probeExitBatch({ groupId: route.id })
      recordExitProbes(res.results)
      const verified = res.results.filter((r) => r.source === 'probe')
      const cnCount = verified.filter((r) => (r.country ?? '').toUpperCase() === 'CN').length
      if (res.failed > 0 && verified.length === 0) {
        showToast('error', `${route.name} 批量验真失败（${res.failed} 个超时）`)
      } else {
        showToast(
          cnCount > 0 ? 'error' : 'ok',
          `${route.name} 已验真 ${verified.length} 个节点${cnCount > 0 ? `，发现 ${cnCount} 个疑送中 (CN)` : ''}`,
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
        showToast('ok', `${cleanNodeDisplayName(nodeName)} 下行带宽：${formatBandwidth(item.bytesPerSec)}`)
      } else {
        showToast('error', `测带宽失败${item?.error ? `：${item.error}` : ''}`)
      }
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '带宽测速失败')
    }
  }

  const probeBandwidthGroup = async (route: RouteView) => {
    if (bwRunning) return
    try {
      const res = await api.probeBandwidth({ groupId: route.id })
      const okCount = res.results.filter((item) => !item.error && item.bytesPerSec > 0).length
      if (res.cancelled) {
        showToast('ok', `已停止测带宽，完成 ${okCount} 个节点`)
      } else {
        showToast(
          okCount > 0 ? 'ok' : 'error',
          `${route.name} 测带宽完成：${okCount} 个成功${res.failed > 0 ? `，${res.failed} 个失败` : ''}`,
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

  const copyText = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text)
      showToast('ok', `已复制${label}`)
    } catch {
      showToast('error', '复制失败')
    }
  }

  const locateCurrentNode = (route: RouteView) => {
    const liveName = routeNodesTick[route.id]?.node || route.currentNode
    const target =
      route.nodes.find((n) => (liveName ? n.name === liveName : n.selected))?.name ?? liveName
    if (!target) return
    setDetailTab('nodes')
    if (effectiveRegion !== 'all' || filter || hideFailed || onlyNonCn) {
      setRegionFilter('all')
      setFilter('')
      setHideFailed(false)
      setOnlyNonCn(false)
    }
    window.setTimeout(() => {
      const el = nodeRefs.current.get(`${route.id}:${target}`)
      if (el) {
        el.scrollIntoView({ behavior: 'smooth', block: 'center' })
        setLocatedNode(`${route.id}:${target}`)
      }
    }, 45)
  }

  // Linear/Raycast keyboard flow inside the Proxy workspace.
  const latestRef = useRef({
    allRoutes,
    selectedRoute,
    visibleNodes,
    effectiveDetailTab,
    kbNodeIdx,
    filter,
    selectNode,
    probeGroup,
    locateCurrentNode,
  })
  latestRef.current = {
    allRoutes,
    selectedRoute,
    visibleNodes,
    effectiveDetailTab,
    kbNodeIdx,
    filter,
    selectNode,
    probeGroup,
    locateCurrentNode,
  }

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (useUIStore.getState().commandOpen || hasOpenModal()) return
      const target = event.target as HTMLElement | null
      const inInput =
        target !== null &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)

      if (inInput) {
        if (event.key === 'Escape' && target?.getAttribute('data-vane-search') === 'true') {
          event.preventDefault()
          setFilter('')
          target.blur()
        }
        return
      }

      if (event.ctrlKey || event.metaKey) return

      const cur = latestRef.current
      const routesList = cur.allRoutes
      const active = cur.selectedRoute

      // Switch active route group with [ / ] or Alt+ArrowUp / Alt+ArrowDown
      if (
        event.key === '[' ||
        event.key === ']' ||
        (event.altKey && (event.key === 'ArrowUp' || event.key === 'ArrowDown'))
      ) {
        if (routesList.length === 0) return
        event.preventDefault()
        const idx = Math.max(0, routesList.findIndex((r) => r.id === active?.id))
        const delta = event.key === '[' || event.key === 'ArrowUp' ? -1 : 1
        const nextIdx = (idx + delta + routesList.length) % routesList.length
        const nextRoute = routesList[nextIdx]
        if (nextRoute) {
          setActiveGroupId(nextRoute.id)
          setRegionFilter('all')
          setKbNodeIdx(-1)
        }
        return
      }

      if (event.altKey || !active) return

      // Toggle Nodes <-> Rules in place with R
      if (event.key.toLowerCase() === 'r') {
        event.preventDefault()
        if (active.action === 'proxy') {
          setDetailTab(cur.effectiveDetailTab === 'rules' ? 'nodes' : 'rules')
        } else {
          setDetailTab('rules')
        }
        return
      }

      // Speed test active group with T
      if (event.key.toLowerCase() === 't' && active.action === 'proxy') {
        event.preventDefault()
        void cur.probeGroup(active)
        return
      }

      // Locate active node with L
      if (event.key.toLowerCase() === 'l' && active.action === 'proxy') {
        event.preventDefault()
        cur.locateCurrentNode(active)
        return
      }

      // Node grid keyboard navigation
      if (cur.effectiveDetailTab === 'nodes' && cur.visibleNodes.length > 0) {
        if (event.key === 'ArrowDown' || event.key === 'j') {
          event.preventDefault()
          setKbNodeIdx((prev) => (prev < 0 ? 0 : Math.min(cur.visibleNodes.length - 1, prev + 1)))
          return
        }
        if (event.key === 'ArrowUp' || event.key === 'k') {
          event.preventDefault()
          setKbNodeIdx((prev) => (prev <= 0 ? 0 : prev - 1))
          return
        }
        if (event.key === 'Enter' && cur.kbNodeIdx >= 0) {
          const picked = cur.visibleNodes[cur.kbNodeIdx]
          if (picked) {
            event.preventDefault()
            void cur.selectNode(active, picked)
          }
          return
        }
        if (event.key === 'Escape') {
          if (cur.kbNodeIdx >= 0) {
            event.preventDefault()
            setKbNodeIdx(-1)
          } else if (cur.filter) {
            event.preventDefault()
            setFilter('')
          }
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [setDetailTab, setFilter, setRegionFilter])

  if (!snapshot) {
    return (
      <div style={{ padding: 36 }}>
        <EmptyState
          icon={<Waypoints size={18} />}
          title="正在读取核心状态…"
          description="如果长时间未响应，请检查 vane-core 是否正常运行。"
        />
      </div>
    )
  }

  const activeNodeForSelected = selectedRoute
    ? routeNodesTick[selectedRoute.id]?.node || selectedRoute.currentNode
    : ''

  const anyProbing =
    probingAll ||
    Boolean(probingGroupId) ||
    batchProbing ||
    bwRunning ||
    probingNodes.size > 0

  return (
    <div className="v-master-detail">
      {/* Left Master Pane (264px): Unified Priority List with Direct Drag-to-Reorder */}
      <aside className="v-master-pane">
        <div
          style={{
            flex: 'none',
            height: 48,
            padding: '0 16px',
            borderBottom: '1px solid var(--border)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 8,
          }}
        >
          <span
            className="v-text-cap"
            style={{
              fontSize: 11.5,
              fontWeight: 600,
              lineHeight: 1.2,
              letterSpacing: '0.02em',
              color: 'var(--text-faint)',
            }}
            title="拖拽策略组可直接调整匹配优先级（越靠前越优先）"
          >
            策略优先级 ({allRoutes.length})
          </span>
          <div style={{ display: 'flex', alignItems: 'center', gap: 2, marginRight: -6 }}>
            <button
              type="button"
              onClick={() => void copyText(`http://127.0.0.1:${snapshot.takeover.mixedPort}`, '本地代理地址')}
              className="v-btn v-btn-ghost v-btn-sm mono"
              style={{ height: 28, padding: '0 6px', fontSize: 11.5, color: 'var(--text-faint)' }}
              title="点击复制本地混合代理地址"
            >
              <span className="v-text-cap">:{snapshot.takeover.mixedPort}</span>
            </button>
            <Button
              small
              variant="ghost"
              iconOnly
              loading={probingAll}
              disabled={proxyRouteCount === 0}
              onClick={() => void probeAll()}
              title="全策略组测速"
            >
              <Zap size={13} />
            </Button>
          </div>
        </div>

        <div style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto' }}>
          {allRoutes.map((route, index) => {
            const active = selectedRoute?.id === route.id
            const dropClass =
              dropPos?.index === index ? (dropPos.after ? 'v-drop-after' : 'v-drop-before') : ''
            return (
              <div
                key={route.id}
                role="button"
                tabIndex={0}
                draggable={busyAction !== 'reorder'}
                onDragStart={(event) => {
                  setDragIdx(index)
                  event.dataTransfer.effectAllowed = 'move'
                  event.dataTransfer.setData('text/plain', route.id)
                }}
                onDragOver={(event) => {
                  if (dragIdx === null || dragIdx === index) return
                  event.preventDefault()
                  const rect = event.currentTarget.getBoundingClientRect()
                  const after = event.clientY > rect.top + rect.height / 2
                  setDropPos((prev) =>
                    prev && prev.index === index && prev.after === after ? prev : { index, after },
                  )
                }}
                onDrop={(event) => {
                  event.preventDefault()
                  if (dragIdx === null || !dropPos) return
                  let to = dropPos.index + (dropPos.after ? 1 : 0)
                  if (dragIdx < to) to -= 1
                  setDragIdx(null)
                  setDropPos(null)
                  if (to !== dragIdx) void reorderRoute(dragIdx, to)
                }}
                onDragEnd={() => {
                  setDragIdx(null)
                  setDropPos(null)
                }}
                onClick={() => {
                  setActiveGroupId(route.id)
                  setRegionFilter('all')
                  setKbNodeIdx(-1)
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    setActiveGroupId(route.id)
                    setRegionFilter('all')
                    setKbNodeIdx(-1)
                  }
                }}
                className={[
                  'v-master-row',
                  active ? 'v-master-row-active' : '',
                  dropClass,
                  dragIdx === index ? 'v-drag-origin' : '',
                ]
                  .filter(Boolean)
                  .join(' ')}
              >
                {route.action === 'proxy' ? (
                  <GroupRowLive route={route} />
                ) : (
                  <>
                    <GripVertical size={11} className="v-master-grip" aria-hidden="true" />
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                      <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.2, color: 'var(--text)' }}>
                        {route.name}
                      </span>
                      <span
                        className="mono v-text-cap"
                        style={{
                          fontSize: 10.5,
                          fontWeight: 600,
                          lineHeight: 1.2,
                          color: route.action === 'reject' ? 'var(--danger)' : 'var(--ok)',
                        }}
                      >
                        {route.action === 'reject'
                          ? route.rejectDrop
                            ? 'REJECT-DROP'
                            : 'REJECT'
                          : 'DIRECT'}
                      </span>
                    </div>
                    <div className="v-text-cap" style={{ fontSize: 11, lineHeight: 1.2, color: 'var(--text-faint)' }}>
                      {route.services.length} 内置服务 · {route.ruleCount} 规则
                    </div>
                  </>
                )}
              </div>
            )
          })}
        </div>

        {/* Subtle keyboard shortcut discovery line */}
        <div
          style={{
            padding: '7px 16px',
            borderTop: '1px solid var(--border)',
            fontSize: 10.5,
            color: 'var(--text-faint)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            userSelect: 'none',
          }}
        >
          <span className="v-text-cap">[ ] 切组 · ↑↓ 选节点</span>
          <span className="v-text-cap">T 测速 · R 规则</span>
        </div>

        <MasterTelemetryFooter onOpenInspect={() => setTab('inspect')} />
      </aside>

      {/* Right Detail Pane: Unified Nodes + Inline Rules / Pool / Apps */}
      <section className="v-detail-pane">
        {!selectedRoute ? (
          <div style={{ padding: 36 }}>
            <EmptyState
              icon={<Layers size={18} />}
              title="还没有可用的策略组"
              description="先添加一个订阅源或导入配置文件，即可在此管理节点和分流策略。"
              action={
                <Button variant="primary" onClick={() => setTab('providers')}>
                  前往订阅源
                </Button>
              }
            />
          </div>
        ) : (
          <>
            {/* Top Group Hero Row (exact 48px height aligned with Left Master Header) */}
            <div
              style={{
                flex: 'none',
                height: 48,
                padding: '0 24px',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 12,
                background: 'var(--bg)',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
                <h2
                  className="v-text-cap-ellipsis"
                  style={{
                    margin: 0,
                    fontSize: 16.5,
                    fontWeight: 650,
                    lineHeight: 1.2,
                    letterSpacing: '-0.025em',
                    color: 'var(--text)',
                  }}
                >
                  {selectedRoute.name}
                </h2>
                {selectedRoute.action === 'proxy' ? (
                  <button
                    type="button"
                    disabled={busyAction === `lock:${selectedRoute.id}`}
                    onClick={() => void toggleLock(selectedRoute)}
                    className={`v-btn v-btn-sm ${selectedRoute.locked ? 'v-toggle-pill-ok' : 'v-btn-ghost'}`}
                    title={
                      selectedRoute.lockWarning ||
                      (selectedRoute.locked
                        ? '已锁定出口（仅 TUN / VPN 生效，点击解除）'
                        : '点击开启出口锁定（仅 TUN / VPN 生效）')
                    }
                    style={{
                      height: 24,
                      width: selectedRoute.locked ? undefined : 24,
                      padding: selectedRoute.locked ? '0 7px' : 0,
                      fontSize: 11,
                    }}
                  >
                    {selectedRoute.locked ? <Lock size={12} /> : <Unlock size={13} />}
                    {selectedRoute.locked ? (
                      <span className="v-text-cap">
                        {selectedRoute.lockEffective ? '已锁' : '需TUN'}
                      </span>
                    ) : null}
                  </button>
                ) : (
                  <Pill colour={selectedRoute.action === 'reject' ? 'var(--danger)' : 'var(--ok)'}>
                    {selectedRoute.action === 'reject'
                      ? selectedRoute.rejectDrop
                        ? 'REJECT-DROP'
                        : 'REJECT'
                      : 'DIRECT'}
                  </Pill>
                )}
                <span
                  className="tnum v-text-cap"
                  style={{ fontSize: 12, lineHeight: 1.2, color: 'var(--text-faint)', whiteSpace: 'nowrap' }}
                >
                  {selectedRoute.action === 'proxy'
                    ? `${selectedRoute.nodes.length} 节点 · ${selectedRoute.services.length} 服务`
                    : `${selectedRoute.services.length} 内置服务 · ${selectedRoute.ruleCount} 规则`}
                </span>
              </div>

              {selectedRoute.action === 'proxy' ? (
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flex: 'none' }}>
                  <SegmentedControl
                    small
                    value={selectedRoute.policy}
                    options={POLICIES}
                    disabled={busyAction === `policy:${selectedRoute.id}`}
                    onChange={(next) => void setPolicy(selectedRoute, next)}
                  />
                  <Button
                    small
                    loading={probingGroupId === selectedRoute.id}
                    disabled={selectedRoute.nodes.length === 0 || Boolean(probingGroupId)}
                    onClick={() => void probeGroup(selectedRoute)}
                    title="测本组所有节点延迟 (快捷键 T)"
                  >
                    <Zap size={12} />
                    测速
                  </Button>
                  {bwRunning ? (
                    <Button small variant="danger" onClick={() => void stopBandwidthProbe()}>
                      <Square size={11} />
                      停止 ({bwStatus?.completed ?? 0}/{bwStatus?.total ?? 0})
                    </Button>
                  ) : null}
                  <div ref={toolsMenuRef} style={{ position: 'relative' }} onClick={(e) => e.stopPropagation()}>
                    <Button
                      small
                      iconOnly
                      loading={batchProbing}
                      onClick={() => setToolsMenuOpen((v) => !v)}
                      title="更多探测与定位操作"
                    >
                      <MoreHorizontal size={14} />
                    </Button>
                    {toolsMenuOpen ? (
                      <div
                        className="v-context-menu"
                        style={{ position: 'absolute', right: 0, top: 32, minWidth: 184, zIndex: 60 }}
                      >
                        <button
                          type="button"
                          className="v-context-item"
                          disabled={selectedRoute.nodes.length === 0 || bwRunning}
                          onClick={() => {
                            setToolsMenuOpen(false)
                            void probeBandwidthGroup(selectedRoute)
                          }}
                        >
                          <Gauge size={13} />
                          批量测试下行带宽
                        </button>
                        <button
                          type="button"
                          className="v-context-item"
                          disabled={selectedRoute.nodes.length === 0 || batchProbing}
                          onClick={() => {
                            setToolsMenuOpen(false)
                            void probeBatchGroup(selectedRoute)
                          }}
                        >
                          <ShieldCheck size={13} />
                          批量验证真实出口
                        </button>
                        <button
                          type="button"
                          className="v-context-item"
                          disabled={!activeNodeForSelected}
                          onClick={() => {
                            setToolsMenuOpen(false)
                            locateCurrentNode(selectedRoute)
                          }}
                        >
                          <Crosshair size={13} />
                          定位到当前节点 (L)
                        </button>
                      </div>
                    ) : null}
                  </div>
                </div>
              ) : null}
            </div>

            {/* Unified In-Place Sub-Tab Bar (Zero Nested Drawer!) + Animated Probe Shimmer */}
            <div role="tablist" className="v-detail-tabs">
              {(selectedRoute.action === 'proxy'
                ? ([
                    { value: 'nodes' as const, label: `节点 (${selectedRoute.nodes.length})`, icon: <Server size={12.5} /> },
                    {
                      value: 'rules' as const,
                      label: `分流规则 (${selectedRoute.services.length + selectedRoute.ruleCount})`,
                      icon: <ListChecks size={12.5} />,
                    },
                    {
                      value: 'pool' as const,
                      label: `节点池筛选 (${selectedRoute.matchedNodes})`,
                      icon: <Filter size={12.5} />,
                    },
                    { value: 'apps' as const, label: '进程与规则集', icon: <Sliders size={12.5} /> },
                  ])
                : ([
                    {
                      value: 'rules' as const,
                      label: `分流规则 (${selectedRoute.services.length + selectedRoute.ruleCount})`,
                      icon: <ListChecks size={12.5} />,
                    },
                    { value: 'apps' as const, label: '进程与规则集', icon: <Sliders size={12.5} /> },
                  ])
              ).map((item) => {
                const active = effectiveDetailTab === item.value
                return (
                  <button
                    key={item.value}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => setDetailTab(item.value)}
                    className={`v-detail-tab ${active ? 'v-detail-tab-active' : ''}`}
                  >
                    {item.icon}
                    <span className="v-text-cap">{item.label}</span>
                  </button>
                )
              })}
              {anyProbing ? <div className="v-probe-bar" aria-hidden="true" /> : null}
            </div>

            {/* Active Detail Content */}
            {effectiveDetailTab === 'nodes' && selectedRoute.action === 'proxy' ? (
              <div
                key={`nodes:${selectedRoute.id}`}
                className="v-pane-fade"
                style={{ flex: '1 1 auto', minHeight: 0, display: 'flex', flexDirection: 'column' }}
              >
                {/* Compact Filter Toolbar */}
                <div
                  style={{
                    flex: 'none',
                    padding: '10px 24px',
                    borderBottom: '1px solid var(--border)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 10,
                    flexWrap: 'wrap',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 5, flexWrap: 'wrap', minWidth: 0 }}>
                    {regionChips.length > 1 ? (
                      <>
                        <button
                          type="button"
                          className={`v-region-chip ${effectiveRegion === 'all' ? 'v-region-chip-active' : ''}`}
                          onClick={() => setRegionFilter('all')}
                        >
                          <span className="v-text-cap">全部</span>
                        </button>
                        {regionChips.slice(0, 7).map((chip) => (
                          <button
                            key={chip.code}
                            type="button"
                            className={`v-region-chip ${effectiveRegion === chip.code ? 'v-region-chip-active' : ''}`}
                            onClick={() => setRegionFilter(effectiveRegion === chip.code ? 'all' : chip.code)}
                            title={chip.code === 'OTHER' ? '未识别地区' : countryName(chip.code)}
                          >
                            {chip.code !== 'OTHER' ? <RegionFlag code={chip.code} size={13} /> : null}
                            <span className="v-text-cap">{chip.code === 'OTHER' ? '其他' : chip.code}</span>
                            <span className="tnum v-text-cap" style={{ opacity: 0.65, fontSize: 10.5 }}>
                              {chip.count}
                            </span>
                          </button>
                        ))}
                      </>
                    ) : regionChips.length === 1 ? (
                      <span
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 6,
                          height: 28,
                          fontSize: 12,
                          color: 'var(--text-muted)',
                        }}
                      >
                        {regionChips[0]!.code !== 'OTHER' ? <RegionFlag code={regionChips[0]!.code} size={15} /> : null}
                        <span className="v-text-cap">
                          {regionChips[0]!.code === 'OTHER' ? '未识别地区' : countryName(regionChips[0]!.code)}
                        </span>
                        <span className="tnum v-text-cap" style={{ color: 'var(--text-faint)' }}>
                          ({regionChips[0]!.count})
                        </span>
                      </span>
                    ) : null}
                  </div>

                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, flex: 'none' }}>
                    <button
                      type="button"
                      className={`v-region-chip ${sortMode !== 'default' ? 'v-region-chip-active' : ''}`}
                      onClick={() => {
                        const idx = SORT_OPTIONS.findIndex((o) => o.value === sortMode)
                        const next = SORT_OPTIONS[(idx + 1) % SORT_OPTIONS.length]?.value ?? 'default'
                        setSortMode(next)
                      }}
                      title="点击切换排序方式：默认 / 延迟 / 带宽"
                    >
                      <ArrowDownUp size={11.5} />
                      <span className="v-text-cap">{SORT_OPTIONS.find((o) => o.value === sortMode)?.label ?? '默认'}</span>
                    </button>
                    <button
                      type="button"
                      className={`v-region-chip ${hideFailed ? 'v-region-chip-active' : ''}`}
                      onClick={() => setHideFailed(!hideFailed)}
                      title="隐藏测速超时节点"
                    >
                      <EyeOff size={11.5} />
                      <span className="v-text-cap">隐超时</span>
                    </button>
                    <button
                      type="button"
                      className={`v-region-chip ${onlyNonCn ? 'v-region-chip-active' : ''}`}
                      onClick={() => setOnlyNonCn(!onlyNonCn)}
                      title="仅显示非中国大陆出口节点"
                    >
                      <Globe size={11.5} />
                      <span className="v-text-cap">非 CN</span>
                    </button>
                    <div style={{ width: 185 }}>
                      <SearchInput
                        compact
                        shortcutTarget
                        value={filter}
                        onChange={setFilter}
                        placeholder="筛选节点 / 地区… (/)"
                      />
                    </div>
                  </div>
                </div>

                {bwRunning && bwStatus?.current ? (
                  <div
                    className="mono"
                    style={{
                      flex: 'none',
                      margin: '10px 24px 0',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      padding: '6px 10px',
                      borderRadius: 6,
                      background: 'var(--surface-raised)',
                      border: '1px solid var(--border)',
                      fontSize: 11.5,
                      color: 'var(--text-muted)',
                    }}
                  >
                    <span>
                      正在测带宽：{cleanNodeDisplayName(bwStatus.current)} ({bwStatus.completed}/{bwStatus.total})
                    </span>
                    <button
                      type="button"
                      onClick={() => void stopBandwidthProbe()}
                      style={{
                        background: 'none',
                        border: 'none',
                        color: 'var(--danger)',
                        cursor: 'pointer',
                        fontSize: 11.5,
                        fontWeight: 600,
                      }}
                    >
                      停止
                    </button>
                  </div>
                ) : null}

                {/* Node Grid */}
                <div style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', padding: '16px 24px 28px' }}>
                  {selectedRoute.nodes.length === 0 ? (
                    <EmptyState
                      icon={<Layers size={18} />}
                      title="当前策略组没有可用节点"
                      description="请先在订阅源中添加节点，或检查该策略组的节点池筛选条件。"
                      action={
                        <div style={{ display: 'flex', gap: 8 }}>
                          <Button variant="primary" onClick={() => setTab('providers')}>
                            前往订阅源
                          </Button>
                          <Button onClick={() => setDetailTab('pool')}>检查筛选条件</Button>
                        </div>
                      }
                    />
                  ) : visibleNodes.length === 0 ? (
                    <EmptyState
                      icon={<Globe size={18} />}
                      title="没有匹配的节点"
                      description="当前搜索词或地区/过滤条件筛掉了所有节点。"
                      action={
                        <Button
                          onClick={() => {
                            setFilter('')
                            setRegionFilter('all')
                            setHideFailed(false)
                            setOnlyNonCn(false)
                          }}
                        >
                          重置筛选条件
                        </Button>
                      }
                    />
                  ) : (
                    <div className="v-node-grid">
                      {visibleNodes.map((node, idx) => {
                        const isSelected = activeNodeForSelected
                          ? node.name === activeNodeForSelected
                          : node.selected
                        const exit = resolveEffectiveExit(node, exitProbes)
                        const probing = isNodeProbing(node)
                        const bwText = formatBandwidth(node.bandwidthBps ?? 0)
                        const locateKey = `${selectedRoute.id}:${node.name}`
                        const isLocated = locatedNode === locateKey
                        const kbFocused = kbNodeIdx === idx

                        const metaLeft = node.failed
                          ? '探测超时'
                          : node.refused
                            ? `站点拒绝 (HTTP ${node.httpStatus || 403})`
                            : exit.verified
                              ? `${exit.country ?? ''}${exit.colo ? ` · ${exit.colo}` : ''}${exit.ip ? ` · ${exit.ip}` : ''}`
                              : node.provider || (exit.resolved ? countryName(exit.resolved) : '双击验证真实出口')

                        return (
                          <div
                            key={node.name}
                            ref={(el) => {
                              if (el) nodeRefs.current.set(locateKey, el)
                              else nodeRefs.current.delete(locateKey)
                            }}
                            role="button"
                            tabIndex={0}
                            onClick={() => {
                              setKbNodeIdx(idx)
                              void selectNode(selectedRoute, node)
                            }}
                            onDoubleClick={(e) => {
                              e.stopPropagation()
                              void probeExit(node.name)
                            }}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' || e.key === ' ') {
                                e.preventDefault()
                                void selectNode(selectedRoute, node)
                              }
                            }}
                            onContextMenu={(e) => {
                              e.preventDefault()
                              setCtxMenu({
                                clientX: e.clientX,
                                clientY: e.clientY,
                                routeId: selectedRoute.id,
                                node,
                              })
                            }}
                            className={[
                              'v-node-tile',
                              isSelected ? 'v-node-tile-active' : '',
                              node.failed && !isSelected ? 'v-node-tile-dim' : '',
                              isLocated ? 'v-node-located' : '',
                              kbFocused ? 'v-node-tile-kb' : '',
                            ]
                              .filter(Boolean)
                              .join(' ')}
                          >
                            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                              <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: 1 }}>
                                <RegionFlag code={exit.resolved} size={18} />
                                <span
                                  title={node.name}
                                  className="v-text-cap-ellipsis"
                                  style={{
                                    fontSize: 13,
                                    fontWeight: isSelected ? 650 : 550,
                                    color: 'var(--text)',
                                  }}
                                >
                                  {cleanNodeDisplayName(node.name)}
                                </span>
                                {isSelected ? (
                                  <Check size={13} strokeWidth={2.5} style={{ color: 'var(--ok)', flex: 'none' }} />
                                ) : null}
                              </div>
                              <DelayBadge
                                delay={node.delay}
                                failed={node.failed}
                                refused={node.refused}
                                httpStatus={node.httpStatus}
                              />
                            </div>

                            <div
                              className="mono"
                              style={{
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6,
                                minWidth: 0,
                                fontSize: 11,
                                lineHeight: 1.2,
                                color: node.failed || node.refused ? 'var(--danger)' : 'var(--text-faint)',
                              }}
                            >
                              <span className="v-text-cap-ellipsis" style={{ lineHeight: 1.2 }} title={metaLeft}>
                                {metaLeft}
                              </span>
                              {exit.isCN ? (
                                <span
                                  className="v-text-cap"
                                  style={{
                                    padding: '2px 5px',
                                    borderRadius: 4,
                                    fontSize: 10,
                                    lineHeight: 1.2,
                                    fontWeight: 600,
                                    background: 'var(--danger-soft)',
                                    color: 'var(--danger)',
                                    flex: 'none',
                                  }}
                                >
                                  送中
                                </span>
                              ) : exit.isSpoofed ? (
                                <span
                                  className="v-text-cap"
                                  title={`名称标称 ${exit.nameGuess}，实测 ${exit.country}`}
                                  style={{
                                    padding: '2px 5px',
                                    borderRadius: 4,
                                    fontSize: 10,
                                    lineHeight: 1.2,
                                    fontWeight: 600,
                                    background: 'var(--warn-soft)',
                                    color: 'var(--warn)',
                                    flex: 'none',
                                  }}
                                >
                                  偏离
                                </span>
                              ) : null}
                              {bwText ? (
                                <span
                                  className="tnum v-text-cap"
                                  style={{
                                    padding: '2px 5px',
                                    borderRadius: 4,
                                    fontSize: 10,
                                    lineHeight: 1.2,
                                    background: 'var(--surface-raised)',
                                    border: '1px solid var(--border)',
                                    color: 'var(--text-muted)',
                                    flex: 'none',
                                  }}
                                >
                                  {bwText}
                                </span>
                              ) : null}
                            </div>

                            <div
                              className="v-node-tile-actions"
                              style={{ display: 'inline-flex', alignItems: 'center', gap: 2 }}
                              onClick={(e) => e.stopPropagation()}
                            >
                                <button
                                  type="button"
                                  disabled={probing}
                                  onClick={() => void probeExit(node.name)}
                                  className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                                  style={{ width: 22, height: 22 }}
                                  title="实测真实出口 IP 与机房（也可双击卡片）"
                                >
                                  <RefreshCw size={11} className={probing ? 'v-spin' : undefined} />
                                </button>
                                <button
                                  type="button"
                                  disabled={bwRunning}
                                  onClick={() => void probeBandwidthNode(node.name)}
                                  className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                                  style={{ width: 22, height: 22 }}
                                  title="测此节点下行带宽"
                                >
                                  <Gauge size={11} />
                                </button>
                                <button
                                  type="button"
                                  onClick={() => void copyText(node.name, '节点名称')}
                                  className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                                  style={{ width: 22, height: 22 }}
                                  title="复制节点名称"
                              >
                                <Copy size={11} />
                              </button>
                            </div>
                          </div>
                        )
                      })}
                    </div>
                  )}
                </div>
              </div>
            ) : (
              /* Inline Rules / Node Pool / Apps & RuleSets Editor (Zero Modal Drawer!) */
              <div
                key={`editor:${selectedRoute.id}:${effectiveDetailTab}`}
                className="v-pane-fade"
                style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', padding: '0 0 24px' }}
              >
                <RoutesPage
                  embedded={{
                    routeId: selectedRoute.id,
                    subTab: effectiveDetailTab === 'nodes' ? 'rules' : effectiveDetailTab,
                  }}
                />
              </div>
            )}
          </>
        )}
      </section>

      {/* Node Context Menu */}
      {ctxMenu ? (
        <div
          ref={ctxMenuRef}
          className="v-context-menu"
          style={{
            position: 'fixed',
            left: ctxPos.left,
            top: ctxPos.top,
            transformOrigin: ctxPos.origin,
            minWidth: 184,
            zIndex: 80,
          }}
          onClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const target = ctxMenu
              setCtxMenu(null)
              const r = allRoutes.find((item) => item.id === target.routeId)
              if (r) void selectNode(r, target.node)
            }}
          >
            <Check size={13} />
            设为当前节点
          </button>
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const target = ctxMenu
              setCtxMenu(null)
              void probeExit(target.node.name)
            }}
          >
            <ShieldCheck size={13} />
            验证真实出口
          </button>
          <button
            type="button"
            className="v-context-item"
            disabled={bwRunning}
            onClick={() => {
              const target = ctxMenu
              setCtxMenu(null)
              void probeBandwidthNode(target.node.name)
            }}
          >
            <Gauge size={13} />
            测试下行带宽
          </button>
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const target = ctxMenu
              setCtxMenu(null)
              void copyText(target.node.name, '节点名称')
            }}
          >
            <Copy size={13} />
            复制节点名称
          </button>
        </div>
      ) : null}
    </div>
  )
}