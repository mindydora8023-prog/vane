/**
 * Main desktop window: frameless integrated shell with a 208px navigation rail,
 * unified global control dock, 38px draggable titlebar, and crisp page workspace.
 *
 * Tick subscriptions are strictly isolated inside `NavActivityBadge` and
 * `SidebarLiveRate` so 1Hz telemetry never repaints the sidebar frame or inactive pages.
 */

import { useEffect, useRef, useState, type ReactNode } from 'react'
import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import {
  Activity,
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Layers,
  LayoutDashboard,
  Minus,
  Monitor,
  Moon,
  Power,
  Search,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Square,
  Sun,
  Terminal,
  Waypoints,
  X,
} from 'lucide-react'
import { api } from '../api/client'
import type { ProxyMode, TakeoverMethod } from '../api/types'
import { useSnapshotStore, useTickStore, useUIStore, type Tab } from '../store/stores'
import { AlertBar } from '../components/AlertBar'
import { ApprovalBar } from '../components/ApprovalBar'
import { CommandPalette } from '../components/CommandPalette'
import {
  Button,
  Pill,
  SegmentedControl,
  StatusDot,
  ToastBanner,
  VaneLogo,
  formatRate,
  hasOpenModal,
  healthLabel,
} from '../components/primitives'
import { OverviewPage } from '../pages/OverviewPage'
import { ActivityPage } from '../pages/ActivityPage'
import { ProvidersPage } from '../pages/ProvidersPage'
import { RoutesPage } from '../pages/RoutesPage'
import { SettingsPage } from '../pages/SettingsPage'

const TABS: { value: Tab; label: string; title: string; icon: ReactNode }[] = [
  { value: 'overview', label: '总览', title: '概览与节点选择', icon: <LayoutDashboard size={15} /> },
  { value: 'routes', label: '路由规则', title: '分流规则与节点池配置', icon: <Waypoints size={15} /> },
  { value: 'providers', label: '订阅源', title: '订阅链接与节点来源管理', icon: <Layers size={15} /> },
  { value: 'activity', label: '活动', title: '实时连接与内核日志', icon: <Activity size={15} /> },
  { value: 'settings', label: '设置', title: '代理、网络服务、同步与权限', icon: <Settings size={15} /> },
]

const MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
]

const METHODS: { value: TakeoverMethod; label: string; title?: string }[] = [
  { value: 'system-proxy', label: '系统代理', title: '仅修改系统 HTTP/SOCKS 代理' },
  { value: 'tun', label: 'TUN', title: '虚拟网卡全局接管（需后台服务就绪）' },
]

function inTauri(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

/** Leaf tick subscriber for the Activity nav badge. */
function NavActivityBadge() {
  const count = useTickStore((state) => state.counters?.activeConns ?? 0)
  if (count <= 0) return null
  return (
    <span
      className="tnum"
      title={`${count} 条活动连接`}
      style={{
        fontSize: 10.5,
        padding: '1px 6px',
        borderRadius: 999,
        background: 'var(--surface)',
        border: '1px solid var(--border)',
        color: 'var(--text-muted)',
      }}
    >
      {count > 999 ? '999+' : count}
    </span>
  )
}

/** Leaf subscriber for the Settings attention dot (MCP approvals or sync conflict). */
function NavSettingsDot() {
  const needsAttention = useSnapshotStore((state) => {
    const snap = state.snapshot
    if (!snap) return false
    return (snap.mcpApprovals?.length ?? 0) > 0 || Boolean(snap.sync.conflict)
  })
  if (!needsAttention) return null
  return (
    <span
      aria-label="有待处理项"
      style={{
        width: 7,
        height: 7,
        borderRadius: '50%',
        background: 'var(--warn)',
        boxShadow: '0 0 0 2px var(--warn-soft)',
      }}
    />
  )
}

/** Leaf tick subscriber for live up/down speed inside the sidebar dock. */
function SidebarLiveRate() {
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
        gap: 7,
        fontSize: 10.5,
        color: 'var(--text-muted)',
        minWidth: 0,
        whiteSpace: 'nowrap',
        overflow: 'hidden',
      }}
    >
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 2.5, overflow: 'hidden', textOverflow: 'ellipsis' }}>
        <ArrowDown size={10} style={{ color: 'var(--accent)', flex: 'none' }} />
        {formatRate(down)}
      </span>
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 2.5, overflow: 'hidden', textOverflow: 'ellipsis' }}>
        <ArrowUp size={10} style={{ color: 'var(--ok)', flex: 'none' }} />
        {formatRate(up)}
      </span>
    </div>
  )
}

