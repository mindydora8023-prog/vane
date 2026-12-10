/**
 * Proxies: Layout B (vertically stacked collapsible route group accordions) +
 * Option C (ultra-minimal single-line node cards with warning dots + rich hover tooltip).
 *
 * Tick subscriptions remain strictly isolated inside `GroupHeaderLive`.
 */

import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowDownUp,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  Crosshair,
  ExternalLink,
  EyeOff,
  Filter,
  Gauge,
  Globe,
  Lock,
  MoreHorizontal,
  RefreshCw,
  Square,
  Unlock,
  Waypoints,
  Zap,
} from 'lucide-react'
import type { ExitProbeResult, NodeView, Policy, ProxyMode, RouteView, TakeoverMethod } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import { RegionFlag, cleanNodeDisplayName, countryName, resolveCountryCode } from '../components/RegionFlag'
import {
  Button,
  DelayBadge,
  EmptyState,
  Pill,
  SearchInput,
  SegmentedControl,
  StatusDot,
  Switch,
  hasOpenModal,
} from '../components/primitives'

const PROXY_MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
]

const TAKEOVER_METHODS: { value: TakeoverMethod; label: string }[] = [
  { value: 'system-proxy', label: '系统代理' },
  { value: 'tun', label: 'TUN' },
]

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

/** Leaf tick subscriber for each collapsible group header's active node & latency. */
const GroupHeaderLive = memo(function GroupHeaderLive({ route }: { route: RouteView }) {
  const live = useTickStore((state) => state.routeNodes[route.id])
  const nodeName = live?.node || route.currentNode
  const delay = live?.delay ?? route.currentDelay
  const matched = route.nodes.find((n) => n.name === nodeName)
  const flagCode = resolveCountryCode({ name: nodeName, exitCountry: matched?.exitCountry })

  if (!nodeName) {
    return (
      <span className="v-text-cap" style={{ fontSize: 12, lineHeight: 1.2, color: 'var(--text-faint)', display: 'inline-flex', alignItems: 'center' }}>
        待选择
      </span>
    )
  }

  return (
    <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
      <RegionFlag code={flagCode} size={17} />
      <span
        title={nodeName}
        className="v-text-cap-ellipsis"
        style={{
          fontSize: 12.5,
          fontWeight: 500,
          lineHeight: 1.2,
          color: 'var(--text-muted)',
          maxWidth: 230,
        }}
      >
        {cleanNodeDisplayName(nodeName)}
      </span>
      <span
        style={{
          minWidth: 56,
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'flex-end',
          flex: 'none',
        }}
      >
        <DelayBadge delay={delay} />
      </span>
    </div>
  )
})

/** Viewport-clamped floating hover tooltip for Option C single-line node cards. */
function NodeTooltip({
  anchorRect,
  node,
  exit,
  probingExit,
}: {
  anchorRect: DOMRect
  node: NodeView
  exit: EffectiveExit
  probingExit: boolean
}) {
  const ref = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState<{ left: number; top: number }>({
    left: anchorRect.left,
    top: anchorRect.bottom + 6,
  })

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const w = el.offsetWidth || 288
    const h = el.offsetHeight || 110
    const left = Math.min(window.innerWidth - w - 10, Math.max(10, anchorRect.left))
    const showAbove = anchorRect.bottom + 8 + h > window.innerHeight - 10 && anchorRect.top - 8 - h >= 10
    const top = showAbove ? anchorRect.top - h - 8 : Math.min(window.innerHeight - h - 10, anchorRect.bottom + 8)
    setPos({ left, top })
  }, [anchorRect])

  return (
    <div ref={ref} className="v-node-tooltip" style={{ left: pos.left, top: pos.top }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div style={{ fontSize: 12, fontWeight: 600, color: 'var(--text)', wordBreak: 'break-all', lineHeight: 1.35 }}>
          {node.name}
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 3, fontSize: 11 }}>
          {probingExit ? (
            <span style={{ color: 'var(--accent)' }}>正在实测 Cloudflare 出口…</span>
          ) : exit.verified && exit.isCN ? (
            <span style={{ color: 'var(--danger)', fontWeight: 550 }}>
              ⚠ 实测出口位于中国大陆（{exit.country}
              {exit.colo ? `·${exit.colo}` : ''}）
              {exit.ip ? ` · ${exit.ip}` : ''}
            </span>
          ) : exit.isSpoofed ? (
            <span style={{ color: 'var(--warn)', fontWeight: 550 }}>
              ⚠ 节点标称 {exit.nameGuess}，实测出口 {exit.country}
              {exit.colo ? `·${exit.colo}` : ''}
              {exit.ip ? ` · ${exit.ip}` : ''}
            </span>
          ) : exit.verified && exit.country ? (
            <span style={{ color: 'var(--ok)' }}>
              ● 实测出口：{exit.country}
              {exit.colo ? `·${exit.colo}` : ''}
              {exit.ip ? ` · ${exit.ip}` : ''}
              {exit.warp ? ' · WARP' : ''}
            </span>
          ) : exit.country ? (
            <span style={{ color: 'var(--text-muted)' }}>推测地区：{countryName(exit.country)}（未实测）</span>
          ) : (
            <span style={{ color: 'var(--text-faint)' }}>出口地区未核验</span>
          )}

          {node.bandwidthProbing ? (
            <span style={{ color: 'var(--accent)' }}>正在测试下行带宽…</span>
          ) : node.bandwidthBps && node.bandwidthBps > 0 ? (
            <span className="tnum" style={{ color: 'var(--text-muted)' }}>
              实测下行带宽：{formatBandwidth(node.bandwidthBps)}
            </span>
          ) : null}

          {node.refused ? (
            <span style={{ color: 'var(--warn)' }}>
              目标站点返回 {node.httpStatus || 403} 拒绝（节点本身连通）
            </span>
          ) : null}

          {node.provider ? (
            <span style={{ color: 'var(--text-faint)' }}>订阅源：{node.provider}</span>
          ) : null}
        </div>

        <div
          style={{
            paddingTop: 5,
            borderTop: '1px solid var(--border)',
            fontSize: 10.5,
            color: 'var(--text-faint)',
          }}
        >
          左键固定切换 · 右键查看更多操作
        </div>
      </div>
    </div>
  )
}

