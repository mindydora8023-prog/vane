/**
 * The tray popover: 360x480, one screen, no scrolling to reach the switch.
 *
 * This window exists so the common case - "is it on, and can I change node" - costs
 * one click instead of restoring a 1280px window. Everything here is sized for the
 * logical box: the shell converts it to 540x720 physical at 150%, and a layout that
 * assumed the physical size would overflow.
 *
 * The two footer buttons are the shell's window commands, not API calls: hiding the
 * popover and quitting are things only the shell may do.
 */

import { useMemo, useState, type CSSProperties } from 'react'
import { invoke } from '@tauri-apps/api/core'
import { TargetAuto, TargetFallback, type Policy, type ProxyMode, type RouteView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import { Button, Pill, StatusDot, formatBytes, formatRate, healthLabel } from '../components/primitives'

const MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
]

const POLICY_LABEL: Record<Policy, string> = {
  auto: '自动',
  fallback: '故障转移',
  fixed: '固定',
}

/** callingShell is false in a plain browser, where the window commands do not exist. */
function callingShell(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

/** TrayLiveMetrics is the only tick subscriber in the popover. */
function TrayLiveMetrics() {
  const down = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.downBps ?? 0
  })
  const up = useTickStore((state) => {
    const last = state.speedRing[state.speedRing.length - 1]
    return last?.upBps ?? 0
  })
  const counters = useTickStore((state) => state.counters)

  return (
    <div
      style={{
        display: 'grid',
        gridTemplateColumns: '1fr 1fr 1fr',
        gap: 1,
        borderBottom: '1px solid var(--border)',
        background: 'var(--border)',
      }}
    >
      {[
        { label: '下载', value: formatRate(down) },
        { label: '上传', value: formatRate(up) },
        { label: '今日', value: formatBytes(counters?.downToday ?? 0) },
      ].map((cell) => (
        <div
          key={cell.label}
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 1,
            padding: '5px 8px',
            background: 'var(--surface)',
          }}
        >
          <span style={{ fontSize: 9.5, color: 'var(--text-faint)' }}>{cell.label}</span>
          <span className="tnum" style={{ fontSize: 11.5 }}>
            {cell.value}
          </span>
        </div>
      ))}
    </div>
  )
}

