/**
 * The one entry point, for two windows.
 *
 * `index.html#/tray` is the popover; everything else is the main window. Same bundle,
 * same stores, so a theme change or a node selection in one is already true in the
 * other - the core's socket is what keeps them agreeing, not a message between
 * windows.
 *
 * This file also owns the three things that must happen once, not per page:
 *
 *   * discovering the core, and saying so plainly when there is none;
 *   * resolving the theme, because both windows and the pre-paint colour must agree;
 *   * streaming events, with visibility wired to the stores so a hidden window
 *     stops animating.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api, connect, openEvents } from './api/client'
import { applyEvent, useSnapshotStore, useTickStore, useUIStore } from './store/stores'
import { MainWindow } from './windows/MainWindow'
import { TrayPanel } from './windows/TrayPanel'

type Phase = 'connecting' | 'ready' | 'failed'

/** resolvedTheme turns the preference into the theme actually applied. */
function resolvedTheme(preference: 'system' | 'light' | 'dark'): 'light' | 'dark' {
  if (preference !== 'system') return preference
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

/** The startup screen. A spinner that never explains itself is worse than an error. */
function BootScreen({ phase, error, onRetry }: { phase: Phase; error: string | null; onRetry: () => void }) {
  return (
    <div
      style={{
        height: '100vh',
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        gap: 10,
        padding: 24,
        background: 'var(--bg)',
      }}
    >
      <span style={{ fontSize: 15, fontWeight: 600, letterSpacing: '0.01em' }}>Vane</span>
      {phase === 'connecting' ? (
        <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>正在连接本地核心…</span>
      ) : (
        <>
          <span style={{ fontSize: 12, color: 'var(--danger)', textAlign: 'center', maxWidth: 460 }} className="selectable">
            {error ?? '无法连接本地核心'}
          </span>
          <span style={{ fontSize: 11, color: 'var(--text-faint)', textAlign: 'center', maxWidth: 460 }}>
            核心未启动时可以手动运行 vane-core，或重新执行 scripts/build-win.ps1。
          </span>
          <button
            type="button"
            onClick={onRetry}
            style={{
              marginTop: 4,
              padding: '3px 12px',
              fontSize: 12,
              borderRadius: 4,
              cursor: 'pointer',
              background: 'var(--surface-raised)',
              color: 'var(--text)',
              border: '1px solid var(--border)',
            }}
          >
            重试连接
          </button>
        </>
      )}
    </div>
  )
}

export function App() {
  const isTray = useMemo(() => window.location.hash === '#/tray', [])
  const [phase, setPhase] = useState<Phase>('connecting')
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  const started = useRef(false)

  const themePreference = useUIStore((state) => state.themePreference)
  const setTheme = useUIStore((state) => state.setTheme)

  // Theme: applied to <html> so every token flips at once, and so the pre-paint
  // colour in index.html is overridden by the same attribute.
  useEffect(() => {
    const apply = () => {
      const theme = resolvedTheme(themePreference)
      setTheme(theme)
      document.documentElement.dataset.theme = theme
    }
    apply()
    if (themePreference !== 'system') return
    const media = window.matchMedia('(prefers-color-scheme: dark)')
    media.addEventListener('change', apply)
    return () => media.removeEventListener('change', apply)
  }, [themePreference, setTheme])

  // Visibility: a hidden window is a window that should not be animating a
  // sparkline or polling a connection list.
  useEffect(() => {
    const setVisible = useUIStore.getState().setVisible
    const sync = () => setVisible(!document.hidden)
    sync()
    document.addEventListener('visibilitychange', sync)
    return () => document.removeEventListener('visibilitychange', sync)
  }, [])

  const start = useCallback(async () => {
    setPhase('connecting')
    setError(null)
    try {
      const connection = await connect()
      useSnapshotStore.getState().setConnection(connection)

      // The initial read, so the first paint has real state rather than an empty
      // frame that fills in a second later when the socket's snapshot lands.
      const [snapshot, settings] = await Promise.all([api.snapshot(), api.settings()])
      useSnapshotStore.getState().applySnapshot(snapshot)
      useTickStore.getState().seedFromSnapshot(snapshot)

      // The stored preference is the truth; the UI store only holds the choice. A
      // theme picked on another device arrives here.
      const stored = settings.local.themeOverride || settings.general.theme
      if (stored === 'system' || stored === 'light' || stored === 'dark') {
        useUIStore.getState().setThemePreference(stored)
      }

      setPhase('ready')
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure))
      setPhase('failed')
    }
  }, [])

  useEffect(() => {
    if (started.current && attempt === 0) return
    started.current = true
    void start()
  }, [start, attempt])

  // The stream opens only once the core answered, so a failed start does not leave a
  // socket retrying against a port that was never bound.
  useEffect(() => {
    if (phase !== 'ready') return
    const close = openEvents(applyEvent, (connected) => {
      useSnapshotStore.getState().setConnected(connected)
    })
    return close
  }, [phase])

  // A snapshot that stops arriving is worth saying out loud, but only in the main
  // window: the popover shows a status light instead.
  if (phase !== 'ready') {
    return <BootScreen phase={phase} error={error} onRetry={() => setAttempt((n) => n + 1)} />
  }

  return isTray ? <TrayPanel /> : <MainWindow />
}