export function ProxiesPage() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const connected = useSnapshotStore((state) => state.connected)
  const setTab = useUIStore((state) => state.setTab)
  const focusRouteId = useUIStore((state) => state.focusRouteId)
  const setFocusRouteId = useUIStore((state) => state.setFocusRouteId)
  const openRouteDrawer = useUIStore((state) => state.openRouteDrawer)
  const [heroBusy, setHeroBusy] = useState(false)
  const expandedProxyGroups = useUIStore((state) => state.expandedProxyGroups)
  const setProxyGroupExpanded = useUIStore((state) => state.setProxyGroupExpanded)
  const setAllProxyGroupsExpanded = useUIStore((state) => state.setAllProxyGroupsExpanded)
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

  const [probingAll, setProbingAll] = useState(false)
  const [probingGroupId, setProbingGroupId] = useState<string | null>(null)
  const [batchProbing, setBatchProbing] = useState(false)
  const [probingNodes, setProbingNodes] = useState<Set<string>>(() => new Set())
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [locatedNode, setLocatedNode] = useState<string | null>(null)

  const [moreOpen, setMoreOpen] = useState(false)
  const [morePos, setMorePos] = useState<{ left: number; top: number; origin: string }>({
    left: 0,
    top: 0,
    origin: 'top right',
  })
  const moreBtnRef = useRef<HTMLButtonElement>(null)
  const moreMenuRef = useRef<HTMLDivElement>(null)

  const [groupMenu, setGroupMenu] = useState<{ route: RouteView; rect: DOMRect } | null>(null)
  const [groupMenuPos, setGroupMenuPos] = useState<{ left: number; top: number; origin: string }>({
    left: 0,
    top: 0,
    origin: 'top right',
  })
  const groupMenuRef = useRef<HTMLDivElement>(null)

  const [ctxMenu, setCtxMenu] = useState<{ clientX: number; clientY: number; routeId: string; node: NodeView } | null>(
    null,
  )
  const [ctxPos, setCtxPos] = useState<{ left: number; top: number; origin: string }>({
    left: 0,
    top: 0,
    origin: 'top left',
  })
  const ctxMenuRef = useRef<HTMLDivElement>(null)

  const [hoverInfo, setHoverInfo] = useState<{ rect: DOMRect; node: NodeView } | null>(null)
  const hoverTimerRef = useRef<number | undefined>(undefined)

  const groupRefs = useRef<Map<string, HTMLElement>>(new Map())
  const nodeRefs = useRef<Map<string, HTMLDivElement>>(new Map())

  const routeNodesTick = useTickStore((state) => state.routeNodes)

  const proxyRoutes = useMemo<RouteView[]>(
    () => (snapshot?.routes ?? []).filter((route) => route.action === 'proxy'),
    [snapshot?.routes],
  )
  const otherRoutes = useMemo<RouteView[]>(
    () => (snapshot?.routes ?? []).filter((route) => route.action !== 'proxy'),
    [snapshot?.routes],
  )
  const enabledProviderNodes = useMemo(
    () => (snapshot?.providers ?? []).filter((p) => p.enabled).reduce((sum, p) => sum + p.nodeCount, 0),
    [snapshot?.providers],
  )

  const defaultOpenId = useMemo(
    () => proxyRoutes.find((r) => r.id === 'default')?.id ?? proxyRoutes[0]?.id ?? null,
    [proxyRoutes],
  )

  const isGroupExpanded = (id: string) => {
    const val = expandedProxyGroups[id]
    if (val !== undefined) return val
    return id === defaultOpenId
  }

  // Handle focusRouteId navigation from Dashboard / Alerts / CommandPalette.
  useEffect(() => {
    if (!focusRouteId || proxyRoutes.length === 0) return
    const target = proxyRoutes.find((r) => r.id === focusRouteId)
    if (!target) {
      setFocusRouteId(null)
      return
    }
    setProxyGroupExpanded(target.id, true)
    setFocusRouteId(null)
    window.setTimeout(() => {
      groupRefs.current.get(target.id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
    }, 40)
  }, [focusRouteId, proxyRoutes, setFocusRouteId, setProxyGroupExpanded])

  // Clear located pulse after animation finishes.
  useEffect(() => {
    if (!locatedNode) return
    const t = window.setTimeout(() => setLocatedNode(null), 1150)
    return () => window.clearTimeout(t)
  }, [locatedNode])

  // Global close listeners for popovers & menus.
  useEffect(() => {
    if (!moreOpen && !groupMenu && !ctxMenu) return
    const closeAll = () => {
      setMoreOpen(false)
      setGroupMenu(null)
      setCtxMenu(null)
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
  }, [moreOpen, groupMenu, ctxMenu])

  // Clear hover tooltip on unmount or menu open.
  useEffect(() => {
    return () => {
      if (hoverTimerRef.current !== undefined) window.clearTimeout(hoverTimerRef.current)
    }
  }, [])

  useLayoutEffect(() => {
    if (!moreOpen || !moreBtnRef.current || !moreMenuRef.current) return
    const rect = moreBtnRef.current.getBoundingClientRect()
    const w = moreMenuRef.current.offsetWidth || 240
    const h = moreMenuRef.current.offsetHeight || 280
    const left = Math.max(8, Math.min(window.innerWidth - w - 8, rect.right - w))
    const flipY = rect.bottom + 6 + h > window.innerHeight - 8 && rect.top - 6 - h >= 8
    const top = flipY ? rect.top - h - 6 : Math.min(window.innerHeight - h - 8, rect.bottom + 6)
    setMorePos({ left, top, origin: `${flipY ? 'bottom' : 'top'} right` })
  }, [moreOpen])

  useLayoutEffect(() => {
    if (!groupMenu || !groupMenuRef.current) return
    const rect = groupMenu.rect
    const w = groupMenuRef.current.offsetWidth || 210
    const h = groupMenuRef.current.offsetHeight || 240
    const left = Math.max(8, Math.min(window.innerWidth - w - 8, rect.right - w))
    const flipY = rect.bottom + 6 + h > window.innerHeight - 8 && rect.top - 6 - h >= 8
    const top = flipY ? rect.top - h - 6 : Math.min(window.innerHeight - h - 8, rect.bottom + 6)
    setGroupMenuPos({ left, top, origin: `${flipY ? 'bottom' : 'top'} right` })
  }, [groupMenu])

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

  // Aggregate regions across all proxy groups for the "⋯ 更多" region filter.
  const regionChips = useMemo(() => {
    const counts = new Map<string, number>()
    const seen = new Set<string>()
    for (const route of proxyRoutes) {
      for (const node of route.nodes) {
        if (seen.has(node.name)) continue
        seen.add(node.name)
        const cached = exitProbes[node.name]
        const code = resolveCountryCode({ name: node.name, exitCountry: cached?.country ?? node.exitCountry }) || 'OTHER'
        counts.set(code, (counts.get(code) ?? 0) + 1)
      }
    }
    return Array.from(counts.entries())
      .sort((a, b) => b[1] - a[1])
      .map(([code, count]) => ({ code, count }))
  }, [proxyRoutes, exitProbes])

  const effectiveRegion =
    regionFilter !== 'all' && !regionChips.some((c) => c.code === regionFilter) ? 'all' : regionFilter

  const filterNodes = (route: RouteView): NodeView[] => {
    const needle = filter.trim().toLowerCase()
    const groupHit = needle && route.name.toLowerCase().includes(needle)
    let list = route.nodes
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
    if (needle && !groupHit) {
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
  }

  if (!snapshot) {
    return (
      <EmptyState
        icon={<Waypoints size={18} />}
        title="正在读取核心状态…"
        description="如果长时间未响应，请检查 vane-core 是否正常运行。"
      />
    )
  }

  const bwStatus = snapshot.bandwidthProbe
  const bwRunning = Boolean(bwStatus?.running)
  const isNodeProbing = (node: NodeView) => Boolean(node.exitProbing) || probingNodes.has(node.name)

  const selectNode = async (routeId: string, nodeName: string) => {
    setBusyAction(`node:${routeId}:${nodeName}`)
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

  const probeBatchNodes = async (groupId: string | undefined, nodes: string[], label: string) => {
    if (batchProbing || nodes.length === 0) return
    setBatchProbing(true)
    try {
      const res = await api.probeExitBatch({ groupId, nodes: groupId ? undefined : nodes })
      recordExitProbes(res.results)
      const verified = res.results.filter((r) => r.source === 'probe')
      const cnCount = verified.filter((r) => (r.country ?? '').toUpperCase() === 'CN').length
      if (res.failed > 0 && verified.length === 0) {
        showToast('error', `${label}批量验真失败（${res.failed} 个超时）`)
      } else {
        showToast(
          cnCount > 0 ? 'error' : 'ok',
          `${label}已验真 ${verified.length} 个节点${cnCount > 0 ? `，发现 ${cnCount} 个疑送中 (CN)` : ''}`,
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
    setProxyGroupExpanded(route.id, true)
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

  const scheduleHover = (target: HTMLElement, node: NodeView) => {
    if (hoverTimerRef.current !== undefined) window.clearTimeout(hoverTimerRef.current)
    const rect = target.getBoundingClientRect()
    hoverTimerRef.current = window.setTimeout(() => {
      setHoverInfo({ rect, node })
    }, 240)
  }

  const cancelHover = () => {
    if (hoverTimerRef.current !== undefined) {
      window.clearTimeout(hoverTimerRef.current)
      hoverTimerRef.current = undefined
    }
    setHoverInfo(null)
  }

  const hasActiveFilters = sortMode !== 'default' || hideFailed || onlyNonCn || effectiveRegion !== 'all'
  const allExpanded = proxyRoutes.length > 0 && proxyRoutes.every((r) => isGroupExpanded(r.id))
  const visibleNodeNames = Array.from(
    new Set(proxyRoutes.flatMap((r) => filterNodes(r).map((n) => n.name))),
  )

  const takeover = snapshot?.takeover
  const health = snapshot?.health ?? 'untaken'
  const mode = snapshot?.mode ?? 'rule'

  const toggleTakeover = async (next: boolean) => {
    if (!takeover || heroBusy) return
    setHeroBusy(true)
    try {
      await api.setTakeover(next, takeover.method)
      showToast('ok', next ? '已开启流量接管' : '已停止流量接管')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换接管失败')
    } finally {
      setHeroBusy(false)
    }
  }

  const switchMethod = async (next: TakeoverMethod) => {
    if (!takeover || next === takeover.method || heroBusy) return
    setHeroBusy(true)
    try {
      await api.setTakeover(takeover.enabled, next)
      showToast('ok', next === 'tun' ? '已切换为 TUN 虚拟网卡' : '已切换为系统代理')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换接管方式失败')
    } finally {
      setHeroBusy(false)
    }
  }

  const switchMode = async (next: ProxyMode) => {
    if (next === mode || heroBusy) return
    setHeroBusy(true)
    try {
      await api.setMode(next)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换模式失败')
    } finally {
      setHeroBusy(false)
    }
  }

  const takeoverEnabled = takeover?.enabled ?? false
  const heroTitle = !connected
    ? '核心连接中断'
    : !takeoverEnabled
      ? '未接管'
      : health === 'error'
        ? '运行异常'
        : health === 'degraded'
          ? '状态降级'
          : takeover?.method === 'tun'
            ? 'TUN 已接管'
            : '系统代理已接管'

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Stash + Surge Calm Hero Control Bar */}
      <section
        className="v-surface"
        style={{
          padding: '14px 18px',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 14,
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 12, minWidth: 0 }}>
          <Switch
            tone="ok"
            checked={takeoverEnabled}
            disabled={!takeover || heroBusy}
            ariaLabel="切换流量接管"
            onChange={(next) => void toggleTakeover(next)}
          />
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
            {!connected || health === 'error' || health === 'degraded' ? (
              <StatusDot health={connected ? health : 'error'} size={8} />
            ) : null}
            <span className="v-text-cap" style={{ fontSize: 14, fontWeight: 650, color: 'var(--text)' }}>
              {heroTitle}
            </span>
          </div>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <SegmentedControl
            value={mode}
            options={PROXY_MODES}
            disabled={heroBusy}
            onChange={(next) => void switchMode(next)}
          />
          <SegmentedControl
            value={takeover?.method ?? 'system-proxy'}
            options={TAKEOVER_METHODS}
            disabled={!takeover || heroBusy}
            onChange={(next) => void switchMethod(next)}
          />
          <Button
            onClick={() => openRouteDrawer('__all__')}
            title="管理路由规则、内置服务与匹配优先级"
          >
            <Waypoints size={13} />
            规则与优先级
          </Button>
        </div>
      </section>

      {/* Single Clean Global Top Bar (Option C: Search + Speed Test + ⋯ More) */}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', flex: '1 1 260px', minWidth: 0 }}>
          <SearchInput
            compact
            surface
            value={filter}
            onChange={setFilter}
            placeholder="筛选当前页节点或策略组"
            style={{ width: 248 }}
          />
          {hasActiveFilters ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 5, flexWrap: 'wrap' }}>
              {effectiveRegion !== 'all' ? (
                <button
                  type="button"
                  onClick={() => setRegionFilter('all')}
                  className="v-btn v-btn-sm v-toggle-pill-active"
                  title="点击清除地区筛选"
                >
                  <span className="v-text-cap">
                    {effectiveRegion === 'OTHER' ? '其他地区' : countryName(effectiveRegion)} ×
                  </span>
                </button>
              ) : null}
              {sortMode !== 'default' ? (
                <button
                  type="button"
                  onClick={() => setSortMode('default')}
                  className="v-btn v-btn-sm v-toggle-pill-active"
                  title="点击恢复默认排序"
                >
                  <span className="v-text-cap">{sortMode === 'bandwidth' ? '按带宽 ×' : '按延迟 ×'}</span>
                </button>
              ) : null}
              {hideFailed ? (
                <button
                  type="button"
                  onClick={() => setHideFailed(false)}
                  className="v-btn v-btn-sm v-toggle-pill-active"
                  title="点击显示超时节点"
                >
                  <span className="v-text-cap">隐藏超时 ×</span>
                </button>
              ) : null}
              {onlyNonCn ? (
                <button
                  type="button"
                  onClick={() => setOnlyNonCn(false)}
                  className="v-btn v-btn-sm v-toggle-pill-ok"
                  title="点击取消仅非CN过滤"
                >
                  <span className="v-text-cap">仅非CN ×</span>
                </button>
              ) : null}
            </div>
          ) : null}
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: 'none' }}>
          {bwRunning ? (
            <Button small variant="danger" onClick={() => void stopBandwidthProbe()} title={bwStatus?.current || '停止带宽测试'}>
              <Square size={10} fill="currentColor" />
              <span className="tnum">
                停止 {bwStatus?.completed ?? 0}/{bwStatus?.total ?? 0}
              </span>
            </Button>
          ) : null}

          <Button
            small
            variant="primary"
            loading={probingAll}
            disabled={proxyRoutes.length === 0}
            onClick={() => void probeAll()}
            title="测速全部代理策略组"
          >
            <Zap size={12} />
            测速
          </Button>

          <button
            ref={moreBtnRef}
            type="button"
            aria-haspopup="menu"
            aria-expanded={moreOpen}
            title="筛选、排序、批量核验与展开控制"
            onClick={(e) => {
              e.stopPropagation()
              setGroupMenu(null)
              setCtxMenu(null)
              setMoreOpen((v) => !v)
            }}
            className={`v-btn v-btn-sm ${moreOpen || hasActiveFilters ? 'v-toggle-pill-active' : 'v-btn-default'}`}
          >
            <MoreHorizontal size={14} style={{ flex: 'none', display: 'block' }} />
            <span className="v-text-cap">更多</span>
          </button>
        </div>
      </div>

      {/* Vertically Stacked Collapsible Route Group Accordions */}
      {proxyRoutes.length === 0 ? (
        <div className="v-surface">
          <EmptyState
            icon={<Waypoints size={18} />}
            title="还没有代理路由组"
            description="请先前往「订阅源」添加订阅或节点文件。"
            action={
              <Button small variant="primary" onClick={() => setTab('providers')}>
                前往订阅源
              </Button>
            }
          />
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {proxyRoutes.map((route) => {
            const expanded = isGroupExpanded(route.id)
            const filtered = filterNodes(route)
            const liveNode = routeNodesTick[route.id]?.node || route.currentNode
            const isSearching = Boolean(filter.trim() || hasActiveFilters)

            return (
              <section
                key={route.id}
                ref={(el) => {
                  if (el) groupRefs.current.set(route.id, el)
                  else groupRefs.current.delete(route.id)
                }}
                className={`v-accordion ${expanded ? 'v-accordion-open' : ''}`}
              >
                {/* Accordion Header */}
                <div
                  role="button"
                  tabIndex={0}
                  aria-expanded={expanded}
                  onClick={() => setProxyGroupExpanded(route.id, !expanded)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      setProxyGroupExpanded(route.id, !expanded)
                    }
                  }}
                  className="v-accordion-header"
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                    <span
                      style={{
                        width: 16,
                        height: 16,
                        color: 'var(--text-faint)',
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        flex: 'none',
                      }}
                    >
                      {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                    </span>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 78, flex: 'none' }}>
                      <span className="v-text-cap" style={{ fontSize: 13.5, fontWeight: 600, lineHeight: 1.2, color: 'var(--text)' }}>
                        {route.name}
                      </span>
                      {route.locked ? (
                        <span
                          title={route.lockEffective ? '出口锁定已生效' : route.lockWarning || '出口锁定告警'}
                          style={{
                            display: 'inline-flex',
                            alignItems: 'center',
                            color: route.lockEffective ? 'var(--ok)' : 'var(--warn)',
                            flex: 'none',
                          }}
                        >
                          <Lock size={12} />
                        </span>
                      ) : null}
                    </span>
                    <span
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        height: 20,
                        padding: '0 7px',
                        borderRadius: 6,
                        background: 'var(--surface-raised)',
                        fontSize: 11,
                        fontWeight: 500,
                        lineHeight: 1.2,
                        color: 'var(--text-muted)',
                        flex: 'none',
                      }}
                    >
                      <span className="v-text-cap">{POLICY_LABEL[route.policy]}</span>
                    </span>
                    {(() => {
                      const poolTotal = route.poolNodes.length
                      const hasGroupNarrowing = poolTotal > route.nodes.length
                      const hasHiddenUpstream = !hasGroupNarrowing && enabledProviderNodes > route.nodes.length && route.nodes.length > 0
                      const countText = isSearching
                        ? `${filtered.length} / ${route.nodes.length} 节点`
                        : hasGroupNarrowing
                          ? `${route.nodes.length} / ${poolTotal} 节点`
                          : `${route.nodes.length} 节点`
                      const countTitle = hasGroupNarrowing
                        ? `该策略组已筛选保留 ${route.nodes.length} / ${poolTotal} 个候选节点`
                        : hasHiddenUpstream
                          ? `当前可用 ${route.nodes.length} 个节点（订阅共 ${enabledProviderNodes} 项，已自动排除订阅信息条或无效条目）`
                          : undefined
                      return (
                        <span
                          className="tnum v-text-cap"
                          title={countTitle}
                          style={{
                            fontSize: 11.5,
                            lineHeight: 1.2,
                            color: 'var(--text-faint)',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          {countText}
                          {!isSearching && hasHiddenUpstream ? ` · 共 ${enabledProviderNodes} 项` : ''}
                        </span>
                      )
                    })()}
                  </div>

                  <div
                    onClick={(e) => e.stopPropagation()}
                    style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flex: 'none' }}
                  >
                    <GroupHeaderLive route={route} />

                    <span style={{ width: 1, height: 14, background: 'var(--border-strong)', flex: 'none' }} />

                    <div style={{ display: 'inline-flex', alignItems: 'center', gap: 2, flex: 'none' }}>
                      <button
                        type="button"
                        title={`测速「${route.name}」`}
                        disabled={probingGroupId === route.id || route.nodes.length === 0}
                        onClick={() => void probeGroup(route)}
                        className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                        style={{ width: 28, height: 28 }}
                      >
                        <RefreshCw size={13} className={probingGroupId === route.id ? 'v-spin' : undefined} />
                      </button>

                      <button
                        type="button"
                        title="策略与更多组操作"
                        aria-haspopup="menu"
                        onClick={(e) => {
                          const rect = e.currentTarget.getBoundingClientRect()
                          setMoreOpen(false)
                          setCtxMenu(null)
                          setGroupMenu((prev) => (prev?.route.id === route.id ? null : { route, rect }))
                        }}
                        className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                        style={{ width: 28, height: 28 }}
                      >
                        <MoreHorizontal size={14} />
                      </button>
                    </div>
                  </div>
                </div>

                {/* Accordion Body: Option C Ultra-Minimal Single-Line Node Cards */}
                {expanded ? (
                  <div style={{ padding: '14px 18px' }}>
                    {filtered.length === 0 ? (
                      <div
                        style={{
                          padding: '18px 12px',
                          textAlign: 'center',
                          fontSize: 12,
                          color: 'var(--text-faint)',
                        }}
                      >
                        {route.nodes.length === 0
                          ? '该策略组暂无可用节点，请前往「订阅源」或「路由规则 → 节点池筛选」检查。'
                          : '当前筛选条件下没有匹配节点。'}
                      </div>
                    ) : (
                      <div
                        style={{
                          display: 'grid',
                          gridTemplateColumns: 'repeat(auto-fill, minmax(236px, 1fr))',
                          gap: 8,
                        }}
                      >
                        {filtered.map((node) => {
                          const selected = liveNode ? liveNode === node.name : node.selected
                          const exit = resolveEffectiveExit(node, exitProbes)
                          const cleanName = cleanNodeDisplayName(node.name)
                          const probingExit = isNodeProbing(node)
                          const switching = busyAction === `node:${route.id}:${node.name}`
                          const hasWarningDot = !probingExit && ((exit.verified && exit.isCN) || exit.isSpoofed)
                          const key = `${route.id}:${node.name}`

                          return (
                            <div
                              key={node.name}
                              ref={(el) => {
                                if (el) nodeRefs.current.set(key, el)
                                else nodeRefs.current.delete(key)
                              }}
                              role="button"
                              tabIndex={0}
                              onClick={() => void selectNode(route.id, node.name)}
                              onMouseEnter={(e) => scheduleHover(e.currentTarget, node)}
                              onMouseLeave={cancelHover}
                              onContextMenu={(e) => {
                                e.preventDefault()
                                cancelHover()
                                setMoreOpen(false)
                                setGroupMenu(null)
                                setCtxMenu({ clientX: e.clientX, clientY: e.clientY, routeId: route.id, node })
                              }}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter' || e.key === ' ') {
                                  e.preventDefault()
                                  void selectNode(route.id, node.name)
                                }
                              }}
                              className={[
                                'v-node-row-card',
                                selected ? 'v-node-row-card-active' : '',
                                node.failed && !selected ? 'v-node-row-card-dim' : '',
                                locatedNode === key ? 'v-node-located' : '',
                              ]
                                .filter(Boolean)
                                .join(' ')}
                            >
                              <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: 1 }}>
                                <RegionFlag code={exit.resolved} size={17} />
                                <span
                                  className="v-text-cap-ellipsis"
                                  style={{
                                    flex: 1,
                                    minWidth: 0,
                                    fontSize: 12.5,
                                    fontWeight: selected ? 600 : 500,
                                    lineHeight: 1.2,
                                    color: 'var(--text)',
                                  }}
                                >
                                  {cleanName}
                                </span>
                                {switching ? (
                                  <RefreshCw size={12} className="v-spin" style={{ color: 'var(--accent)', flex: 'none' }} />
                                ) : selected ? (
                                  <Check size={13} strokeWidth={2.5} style={{ color: 'var(--accent)', flex: 'none' }} />
                                ) : null}
                              </div>

                              <div style={{ display: 'flex', alignItems: 'center', gap: 6, flex: 'none' }}>
                                {(node.bandwidthBps ?? 0) > 0 ? (
                                  <span
                                    className="tnum v-text-cap"
                                    title={`实测下行带宽 ${formatBandwidth(node.bandwidthBps ?? 0)}`}
                                    style={{
                                      fontSize: 10.5,
                                      fontWeight: 550,
                                      color: 'var(--info)',
                                      background: 'var(--info-soft)',
                                      padding: '2px 5px',
                                      borderRadius: 5,
                                      whiteSpace: 'nowrap',
                                    }}
                                  >
                                    {formatBandwidth(node.bandwidthBps ?? 0)}
                                  </span>
                                ) : null}
                                {probingExit || node.bandwidthProbing ? (
                                  <span
                                    className="v-pulse"
                                    style={{
                                      width: 6,
                                      height: 6,
                                      borderRadius: '50%',
                                      background: 'var(--accent)',
                                    }}
                                  />
                                ) : hasWarningDot ? (
                                  <span
                                    style={{
                                      width: 6,
                                      height: 6,
                                      borderRadius: '50%',
                                      background: exit.isCN ? 'var(--danger)' : 'var(--warn)',
                                    }}
                                  />
                                ) : null}
                                <DelayBadge
                                  delay={node.delay}
                                  failed={node.failed}
                                  refused={node.refused}
                                  httpStatus={node.httpStatus}
                                />
                              </div>
                            </div>
                          )
                        })}
                      </div>
                    )}
                  </div>
                ) : null}
              </section>
            )
          })}
        </div>
      )}

      {/* Calm grouped static routes (Direct / Reject) opening directly into the slide-over rules drawer */}
      {otherRoutes.length > 0 ? (
        <section className="v-surface" style={{ overflow: 'hidden' }}>
          <div
            style={{
              padding: '10px 18px',
              borderBottom: '1px solid var(--border)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
            }}
          >
            <span className="v-text-cap" style={{ fontSize: 12, fontWeight: 600, color: 'var(--text-muted)' }}>
              直连与拦截分流 · {otherRoutes.length} 组
            </span>
            <span className="v-text-cap" style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
              点击编辑服务与自定义规则
            </span>
          </div>
          {otherRoutes.map((route, idx) => {
            const isReject = route.action === 'reject'
            const actionLabel = isReject ? '拦截' : '直连'
            const duplicateName = route.name.trim() === actionLabel
            return (
              <div
                key={route.id}
                role="button"
                tabIndex={0}
                onClick={() => openRouteDrawer(route.id)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    openRouteDrawer(route.id)
                  }
                }}
                style={{
                  padding: '11px 18px',
                  borderTop: idx === 0 ? 'none' : '1px solid var(--border)',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 12,
                  cursor: 'pointer',
                }}
                className="v-row-interactive"
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
                  <span
                    aria-hidden
                    style={{
                      width: 7,
                      height: 7,
                      borderRadius: '50%',
                      background: isReject ? 'var(--danger)' : 'var(--ok)',
                      flex: 'none',
                    }}
                  />
                  <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 600, color: 'var(--text)' }}>
                    {route.name}
                  </span>
                  {!duplicateName ? (
                    <Pill colour={isReject ? 'var(--danger)' : 'var(--ok)'}>
                      {actionLabel}
                    </Pill>
                  ) : null}
                  <span className="tnum v-text-cap" style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
                    {route.ruleCount} 条规则 · {route.services.length} 项内置服务
                  </span>
                </div>
                <ChevronRight size={14} style={{ color: 'var(--text-faint)', flex: 'none' }} />
              </div>
            )
          })}
        </section>
      ) : null}

      {/* Global "⋯ 更多" Filter / Sort / Batch Popover */}
      {moreOpen ? (
        <div
          ref={moreMenuRef}
          role="menu"
          className="v-popover-menu"
          onClick={(e) => e.stopPropagation()}
          style={{
            left: morePos.left,
            top: morePos.top,
            transformOrigin: morePos.origin,
            width: 248,
            padding: 8,
            display: 'flex',
            flexDirection: 'column',
            gap: 2,
          }}
        >
          <div style={{ padding: '4px 8px', fontSize: 10.5, fontWeight: 600, color: 'var(--text-faint)' }}>
            排序与过滤
          </div>
          <button
            type="button"
            className="v-context-item"
            onClick={() => setSortMode(sortMode === 'delay' ? 'default' : 'delay')}
          >
            <ArrowDownUp size={13} style={{ color: sortMode === 'delay' ? 'var(--ok)' : 'var(--text-muted)' }} />
            <span style={{ flex: 1 }}>按延迟从低到高</span>
            {sortMode === 'delay' ? <Check size={13} style={{ color: 'var(--ok)' }} /> : null}
          </button>
          <button
            type="button"
            className="v-context-item"
            onClick={() => setSortMode(sortMode === 'bandwidth' ? 'default' : 'bandwidth')}
          >
            <Gauge size={13} style={{ color: sortMode === 'bandwidth' ? 'var(--ok)' : 'var(--text-muted)' }} />
            <span style={{ flex: 1 }}>按实测带宽从高到低</span>
            {sortMode === 'bandwidth' ? <Check size={13} style={{ color: 'var(--ok)' }} /> : null}
          </button>
          <button type="button" className="v-context-item" onClick={() => setHideFailed(!hideFailed)}>
            <EyeOff size={13} style={{ color: hideFailed ? 'var(--ok)' : 'var(--text-muted)' }} />
            <span style={{ flex: 1 }}>隐藏超时节点</span>
            {hideFailed ? <Check size={13} style={{ color: 'var(--ok)' }} /> : null}
          </button>
          <button type="button" className="v-context-item" onClick={() => setOnlyNonCn(!onlyNonCn)}>
            <Filter size={13} style={{ color: onlyNonCn ? 'var(--ok)' : 'var(--text-muted)' }} />
            <span style={{ flex: 1 }}>仅看非送中（CN）</span>
            {onlyNonCn ? <Check size={13} style={{ color: 'var(--ok)' }} /> : null}
          </button>

          {regionChips.length >= 2 ? (
            <>
              <div style={{ height: 1, background: 'var(--border)', margin: '5px 4px' }} />
              <div style={{ padding: '4px 8px', fontSize: 10.5, fontWeight: 600, color: 'var(--text-faint)' }}>
                按地区筛选
              </div>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, padding: '4px 6px 6px' }}>
                <button
                  type="button"
                  onClick={() => setRegionFilter('all')}
                  className={`v-btn v-btn-sm ${effectiveRegion === 'all' ? 'v-toggle-pill-active' : 'v-btn-default'}`}
                  style={{ height: 28, padding: '0 8px', fontSize: 11.5 }}
                >
                  <span className="v-text-cap">全部</span>
                </button>
                {regionChips.slice(0, 10).map((chip) => {
                  const active = effectiveRegion === chip.code
                  return (
                    <button
                      key={chip.code}
                      type="button"
                      onClick={() => setRegionFilter(active ? 'all' : chip.code)}
                      className={`v-btn v-btn-sm ${active ? 'v-toggle-pill-active' : 'v-btn-default'}`}
                      style={{ height: 28, padding: '0 8px', fontSize: 11.5, gap: 5 }}
                    >
                      <RegionFlag code={chip.code === 'OTHER' ? '' : chip.code} size={17} />
                      <span className="v-text-cap">{chip.code === 'OTHER' ? '其他' : countryName(chip.code)}</span>
                    </button>
                  )
                })}
              </div>
            </>
          ) : null}

          <div style={{ height: 1, background: 'var(--border)', margin: '4px 4px' }} />
          <div style={{ padding: '4px 8px', fontSize: 10.5, fontWeight: 600, color: 'var(--text-faint)' }}>
            分组与批量探测
          </div>
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              setAllProxyGroupsExpanded(
                proxyRoutes.map((r) => r.id),
                !allExpanded,
              )
              setMoreOpen(false)
            }}
          >
            {allExpanded ? <ChevronRight size={13} /> : <ChevronDown size={13} />}
            <span>{allExpanded ? '全部收起策略组' : '全部展开策略组'}</span>
          </button>
          <button
            type="button"
            className="v-context-item"
            disabled={batchProbing || visibleNodeNames.length === 0}
            onClick={() => {
              setMoreOpen(false)
              void probeBatchNodes(undefined, visibleNodeNames, '全部可见')
            }}
          >
            <Globe size={13} style={{ color: 'var(--text-muted)' }} />
            <span>{batchProbing ? '正在批量验真…' : '批量核验可见节点出口'}</span>
          </button>
        </div>
      ) : null}

      {/* Per-Group "⋯" Action Popover */}
      {groupMenu ? (
        <div
          ref={groupMenuRef}
          role="menu"
          className="v-popover-menu"
          onClick={(e) => e.stopPropagation()}
          style={{
            left: groupMenuPos.left,
            top: groupMenuPos.top,
            transformOrigin: groupMenuPos.origin,
            width: 214,
            padding: 6,
          }}
        >
          <div style={{ padding: '4px 8px', fontSize: 10.5, fontWeight: 600, color: 'var(--text-faint)' }}>
            选路策略
          </div>
          {POLICIES.map((p) => {
            const active = groupMenu.route.policy === p.value
            return (
              <button
                key={p.value}
                type="button"
                className="v-context-item"
                disabled={busyAction === `policy:${groupMenu.route.id}`}
                onClick={() => {
                  const r = groupMenu.route
                  setGroupMenu(null)
                  void setPolicy(r, p.value)
                }}
              >
                <span style={{ flex: 1 }}>{p.label}</span>
                {active ? <Check size={13} style={{ color: 'var(--ok)' }} /> : null}
              </button>
            )
          })}

          <div style={{ height: 1, background: 'var(--border)', margin: '5px 4px' }} />

          <button
            type="button"
            className="v-context-item"
            disabled={busyAction === `lock:${groupMenu.route.id}`}
            onClick={() => {
              const r = groupMenu.route
              setGroupMenu(null)
              void toggleLock(r)
            }}
          >
            {groupMenu.route.locked ? <Unlock size={13} /> : <Lock size={13} />}
            <span>{groupMenu.route.locked ? '解除出口锁定' : '锁定出口不回退直连'}</span>
          </button>
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const r = groupMenu.route
              setGroupMenu(null)
              locateCurrentNode(r)
            }}
          >
            <Crosshair size={13} />
            <span>定位当前使用节点</span>
          </button>
          <button
            type="button"
            className="v-context-item"
            disabled={groupMenu.route.nodes.length === 0 || batchProbing}
            onClick={() => {
              const r = groupMenu.route
              setGroupMenu(null)
              void probeBatchNodes(r.id, r.nodes.map((n) => n.name), `${r.name} `)
            }}
          >
            <Globe size={13} />
            <span>核验本组节点出口</span>
          </button>
          <button
            type="button"
            className="v-context-item"
            disabled={groupMenu.route.nodes.length === 0 || bwRunning}
            onClick={() => {
              const r = groupMenu.route
              setGroupMenu(null)
              void probeBandwidthGroup(r)
            }}
          >
            <Gauge size={13} />
            <span>测试本组下载带宽</span>
          </button>

          <div style={{ height: 1, background: 'var(--border)', margin: '5px 4px' }} />

          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const id = groupMenu.route.id
              setGroupMenu(null)
              openRouteDrawer(id)
            }}
          >
            <ExternalLink size={13} style={{ color: 'var(--text-muted)' }} />
            <span>编辑此组规则</span>
          </button>
        </div>
      ) : null}

      {/* Floating Hover Tooltip */}
      {hoverInfo && !ctxMenu && !moreOpen && !groupMenu ? (
        <NodeTooltip
          anchorRect={hoverInfo.rect}
          node={hoverInfo.node}
          exit={resolveEffectiveExit(hoverInfo.node, exitProbes)}
          probingExit={isNodeProbing(hoverInfo.node)}
        />
      ) : null}

      {/* Right-Click Context Menu for Node Cards */}
      {ctxMenu ? (
        <div
          ref={ctxMenuRef}
          className="v-context-menu"
          style={{ left: ctxPos.left, top: ctxPos.top, transformOrigin: ctxPos.origin }}
          onClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const { routeId, node } = ctxMenu
              setCtxMenu(null)
              void selectNode(routeId, node.name)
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
            disabled={bwRunning}
            onClick={() => {
              const target = ctxMenu.node
              setCtxMenu(null)
              void probeBandwidthNode(target.name)
            }}
          >
            <Gauge size={13} style={{ color: 'var(--text-muted)' }} />
            测试下载带宽
          </button>
          <button
            type="button"
            className="v-context-item"
            onClick={() => {
              const target = ctxMenu.node
              setCtxMenu(null)
              void copyText(target.name, '节点名称')
            }}
          >
            <Copy size={13} style={{ color: 'var(--text-muted)' }} />
            复制节点名称
          </button>
          {(() => {
            const exitIp = resolveEffectiveExit(ctxMenu.node, exitProbes).ip
            if (!exitIp) return null
            return (
              <button
                type="button"
                className="v-context-item"
                onClick={() => {
                  setCtxMenu(null)
                  void copyText(exitIp, '出口 IP')
                }}
              >
                <Copy size={13} style={{ color: 'var(--text-muted)' }} />
                复制出口 IP ({exitIp})
              </button>
            )
          })()}
        </div>
      ) : null}
    </div>
  )
}
