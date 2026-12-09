/**
 * The alert strip pinned above the workspace: visible across all tabs and
 * dismisses automatically only when its underlying cause resolves.
 */

import { useState } from 'react'
import { AlertTriangle, Info, ShieldAlert } from 'lucide-react'
import type { AlertView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button } from './primitives'

function tone(severity: AlertView['severity']): { fg: string; bg: string; border: string } {
  switch (severity) {
    case 'critical':
      return {
        fg: 'var(--danger)',
        bg: 'var(--danger-soft)',
        border: 'color-mix(in srgb, var(--danger) 30%, transparent)',
      }
    case 'warning':
      return {
        fg: 'var(--warn)',
        bg: 'var(--warn-soft)',
        border: 'color-mix(in srgb, var(--warn) 30%, transparent)',
      }
    default:
      return {
        fg: 'var(--text-muted)',
        bg: 'var(--surface-raised)',
        border: 'var(--border)',
      }
  }
}

function actionLabel(action: AlertView['action']): string {
  switch (action) {
    case 'repair_sysproxy':
      return '重新接管'
    case 'restart_engine':
      return '重启内核'
    case 'open_providers':
      return '前往订阅源'
    case 'pick_node':
      return '选择节点'
    default:
      return ''
  }
}

function SeverityIcon({ severity, color }: { severity: AlertView['severity']; color: string }) {
  if (severity === 'critical') return <ShieldAlert size={14} style={{ color, flex: 'none' }} />
  if (severity === 'warning') return <AlertTriangle size={14} style={{ color, flex: 'none' }} />
  return <Info size={14} style={{ color, flex: 'none' }} />
}

export function AlertBar({ onPickRoute }: { onPickRoute?: (groupId?: string) => void }) {
  const alerts = useSnapshotStore((state) => state.snapshot?.alerts)
  const setTab = useUIStore((state) => state.setTab)
  const showToast = useUIStore((state) => state.showToast)
  const [busy, setBusy] = useState<string | null>(null)

  if (!alerts || alerts.length === 0) return null

  const run = async (alert: AlertView) => {
    switch (alert.action) {
      case 'repair_sysproxy': {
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
      case 'restart_engine': {
        setBusy(alert.code)
        try {
          const takeover = useSnapshotStore.getState().snapshot?.takeover
          await api.setTakeover(takeover?.enabled ?? true, takeover?.method)
          showToast('ok', '已触发内核重启与重载')
        } catch (error) {
          showToast('error', error instanceof Error ? error.message : '重启内核失败')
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
    <div style={{ display: 'flex', flexDirection: 'column', flex: 'none' }}>
      {alerts.map((alert) => {
        const t = tone(alert.severity)
        const label = actionLabel(alert.action)
        return (
          <div
            key={alert.code}
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 9,
              padding: '7px max(26px, calc((100% - 1286px) / 2))',
              background: t.bg,
              borderBottom: `1px solid ${t.border}`,
              fontSize: 12.5,
            }}
          >
            <SeverityIcon severity={alert.severity} color={t.fg} />
            <span style={{ color: 'var(--text)', flex: '1 1 auto', minWidth: 0 }} className="selectable">
              {alert.message}
            </span>
            {label ? (
              <Button
                small
                variant={alert.severity === 'critical' ? 'danger' : 'default'}
                loading={busy === alert.code}
                onClick={() => void run(alert)}
              >
                {label}
              </Button>
            ) : null}
          </div>
        )
      })}
    </div>
  )
}
