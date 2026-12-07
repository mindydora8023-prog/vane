/**
 * Main desktop window: frameless integrated shell with a 196px navigation rail,
 * top status card, minimal mode/rate footer, 44px titlebar with utility icons,
 * and clean Scheme A page workspace.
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
  Globe,
  Layers,
  LayoutDashboard,
  Minus,
  Monitor,
  Moon,
  Search,
  Settings,
  ShieldAlert,
  Square,
  Sun,
  Terminal,
  Waypoints,
  X,
} from 'lucide-react'
import { api } from '../api/client'
import type { ProxyMode } from '../api/types'
import { useSnapshotStore, useTickStore, useUIStore, type Tab } from '../store/stores'
import { AlertBar } from '../components/AlertBar'
import { ApprovalBar } from '../components/ApprovalBar'
import { CommandPalette } from '../components/CommandPalette'
import {
  Button,
  Pill,
  SegmentedControl,
  Switch,
  ToastBanner,
  VaneLogo,
  formatRate,
  hasOpenModal,
} from '../components/primitives'
import { DashboardPage } from '../pages/DashboardPage'
import { ProxiesPage } from '../pages/ProxiesPage'
import { ActivityPage } from '../pages/ActivityPage'
import { ProvidersPage } from '../pages/ProvidersPage'
import { RoutesPage } from '../pages/RoutesPage'
import { SettingsPage } from '../pages/SettingsPage'

const TABS: { value: Tab; label: string; icon: ReactNode }[] = [
  { value: 'dashboard', label: '仪表盘', icon: <LayoutDashboard size={15} /> },
  { value: 'proxies', label: '节点', icon: <Globe size={15} /> },
  { value: 'routes', label: '路由规则', icon: <Waypoints size={15} /> },
  { value: 'providers', label: '订阅源', icon: <Layers size={15} /> },
  { value: 'activity', label: '活动', icon: <Activity size={15} /> },
  { value: 'settings', label: '设置', icon: <Settings size={15} /> },
]

const MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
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
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        minWidth: 20,
        height: 18,
        padding: '0 6px',
        borderRadius: 999,
        fontSize: 10.5,
        fontWeight: 550,
        lineHeight: 1.2,
        background: 'color-mix(in srgb, var(--text) 7.5%, transparent)',
        color: 'var(--text-muted)',
        flex: 'none',
      }}
    >
      <span className="v-text-cap">{count > 999 ? '999+' : count}</span>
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

/** Top calm takeover status card in the sidebar. */
function SidebarStatusCard() {
  const takeover = useSnapshotStore((state) => state.snapshot?.takeover)
  const health = useSnapshotStore((state) => state.snapshot?.health ?? 'untaken')
  const connected = useSnapshotStore((state) => state.connected)
  const showToast = useUIStore((state) => state.showToast)
  const [busy, setBusy] = useState(false)

  const toggleTakeover = async (next: boolean) => {
    if (!takeover || busy) return
    setBusy(true)
    try {
      await api.setTakeover(next, takeover.method)
      showToast('ok', next ? '已开启流量接管' : '已停止流量接管')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换接管失败')
    } finally {
      setBusy(false)
    }
  }

  const enabled = takeover?.enabled ?? false
  const methodText = takeover?.method === 'tun' ? 'TUN 已接管' : '系统代理已接管'
  const statusText = !connected
    ? '核心连接中断'
    : !enabled
      ? '未接管'
      : health === 'error'
        ? '运行异常'
        : health === 'degraded'
          ? '状态降级'
          : methodText

  return (
    <div style={{ padding: '2px 10px 10px' }}>
      <div
        className={`v-status-card ${enabled && connected ? 'v-status-card-active' : ''}`}
        onClick={() => {
          if (!busy && takeover) void toggleTakeover(!enabled)
        }}
        role="button"
        tabIndex={0}
        onKeyDown={(e) => {
          if ((e.key === 'Enter' || e.key === ' ') && !busy && takeover) {
            e.preventDefault()
            void toggleTakeover(!enabled)
          }
        }}
        title={enabled ? '点击停止流量接管' : '点击开启流量接管'}
        style={{ cursor: takeover && !busy ? 'pointer' : 'default' }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 3, minWidth: 0, flex: 1 }}>
          <span
            style={{
              fontSize: 12.5,
              fontWeight: 600,
              lineHeight: 1.3,
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
              color:
                !connected || health === 'degraded'
                  ? 'var(--warn)'
                  : health === 'error'
                    ? 'var(--danger)'
                    : 'var(--text)',
            }}
          >
            {statusText}
          </span>
          <span
            className="tnum"
            style={{
              fontSize: 11,
              lineHeight: 1.3,
              color: 'var(--text-faint)',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
          >
            {!connected
              ? '正在重连…'
              : takeover
                ? `:${takeover.mixedPort} · ${takeover.engineRunning ? '内核就绪' : '核心未起'}`
                : '读取中…'}
          </span>
        </div>
        <div onClick={(e) => e.stopPropagation()} style={{ flex: 'none', display: 'inline-flex' }}>
          <Switch
            tone="ok"
            checked={enabled}
            disabled={!takeover || busy}
            ariaLabel="切换流量接管"
            onChange={(next) => void toggleTakeover(next)}
          />
        </div>
      </div>
    </div>
  )
}

/** Leaf tick subscriber for live up/down speed inside the sidebar footer. */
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
        justifyContent: 'space-between',
        gap: 8,
        fontSize: 11,
        color: 'var(--text-muted)',
        padding: '0 10px',
      }}
    >
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, minWidth: 0 }}>
        <ArrowDown size={11} style={{ color: 'var(--ok)', flex: 'none', display: 'block' }} />
        <span className="v-text-cap-ellipsis" style={{ lineHeight: 1.2 }}>
          {formatRate(down)}
        </span>
      </span>
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, minWidth: 0 }}>
        <ArrowUp size={11} style={{ color: 'var(--info)', flex: 'none', display: 'block' }} />
        <span className="v-text-cap-ellipsis" style={{ lineHeight: 1.2 }}>
          {formatRate(up)}
        </span>
      </span>
    </div>
  )
}

