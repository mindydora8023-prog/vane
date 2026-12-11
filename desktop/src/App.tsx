/**
 * The one entry point, for two windows.
 *
 * `index.html#/tray` is the popover; everything else is the main window.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import { AlertCircle, Loader2, RefreshCw, X } from 'lucide-react'
import { api, connect, openEvents, resetConnection } from './api/client'
import { applyEvent, useSnapshotStore, useTickStore, useUIStore } from './store/stores'
import { Button, VaneLogo } from './components/primitives'
import { MainWindow } from './windows/MainWindow'
import { TrayPanel } from './windows/TrayPanel'

type Phase = 'connecting' | 'ready' | 'failed'

function resolvedTheme(preference: 'system' | 'light' | 'dark'): 'light' | 'dark' {
  if (preference !== 'system') return preference
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

/** BootScreen presents connection status clearly inside the frameless window. */
function BootScreen({
  phase,
  error,
  onRetry,
  isTray,
}: {
  phase: Phase
  error: string | null
  onRetry: () => void
  isTray: boolean
}) {
  const inTauri = typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
  return (
    <div
      style={{
        height: '100vh',
        display: 'flex',
        flexDirection: 'column',
        background: 'var(--bg)',
      }}
    >
      <div
        data-tauri-drag-region
        style={{
          height: 38,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'flex-end',
          padding: '0 8px',
        }}
      >
        {inTauri ? (
          <button
            type="button"
            className="v-titlebar-btn v-titlebar-close"
            onClick={() => void invoke(isTray ? 'hide_tray_window' : 'window_hide_main')}
            title="隐藏窗口"
            aria-label="隐藏窗口"
          >
            <X size={14} />
          </button>
        ) : null}
      </div>
      <div
        style={{
          flex: 1,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          padding: '0 24px 36px',
        }}
      >
        <div
          className="v-surface"
          style={{
            width: '100%',
            maxWidth: 400,
            padding: '28px 24px',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            textAlign: 'center',
            gap: 13,
          }}
        >
          <VaneLogo size={36} />
          <div style={{ fontSize: 16.5, fontWeight: 700, letterSpacing: '0.02em' }}>Vane</div>

          {phase === 'connecting' ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12.5, color: 'var(--text-muted)' }}>
              <Loader2 size={14} className="v-spin" style={{ color: 'var(--accent)' }} />
              <span>正在连接本地核心…</span>
            </div>
          ) : (
            <>
              <div
                style={{
                  width: '100%',
                  display: 'flex',
                  alignItems: 'flex-start',
                  gap: 8,
                  textAlign: 'left',
                  padding: '10px 12px',
                  borderRadius: 9,
                  background: 'var(--danger-soft)',
                  border: '1px solid color-mix(in srgb, var(--danger) 30%, transparent)',
                  color: 'var(--danger)',
                  fontSize: 12,
                }}
              >
                <AlertCircle size={15} style={{ flex: 'none', marginTop: 2 }} />
                <span className="selectable">{error ?? '无法连接本地核心'}</span>
              </div>
              <p style={{ margin: 0, fontSize: 11.5, color: 'var(--text-faint)', lineHeight: 1.5 }}>
                核心未启动时可以手动运行 <span className="mono">vane-core</span>，或重新执行构建脚本。
              </p>
              <Button variant="primary" onClick={onRetry}>
                <RefreshCw size={13} />
                重试连接
              </Button>
            </>
          )}
        </div>
      </div>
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
  const visible = useUIStore((state) => state.visible)
  const wasHiddenRef = useRef(false)

  const health = useSnapshotStore((state) => state.snapshot?.health ?? 'untaken')
  const takeoverEnabled = useSnapshotStore((state) => state.snapshot?.takeover.enabled ?? false)
  const takeoverMethod = useSnapshotStore((state) => state.snapshot?.takeover.method ?? 'system-proxy')

  useEffect(() => {
    if (typeof window === 'undefined' || !('__TAURI_INTERNALS__' in window)) return
    let disposed = false
    let unlisten: (() => void) | undefined
    void listen<string>('vane://theme-changed', (event) => {
      const next = event.payload === 'light' ? 'light' : 'dark'
      setTheme(next)
      document.documentElement.dataset.theme = next
    }).then((fn) => {
      if (disposed) {
        fn()
      } else {
        unlisten = fn
      }
    })
    return () => {
      disposed = true
      unlisten?.()
    }
  }, [setTheme])

  useEffect(() => {
    let cancelled = false
    const inTauriShell = typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window

    const applyResolved = (next: 'light' | 'dark') => {
      if (cancelled) return
      setTheme(next)
      document.documentElement.dataset.theme = next
    }

    const apply = () => {
      if (!inTauriShell) {
        applyResolved(resolvedTheme(themePreference))
        return
      }
      if (!isTray) {
        void invoke<string>('set_window_theme', { theme: themePreference })
          .then((resolved) => applyResolved(resolved === 'light' ? 'light' : 'dark'))
          .catch(() => applyResolved(resolvedTheme(themePreference)))
        return
      }
      if (themePreference === 'system') {
        void invoke<string>('get_system_theme')
          .then((resolved) => applyResolved(resolved === 'light' ? 'light' : 'dark'))
          .catch(() => applyResolved(resolvedTheme(themePreference)))
      } else {
        applyResolved(themePreference)
      }
    }

    apply()
    if (themePreference !== 'system') return () => { cancelled = true }
    const media = window.matchMedia('(prefers-color-scheme: dark)')
    media.addEventListener('change', apply)
    window.addEventListener('focus', apply)
    return () => {
      cancelled = true
      media.removeEventListener('change', apply)
      window.removeEventListener('focus', apply)
    }
  }, [themePreference, setTheme, isTray])

  useEffect(() => {
    if (phase !== 'ready') return
    if (typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window) {
      void invoke('set_tray_status', {
        health,
        method: takeoverMethod,
        enabled: takeoverEnabled,
      }).catch(() => {})
    }
  }, [phase, health, takeoverMethod, takeoverEnabled])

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
    resetConnection()
    try {
      const connection = await connect()
      useSnapshotStore.getState().setConnection(connection)

      const [snapshot, settings] = await Promise.all([api.snapshot(), api.settings()])
      useSnapshotStore.getState().applySnapshot(snapshot)
      useTickStore.getState().seedFromSnapshot(snapshot)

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

  // Pause 1Hz /v1/events WebSocket whenever the window is hidden or minimized to the tray,
  // and immediately refresh the snapshot when returning to the foreground.
  useEffect(() => {
    if (phase !== 'ready') return
    if (!visible) {
      wasHiddenRef.current = true
      return
    }
    if (wasHiddenRef.current) {
      wasHiddenRef.current = false
      void api
        .snapshot()
        .then((snap) => {
          useSnapshotStore.getState().applySnapshot(snap)
          useTickStore.getState().seedFromSnapshot(snap)
        })
        .catch(() => {})
    }
    const close = openEvents(
      applyEvent,
      (connected) => {
        useSnapshotStore.getState().setConnected(connected)
      },
      (conn) => {
        useSnapshotStore.getState().setConnection(conn)
      },
    )
    return close
  }, [phase, visible])

  if (phase !== 'ready') {
    return <BootScreen phase={phase} error={error} isTray={isTray} onRetry={() => setAttempt((n) => n + 1)} />
  }

  return isTray ? <TrayPanel /> : <MainWindow />
}