/** Unified global control dock at the bottom of the sidebar (the only place for master switches). */
function SidebarLiveDock() {
  const takeover = useSnapshotStore((state) => state.snapshot?.takeover)
  const serviceReady = useSnapshotStore((state) => state.snapshot?.service?.pipeReady ?? false)
  const mode = useSnapshotStore((state) => state.snapshot?.mode ?? 'rule')
  const health = useSnapshotStore((state) => state.snapshot?.health ?? 'untaken')
  const connected = useSnapshotStore((state) => state.connected)

  const themePreference = useUIStore((state) => state.themePreference)
  const setThemePreference = useUIStore((state) => state.setThemePreference)
  const showToast = useUIStore((state) => state.showToast)

  const [busy, setBusy] = useState<string | null>(null)
  const [proxyMenuOpen, setProxyMenuOpen] = useState(false)
  const proxyMenuRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!proxyMenuOpen) return
    const onDown = (event: MouseEvent) => {
      if (proxyMenuRef.current && !proxyMenuRef.current.contains(event.target as Node)) {
        setProxyMenuOpen(false)
      }
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !useUIStore.getState().commandOpen && !hasOpenModal()) {
        event.stopPropagation()
        setProxyMenuOpen(false)
      }
    }
    window.addEventListener('mousedown', onDown)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('mousedown', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [proxyMenuOpen])

  const copyTerminalProxy = async (shell: 'ps' | 'bash' | 'cmd') => {
    if (!takeover) return
    const p = takeover.mixedPort
    const cmd =
      shell === 'ps'
        ? `$env:HTTP_PROXY="http://127.0.0.1:${p}"; $env:HTTPS_PROXY="http://127.0.0.1:${p}"; $env:ALL_PROXY="socks5://127.0.0.1:${p}"`
        : shell === 'bash'
          ? `export http_proxy=http://127.0.0.1:${p} https_proxy=http://127.0.0.1:${p} all_proxy=socks5://127.0.0.1:${p}`
          : `set http_proxy=http://127.0.0.1:${p} && set https_proxy=http://127.0.0.1:${p}`
    setProxyMenuOpen(false)
    try {
      await navigator.clipboard.writeText(cmd)
      showToast('ok', `已复制 ${shell === 'ps' ? 'PowerShell' : shell === 'bash' ? 'Bash' : 'CMD'} 代理命令 (:${p})`)
    } catch {
      showToast('error', '复制失败')
    }
  }

  const toggleTakeover = async () => {
    if (!takeover || busy) return
    setBusy('takeover')
    try {
      await api.setTakeover(!takeover.enabled, takeover.method)
      showToast('ok', takeover.enabled ? '已停止流量接管' : '已开启流量接管')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换接管失败')
    } finally {
      setBusy(null)
    }
  }

  const switchMethod = async (next: TakeoverMethod) => {
    if (!takeover || next === takeover.method || busy) return
    setBusy('method')
    try {
      await api.setTakeover(takeover.enabled, next)
      showToast('ok', next === 'tun' ? '已切换为 TUN 虚拟网卡' : '已切换为系统代理')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换接管方式失败')
    } finally {
      setBusy(null)
    }
  }

  const switchMode = async (next: ProxyMode) => {
    if (next === mode || busy) return
    setBusy('mode')
    try {
      await api.setMode(next)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换模式失败')
    } finally {
      setBusy(null)
    }
  }

  const cycleTheme = async () => {
    const order: ('system' | 'dark' | 'light')[] = ['system', 'dark', 'light']
    const next = order[(order.indexOf(themePreference) + 1) % order.length]!
    setThemePreference(next)
    try {
      await api.patchLocal({ themeOverride: next === 'system' ? '' : next })
    } catch {
      // Visual change already applied locally.
    }
  }

  const enabled = takeover?.enabled ?? false
  const themeLabel =
    themePreference === 'dark' ? '深色主题' : themePreference === 'light' ? '浅色主题' : '跟随系统'

  const methodOptions = METHODS.map((item) =>
    item.value === 'tun' && !serviceReady
      ? { ...item, title: 'TUN 服务尚未运行，可在「设置 → 网络与系统服务」中安装/启动' }
      : item,
  )

  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 9,
        padding: '11px 10px',
        borderTop: '1px solid var(--border)',
        background: 'color-mix(in srgb, var(--bg) 35%, var(--sidebar-bg))',
      }}
    >
      {/* Master Takeover Button */}
      <button
        type="button"
        disabled={!takeover || busy === 'takeover'}
        onClick={() => void toggleTakeover()}
        className={`v-row ${enabled ? '' : 'v-hover-surface'}`}
        style={{
          display: 'flex',
          alignItems: 'center',
          gap: 10,
          width: '100%',
          padding: '9px 10px',
          borderRadius: 10,
          cursor: busy === 'takeover' ? 'wait' : 'pointer',
          textAlign: 'left',
          background: enabled ? 'var(--dock-active-bg)' : undefined,
          border: `1px solid ${enabled ? 'color-mix(in srgb, var(--ok) 36%, transparent)' : 'var(--border)'}`,
          boxShadow: 'var(--highlight-top)',
        }}
      >
        <div
          style={{
            width: 30,
            height: 30,
            borderRadius: 8,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            flex: 'none',
            background: enabled ? 'var(--ok)' : 'var(--surface-raised)',
            color: enabled ? '#ffffff' : 'var(--text-muted)',
            boxShadow: enabled ? '0 0 0 3px var(--ok-soft)' : undefined,
            transition: 'all 150ms ease',
          }}
        >
          <Power size={15} />
        </div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0, flex: 1 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <StatusDot health={connected ? health : 'degraded'} size={6} pulse={connected} />
            <span style={{ fontSize: 12.5, fontWeight: 650, color: connected ? 'var(--text)' : 'var(--warn)' }}>
              {connected ? healthLabel(health) : '核心连接中断'}
            </span>
          </div>
          <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
            {!connected
              ? '正在重连…'
              : takeover
                ? `:${takeover.mixedPort} · ${takeover.engineRunning ? '内核就绪' : '核心未起'}`
                : '读取中…'}
          </span>
        </div>
      </button>

      {/* Terminal Proxy One-Click Copy Strip */}
      {takeover ? (
        <div ref={proxyMenuRef} style={{ position: 'relative', display: 'flex', alignItems: 'center', gap: 4 }}>
          <button
            type="button"
            onClick={() => void copyTerminalProxy('ps')}
            title={`点击复制 PowerShell 终端代理命令 (127.0.0.1:${takeover.mixedPort})`}
            className="v-btn v-btn-default v-btn-sm"
            style={{ flex: 1, justifyContent: 'space-between', height: 26, fontSize: 11, padding: '0 8px' }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, color: 'var(--text-muted)' }}>
              <Terminal size={11} />
              复制终端代理
            </span>
            <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              :{takeover.mixedPort}
            </span>
          </button>
          <button
            type="button"
            onClick={() => setProxyMenuOpen((v) => !v)}
            title="选择终端格式 (PowerShell / Bash / CMD)"
            className="v-btn v-btn-default v-btn-sm"
            style={{ height: 26, padding: '0 6px', fontSize: 10.5, color: 'var(--text-muted)' }}
          >
            ▾
          </button>
          {proxyMenuOpen ? (
            <div
              className="v-context-menu"
              style={{ position: 'absolute', left: 0, right: 0, bottom: 30, minWidth: 0 }}
            >
              <button type="button" className="v-context-item" onClick={() => void copyTerminalProxy('ps')}>
                PowerShell ($env:HTTP_PROXY)
              </button>
              <button type="button" className="v-context-item" onClick={() => void copyTerminalProxy('bash')}>
                Bash / Zsh (export http_proxy)
              </button>
              <button type="button" className="v-context-item" onClick={() => void copyTerminalProxy('cmd')}>
                Windows CMD (set http_proxy)
              </button>
            </div>
          ) : null}
        </div>
      ) : null}

      {/* One-click System Proxy <-> TUN switcher */}
      <SegmentedControl
        fullWidth
        small
        value={takeover?.method ?? 'system-proxy'}
        options={methodOptions}
        disabled={!takeover || busy !== null}
        onChange={(next) => void switchMethod(next)}
      />

      {/* Proxy Mode switcher */}
      <SegmentedControl
        fullWidth
        small
        value={mode}
        options={MODES}
        disabled={busy !== null}
        onChange={(next) => void switchMode(next)}
      />

      {/* Live speed + theme cycler */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 6,
          paddingTop: 2,
        }}
      >
        <SidebarLiveRate />
        <button
          type="button"
          onClick={() => void cycleTheme()}
          title={`外观：${themeLabel}（点击切换）`}
          className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
          aria-label={`外观：${themeLabel}`}
        >
          {themePreference === 'dark' ? (
            <Moon size={13} />
          ) : themePreference === 'light' ? (
            <Sun size={13} />
          ) : (
            <Monitor size={13} />
          )}
        </button>
      </div>
    </div>
  )
}