export function TrayPanel() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const connected = useSnapshotStore((state) => state.connected)
  const showToast = useUIStore((state) => state.showToast)

  const [busy, setBusy] = useState<string | null>(null)

  // The default group: the one named `default` if it is a proxy group, else the first
  // proxy group. A popover that has to ask which group you meant is not a quick panel.
  const group = useMemo<RouteView | null>(() => {
    const routes = snapshot?.routes ?? []
    const preferred = routes.find((route) => route.id === 'default' && route.action === 'proxy')
    return preferred ?? routes.find((route) => route.action === 'proxy') ?? null
  }, [snapshot?.routes])

  const act = async (key: string, action: () => Promise<unknown>, ok?: string) => {
    setBusy(key)
    try {
      await action()
      if (ok) showToast('ok', ok)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '操作失败')
    } finally {
      setBusy(null)
    }
  }

  const openMain = () => {
    if (!callingShell()) return
    void invoke('show_main_window')
    void invoke('hide_tray_window')
  }

  const quit = () => {
    if (!callingShell()) return
    void invoke('quit_app')
  }

  if (!snapshot) {
    return (
      <div
        style={{
          height: '100vh',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          justifyContent: 'center',
          gap: 6,
          background: 'var(--bg)',
        }}
      >
        <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>Vane</span>
        <span style={{ fontSize: 11, color: 'var(--text-faint)' }}>正在读取状态…</span>
      </div>
    )
  }

  const { takeover, mode, health } = snapshot

  return (
    <div
      style={{
        height: '100vh',
        display: 'flex',
        flexDirection: 'column',
        background: 'var(--bg)',
        overflow: 'hidden',
      }}
    >
      {/* Header: state, mode, and the switch. */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          alignItems: 'center',
          gap: 7,
          padding: '7px 9px',
          borderBottom: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <StatusDot health={health} pulse={connected} />
        <span style={{ fontSize: 12, fontWeight: 600 }}>{healthLabel(health)}</span>
        <Pill>{mode === 'rule' ? '规则' : mode === 'global' ? '全局' : '直连'}</Pill>
        {takeover.noSystemProxy ? (
          <Pill colour="var(--warn)" title="开发模式：不会改写本机系统代理">
            安全调试
          </Pill>
        ) : null}
        <span style={{ flex: '1 1 auto' }} />
        <Button
          small
          variant={takeover.enabled ? 'default' : 'primary'}
          disabled={busy === 'takeover'}
          onClick={() => void act('takeover', () => api.setTakeover(!takeover.enabled), takeover.enabled ? '已停止接管' : '已开始接管')}
        >
          {takeover.enabled ? '停止' : '接管'}
        </Button>
      </div>

      <TrayLiveMetrics />

      {/* Mode: three buttons, because these are the three the engine has. */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          gap: 0,
          padding: '7px 9px',
          borderBottom: '1px solid var(--border)',
        }}
      >
        <div style={{ display: 'flex', flex: '1 1 auto', border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}>
          {MODES.map((option) => {
            const active = mode === option.value
            return (
              <button
                key={option.value}
                type="button"
                disabled={busy === `mode:${option.value}`}
                onClick={() => void act(`mode:${option.value}`, () => api.setMode(option.value))}
                style={{
                  flex: 1,
                  padding: '2px 0',
                  fontSize: 11,
                  cursor: 'pointer',
                  background: active ? 'var(--accent-soft)' : 'transparent',
                  color: active ? 'var(--accent)' : 'var(--text-muted)',
                  border: 'none',
                  borderRight: option.value === 'direct' ? 'none' : '1px solid var(--border)',
                  fontWeight: active ? 600 : 400,
                }}
              >
                {option.label}
              </button>
            )
          })}
        </div>
      </div>

      {/* The quick selector. */}
      <div style={{ flex: '1 1 auto', minHeight: 0, display: 'flex', flexDirection: 'column' }}>
        {group ? (
          <>
            <div
              style={{
                flex: 'none',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 6,
                padding: '6px 9px',
                borderBottom: '1px solid var(--border)',
              }}
            >
              <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>{group.name}</span>
              <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>{POLICY_LABEL[group.policy]}</span>
            </div>

            <div style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto' }}>
              {[
                { target: TargetAuto, name: '自动测速', detail: '延迟最低' },
                { target: TargetFallback, name: '故障转移', detail: '第一个可用' },
              ].map((row) => {
                const active = group.currentNode === row.target
                return (
                  <button
                    key={row.target}
                    type="button"
                    disabled={busy === row.target}
                    onClick={() => void act(row.target, () => api.selectNode(group.id, row.target))}
                    style={rowStyle(active)}
                  >
                    <span style={{ display: 'flex', flexDirection: 'column', gap: 0, minWidth: 0 }}>
                      <span style={{ fontSize: 11.5, color: active ? 'var(--accent)' : 'var(--text)' }}>{row.name}</span>
                      <span style={{ fontSize: 9.5, color: 'var(--text-faint)' }}>{row.detail}</span>
                    </span>
                    {active ? <Pill colour="var(--accent)">当前</Pill> : null}
                  </button>
                )
              })}

              {/* The first handful of nodes: enough to fix a bad exit by hand without
                  turning the popover into a second node list. */}
              {group.nodes.slice(0, 40).map((node) => {
                const active = group.currentNode === node.name
                return (
                  <button
                    key={node.name}
                    type="button"
                    disabled={busy === node.name || node.failed}
                    onClick={() => void act(node.name, () => api.selectNode(group.id, node.name))}
                    style={rowStyle(active)}
                  >
                    <span
                      style={{
                        fontSize: 11.5,
                        color: active ? 'var(--accent)' : node.failed ? 'var(--text-faint)' : 'var(--text)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {node.name}
                    </span>
                    <span className="tnum" style={{ fontSize: 10, color: 'var(--text-faint)', flex: 'none' }}>
                      {node.delay > 0 ? `${node.delay}ms` : '—'}
                    </span>
                  </button>
                )
              })}

              {group.nodes.length === 0 ? (
                <p style={{ margin: 0, padding: '14px 9px', fontSize: 11, color: 'var(--text-faint)' }}>
                  这个路由组还没有节点。
                </p>
              ) : null}
            </div>
          </>
        ) : (
          <p style={{ margin: 0, padding: '14px 9px', fontSize: 11, color: 'var(--text-faint)' }}>
            还没有可用的代理路由组。
          </p>
        )}
      </div>

      {/* Footer: the two window commands. */}
      <div
        style={{
          flex: 'none',
          display: 'flex',
          gap: 6,
          padding: '7px 9px',
          borderTop: '1px solid var(--border)',
          background: 'var(--surface)',
        }}
      >
        <Button small onClick={openMain} disabled={!callingShell()} title={callingShell() ? undefined : '仅在桌面应用中可用'}>
          打开主窗口
        </Button>
        <span style={{ flex: '1 1 auto' }} />
        <Button small variant="ghost" onClick={quit} disabled={!callingShell()} title={callingShell() ? undefined : '仅在桌面应用中可用'}>
          退出 Vane
        </Button>
      </div>
    </div>
  )
}

/** rowStyle is the one row look in the popover's selector. */
function rowStyle(active: boolean): CSSProperties {
  return {
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 6,
    width: '100%',
    padding: '4px 9px',
    textAlign: 'left',
    background: active ? 'var(--accent-soft)' : 'transparent',
    border: 'none',
    borderBottom: '1px solid var(--border)',
    cursor: 'pointer',
  }
}
