/**
 * Pending MCP tool approval strip.
 *
 * Non-modal so the user keeps full visibility, with Reject placed on the left
 * so a hasty scan never approves a proxy mutation by accident.
 */

import { useEffect, useState } from 'react'
import { Bot, Check, Clock, X } from 'lucide-react'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Pill } from './primitives'

function remainingSeconds(expiresAt: number, now: number): number {
  return Math.max(0, Math.ceil((expiresAt - now) / 1000))
}

function shortArguments(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'object') {
    const entries = Object.entries(value as Record<string, unknown>)
    if (entries.length === 0) return ''
    return entries.map(([key, item]) => `${key}=${String(item)}`).join(' ')
  }
  return String(value)
}

export function ApprovalBar() {
  const approvals = useSnapshotStore((state) => state.snapshot?.mcpApprovals)
  const showToast = useUIStore((state) => state.showToast)
  const [busy, setBusy] = useState<string | null>(null)
  const [now, setNow] = useState(() => Date.now())

  const waiting = approvals?.length ?? 0
  useEffect(() => {
    if (waiting === 0) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [waiting])

  if (!approvals || approvals.length === 0) return null

  async function decide(id: string, approve: boolean) {
    setBusy(id)
    try {
      await api.decideMCPApproval(id, approve)
      showToast('ok', approve ? '已允许这次调用' : '已拒绝这次调用')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '处理审批失败')
    } finally {
      setBusy(null)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', flex: 'none' }}>
      {approvals.map((approval) => {
        const left = remainingSeconds(approval.expiresAt, now)
        const args = shortArguments(approval.arguments)
        return (
          <div
            key={approval.id}
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 10,
              flexWrap: 'wrap',
              padding: '7px 20px',
              background: 'var(--accent-soft)',
              borderBottom: '1px solid color-mix(in srgb, var(--accent) 22%, transparent)',
              fontSize: 12.5,
            }}
          >
            <Pill colour="var(--accent)" icon={<Bot size={11} />}>
              MCP 请求
            </Pill>
            <span
              style={{
                fontWeight: 600,
                minWidth: 0,
                maxWidth: 260,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {approval.summary || approval.tool}
            </span>
            <span
              className="mono selectable"
              style={{
                color: 'var(--text-muted)',
                fontSize: 11.5,
                minWidth: 0,
                maxWidth: 180,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {approval.tool}
            </span>
            {args ? (
              <span
                className="mono selectable"
                style={{
                  color: 'var(--text-faint)',
                  fontSize: 11,
                  maxWidth: 280,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {args}
              </span>
            ) : null}
            <span style={{ flex: 1 }} />
            <span
              className="tnum"
              style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: 'var(--warn)', fontSize: 11.5 }}
            >
              <Clock size={12} />
              {left}s 后拒绝
            </span>
            <Button small disabled={busy === approval.id} onClick={() => void decide(approval.id, false)}>
              <X size={12} />
              拒绝
            </Button>
            <Button small variant="primary" disabled={busy === approval.id} onClick={() => void decide(approval.id, true)}>
              <Check size={12} />
              允许
            </Button>
          </div>
        )
      })}
    </div>
  )
}
