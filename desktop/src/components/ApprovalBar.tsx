/**
 * The approval banner: one MCP tool call waiting for a person.
 *
 * It sits directly under the alert strip rather than in a modal, for two reasons. A modal
 * would block the window a user is working in, and this request has a deadline - it will
 * be refused on its own. A strip says "this is waiting" without taking the screen away.
 *
 * Three details that are not decoration:
 *
 *   The countdown is real. The core refuses the request at its deadline, so a banner that
 *   showed nothing would be a button that sometimes fails for no visible reason.
 *
 *   Reject comes first. A person scanning a banner hits the left button; making that the
 *   safe one means a misclick does not change the proxy.
 *
 *   The arguments are already redacted. The core removes the secrets before the request
 *   reaches here, so this component never has a passphrase to accidentally show.
 */

import { useEffect, useState } from 'react'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Pill } from './primitives'

/** remainingSeconds is how long a request has left, floor'd and never below zero. */
function remainingSeconds(expiresAt: number, now: number): number {
  return Math.max(0, Math.ceil((expiresAt - now) / 1000))
}

/** shortArguments renders the redacted call in one line, if there is one. */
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
  // Answering in flight, so a second click cannot send a second decision: the core
  // refuses the second one, and the resulting error would look like a failure.
  const [busy, setBusy] = useState<string | null>(null)
  // The clock only ticks while there is something to count down. A permanent interval
  // would be a repaint every second for a component that usually has nothing to show.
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
      // A request that expired between the paint and the click is normal, and the message
      // says so rather than looking like a bug.
      showToast('error', error instanceof Error ? error.message : '处理审批失败')
    } finally {
      setBusy(null)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
      {approvals.map((approval) => {
        const left = remainingSeconds(approval.expiresAt, now)
        const args = shortArguments(approval.arguments)
        return (
          <div
            key={approval.id}
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 8,
              padding: '5px 12px',
              background: 'var(--accent-soft)',
              borderBottom: '1px solid var(--border)',
              fontSize: 11.5,
            }}
          >
            <Pill colour="var(--accent)">MCP</Pill>
            <span style={{ fontWeight: 600 }}>{approval.summary || approval.tool}</span>
            <span className="selectable" style={{ color: 'var(--text-faint)', fontSize: 10.5 }}>
              {approval.tool}
            </span>
            {args ? (
              <span
                className="selectable tnum"
                style={{
                  color: 'var(--text-muted)',
                  fontSize: 10.5,
                  maxWidth: 260,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {args}
              </span>
            ) : null}
            <span style={{ flex: 1 }} />
            <span className="tnum" style={{ color: 'var(--warn)', fontSize: 10.5 }}>
              {left}s 后自动拒绝
            </span>
            <Button small disabled={busy === approval.id} onClick={() => void decide(approval.id, false)}>
              拒绝
            </Button>
            <Button small disabled={busy === approval.id} onClick={() => void decide(approval.id, true)}>
              允许
            </Button>
          </div>
        )
      })}
    </div>
  )
}
