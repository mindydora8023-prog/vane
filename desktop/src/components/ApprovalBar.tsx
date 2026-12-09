/**
 * Pending MCP tool approval strip.
 *
 * Non-modal so the user keeps full visibility, with Reject placed on the left
 * so a hasty scan never approves a proxy mutation by accident.
 */

import { useEffect, useState } from 'react'
import { Bot, Check, ChevronLeft, ChevronRight, Clock, X } from 'lucide-react'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, InlineCode, Pill } from './primitives'

function remainingSeconds(expiresAt: number, now: number): number {
  return Math.max(0, Math.ceil((expiresAt - now) / 1000))
}

function argumentEntries(value: unknown): [string, string][] {
  if (value === null || value === undefined) return []
  if (typeof value === 'object' && !Array.isArray(value)) {
    return Object.entries(value as Record<string, unknown>).map(([k, v]) => [k, String(v)])
  }
  return [['arg', String(value)]]
}

export function ApprovalBar() {
  const approvals = useSnapshotStore((state) => state.snapshot?.mcpApprovals)
  const showToast = useUIStore((state) => state.showToast)
  const [busyIds, setBusyIds] = useState<ReadonlySet<string>>(() => new Set())
  const [now, setNow] = useState(() => Date.now())
  const [activeId, setActiveId] = useState<string | null>(null)

  const waiting = approvals?.length ?? 0
  useEffect(() => {
    if (waiting === 0) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [waiting])

  if (!approvals || approvals.length === 0) return null

  const foundIdx = activeId ? approvals.findIndex((item) => item.id === activeId) : -1
  const safeIdx = foundIdx >= 0 ? foundIdx : 0
  const approval = approvals[safeIdx]!
  const isBusy = busyIds.has(approval.id)
  const left = remainingSeconds(approval.expiresAt, now)
  const entries = argumentEntries(approval.arguments)
  const shownEntries = entries.slice(0, 3)
  const hiddenCount = entries.length - shownEntries.length
  const fullArgsTitle = entries.map(([k, v]) => `${k}=${v}`).join(' ')

  async function decide(id: string, approve: boolean) {
    if (busyIds.has(id)) return
    setBusyIds((prev) => new Set(prev).add(id))
    try {
      await api.decideMCPApproval(id, approve)
      showToast('ok', approve ? '已允许这次调用' : '已拒绝这次调用')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '处理审批失败')
    } finally {
      setBusyIds((prev) => {
        const next = new Set(prev)
        next.delete(id)
        return next
      })
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', flex: 'none', position: 'relative' }}>
      <div
        key={approval.id}
        style={{
          display: 'flex',
          alignItems: 'center',
          gap: 10,
          flexWrap: 'wrap',
          padding: '8px max(26px, calc((100% - 1286px) / 2))',
          background: 'var(--accent-soft)',
          borderBottom: '1px solid color-mix(in srgb, var(--accent) 22%, transparent)',
          fontSize: 12.5,
          position: 'relative',
          zIndex: 2,
        }}
      >
        <Pill colour="var(--accent)" icon={<Bot size={11} />}>
          MCP 审批
        </Pill>

        {approvals.length > 1 ? (
          <div
            className="tnum"
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 2,
              fontSize: 11,
              color: 'var(--text-muted)',
              background: 'var(--surface)',
              border: '1px solid var(--border)',
              borderRadius: 999,
              padding: '1px 4px',
            }}
          >
            <button
              type="button"
              aria-label="上一条请求"
              disabled={safeIdx === 0}
              onClick={() => {
                const prev = approvals[Math.max(0, safeIdx - 1)]
                if (prev) setActiveId(prev.id)
              }}
              className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
              style={{ width: 18, height: 18 }}
            >
              <ChevronLeft size={11} />
            </button>
            <span style={{ padding: '0 3px' }}>
              {safeIdx + 1}/{approvals.length}
            </span>
            <button
              type="button"
              aria-label="下一条请求"
              disabled={safeIdx >= approvals.length - 1}
              onClick={() => {
                const next = approvals[Math.min(approvals.length - 1, safeIdx + 1)]
                if (next) setActiveId(next.id)
              }}
              className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
              style={{ width: 18, height: 18 }}
            >
              <ChevronRight size={11} />
            </button>
          </div>
        ) : null}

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

        <InlineCode>{approval.tool}</InlineCode>

        {shownEntries.map(([key, item]) => (
          <InlineCode key={key} title={`${key}=${item}`}>
            {key}={item.length > 26 ? `${item.slice(0, 24)}…` : item}
          </InlineCode>
        ))}

        {hiddenCount > 0 ? <Pill title={fullArgsTitle}>+{hiddenCount}</Pill> : null}

        <span style={{ flex: 1 }} />

        <span
          className="tnum"
          style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: 'var(--warn)', fontSize: 11.5 }}
        >
          <Clock size={12} />
          {left}s 后拒绝
        </span>
        <Button small disabled={isBusy} onClick={() => void decide(approval.id, false)}>
          <X size={12} />
          拒绝
        </Button>
        <Button
          small
          variant="primary"
          loading={isBusy}
          onClick={() => void decide(approval.id, true)}
        >
          <Check size={12} />
          允许
        </Button>
      </div>

      {/* Card Stack depth cue when multiple MCP approvals are queued */}
      {approvals.length > 1 ? (
        <div
          aria-hidden
          style={{
            height: 4,
            margin: '0 14px',
            background: 'color-mix(in srgb, var(--accent) 8%, var(--surface))',
            borderBottom: '1px solid color-mix(in srgb, var(--accent) 18%, transparent)',
            borderBottomLeftRadius: 6,
            borderBottomRightRadius: 6,
          }}
        />
      ) : null}
    </div>
  )
}