/** Frameless integrated titlebar at top of the main workspace. */
function WindowTitlebar({ tab }: { tab: Tab }) {
  const entries = useSnapshotStore((state) => state.snapshot?.entries ?? [])
  const takeover = useSnapshotStore((state) => state.snapshot?.takeover)
  const health = useSnapshotStore((state) => state.snapshot?.health ?? 'untaken')
  const setCommandOpen = useUIStore((state) => state.setCommandOpen)
  const showToast = useUIStore((state) => state.showToast)
  const [maximized, setMaximized] = useState(false)
  const [repairing, setRepairing] = useState(false)

  useEffect(() => {
    if (!inTauri()) return
    void invoke<boolean>('window_is_maximized')
      .then(setMaximized)
      .catch(() => {})
    let disposed = false
    let unlistenMax: (() => void) | undefined
    void listen<boolean>('vane://window-maximized', (event) => {
      setMaximized(Boolean(event.payload))
    }).then((fn) => {
      if (disposed) fn()
      else unlistenMax = fn
    })
    return () => {
      disposed = true
      unlistenMax?.()
    }
  }, [])

  const toggleMaximize = async () => {
    if (!inTauri()) return
    try {
      const next = await invoke<boolean>('window_toggle_maximize')
      setMaximized(next)
    } catch {
      // Ignore outside desktop shell.
    }
  }

  const minimize = () => {
    if (!inTauri()) return
    void invoke('window_minimize')
  }

  const hideToTray = () => {
    if (!inTauri()) return
    void invoke('window_hide_main')
  }

  const repairProxy = async () => {
    setRepairing(true)
    try {
      await api.repair()
      showToast('ok', '已重新接管系统代理')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修复失败')
    } finally {
      setRepairing(false)
    }
  }

  const meta = TABS.find((t) => t.value === tab)
  const hasTampered = entries.some((entry) => entry.status === 'tampered')
  const ambientBg =
    health === 'error'
      ? 'linear-gradient(90deg, transparent 0%, color-mix(in srgb, var(--danger) 55%, transparent) 50%, transparent 100%)'
      : health === 'degraded'
        ? 'linear-gradient(90deg, transparent 0%, color-mix(in srgb, var(--warn) 55%, transparent) 50%, transparent 100%)'
        : takeover?.enabled && takeover.method === 'tun'
          ? 'linear-gradient(90deg, transparent 0%, color-mix(in srgb, var(--ok) 60%, transparent) 50%, transparent 100%)'
          : takeover?.enabled
            ? 'linear-gradient(90deg, transparent 0%, color-mix(in srgb, var(--accent) 55%, transparent) 50%, transparent 100%)'
            : 'transparent'

  return (
    <div style={{ flex: 'none', display: 'flex', flexDirection: 'column' }}>
      <div className="v-ambient-bar" style={{ background: ambientBg }} />
      <header
        data-tauri-drag-region
        onDoubleClick={(event) => {
          const target = event.target as HTMLElement
          if (target.closest('button')) return
          void toggleMaximize()
        }}
        style={{
          height: 42,
          flex: 'none',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 12,
          padding: '0 8px 0 22px',
          borderBottom: '1px solid var(--border)',
          background: 'var(--bg)',
        }}
      >
        <div
          data-tauri-drag-region
          style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, overflow: 'hidden' }}
        >
          <span data-tauri-drag-region style={{ fontSize: 13, fontWeight: 600, color: 'var(--text)', flex: 'none' }}>
            {meta?.label}
          </span>
          <span
            data-tauri-drag-region
            style={{
              fontSize: 11.5,
              color: 'var(--text-faint)',
              whiteSpace: 'nowrap',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
            }}
          >
            {meta?.title}
          </span>

          {tab === 'overview' && entries.length > 0 ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginLeft: 4, flex: 'none' }}>
              {entries.map((entry) => {
                const ok = entry.status === 'active'
                const tampered = entry.status === 'tampered'
                const err = entry.status === 'error'
                return (
                  <Pill
                    key={entry.kind}
                    colour={ok ? 'var(--ok)' : tampered ? 'var(--warn)' : err ? 'var(--danger)' : undefined}
                    icon={ok ? <ShieldCheck size={11} /> : tampered || err ? <AlertTriangle size={11} /> : undefined}
                    title={entry.detail}
                  >
                    {entry.label}
                  </Pill>
                )
              })}
              {hasTampered ? (
                <Button small variant="danger" loading={repairing} onClick={() => void repairProxy()}>
                  立即修复
                </Button>
              ) : null}
            </div>
          ) : null}
        </div>

        {/* Center-Right Global Command Trigger + Window Controls */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: 'none' }}>
          <button
            type="button"
            onClick={() => setCommandOpen(true)}
            title="打开全局命令面板 (Ctrl+K)"
            className="v-titlebar-cmd"
          >
            <Search size={12} />
            <span>命令 / 搜节点 / 测域名</span>
            <span className="v-kbd" style={{ height: 16, fontSize: 9.5 }}>Ctrl K</span>
          </button>

          <div style={{ display: 'flex', alignItems: 'center', gap: 2 }}>
            <button
              type="button"
              className="v-titlebar-btn"
              onClick={minimize}
              title="最小化"
              aria-label="最小化"
            >
              <Minus size={14} />
            </button>
            <button
              type="button"
              className="v-titlebar-btn"
              onClick={() => void toggleMaximize()}
              title={maximized ? '还原窗口' : '最大化'}
              aria-label={maximized ? '还原窗口' : '最大化'}
            >
              {maximized ? (
                <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.2" aria-hidden="true">
                  <rect x="3.5" y="1.5" width="7" height="7" rx="1" />
                  <path d="M1.5 3.5v6.5a.5.5 0 0 0 .5.5h6.5" />
                </svg>
              ) : (
                <Square size={12} />
              )}
            </button>
            <button
              type="button"
              className="v-titlebar-btn v-titlebar-close"
              onClick={hideToTray}
              title="隐藏到托盘（保持后台代理运行）"
              aria-label="隐藏到托盘"
            >
              <X size={14} />
            </button>
          </div>
        </div>
      </header>
    </div>
  )
}

