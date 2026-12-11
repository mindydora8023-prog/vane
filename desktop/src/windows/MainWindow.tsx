/**
 * Main desktop window — Scheme A (Vercel Geist):
 * Frameless integrated 50px top bar with inline navigation tabs, takeover & mode controls,
 * live rate badge, command palette, terminal proxy menu, and window controls.
 *
 * Tick subscriptions remain strictly isolated inside `NavActivityBadge` and `TopbarLiveRate`
 * so 1Hz telemetry never repaints the window frame or inactive pages.
 */

import { useEffect, useRef, useState } from 'react'
import { invoke } from '@tauri-apps/api/core'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Minus,
  Monitor,
  Moon,
  Search,
  ShieldAlert,
  Sun,
  Terminal,
  X,
} from 'lucide-react'
import type { ProxyMode, TakeoverMethod } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore, type Tab } from '../store/stores'
import { AlertBar } from '../components/AlertBar'
import { ApprovalBar } from '../components/ApprovalBar'
import { CommandPalette } from '../components/CommandPalette'
import {
  Button,
  Pill,
  SegmentedControl,
  StatusDot,
  Switch,
  ToastBanner,
  VaneLogo,
  formatRate,
  hasOpenModal,
} from '../components/primitives'
import { ProxiesPage } from '../pages/ProxiesPage'
import { ActivityPage } from '../pages/ActivityPage'
import { ProvidersPage } from '../pages/ProvidersPage'
import { SettingsPage } from '../pages/SettingsPage'

const TABS: { value: Tab; label: string }[] = [
  { value: 'proxy', label: '代理' },
  { value: 'providers', label: '订阅' },
  { value: 'inspect', label: '诊断' },
  { value: 'settings', label: '设置' },
]

const PROXY_MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
]

function inTauri(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

/** Leaf tick subscriber for the Diagnostics tab connection badge. */
function NavActivityBadge() {
  const count = useTickStore((state) => state.counters?.activeConns ?? 0)
  if (count <= 0) return null
  return (
    <span
      className="tnum"
      title={`当前 ${count} 条活动连接`}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        minWidth: 18,
        height: 17,
        padding: '0 5px',
        borderRadius: 999,
        fontSize: 10.5,
        fontWeight: 550,
        lineHeight: 1.2,
        background: 'var(--surface-raised)',
        border: '1px solid var(--border)',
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
      title="有待处理项"
      style={{
        width: 6,
        height: 6,
        borderRadius: '50%',
        background: 'var(--warn)',
        boxShadow: '0 0 0 2px var(--warn-soft)',
        flex: 'none',
      }}
    />
  )
}

/** Leaf tick subscriber for live stacked Up/Down throughput in the top bar (fixed width: zero layout jitter). */
function TopbarLiveRate({ onOpenInspect }: { onOpenInspect: () => void }) {
  const down = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.downBps ?? 0
  })
  const up = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.upBps ?? 0
  })

  return (
    <button
      type="button"
      onClick={onOpenInspect}
      title="查看实时诊断与流量"
      className="v-btn v-btn-ghost mono tnum"
      style={{
        width: 82,
        height: 32,
        padding: '0 6px',
        flex: 'none',
        flexDirection: 'column',
        alignItems: 'stretch',
        justifyContent: 'center',
        gap: 4,
        fontSize: 10.5,
        lineHeight: 1,
        color: 'var(--text-muted)',
      }}
    >
      <span
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 4,
          width: '100%',
        }}
      >
        <ArrowUp size={9.5} style={{ color: 'var(--info)', flex: 'none', display: 'block' }} />
        <span className="v-text-cap" style={{ textAlign: 'right', flex: 1 }}>
          {formatRate(up)}
        </span>
      </span>
      <span
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 4,
          width: '100%',
        }}
      >
        <ArrowDown size={9.5} style={{ color: 'var(--ok)', flex: 'none', display: 'block' }} />
        <span className="v-text-cap" style={{ textAlign: 'right', flex: 1, color: 'var(--text)' }}>
          {formatRate(down)}
        </span>
      </span>
    </button>
  )
}

