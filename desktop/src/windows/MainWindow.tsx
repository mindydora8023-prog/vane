/**
 * The main window's frame: one top bar, one alert strip, one page.
 *
 * The bar is 44px because that is the height at which a 13px label and a status light
 * sit on one line without either feeling cramped.
 *
 * The alert strip lives here, above the page, rather than inside the overview: an
 * alert about a broken system proxy is not less urgent because the user happens to be
 * looking at providers.
 */

import { useEffect } from 'react'
import { useSnapshotStore, useTickStore, useUIStore, type Tab } from '../store/stores'
import { AlertBar } from '../components/AlertBar'
import { ApprovalBar } from '../components/ApprovalBar'
import { StatusDot, healthLabel, formatRate } from '../components/primitives'
import { OverviewPage } from '../pages/OverviewPage'
import { ActivityPage } from '../pages/ActivityPage'
import { ProvidersPage } from '../pages/ProvidersPage'
import { RoutesPage } from '../pages/RoutesPage'
import { SettingsPage } from '../pages/SettingsPage'

const TABS: { value: Tab; label: string }[] = [
  { value: 'overview', label: '总览' },
  { value: 'activity', label: '活动' },
  { value: 'providers', label: 'Provider' },
  { value: 'routes', label: '路由组' },
]

/**
 * TopBarStats is the only tick subscriber in the bar.
 *
 * Two primitive selectors rather than one object: a selector that returns a fresh
 * object makes Zustand compare by reference, which would re-render this component on
 * every tick even when neither number changed.
 */
function TopBarStats() {
  const connected = useSnapshotStore((state) => state.connected)
  const health = useSnapshotStore((state) => state.snapshot?.health ?? 'untaken')
  const down = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.downBps ?? 0
  })
  const up = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.upBps ?? 0
  })

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
      <StatusDot health={health} size={7} pulse={connected} />
      <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>{healthLabel(health)}</span>
      <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
        ↓{formatRate(down)} ↑{formatRate(up)}
      </span>
    </div>
  )
}

/** Toast is one line, auto-dismissed, and it never covers the top bar. */
function Toast() {
  const toast = useUIStore((state) => state.toast)
  const clearToast = useUIStore((state) => state.clearToast)

  useEffect(() => {
    if (!toast) return
    const timer = window.setTimeout(clearToast, 3500)
    return () => window.clearTimeout(timer)
  }, [toast, clearToast])

  if (!toast) return null
  const colour = toast.kind === 'ok' ? 'var(--ok)' : 'var(--danger)'
  return (
    <div
      role="status"
      onClick={clearToast}
      style={{
        position: 'fixed',
        right: 14,
        bottom: 14,
        zIndex: 50,
        maxWidth: 420,
        padding: '6px 11px',
        fontSize: 11.5,
        borderRadius: 5,
        background: 'var(--surface-raised)',
        color: 'var(--text)',
        border: `1px solid ${colour}`,
        boxShadow: '0 6px 20px rgb(0 0 0 / 0.28)',
        cursor: 'pointer',
      }}
      className="selectable"
    >
      {toast.text}
    </div>
  )
}

export function MainWindow() {
  const tab = useUIStore((state) => state.tab)
  const setTab = useUIStore((state) => state.setTab)
  const noSystemProxy = useSnapshotStore((state) => state.snapshot?.takeover.noSystemProxy ?? false)

  return (
    <div style={{ height: '100vh', display: 'flex', flexDirection: 'column', background: 'var(--bg)' }}>
      <header
        style={{
          flex: 'none',
          height: 44,
          display: 'flex',
          alignItems: 'center',
          gap: 12,
          padding: '0 12px',
          borderBottom: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <span style={{ fontSize: 13, fontWeight: 650, letterSpacing: '0.04em' }}>Vane</span>

        <nav style={{ display: 'flex', border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}>
          {TABS.map((option) => {
            const active = tab === option.value
            return (
              <button
                key={option.value}
                type="button"
                onClick={() => setTab(option.value)}
                style={{
                  padding: '2px 12px',
                  fontSize: 11.5,
                  cursor: 'pointer',
                  background: active ? 'var(--accent-soft)' : 'transparent',
                  color: active ? 'var(--accent)' : 'var(--text-muted)',
                  border: 'none',
                  borderRight: option.value === 'routes' ? 'none' : '1px solid var(--border)',
                  fontWeight: active ? 600 : 400,
                }}
              >
                {option.label}
              </button>
            )
          })}
        </nav>

        {noSystemProxy ? (
          <span
            title="开发模式默认 --no-system-proxy：切换接管不会改写本机 WinINet，避免测试时断开当前网络。"
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 4,
              padding: '1px 7px',
              fontSize: 10.5,
              borderRadius: 4,
              whiteSpace: 'nowrap',
              color: 'var(--warn)',
              background: 'var(--warn-soft)',
              border: '1px solid color-mix(in srgb, var(--warn) 32%, transparent)',
            }}
          >
            安全调试 · 不改系统代理
          </span>
        ) : null}

        <span style={{ flex: '1 1 auto' }} />

        <TopBarStats />

        <button
          type="button"
          title="设置"
          onClick={() => setTab('settings')}
          style={{
            padding: '2px 8px',
            fontSize: 11.5,
            cursor: 'pointer',
            borderRadius: 4,
            background: tab === 'settings' ? 'var(--accent-soft)' : 'transparent',
            color: tab === 'settings' ? 'var(--accent)' : 'var(--text-muted)',
            border: '1px solid var(--border)',
          }}
        >
          设置
        </button>
      </header>

      <AlertBar onPickRoute={() => setTab('overview')} />
      {/* An MCP approval sits under the alerts and above the page: it has a deadline, so
          it must be visible whatever tab is open, but it must not take the window away. */}
      <ApprovalBar />

      <main style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', padding: 10 }}>
        {tab === 'overview' ? <OverviewPage /> : null}
        {tab === 'activity' ? <ActivityPage /> : null}
        {tab === 'providers' ? <ProvidersPage /> : null}
        {tab === 'routes' ? <RoutesPage /> : null}
        {tab === 'settings' ? <SettingsPage /> : null}
      </main>

      <Toast />
    </div>
  )
}