function ConnectedToast() {
  const toast = useUIStore((state) => state.toast)
  const clearToast = useUIStore((state) => state.clearToast)
  return <ToastBanner toast={toast} onClear={clearToast} />
}

export function MainWindow() {
  const tab = useUIStore((state) => state.tab)
  const setTab = useUIStore((state) => state.setTab)
  const setFocusRouteId = useUIStore((state) => state.setFocusRouteId)
  const setCommandOpen = useUIStore((state) => state.setCommandOpen)
  const noSystemProxy = useSnapshotStore((state) => state.snapshot?.takeover.noSystemProxy ?? false)
  const version = useSnapshotStore((state) => state.snapshot?.version ?? '')

  useEffect(() => {
    if (!inTauri()) return
    let disposed = false
    let unlisten: (() => void) | undefined
    void listen('vane://open-command-palette', () => {
      setCommandOpen(true)
    }).then((fn) => {
      if (disposed) fn()
      else unlisten = fn
    })
    return () => {
      disposed = true
      unlisten?.()
    }
  }, [setCommandOpen])

  // Global keyboard shortcuts: Ctrl+K opens Command Palette, / focuses inline search, 1-5 switch pages.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null
      const inInput =
        target !== null &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)

      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        if (!hasOpenModal()) {
          setCommandOpen(!useUIStore.getState().commandOpen)
        }
        return
      }

      if (useUIStore.getState().commandOpen || hasOpenModal()) return

      if (inInput || event.ctrlKey || event.metaKey || event.altKey) return

      if (event.key === '/') {
        const search = document.querySelector<HTMLInputElement>('[data-vane-search="true"]')
        if (search) {
          event.preventDefault()
          search.focus()
          search.select()
        }
        return
      }

      const idx = Number(event.key) - 1
      if (idx >= 0 && idx < TABS.length) {
        event.preventDefault()
        setTab(TABS[idx]!.value)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [setTab, setCommandOpen])

  return (
    <div
      onContextMenu={(event) => {
        const target = event.target as HTMLElement | null
        const allowNative =
          target !== null &&
          (target.tagName === 'INPUT' ||
            target.tagName === 'TEXTAREA' ||
            target.isContentEditable ||
            Boolean(window.getSelection()?.toString()))
        if (!allowNative) {
          event.preventDefault()
        }
      }}
      style={{ height: '100vh', display: 'flex', overflow: 'hidden', background: 'var(--bg)' }}
    >
      {/* Left Navigation Sidebar */}
      <aside
        style={{
          width: 208,
          flex: 'none',
          display: 'flex',
          flexDirection: 'column',
          background: 'var(--sidebar-bg)',
          borderRight: '1px solid var(--border)',
        }}
      >
        <div
          data-tauri-drag-region
          style={{
            height: 44,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 8,
            padding: '0 14px',
          }}
        >
          <div data-tauri-drag-region style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
            <VaneLogo size={22} />
            <div data-tauri-drag-region style={{ display: 'flex', alignItems: 'baseline', gap: 6 }}>
              <span data-tauri-drag-region style={{ fontSize: 14.5, fontWeight: 700, letterSpacing: '0.01em' }}>
                Vane
              </span>
              {version ? (
                <span data-tauri-drag-region className="tnum" style={{ fontSize: 10, color: 'var(--text-faint)' }}>
                  v{version}
                </span>
              ) : null}
            </div>
          </div>
          {noSystemProxy ? (
            <Pill
              colour="var(--warn)"
              icon={<ShieldAlert size={10} />}
              title="安全调试模式：切换接管不会改写本机系统代理"
            >
              调试
            </Pill>
          ) : null}
        </div>

        <nav
          aria-label="主导航"
          style={{
            flex: '1 1 auto',
            display: 'flex',
            flexDirection: 'column',
            gap: 2,
            padding: '6px 9px',
            overflowY: 'auto',
          }}
        >
          {TABS.map((option) => {
            const active = tab === option.value
            return (
              <button
                key={option.value}
                type="button"
                onClick={() => setTab(option.value)}
                className={`v-nav-item ${active ? 'v-nav-item-active' : ''}`}
              >
                <span style={{ display: 'inline-flex', flex: 'none', opacity: active ? 1 : 0.8 }}>
                  {option.icon}
                </span>
                <span style={{ flex: 1 }}>{option.label}</span>
                {option.value === 'activity' ? <NavActivityBadge /> : null}
                {option.value === 'settings' ? <NavSettingsDot /> : null}
              </button>
            )
          })}
        </nav>

        <SidebarLiveDock />
      </aside>

      {/* Main Content Area */}
      <div style={{ flex: '1 1 auto', minWidth: 0, display: 'flex', flexDirection: 'column', background: 'var(--bg)' }}>
        <WindowTitlebar tab={tab} />
        <AlertBar
          onPickRoute={(groupId) => {
            if (groupId) setFocusRouteId(groupId)
            setTab('overview')
          }}
        />
        <ApprovalBar />

        <main style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', scrollbarGutter: 'stable', padding: '16px 22px 24px' }}>
          <div
            key={tab}
            className="v-page-enter"
            style={{ maxWidth: 1420, margin: '0 auto', height: tab === 'activity' ? '100%' : undefined }}
          >
            {tab === 'overview' ? <OverviewPage /> : null}
            {tab === 'routes' ? <RoutesPage /> : null}
            {tab === 'providers' ? <ProvidersPage /> : null}
            {tab === 'activity' ? <ActivityPage /> : null}
            {tab === 'settings' ? <SettingsPage /> : null}
          </div>
        </main>
      </div>

      <CommandPalette />
      <ConnectedToast />
    </div>
  )
}
