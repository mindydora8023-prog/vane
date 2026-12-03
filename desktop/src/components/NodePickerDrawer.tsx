/**
 * The node picker.
 *
 * A route group needs one control that does everything to it: pick a policy, pick a
 * node, lock the exit. Splitting those across three screens is how a proxy client
 * ends up with a settings page nobody can map back to the traffic they see.
 *
 * The drawer reads the group from the snapshot and the live node from the tick store,
 * so an open drawer with a stable route does not repaint on every tick - only the one
 * line that shows the delay does.
 */

import { useCallback, useEffect, useMemo, useState } from 'react'
import { TargetAuto, TargetFallback, type Policy, type RouteView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import { Button, Pill, formatDelay, inputStyle } from './primitives'

/** The live line: node and delay, subscribed to the smallest slice available. */
function LiveNode({ routeId, fallbackNode }: { routeId: string; fallbackNode: string }) {
  const live = useTickStore((state) => state.routeNodes[routeId])
  const node = live?.node ?? fallbackNode
  const delay = live?.delay ?? 0
  return (
    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
      <span className="selectable" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
        {node || '未选择'}
      </span>
      <span className="tnum" style={{ color: 'var(--text-faint)', fontSize: 11 }}>
        {formatDelay(delay)}
      </span>
    </span>
  )
}

const POLICIES: { value: Policy; label: string; hint: string }[] = [
  { value: 'auto', label: '自动', hint: '每秒测速，取最快的一个' },
  { value: 'fallback', label: '故障转移', hint: '按顺序尝试，直到一个可用' },
  { value: 'fixed', label: '固定', hint: '只使用选定的节点' },
]

export function NodePickerDrawer({ route, onClose }: { route: RouteView; onClose: () => void }) {
  // The snapshot is the source of truth for the group, so a selection is reflected
  // even if it was made from another window or the CLI.
  const current = useSnapshotStore((state) => state.snapshot?.routes.find((r) => r.id === route.id) ?? route)
  const showToast = useUIStore((state) => state.showToast)
  const [filter, setFilter] = useState('')
  const [busy, setBusy] = useState<string | null>(null)
  const [testing, setTesting] = useState(false)

  /**
   * runSpeedTest measures this group's nodes.
   *
   * The results come back through the snapshot, not as a return value: a node's verdict
   * belongs to the group, and the list has to repaint with badges rather than with a
   * one-off message.
   */
  const runSpeedTest = useCallback(async () => {
    setTesting(true)
    try {
      await api.probeSpeed(current.id)
      showToast('ok', '测速完成')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '测速失败')
    } finally {
      setTesting(false)
    }
  }, [current.id, showToast])

  /** probeExit asks where one node appears from, through Cloudflare's trace. */
  const probeExit = async (node: string) => {
    setBusy(`exit:${node}`)
    try {
      const result = await api.probeExit(node)
      // The answer can be a guess from the name, and saying which is the difference
      // between information and a plausible-looking error.
      const where = result.country
        ? `${result.country}${result.colo ? ` · ${result.colo}` : ''}${result.ip ? ` · ${result.ip}` : ''}`
        : '未知'
      showToast('ok', result.source === 'probe' ? `出口 ${where}` : `出口推测 ${where}（未实测）`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '出口探测失败')
    } finally {
      setBusy(null)
    }
  }

  // Escape closes, which is the reflex for a drawer.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  const nodes = useMemo(() => {
    const needle = filter.trim().toLowerCase()
    if (!needle) return current.nodes
    return current.nodes.filter(
      (node) =>
        node.name.toLowerCase().includes(needle) ||
        (node.provider ?? '').toLowerCase().includes(needle),
    )
  }, [current.nodes, filter])

  const select = async (target: string) => {
    setBusy(target)
    try {
      await api.selectNode(current.id, target)
      showToast('ok', `已切换到 ${target === TargetAuto ? '自动测速' : target === TargetFallback ? '故障转移' : target}`)
      onClose()
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换节点失败')
    } finally {
      setBusy(null)
    }
  }

  const setPolicy = async (policy: Policy) => {
    setBusy(`policy:${policy}`)
    try {
      await api.setPolicy(current.id, policy)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修改策略失败')
    } finally {
      setBusy(null)
    }
  }

  const setLock = async (locked: boolean) => {
    setBusy('lock')
    try {
      const result = await api.setLock(current.id, locked)
      // The warning is the honest half: the lock was recorded, and it cannot be kept
      // under a system proxy. Saying "locked" here without it would be a lie.
      if (result.warning) showToast('error', result.warning)
      else showToast('ok', locked ? '已锁定出口' : '已解除锁定')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修改锁定失败')
    } finally {
      setBusy(null)
    }
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`${current.name} 节点选择`}
      style={{ position: 'fixed', inset: 0, zIndex: 40, display: 'flex', justifyContent: 'flex-end' }}
    >
      <div
        onClick={onClose}
        style={{ position: 'absolute', inset: 0, background: 'rgb(0 0 0 / 0.42)' }}
        aria-hidden
      />
      <div
        style={{
          position: 'relative',
          width: 380,
          maxWidth: '100%',
          height: '100%',
          display: 'flex',
          flexDirection: 'column',
          background: 'var(--surface)',
          borderLeft: '1px solid var(--border-strong)',
        }}
      >
        <header
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 8,
            padding: '9px 12px',
            borderBottom: '1px solid var(--border)',
          }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
            <span style={{ fontSize: 12, fontWeight: 600 }}>{current.name}</span>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
              <LiveNode routeId={current.id} fallbackNode={current.currentNode} />
            </span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
            <Button
              small
              disabled={testing}
              title="对这个路由组的节点测速。站点返回 401/403 会标记为「拒绝」，而不是失败。"
              onClick={runSpeedTest}
            >
              {testing ? '测速中…' : '测速'}
            </Button>
            <Button small variant="ghost" onClick={onClose} title="关闭">
              关闭
            </Button>
          </div>
        </header>
        <div style={{ padding: '9px 12px', borderBottom: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 9 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>策略</span>
            <div style={{ display: 'flex', gap: 0, border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}>
              {POLICIES.map((policy) => {
                const active = current.policy === policy.value
                return (
                  <button
                    key={policy.value}
                    type="button"
                    title={policy.hint}
                    onClick={() => void setPolicy(policy.value)}
                    disabled={busy === `policy:${policy.value}`}
                    style={{
                      flex: 1,
                      padding: '3px 0',
                      fontSize: 11,
                      cursor: 'pointer',
                      background: active ? 'var(--accent-soft)' : 'transparent',
                      color: active ? 'var(--accent)' : 'var(--text-muted)',
                      border: 'none',
                      borderRight: policy.value === 'fixed' ? 'none' : '1px solid var(--border)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    {policy.label}
                  </button>
                )
              })}
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, cursor: 'pointer', fontSize: 11 }}>
              <input
                type="checkbox"
                checked={current.locked}
                onChange={(event) => void setLock(event.target.checked)}
                disabled={busy === 'lock'}
              />
              <span>锁定出口</span>
            </label>
            {current.locked ? (
              current.lockEffective ? (
                <Pill colour="var(--ok)">已锁定</Pill>
              ) : (
                <Pill colour="var(--warn)" title={current.lockWarning}>
                  锁定未生效
                </Pill>
              )
            ) : null}
          </div>

          {current.locked && !current.lockEffective ? (
            <p style={{ margin: 0, fontSize: 10.5, lineHeight: 1.5, color: 'var(--warn)' }}>
              {current.lockWarning ??
                '系统代理模式下无法保证出口锁定：应用可以绕过代理直连。改为 TUN 模式后才会全量生效。'}
            </p>
          ) : null}

          <input
            style={inputStyle}
            placeholder="搜索节点或 Provider…"
            value={filter}
            onChange={(event) => setFilter(event.target.value)}
          />
        </div>

        <div style={{ flex: '1 1 auto', overflowY: 'auto' }}>
          {[
            {
              target: TargetAuto,
              name: '自动测速',
              detail: '延迟最低的可用节点',
              delay: 0,
              failed: false,
              selected: current.currentNode === TargetAuto,
            },
            {
              target: TargetFallback,
              name: '故障转移',
              detail: '按顺序取第一个可用节点',
              delay: 0,
              failed: false,
              selected: current.currentNode === TargetFallback,
            },
          ].map((row) => (
            <button
              key={row.target}
              type="button"
              onClick={() => void select(row.target)}
              disabled={busy === row.target}
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                width: '100%',
                padding: '6px 12px',
                textAlign: 'left',
                background: row.selected ? 'var(--accent-soft)' : 'transparent',
                border: 'none',
                borderBottom: '1px solid var(--border)',
                cursor: 'pointer',
              }}
            >
              <span style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
                <span style={{ fontSize: 12, color: row.selected ? 'var(--accent)' : 'var(--text)' }}>{row.name}</span>
                <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>{row.detail}</span>
              </span>
              {row.selected ? <Pill colour="var(--accent)">当前</Pill> : null}
            </button>
          ))}

          {nodes.length === 0 ? (
            <p style={{ padding: '16px 12px', margin: 0, fontSize: 11.5, color: 'var(--text-faint)' }}>
              {current.nodes.length === 0 ? '这个路由组还没有节点；先在 Provider 页添加订阅。' : '没有匹配的节点。'}
            </p>
          ) : null}

          {nodes.map((node) => {
            const selected = current.currentNode === node.name
            return (
              <button
                key={node.name}
                type="button"
                onClick={() => void select(node.name)}
                disabled={busy === node.name}
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 8,
                  width: '100%',
                  padding: '5px 12px',
                  textAlign: 'left',
                  background: selected ? 'var(--accent-soft)' : 'transparent',
                  border: 'none',
                  borderBottom: '1px solid var(--border)',
                  cursor: 'pointer',
                }}
              >
                <span style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                  <span
                    style={{
                      fontSize: 12,
                      color: selected ? 'var(--accent)' : 'var(--text)',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {node.name}
                  </span>
                  {node.provider ? <Pill>{node.provider}</Pill> : null}
                  {/* A refusal is not a failure: the node reached the site and the site
                      said no. Showing it as 失败 would send a user replacing a node that
                      works for everything else. */}
                  {node.refused ? (
                    <Pill colour="var(--warn)" title="站点拒绝该节点位置；节点本身可用">
                      {node.httpStatus || 403} 拒绝
                    </Pill>
                  ) : node.failed ? (
                    <Pill colour="var(--danger)">失败</Pill>
                  ) : null}
                  {node.exitCountry ? (
                    <Pill
                      title={node.exitSource === 'probe' ? 'Cloudflare 实测出口' : '按节点名称推测，未实测'}
                    >
                      {node.exitCountry}
                      {node.exitColo ? `·${node.exitColo}` : ''}
                    </Pill>
                  ) : null}
                </span>
                <span style={{ display: 'flex', alignItems: 'center', gap: 5, flex: 'none' }}>
                  <span className="tnum" style={{ fontSize: 11, color: 'var(--text-faint)' }}>
                    {formatDelay(node.delay)}
                  </span>
                  <button
                    type="button"
                    title="通过 Cloudflare 实测该节点的出口"
                    disabled={busy === `exit:${node.name}`}
                    onClick={(event) => {
                      // The row itself selects the node; this button must not.
                      event.stopPropagation()
                      void probeExit(node.name)
                    }}
                    style={{
                      border: 'none',
                      background: 'transparent',
                      color: 'var(--text-faint)',
                      cursor: 'pointer',
                      fontSize: 10,
                      padding: 0,
                      lineHeight: 1,
                    }}
                  >
                    出口
                  </button>
                </span>
              </button>
            )
          })}
        </div>
      </div>
    </div>
  )
}
