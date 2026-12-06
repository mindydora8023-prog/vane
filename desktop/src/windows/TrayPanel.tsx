/**
 * The tray popover: 360x500 logical box anchored above the tray icon.
 *
 * Mirrors the main window's polar-night / crisp paper-white aesthetic with:
 * takeover toggle + System Proxy <-> TUN quick switch + mode + live metrics +
 * route group pills + vector-flagged node selector.
 */

import { useEffect, useMemo, useState } from 'react'
import { invoke } from '@tauri-apps/api/core'
import {
  ArrowDown,
  ArrowUp,
  Check,
  ExternalLink,
  LogOut,
  RefreshCw,
  Search,
  ShieldAlert,
  ShieldCheck,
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
  formatBytes,
  formatRate,
  healthLabel,
} from '../components/primitives'

const MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
]

const METHODS: { value: TakeoverMethod; label: string }[] = [
  { value: 'system-proxy', label: '系统代理' },
  { value: 'tun', label: 'TUN' },
]

function callingShell(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

/** Leaf tick subscriber inside the tray popover. */
function TrayLiveMetrics() {
  const down = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.downBps ?? 0
  })
  const up = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.upBps ?? 0
  })
  const counters = useTickStore((state) => state.counters)

  return (
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: '1fr 1fr 1fr',
        borderBottom: '1px solid var(--border)',
        background: 'var(--surface)',
        flex: 'none',
      }}
    >
      {[
        { label: '下载', value: formatRate(down), icon: <ArrowDown size={10} style={{ color: 'var(--accent)' }} /> },
        { label: '上传', value: formatRate(up), icon: <ArrowUp size={10} style={{ color: 'var(--ok)' }} /> },
        { label: '今日已用', value: formatBytes(counters?.downToday ?? 0), icon: null },
      ].map((cell, index) => (
        <div
          key={cell.label}
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 2,
            padding: '7px 10px',
            borderRight: index < 2 ? '1px solid var(--border)' : undefined,
          }}
        >
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3, fontSize: 10, color: 'var(--text-faint)' }}>
            {cell.icon}
            {cell.label}
          </span>
          <span className="tnum" style={{ fontSize: 12, fontWeight: 600 }}>
            {cell.value}
          </span>
        </div>
      ))}
    </div>
  )
}

export function TrayPanel() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const connected = useSnapshotStore((state) => state.connected)
  const toast = useUIStore((state) => state.toast)
  const clearToast = useUIStore((state) => state.clearToast)
  const showToast = useUIStore((state) => state.showToast)

  const [busyKeys, setBusyKeys] = useState<ReadonlySet<string>>(() => new Set())
  const [selectedGroupId, setSelectedGroupId] = useState<string | null>(null)
  const [searchOpen, setSearchOpen] = useState(false)
  const [filter, setFilter] = useState('')
  const [testing, setTesting] = useState(false)

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      if (searchOpen) {
        setSearchOpen(false)
        setFilter('')
      } else if (callingShell()) {
        void invoke('hide_tray_window')
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [searchOpen])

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
      {/* Header: Health + Takeover Switch */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          alignItems: 'center',
          gap: 8,
          padding: '10px 12px',
          borderBottom: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <StatusDot health={connected ? health : 'degraded'} size={8} pulse={connected} />
        <div style={{ display: 'flex', flexDirection: 'column', minWidth: 0 }}>
          <span style={{ fontSize: 13, fontWeight: 650, lineHeight: 1.2, color: connected ? undefined : 'var(--warn)' }}>
            {connected ? healthLabel(health) : '核心连接中断'}
          </span>
          <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
            {!connected
              ? '正在重连…'
              : `:${takeover.mixedPort} · ${takeover.method === 'tun' ? 'TUN 虚拟网卡' : '系统代理'}`}
          </span>
        </div>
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
          onChange={(next) =>
            void act('takeover', () => api.setTakeover(next, takeover.method))
          }
        />
      </div>

      <TrayLiveMetrics />

      {/* Method + Mode Switchers */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          flexDirection: 'column',
          gap: 6,
          padding: '8px 10px',
          borderBottom: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1.35fr', gap: 6 }}>
          <SegmentedControl
            fullWidth
            small
            value={takeover.method}
            options={METHODS}
            disabled={busyKeys.has('method')}
            onChange={(next) =>
              void act('method', () => api.setTakeover(takeover.enabled, next))
            }
          />
          <SegmentedControl
            fullWidth
            small
            value={mode}
            options={MODES}
            disabled={[...busyKeys].some((k) => k.startsWith('mode:'))}
            onChange={(next) => void act(`mode:${next}`, () => api.setMode(next))}
          />
        </div>
      </div>

      {/* Route Group Switcher + Node List */}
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
                      {r.name}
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
                  padding: '7px 10px',
                  borderBottom: '1px solid var(--border)',
                }}
              >
                {[
                  { target: TargetAuto, name: '自动测速', icon: <Zap size={12} /> },
                  { target: TargetFallback, name: '故障转移', icon: <ShieldCheck size={12} /> },
                ].map((item) => {
                  const active = group.currentNode === item.target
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
                        padding: '5px 8px',
                        borderRadius: 7,
                        fontSize: 11.5,
                        fontWeight: active ? 600 : 500,
                        color: active ? 'var(--accent)' : 'var(--text-muted)',
                        border: `1px solid ${active ? 'color-mix(in srgb, var(--accent) 40%, transparent)' : 'var(--border)'}`,
                        cursor: 'pointer',
                      }}
                    >
                      {item.icon}
                      {item.name}
                    </button>
                  )
                })}
              </div>

              {filteredNodes.map((node) => {
                const active = group.currentNode === node.name || node.selected
                const code = resolveCountryCode(node)
                return (
                  <button
                    key={node.name}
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
                      padding: '7px 11px',
                      textAlign: 'left',
                      border: 'none',
                      borderBottom: '1px solid var(--border)',
                      boxShadow: active ? 'inset 3px 0 0 var(--ok)' : undefined,
                      background: active ? 'color-mix(in srgb, var(--ok) 9%, transparent)' : undefined,
                      cursor: 'pointer',
                      opacity: node.failed && !active ? 0.56 : 1,
                    }}
                  >
                    <span style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: 1 }}>
                      <RegionFlag code={code} size={18} />
                      <span
                        title={node.name}
                        style={{
                          fontSize: 12,
                          fontWeight: active ? 600 : 450,
                          color: active ? 'var(--text)' : node.failed ? 'var(--text-faint)' : 'var(--text)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {cleanNodeDisplayName(node.name)}
                      </span>
                      {active ? <Check size={12} strokeWidth={2.5} style={{ color: 'var(--ok)', flex: 'none' }} /> : null}
                    </span>
                    <DelayBadge delay={node.delay} failed={node.failed} refused={node.refused} httpStatus={node.httpStatus} />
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

      {/* Footer */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 6,
          padding: '8px 11px',
          borderTop: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <Button small onClick={openMain} disabled={!callingShell()} title={callingShell() ? undefined : '仅在桌面应用中可用'}>
          <ExternalLink size={12} />
          打开主窗口
        </Button>
        <Button small variant="ghost" onClick={quit} disabled={!callingShell()} title={callingShell() ? undefined : '仅在桌面应用中可用'}>
          <LogOut size={12} />
          退出
        </Button>
      </div>
      <ToastBanner compact toast={toast} onClear={clearToast} />
    </div>
  )
}