/** Minimal sidebar footer: live speed + Rule/Global/Direct mode switch only. */
function SidebarFooter() {
  const mode = useSnapshotStore((state) => state.snapshot?.mode ?? 'rule')
  const showToast = useUIStore((state) => state.showToast)
  const [busy, setBusy] = useState(false)

  const switchMode = async (next: ProxyMode) => {
    if (next === mode || busy) return
    setBusy(true)
    try {
      await api.setMode(next)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换模式失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className="v-sidebar-footer"
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 8,
        padding: '10px 10px 12px',
        borderTop: '1px solid var(--border-strong)',
      }}
    >
      <SidebarLiveRate />
      <SegmentedControl
        fullWidth
        small
        value={mode}
        options={MODES}
        disabled={busy}
        onChange={(next) => void switchMode(next)}
      />
    </div>
  )
}

/** Frameless integrated 44px titlebar with clean page label + utility icons + window controls. */
function WindowTitlebar({ tab }: { tab: Tab }) {
  const entries = useSnapshotStore((state) => state.snapshot?.entries ?? [])
  const takeover = useSnapshotStore((state) => state.snapshot?.takeover)
  const health = useSnapshotStore((state) => state.snapshot?.health ?? 'untaken')
  const setCommandOpen = useUIStore((state) => state.setCommandOpen)
  const themePreference = useUIStore((state) => state.themePreference)
  const setThemePreference = useUIStore((state) => state.setThemePreference)
  const showToast = useUIStore((state) => state.showToast)

  const [maximized, setMaximized] = useState(false)
  const [repairing, setRepairing] = useState(false)
  const [proxyMenuOpen, setProxyMenuOpen] = useState(false)
  const proxyMenuRef = useRef<HTMLDivElement>(null)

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

  const cycleTheme = async () => {
    const order: ('system' | 'light' | 'dark')[] = ['system', 'light', 'dark']
    const next = order[(order.indexOf(themePreference) + 1) % order.length]!
    setThemePreference(next)
    try {
      await api.patchLocal({ themeOverride: next === 'system' ? '' : next })
    } catch {
      // Visual change already applied locally.
    }
  }

  const meta = TABS.find((t) => t.value === tab)
  const hasTampered = entries.some((entry) => entry.status === 'tampered')
  const themeLabel =
    themePreference === 'dark' ? '深色模式' : themePreference === 'light' ? '浅色模式' : '跟随系统'

  const ambientBg =
    health === 'error'
      ? 'linear-gradient(90deg, transparent 0%, color-mix(in srgb, var(--danger) 55%, transparent) 50%, transparent 100%)'
      : health === 'degraded'
        ? 'linear-gradient(90deg, transparent 0%, color-mix(in srgb, var(--warn) 55%, transparent) 50%, transparent 100%)'
        : takeover?.enabled
          ? 'linear-gradient(90deg, transparent 0%, color-mix(in srgb, var(--ok) 50%, transparent) 50%, transparent 100%)'
          : 'transparent'

  return (
    <header
      data-tauri-drag-region
      onDoubleClick={(event) => {
        const target = event.target as HTMLElement
        if (target.closest('button')) return
        void toggleMaximize()
      }}
      style={{
        position: 'relative',
        height: 44,
        flex: 'none',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 12,
        padding: '0 8px 0 26px',
        paddingLeft: 'max(26px, calc((100% - 1286px) / 2))',
        borderBottom: '1px solid var(--border)',
        background: 'var(--bg)',
      }}
    >
      <div className="v-ambient-bar" style={{ background: ambientBg }} />
      <div
        data-tauri-drag-region
        style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, height: '100%' }}
      >
        <span
          data-tauri-drag-region
          className="v-text-cap"
          style={{ fontSize: 13.5, fontWeight: 650, lineHeight: 1.2, color: 'var(--text)', flex: 'none' }}
        >
          {meta?.label}
        </span>
        {hasTampered ? (
          <Button small variant="danger" loading={repairing} onClick={() => void repairProxy()}>
            <AlertTriangle size={11} />
            立即修复代理
          </Button>
        ) : null}
      </div>

      {/* Right: Ctrl+K + Terminal Proxy Copy + Theme Cycler + Window Controls */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: 'none' }}>
        <button
          type="button"
          onClick={() => setCommandOpen(true)}
          title="打开全局命令面板 (Ctrl+K)"
          className="v-titlebar-cmd"
        >
          <Search size={12} style={{ flex: 'none', display: 'block' }} />
          <span className="v-text-cap" style={{ lineHeight: 1.2 }}>
            搜索节点 / 命令
          </span>
          <span className="v-kbd" style={{ height: 18, fontSize: 10 }}>
            <span className="v-text-cap">Ctrl K</span>
          </span>
        </button>

        <div style={{ display: 'flex', alignItems: 'center', gap: 2 }}>
          {takeover ? (
            <div ref={proxyMenuRef} style={{ position: 'relative' }}>
              <button
                type="button"
                className="v-titlebar-btn"
                style={{ width: 28, height: 28 }}
                onClick={() => setProxyMenuOpen((v) => !v)}
                title={`复制终端代理命令 (:${takeover.mixedPort})`}
                aria-label="复制终端代理命令"
              >
                <Terminal size={14} />
              </button>
              {proxyMenuOpen ? (
                <div
                  className="v-context-menu"
                  style={{ position: 'absolute', right: 0, top: 32, minWidth: 210 }}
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

          <button
            type="button"
            className="v-titlebar-btn"
            style={{ width: 28, height: 28 }}
            onClick={() => void cycleTheme()}
            title={`外观：${themeLabel}（点击切换）`}
            aria-label={`外观：${themeLabel}`}
          >
            {themePreference === 'dark' ? (
              <Moon size={14} />
            ) : themePreference === 'light' ? (
              <Sun size={14} />
            ) : (
              <Monitor size={14} />
            )}
          </button>
        </div>

        <div style={{ width: 1, height: 14, background: 'var(--border-strong)', margin: '0 0 0 4px' }} />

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

  // Global keyboard shortcuts: Ctrl+K opens Command Palette, / focuses inline search, 1-6 switch pages.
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
      {/* Left Navigation Sidebar (196px) */}
      <aside
        style={{
          width: 196,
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
            padding: '0 12px 0 20px',
          }}
        >
          <div data-tauri-drag-region style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
            <VaneLogo size={20} />
            <div data-tauri-drag-region style={{ display: 'flex', alignItems: 'baseline', gap: 6 }}>
              <span data-tauri-drag-region className="v-text-cap" style={{ fontSize: 14, fontWeight: 700, lineHeight: 1.2, letterSpacing: '0.01em' }}>
                Vane
              </span>
              {version ? (
                <span data-tauri-drag-region className="tnum v-text-cap" style={{ fontSize: 10.5, lineHeight: 1.2, color: 'var(--text-faint)' }}>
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

        <SidebarStatusCard />

        <nav
          aria-label="主导航"
          style={{
            flex: '1 1 auto',
            display: 'flex',
            flexDirection: 'column',
            gap: 2,
            padding: '4px 10px',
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
                <span style={{ display: 'inline-flex', flex: 'none', opacity: active ? 1 : 0.78 }}>
                  {option.icon}
                </span>
                <span className="v-text-cap" style={{ flex: 1, lineHeight: 1.2 }}>
                  {option.label}
                </span>
                {option.value === 'activity' ? <NavActivityBadge /> : null}
                {option.value === 'settings' ? <NavSettingsDot /> : null}
              </button>
            )
          })}
        </nav>

        <SidebarFooter />
      </aside>

      {/* Main Content Area */}
      <div style={{ flex: '1 1 auto', minWidth: 0, display: 'flex', flexDirection: 'column', background: 'var(--bg)' }}>
        <WindowTitlebar tab={tab} />
        <AlertBar
          onPickRoute={(groupId) => {
            if (groupId) setFocusRouteId(groupId)
            setTab('proxies')
          }}
        />
        <ApprovalBar />

        <main style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', scrollbarGutter: 'stable', padding: '20px 26px 28px' }}>
          <div
            key={tab}
            className="v-page-enter"
            style={{ maxWidth: 1280, margin: '0 auto', height: tab === 'activity' ? '100%' : undefined }}
          >
            {tab === 'dashboard' ? <DashboardPage /> : null}
            {tab === 'proxies' ? <ProxiesPage /> : null}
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
