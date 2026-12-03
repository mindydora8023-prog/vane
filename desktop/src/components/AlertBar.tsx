/**
 * The alert strip.
 *
 * An alert is the app admitting something is wrong, so it is placed above the page
 * and carries the one action that fixes it. There is no dismiss button: an alert
 * that can be dismissed without being fixed is an alert the user learns to ignore.
 * It disappears when its cause does.
 */

import { useState } from 'react'
import type { AlertView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'

/** The palette for a severity, kept to the three states the core produces. */
function tone(severity: AlertView['severity']): { fg: string; bg: string; border: string } {
  switch (severity) {
    case 'critical':
      return { fg: 'var(--danger)', bg: 'var(--danger-soft)', border: 'color-mix(in srgb, var(--danger) 32%, transparent)' }
    case 'warning':
      return { fg: 'var(--warn)', bg: 'var(--warn-soft)', border: 'color-mix(in srgb, var(--warn) 32%, transparent)' }
    default:
      return { fg: 'var(--text-muted)', bg: 'var(--surface-raised)', border: 'var(--border)' }
  }
}

/** The verb for an action, so the button says what it will do. */
function actionLabel(action: AlertView['action']): string {
  switch (action) {
    case 'repair_sysproxy':
      return '重新接管'
    case 'restart_engine':
      return '重启内核'
    case 'open_providers':
      return '去 Provider'
    case 'pick_node':
      return '选择节点'
    default:
      return ''
  }
}

export function AlertBar({ onPickRoute }: { onPickRoute?: (groupId?: string) => void }) {
  const alerts = useSnapshotStore((state) => state.snapshot?.alerts)
  const setTab = useUIStore((state) => state.setTab)
  const showToast = useUIStore((state) => state.showToast)
  const [busy, setBusy] = useState<string | null>(null)

  if (!alerts || alerts.length === 0) return null

  const run = async (alert: AlertView) => {
    switch (alert.action) {
      case 'repair_sysproxy':
      case 'restart_engine': {
        setBusy(alert.code)
        try {
          await api.repair()
          showToast('ok', '已重新接管系统代理')
        } catch (error) {
          showToast('error', error instanceof Error ? error.message : '修复失败')
        } finally {
          setBusy(null)
        }
        return
      }
      case 'open_providers':
        setTab('providers')
        return
      case 'pick_node':
        onPickRoute?.(alert.groupId)
        return
      default:
        return
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 1, borderBottom: '1px solid var(--border)' }}>
      {alerts.map((alert) => {
        const t = tone(alert.severity)
        const label = actionLabel(alert.action)
        return (
          <div
            key={alert.code}
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 8,
              padding: '5px 12px',
              background: t.bg,
              borderBottom: `1px solid ${t.border}`,
              fontSize: 12,
            }}
          >
            <span
              aria-hidden
              style={{ width: 6, height: 6, borderRadius: '50%', background: t.fg, flex: 'none' }}
            />
            <span style={{ color: t.fg, flex: '1 1 auto', minWidth: 0 }} className="selectable">
              {alert.message}
            </span>
            {label ? (
              <button
                type="button"
                onClick={() => void run(alert)}
                disabled={busy === alert.code}
                style={{
                  padding: '1px 7px',
                  fontSize: 11,
                  borderRadius: 4,
                  cursor: busy === alert.code ? 'default' : 'pointer',
                  background: 'transparent',
                  color: t.fg,
                  border: `1px solid ${t.border}`,
                  opacity: busy === alert.code ? 0.55 : 1,
                  whiteSpace: 'nowrap',
                }}
              >
                {busy === alert.code ? '处理中…' : label}
              </button>
            ) : null}
          </div>
        )
      })}
    </div>
  )
}