/** Integrated 50px Vercel-style top bar with brand, tabs, mode/takeover controls & window buttons. */
function TopHeader({ tab, onSelectTab }: { tab: Tab; onSelectTab: (next: Tab) => void }) {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const connected = useSnapshotStore((state) => state.connected)
  const setCommandOpen = useUIStore((state) => state.setCommandOpen)
  const themePreference = useUIStore((state) => state.themePreference)
  const setThemePreference = useUIStore((state) => state.setThemePreference)
  const showToast = useUIStore((state) => state.showToast)

  const [busyControl, setBusyControl] = useState(false)
  const [repairing, setRepairing] = useState(false)
  const [proxyMenuOpen, setProxyMenuOpen] = useState(false)
  const proxyMenuRef = useRef<HTMLDivElement>(null)

  const takeover = snapshot?.takeover
  const health = snapshot?.health ?? 'untaken'
  const entries = snapshot?.entries ?? []
  const mode = snapshot?.mode ?? 'rule'
  const noSystemProxy = takeover?.noSystemProxy ?? false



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

  const minimize = () => {
    if (!inTauri()) return
    void invoke('window_minimize')
  }

  const hideToTray = () => {
    if (!inTauri()) return
    void invoke('window_hide_main')
  }

  const toggleTakeover = async (next: boolean) => {
    if (busyControl || !takeover) return
    const prev = takeover.enabled
    useSnapshotStore.getState().patchSnapshot((s) => ({
      ...s,
      takeover: { ...s.takeover, enabled: next },
      health: next ? (s.health === 'untaken' ? 'ok' : s.health) : 'untaken',
    }))
    setBusyControl(true)
    try {
      await api.setTakeover(next, takeover.method)
      showToast('ok', next ? '已开启流量接管' : '已暂停流量接管')
    } catch (error) {
      useSnapshotStore.getState().patchSnapshot((s) => ({
        ...s,
        takeover: { ...s.takeover, enabled: prev },
      }))
      showToast('error', error instanceof Error ? error.message : '切换接管失败')
    } finally {
      setBusyControl(false)
    }
  }

  const cycleTakeoverMethod = async () => {
    if (busyControl || !takeover) return
    const prevEnabled = takeover.enabled
    const prevMethod = takeover.method
    const nextMethod: TakeoverMethod = takeover.method === 'tun' ? 'system-proxy' : 'tun'
    useSnapshotStore.getState().patchSnapshot((s) => ({
      ...s,
      takeover: { ...s.takeover, enabled: true, method: nextMethod },
    }))
    setBusyControl(true)
    try {
      await api.setTakeover(true, nextMethod)
      showToast('ok', nextMethod === 'tun' ? '已切换至 TUN 虚拟网卡' : '已切换至系统代理')
    } catch (error) {
      useSnapshotStore.getState().patchSnapshot((s) => ({
        ...s,
        takeover: { ...s.takeover, enabled: prevEnabled, method: prevMethod },
      }))
      showToast('error', error instanceof Error ? error.message : '切换接管方式失败')
    } finally {
      setBusyControl(false)
    }
  }

  const switchMode = async (next: ProxyMode) => {
    if (busyControl || next === mode) return
    const prevMode = mode
    useSnapshotStore.getState().patchSnapshot((s) => ({ ...s, mode: next }))
    setBusyControl(true)
    try {
      await api.setMode(next)
    } catch (error) {
      useSnapshotStore.getState().patchSnapshot((s) => ({ ...s, mode: prevMode }))
      showToast('error', error instanceof Error ? error.message : '切换模式失败')
    } finally {
      setBusyControl(false)
    }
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
    const next = order[(order.indexOf(themePreference) + 1) % order.length] ?? 'system'
    setThemePreference(next)
    try {
      await api.patchLocal({ themeOverride: next })
    } catch {
      // Visual change already applied locally.
    }
  }

  const hasTampered = entries.some((entry) => entry.status === 'tampered')
  const themeLabel =
    themePreference === 'dark' ? '深色模式' : themePreference === 'light' ? '浅色模式' : '跟随系统'

  const statusToneClass = !connected
    ? 'v-topbar-status-warn'
    : health === 'error'
      ? 'v-topbar-status-danger'
      : health === 'degraded'
        ? 'v-topbar-status-warn'
        : takeover?.enabled
          ? 'v-topbar-status-ok'
          : ''

  const statusLabel = !connected
    ? '重连中'
    : !takeover?.enabled
      ? '未接管'
      : takeover.method === 'tun'
        ? 'TUN'
        : '系统代理'

  return (
    <header data-tauri-drag-region className="v-topbar">
      {/* Left: 264px Brand Block (aligned to Master Pane divider) + 4 Underline Tabs (aligned to Detail Pane) */}
      <div
        data-tauri-drag-region
        style={{ display: 'flex', alignItems: 'center', minWidth: 0, height: '100%' }}
      >
        <div
          data-tauri-drag-region
          className={`v-topbar-brand ${tab === 'proxy' ? 'v-topbar-brand-divided' : ''}`}
        >
          <VaneLogo size={20} />
          <span
            data-tauri-drag-region
            className="v-text-cap"
            style={{ fontSize: 14, fontWeight: 700, letterSpacing: '-0.02em', color: 'var(--text)' }}
          >
            Vane
          </span>
          <button
            type="button"
            disabled={busyControl || !takeover}
            onClick={() => void cycleTakeoverMethod()}
            className={`v-topbar-status ${statusToneClass}`}
            title={
              takeover?.enabled
                ? `当前 ${statusLabel}（点击切换至 ${takeover.method === 'tun' ? '系统代理' : 'TUN'}）`
                : '点击开启代理接管'
            }
          >
            <StatusDot health={connected ? health : 'degraded'} size={6} />
            <span className="v-text-cap">{statusLabel}</span>
          </button>
          {noSystemProxy ? (
            <Pill
              colour="var(--warn)"
              icon={<ShieldAlert size={10} />}
              title="安全调试模式：切换接管不会改写本机系统代理"
            >
              调试
            </Pill>
          ) : null}
          {hasTampered ? (
            <Button small variant="danger" loading={repairing} onClick={() => void repairProxy()}>
              <AlertTriangle size={11} />
              修复代理
            </Button>
          ) : null}
        </div>

        <nav aria-label="主导航" className="v-topbar-nav">
          {TABS.map((option) => {
            const active = tab === option.value
            return (
              <button
                key={option.value}
                type="button"
                onClick={() => onSelectTab(option.value)}
                className={`v-topbar-tab ${active ? 'v-topbar-tab-active' : ''}`}
              >
                <span className="v-text-cap">{option.label}</span>
                {option.value === 'inspect' ? <NavActivityBadge /> : null}
                {option.value === 'settings' ? <NavSettingsDot /> : null}
              </button>
            )
          })}
        </nav>
      </div>

      {/* Right: Mode + Live Rate + Takeover Switch + Utilities + Window Controls */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: 'none' }}>
        {snapshot ? (
          <SegmentedControl
            small
            value={mode}
            options={PROXY_MODES}
            disabled={busyControl}
            onChange={(next) => void switchMode(next)}
          />
        ) : null}

        {tab !== 'proxy' ? <TopbarLiveRate onOpenInspect={() => onSelectTab('inspect')} /> : null}

        {takeover ? (
          <Switch
            checked={takeover.enabled}
            disabled={busyControl}
            onChange={(next) => void toggleTakeover(next)}
            ariaLabel={takeover.enabled ? '暂停代理接管' : '开启代理接管'}
          />
        ) : null}

        <div style={{ width: 1, height: 14, background: 'var(--border-strong)', margin: '0 2px' }} />

        <div style={{ display: 'flex', alignItems: 'center', gap: 2 }}>
          <button
            type="button"
            className="v-titlebar-btn"
            style={{ width: 28, height: 28 }}
            onClick={() => setCommandOpen(true)}
            title="打开全局命令面板 (Ctrl+K)"
            aria-label="打开全局命令面板"
          >
            <Search size={14} />
          </button>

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

        <div style={{ width: 1, height: 14, background: 'var(--border-strong)', margin: '0 2px' }} />

        <div style={{ display: 'flex', alignItems: 'center', gap: 2 }}>
          <button
            type="button"
            tabIndex={-1}
            className="v-titlebar-btn"
            onClick={minimize}
            title="最小化"
            aria-label="最小化"
          >
            <Minus size={14} />
          </button>

          <button
            type="button"
            tabIndex={-1}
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

  // Global keyboard shortcuts: Ctrl+K opens Command Palette, / focuses inline search, 1-4 switch pages.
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
        const targetTab = TABS[idx]
        if (targetTab) {
          event.preventDefault()
          setTab(targetTab.value)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [setTab, setCommandOpen])

  const isEdgeToEdge = tab === 'proxy'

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
      style={{
        height: '100vh',
        display: 'flex',
        flexDirection: 'column',
        overflow: 'hidden',
        background: 'var(--bg)',
      }}
    >
      <TopHeader tab={tab} onSelectTab={setTab} />
      <AlertBar
        onPickRoute={(groupId) => {
          if (groupId) setFocusRouteId(groupId)
          setTab('proxy')
        }}
      />
      <ApprovalBar />

      {isEdgeToEdge ? (
        <main style={{ flex: '1 1 auto', minHeight: 0, overflow: 'hidden' }}>
          <ProxiesPage />
        </main>
      ) : (
        <main
          style={{
            flex: '1 1 auto',
            minHeight: 0,
            overflowY: 'auto',
            padding: '20px 24px 24px',
          }}
        >
          <div
            key={tab}
            className="v-page-enter"
            style={{ width: '100%', height: tab === 'inspect' ? '100%' : undefined }}
          >
            {tab === 'providers' ? <ProvidersPage /> : null}
            {tab === 'inspect' ? <ActivityPage /> : null}
            {tab === 'settings' ? <SettingsPage /> : null}
          </div>
        </main>
      )}

      <CommandPalette />
      <ConnectedToast />
    </div>
  )
}