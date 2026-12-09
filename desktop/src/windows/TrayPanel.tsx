/**
 * Slim 1-second tray popover: 360x500 logical box anchored above the tray icon.
 *
 * Three focused zones:
 *  1. Header: status dot + status + clickable method tag (TUN / 系统代理) + emerald switch,
 *     with Rule / Global / Direct segmented control directly beneath.
 *  2. Body: route group pill strip + quick test/search + compact Auto/Fallback + single-row nodes.
 *  3. Footer: compact live down/up rate on left, "主窗口" & "退出" ghost actions on right.
 */

import { useEffect, useMemo, useRef, useState } from 'react'
import { invoke } from '@tauri-apps/api/core'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Check,
  Eraser,
  ExternalLink,
  LogOut,
  RefreshCw,
  Search,
  ShieldAlert,
  ShieldCheck,
  Terminal,
  Zap,
} from 'lucide-react'
import { TargetAuto, TargetFallback, type ProxyMode, type RouteView, type TakeoverMethod } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import { RegionFlag, cleanNodeDisplayName, resolveCountryCode } from '../components/RegionFlag'
import {
  Button,
  DelayBadge,
  Pill,
  SearchInput,
  SegmentedControl,
  StatusDot,
  Switch,
  ToastBanner,
  formatRate,
} from '../components/primitives'

const MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
]

function callingShell(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

/** Leaf tick subscriber inside the tray popover footer. */
function TrayLiveRate() {
  const down = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.downBps ?? 0
  })
  const up = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.upBps ?? 0
  })

  return (
    <div
      className="tnum"
      style={{
        display: 'flex',
        alignItems: 'center',
        gap: 10,
        fontSize: 11,
        color: 'var(--text-muted)',
        minWidth: 0,
      }}
    >
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3, whiteSpace: 'nowrap' }}>
        <ArrowDown size={11} style={{ color: 'var(--ok)', flex: 'none' }} />
        <span className="v-text-cap">{formatRate(down)}</span>
      </span>
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3, whiteSpace: 'nowrap' }}>
        <ArrowUp size={11} style={{ color: 'var(--info)', flex: 'none' }} />
        <span className="v-text-cap">{formatRate(up)}</span>
      </span>
    </div>
  )
}

export function TrayPanel() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const connected = useSnapshotStore((state) => state.connected)
  const exitProbes = useUIStore((state) => state.exitProbes)
  const toast = useUIStore((state) => state.toast)
  const clearToast = useUIStore((state) => state.clearToast)
  const showToast = useUIStore((state) => state.showToast)

  const [busyKeys, setBusyKeys] = useState<ReadonlySet<string>>(() => new Set())
  const [selectedGroupId, setSelectedGroupId] = useState<string | null>(null)
  const [searchOpen, setSearchOpen] = useState(false)
  const [filter, setFilter] = useState('')
  const [testing, setTesting] = useState(false)
  const [focusIdx, setFocusIdx] = useState(-1)
  const activeNodeRef = useRef<HTMLButtonElement | null>(null)
  const visible = useUIStore((state) => state.visible)

  const proxyRoutes = useMemo<RouteView[]>(
    () => (snapshot?.routes ?? []).filter((route) => route.action === 'proxy'),
    [snapshot?.routes],
  )

  const group = useMemo<RouteView | null>(() => {
    if (proxyRoutes.length === 0) return null
    if (selectedGroupId) {
      const hit = proxyRoutes.find((route) => route.id === selectedGroupId)
      if (hit) return hit
    }
    return proxyRoutes.find((route) => route.id === 'default') ?? proxyRoutes[0] ?? null
  }, [proxyRoutes, selectedGroupId])

  const filteredNodes = useMemo(() => {
    if (!group) return []
    const needle = filter.trim().toLowerCase()
    if (!needle) return group.nodes
    return group.nodes.filter((n) => n.name.toLowerCase().includes(needle))
  }, [group, filter])

  // Auto-scroll active node into view whenever tray opens or group changes.
  useEffect(() => {
    if (!visible) return
    setFocusIdx(-1)
    const timer = window.setTimeout(() => {
      activeNodeRef.current?.scrollIntoView({ block: 'nearest' })
    }, 30)
    return () => window.clearTimeout(timer)
  }, [visible, group?.id])

  // Keyboard navigation inside the tray popover: Esc, ArrowUp/ArrowDown, Enter.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        if (searchOpen) {
          setSearchOpen(false)
          setFilter('')
        } else if (callingShell()) {
          void invoke('hide_tray_window')
        }
        return
      }
      if (!group || filteredNodes.length === 0) return
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        setFocusIdx((prev) => (prev + 1) % filteredNodes.length)
      } else if (event.key === 'ArrowUp') {
        event.preventDefault()
        setFocusIdx((prev) => (prev <= 0 ? filteredNodes.length - 1 : prev - 1))
      } else if (event.key === 'Enter' && focusIdx >= 0 && focusIdx < filteredNodes.length) {
        const picked = filteredNodes[focusIdx]
        if (picked) {
          event.preventDefault()
          void act(picked.name, () => api.selectNode(group.id, picked.name))
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [searchOpen, group, filteredNodes, focusIdx])

  const act = async (key: string, action: () => Promise<unknown>, ok?: string) => {
    if (busyKeys.has(key)) return
    setBusyKeys((prev) => new Set(prev).add(key))
    try {
      await action()
      if (ok) showToast('ok', ok)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '操作失败')
    } finally {
      setBusyKeys((prev) => {
        const next = new Set(prev)
        next.delete(key)
        return next
      })
    }
  }

  const probeCurrentGroup = async () => {
    if (!group || testing) return
    setTesting(true)
    try {
      await api.probeSpeed(group.id)
      showToast('ok', `${group.name} 测速完成`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '测速失败')
    } finally {
      setTesting(false)
    }
  }

  const openMain = () => {
    if (!callingShell()) return
    void invoke('show_main_window')
    void invoke('hide_tray_window')
  }

  const quit = () => {
    if (!callingShell()) return
    void invoke('quit_app')
  }

  if (!snapshot) {
    return (
      <div
        style={{
          height: '100vh',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          justifyContent: 'center',
          gap: 6,
          background: 'var(--bg)',
          border: '1px solid var(--border-strong)',
        }}
      >
        <span style={{ fontSize: 13.5, fontWeight: 650, color: 'var(--text)' }}>Vane</span>
        <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>正在读取状态…</span>
      </div>
    )
  }

  const { takeover, mode, health } = snapshot
  const nextMethod: TakeoverMethod = takeover.method === 'tun' ? 'system-proxy' : 'tun'
  const statusLabel = !connected
    ? '核心中断'
    : !takeover.enabled
      ? '未接管'
      : health === 'error'
        ? '运行异常'
        : health === 'degraded'
          ? '状态降级'
          : '已接管'

  return (
    <div
      onContextMenu={(event) => {
        const target = event.target as HTMLElement | null
        const allowNative =
          target !== null && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')
        if (!allowNative) event.preventDefault()
      }}
      style={{
        height: '100vh',
        display: 'flex',
        flexDirection: 'column',
        background: 'var(--bg)',
        border: '1px solid var(--border-strong)',
        overflow: 'hidden',
      }}
    >
      {/* Zone 1: Clean Header (Status + Method Pill + Switch) + Mode Control */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          flexDirection: 'column',
          gap: 9,
          padding: '10px 12px',
          borderBottom: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <StatusDot health={connected ? health : 'degraded'} size={8} pulse={connected && takeover.enabled} />
          <span
            className="v-text-cap"
            style={{
              fontSize: 12.5,
              fontWeight: 650,
              color: connected ? 'var(--text)' : 'var(--warn)',
            }}
          >
            {statusLabel}
          </span>
          <button
            type="button"
            disabled={busyKeys.has('method')}
            onClick={() =>
              void act(
                'method',
                () => api.setTakeover(takeover.enabled, nextMethod),
                nextMethod === 'tun' ? '已切换为 TUN' : '已切换为系统代理',
              )
            }
            title={`点击切换为${nextMethod === 'tun' ? ' TUN 虚拟网卡' : '系统代理'}`}
            className="v-btn v-btn-sm v-btn-default"
            style={{ height: 24, padding: '0 8px', fontSize: 11, borderRadius: 6 }}
          >
            <span className="v-text-cap">{takeover.method === 'tun' ? 'TUN' : '系统代理'}</span>
          </button>
          {takeover.noSystemProxy ? (
            <Pill colour="var(--warn)" icon={<ShieldAlert size={10} />} title="安全调试：不改本机系统代理">
              调试
            </Pill>
          ) : null}
          <span style={{ flex: '1 1 auto' }} />
          <Switch
            tone="ok"
            checked={takeover.enabled}
            disabled={busyKeys.has('takeover')}
            ariaLabel="切换流量接管"
            onChange={(next) => void act('takeover', () => api.setTakeover(next, takeover.method))}
          />
        </div>

        <SegmentedControl
          fullWidth
          small
          value={mode}
          options={MODES}
          disabled={[...busyKeys].some((k) => k.startsWith('mode:'))}
          onChange={(next) => void act(`mode:${next}`, () => api.setMode(next))}
        />
      </div>

      {/* Inline Alert Banner when degraded / error / MCP waiting */}
      {snapshot.alerts.length > 0 || snapshot.mcpApprovals.length > 0 ? (
        <div
          style={{
            flex: 'none',
            display: 'flex',
            alignItems: 'center',
            gap: 6,
            padding: '6px 12px',
            borderBottom: '1px solid var(--border)',
            background:
              snapshot.alerts[0]?.severity === 'critical'
                ? 'var(--danger-soft)'
                : snapshot.mcpApprovals.length > 0 && snapshot.alerts.length === 0
                  ? 'var(--accent-soft)'
                  : 'var(--warn-soft)',
            fontSize: 11.5,
          }}
        >
          <AlertTriangle
            size={12}
            style={{
              flex: 'none',
              color:
                snapshot.alerts[0]?.severity === 'critical'
                  ? 'var(--danger)'
                  : snapshot.mcpApprovals.length > 0 && snapshot.alerts.length === 0
                    ? 'var(--accent)'
                    : 'var(--warn)',
            }}
          />
          <span
            className="v-text-cap-ellipsis"
            style={{ flex: 1, minWidth: 0, color: 'var(--text)' }}
            title={snapshot.alerts[0]?.message || `${snapshot.mcpApprovals.length} 条 MCP 请求等待审批`}
          >
            {snapshot.alerts[0]?.message || `${snapshot.mcpApprovals.length} 条 MCP 请求等待审批`}
          </span>
          {snapshot.alerts[0]?.action === 'repair_sysproxy' || snapshot.alerts[0]?.action === 'restart_engine' ? (
            <Button
              small
              variant={snapshot.alerts[0]?.severity === 'critical' ? 'danger' : 'default'}
              loading={busyKeys.has('repair')}
              onClick={() => void act('repair', () => api.repair(), '已执行修复')}
            >
              修复
            </Button>
          ) : (
            <Button small variant="default" onClick={openMain}>
              查看
            </Button>
          )}
        </div>
      ) : null}

      {/* Zone 2: Route Group Strip + Ultra-Minimal Node List */}
      <div style={{ flex: '1 1 auto', minHeight: 0, display: 'flex', flexDirection: 'column' }}>
        {group ? (
          <>
            <div
              style={{
                flex: 'none',
                display: 'flex',
                alignItems: 'center',
                gap: 6,
                padding: '7px 10px',
                borderBottom: '1px solid var(--border)',
                background: 'var(--sidebar-bg)',
              }}
            >
              <div
                style={{
                  flex: 1,
                  display: 'flex',
                  alignItems: 'center',
                  gap: 5,
                  overflowX: 'auto',
                  scrollbarWidth: 'none',
                }}
              >
                {proxyRoutes.map((r) => {
                  const active = r.id === group.id
                  return (
                    <button
                      key={r.id}
                      type="button"
                      onClick={() => {
                        setSelectedGroupId(r.id)
                        setFilter('')
                      }}
                      className={`v-route-pill ${active ? 'v-route-pill-active' : ''}`}
                      style={{ height: 24, padding: '0 9px', fontSize: 11 }}
                    >
                      <span className="v-text-cap">{r.name}</span>
                    </button>
                  )
                })}
              </div>
              <button
                type="button"
                title="测速当前路由组"
                disabled={testing}
                onClick={() => void probeCurrentGroup()}
                className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
              >
                <RefreshCw size={12} className={testing ? 'v-spin' : undefined} />
              </button>
              <button
                type="button"
                title="筛选节点"
                onClick={() => {
                  setSearchOpen((v) => !v)
                  if (searchOpen) setFilter('')
                }}
                className={`v-btn v-btn-sm v-btn-icon ${searchOpen ? 'v-btn-primary' : 'v-btn-ghost'}`}
              >
                <Search size={12} />
              </button>
            </div>

            {searchOpen ? (
              <div style={{ padding: '6px 10px', borderBottom: '1px solid var(--border)', flex: 'none' }}>
                <SearchInput
                  compact
                  autoFocus
                  shortcutTarget={false}
                  value={filter}
                  onChange={setFilter}
                  placeholder="搜索当前组节点…"
                />
              </div>
            ) : null}

            <div style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto' }}>
              {/* Quick Auto / Fallback Strip */}
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: '1fr 1fr',
                  gap: 6,
                  padding: '6px 10px',
                  borderBottom: '1px solid var(--border)',
                }}
              >
                {[
                  { target: TargetAuto, name: '自动测速', icon: <Zap size={12} /> },
                  { target: TargetFallback, name: '故障转移', icon: <ShieldCheck size={12} /> },
                ].map((item) => {
                  const active = group.policy === item.target
                  return (
                    <button
                      key={item.target}
                      type="button"
                      disabled={busyKeys.has(item.target)}
                      onClick={() => void act(item.target, () => api.selectNode(group.id, item.target))}
                      className={`v-row ${active ? 'v-row-active' : 'v-hover-surface'}`}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        gap: 5,
                        height: 28,
                        padding: '0 8px',
                        borderRadius: 7,
                        fontSize: 11.5,
                        fontWeight: active ? 600 : 500,
                        color: active ? 'var(--accent)' : 'var(--text-muted)',
                        border: `1px solid ${active ? 'color-mix(in srgb, var(--accent) 36%, transparent)' : 'var(--border)'}`,
                        cursor: 'pointer',
                      }}
                    >
                      {item.icon}
                      <span className="v-text-cap">{item.name}</span>
                    </button>
                  )
                })}
              </div>

              {filteredNodes.map((node, idx) => {
                const active = group.currentNode === node.name || node.selected
                const kbFocused = idx === focusIdx
                const cached = exitProbes[node.name]
                const country = (cached?.country ?? node.exitCountry ?? '').toUpperCase()
                const verified = cached?.source === 'probe' || node.exitSource === 'probe'
                const guess = resolveCountryCode({ name: node.name })
                const code = resolveCountryCode({ name: node.name, exitCountry: country })
                const isCn = verified && country === 'CN'
                const isSpoof = Boolean(verified && guess && country && guess !== country)

                return (
                  <button
                    key={node.name}
                    ref={active ? activeNodeRef : undefined}
                    type="button"
                    disabled={busyKeys.has(node.name)}
                    onClick={() => void act(node.name, () => api.selectNode(group.id, node.name))}
                    className={`v-row ${active ? 'v-row-active' : 'v-hover-transparent'}`}
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: 8,
                      width: '100%',
                      padding: '8px 12px',
                      textAlign: 'left',
                      border: 'none',
                      borderBottom: '1px solid var(--border)',
                      boxShadow: active ? 'inset 2px 0 0 var(--ok)' : undefined,
                      background: active
                        ? 'color-mix(in srgb, var(--ok) 8%, transparent)'
                        : kbFocused
                          ? 'var(--surface-hover)'
                          : undefined,
                      cursor: 'pointer',
                      opacity: node.failed && !active ? 0.54 : 1,
                    }}
                  >
                    <span style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: 1 }}>
                      <RegionFlag code={code} size={17} />
                      <span
                        title={node.name}
                        className="v-text-cap-ellipsis"
                        style={{
                          fontSize: 12,
                          fontWeight: active ? 600 : 450,
                          lineHeight: 1.2,
                          color: active ? 'var(--text)' : node.failed ? 'var(--text-faint)' : 'var(--text)',
                        }}
                      >
                        {cleanNodeDisplayName(node.name)}
                      </span>
                      {active ? <Check size={12} strokeWidth={2.5} style={{ color: 'var(--ok)', flex: 'none' }} /> : null}
                    </span>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flex: 'none' }}>
                      {isCn || isSpoof ? (
                        <span
                          title={isCn ? '实测出口位于中国大陆 (CN)' : `节点名称标称 ${guess}，实测 ${country}`}
                          style={{
                            width: 6,
                            height: 6,
                            borderRadius: '50%',
                            background: isCn ? 'var(--danger)' : 'var(--warn)',
                          }}
                        />
                      ) : null}
                      <DelayBadge delay={node.delay} failed={node.failed} refused={node.refused} httpStatus={node.httpStatus} />
                    </span>
                  </button>
                )
              })}

              {filteredNodes.length === 0 ? (
                <p style={{ margin: 0, padding: '18px 10px', textAlign: 'center', fontSize: 11.5, color: 'var(--text-faint)' }}>
                  {group.nodes.length === 0 ? '这个路由组还没有节点。' : '没有匹配的节点。'}
                </p>
              ) : null}
            </div>
          </>
        ) : (
          <p style={{ margin: 0, padding: '20px 10px', textAlign: 'center', fontSize: 11.5, color: 'var(--text-faint)' }}>
            还没有可用的代理路由组。
          </p>
        )}
      </div>

      {/* Zone 3: Minimal Footer (Live Speed + Main Window / Quit) */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
          padding: '8px 11px',
          borderTop: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <TrayLiveRate />
        <div style={{ display: 'flex', alignItems: 'center', gap: 2, flex: 'none' }}>
          <Button
            small
            iconOnly
            variant="ghost"
            title="复制终端代理命令 (PowerShell)"
            onClick={() => {
              const p = takeover.mixedPort
              const cmd = `$env:HTTP_PROXY="http://127.0.0.1:${p}"; $env:HTTPS_PROXY="http://127.0.0.1:${p}"; $env:ALL_PROXY="socks5h://127.0.0.1:${p}"`
              void navigator.clipboard.writeText(cmd).then(
                () => showToast('ok', '已复制终端代理命令'),
                () => showToast('error', '复制失败'),
              )
            }}
          >
            <Terminal size={12} />
          </Button>
          <Button
            small
            iconOnly
            variant="ghost"
            title="清理 DNS 与 Fake-IP 缓存"
            disabled={busyKeys.has('flush')}
            onClick={() => void act('flush', () => api.flushCache(), '已清理 DNS / Fake-IP 缓存')}
          >
            <Eraser size={12} />
          </Button>
          <Button small variant="ghost" onClick={openMain} disabled={!callingShell()} title={callingShell() ? undefined : '仅在桌面应用中可用'}>
            <ExternalLink size={12} />
            主窗口
          </Button>
          <Button small variant="ghost" onClick={quit} disabled={!callingShell()} title={callingShell() ? undefined : '仅在桌面应用中可用'}>
            <LogOut size={12} />
            退出
          </Button>
        </div>
      </div>
      <ToastBanner compact toast={toast} onClear={clearToast} />
    </div>
  )
}
