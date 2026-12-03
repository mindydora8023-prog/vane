/**
 * The overview: what is happening right now, and the two controls a user reaches for.
 *
 * The layout is a fixed top strip and a filling route matrix, because the window is
 * a fixed 1280x800 and a page that scrolls to reach its own controls is a page that
 * hides them.
 *
 * The render budget is the design here. Three components read live ticks - the speed
 * strip, one cell per route - and everything else reads only the snapshot, which
 * changes when the user changes something. That is why the provider strip and the
 * route names do not repaint sixty times a minute.
 */

import { memo, useMemo, useState } from 'react'
import type { Action, Policy, ProxyMode, RouteView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import { NodePickerDrawer } from '../components/NodePickerDrawer'
import {
  Button,
  Empty,
  Pill,
  Sparkline,
  StatusDot,
  healthLabel,
  formatBytes,
  formatRate,
  formatExpiry,
  quotaPercent,
} from '../components/primitives'

const ACTION_LABEL: Record<Action, string> = {
  proxy: '代理',
  direct: '直连',
  reject: '拒绝',
}

const ACTION_COLOUR: Record<Action, string> = {
  proxy: 'var(--accent)',
  direct: 'var(--text-muted)',
  reject: 'var(--danger)',
}

const POLICY_LABEL: Record<Policy, string> = {
  auto: '自动',
  fallback: '故障转移',
  fixed: '固定',
}

const MODES: { value: ProxyMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' },
]

/**
 * LiveSpeedStrip is the only component in the top strip that reads ticks.
 *
 * It is memoized on the values it renders, so a snapshot change elsewhere re-renders
 * the strip's parent without touching the SVG.
 */
const LiveSpeedStrip = memo(function LiveSpeedStrip({ paused }: { paused: boolean }) {
  const ring = useTickStore((state) => state.speedRing)
  const counters = useTickStore((state) => state.counters)
  const last = ring.length > 0 ? ring[ring.length - 1] : undefined

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 14 }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
        <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>下载 / 上传</span>
        <span className="tnum" style={{ fontSize: 12 }}>
          <span style={{ color: 'var(--accent)' }}>↓ {formatRate(last?.downBps ?? 0)}</span>
          <span style={{ color: 'var(--text-faint)', margin: '0 4px' }}>·</span>
          <span style={{ color: 'var(--text-muted)' }}>↑ {formatRate(last?.upBps ?? 0)}</span>
        </span>
      </div>
      {/* A hidden window passes an empty ring, which draws the placeholder rather
          than an animation the GPU has to keep waking up for. */}
      <Sparkline points={paused ? [] : ring} width={190} height={30} />
      <div style={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
        <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>今日 / 连接</span>
        <span className="tnum" style={{ fontSize: 12 }}>
          {formatBytes(counters?.downToday ?? 0)}
          <span style={{ color: 'var(--text-faint)', margin: '0 4px' }}>·</span>
          {counters?.activeConns ?? 0}
        </span>
      </div>
    </div>
  )
})

/** ProviderStrip reads only the snapshot's providers: a tick cannot repaint it. */
const ProviderStrip = memo(function ProviderStrip({ onOpen }: { onOpen: () => void }) {
  const providers = useSnapshotStore((state) => state.snapshot?.providers ?? [])
  const enabled = providers.filter((provider) => provider.enabled)

  if (enabled.length === 0) {
    return (
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 10,
          padding: '7px 10px',
          border: '1px solid var(--border)',
          borderRadius: 6,
          background: 'var(--surface)',
        }}
      >
        <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>还没有启用中的 Provider。</span>
        <Button small onClick={onOpen}>
          添加订阅
        </Button>
      </div>
    )
  }

  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
      {enabled.map((provider) => {
        const percent = quotaPercent(provider.usage.used, provider.usage.total)
        return (
          <div
            key={provider.id}
            title={provider.lastError ?? provider.url ?? provider.name}
            style={{
              flex: '1 1 190px',
              minWidth: 170,
              display: 'flex',
              flexDirection: 'column',
              gap: 3,
              padding: '6px 9px',
              border: '1px solid var(--border)',
              borderRadius: 6,
              background: 'var(--surface)',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 6 }}>
              <span
                style={{
                  fontSize: 11.5,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {provider.name}
              </span>
              <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)', flex: 'none' }}>
                {provider.nodeCount} 节点
              </span>
            </div>
            <div style={{ height: 3, borderRadius: 2, background: 'var(--surface-hover)', overflow: 'hidden' }}>
              <div
                style={{
                  width: `${percent}%`,
                  height: '100%',
                  background: percent >= 90 ? 'var(--danger)' : percent >= 70 ? 'var(--warn)' : 'var(--accent)',
                }}
              />
            </div>
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                gap: 6,
                fontSize: 10,
                color: 'var(--text-faint)',
              }}
              className="tnum"
            >
              <span>
                {provider.usage.total > 0
                  ? `${formatBytes(provider.usage.used)} / ${formatBytes(provider.usage.total)}`
                  : '无流量信息'}
              </span>
              <span>{formatExpiry(provider.usage.expireAt)}</span>
            </div>
          </div>
        )
      })}
    </div>
  )
})

/** RouteLiveCell is one route's live node, subscribed to exactly that route. */
const RouteLiveCell = memo(function RouteLiveCell({
  routeId,
  fallbackNode,
  fallbackDelay,
  fallbackFailed,
}: {
  routeId: string
  fallbackNode: string
  fallbackDelay: number
  fallbackFailed: number
}) {
  const live = useTickStore((state) => state.routeNodes[routeId])
  const node = live?.node ?? fallbackNode
  const delay = live?.delay ?? fallbackDelay
  const failed = live?.failedNodes ?? fallbackFailed

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
      <span
        style={{
          fontSize: 11.5,
          color: node ? 'var(--text)' : 'var(--text-faint)',
          overflow: 'hidden',
          textOverflow: 'ellipsis',
          whiteSpace: 'nowrap',
        }}
        className="selectable"
      >
        {node || '未选择'}
      </span>
      {delay > 0 ? (
        <span
          className="tnum"
          style={{
            fontSize: 10.5,
            color: delay < 200 ? 'var(--ok)' : delay < 500 ? 'var(--warn)' : 'var(--danger)',
            flex: 'none',
          }}
        >
          {delay}ms
        </span>
      ) : null}
      {failed > 0 ? (
        <Pill colour="var(--danger)" title={`${failed} 个节点不可用`}>
          {failed}
        </Pill>
      ) : null}
    </div>
  )
})

/** LockPill is the honest version of the exit lock. */
function LockPill({ route }: { route: RouteView }) {
  if (!route.locked) return null
  if (route.lockEffective) {
    return (
      <Pill colour="var(--ok)" title="只有 TUN 模式下出口锁定才真正阻止泄漏">
        已锁定
      </Pill>
    )
  }
  return (
    <Pill colour="var(--warn)" title={route.lockWarning}>
      锁定未生效
    </Pill>
  )
}

export function OverviewPage() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const connected = useSnapshotStore((state) => state.connected)
  const visible = useUIStore((state) => state.visible)
  const tab = useUIStore((state) => state.tab)
  const setTab = useUIStore((state) => state.setTab)
  const showToast = useUIStore((state) => state.showToast)

  const [picking, setPicking] = useState<string | null>(null)
  const [busy, setBusy] = useState<string | null>(null)

  // The one condition that means "do not animate": hidden, or the user is looking at
  // another page. Both are common, and both are why the app idles at nothing.
  const paused = !visible || tab !== 'overview'

  const pickingRoute = useMemo(
    () => snapshot?.routes.find((route) => route.id === picking) ?? null,
    [snapshot?.routes, picking],
  )

  if (!snapshot) return <Empty>正在读取核心状态…</Empty>

  const { takeover, entries, mode } = snapshot

  const setTakeover = async (enabled: boolean) => {
    setBusy('takeover')
    try {
      await api.setTakeover(enabled, takeover.method)
      showToast('ok', enabled ? '已接管流量' : '已释放流量接管')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换接管失败')
    } finally {
      setBusy(null)
    }
  }

  const setMode = async (next: ProxyMode) => {
    setBusy(`mode:${next}`)
    try {
      await api.setMode(next)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换模式失败')
    } finally {
      setBusy(null)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      {/* Control strip: takeover, entries, mode, live speed. */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 14,
          padding: '8px 12px',
          border: '1px solid var(--border)',
          borderRadius: 6,
          background: 'var(--surface)',
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <StatusDot health={snapshot.health} pulse={connected} />
          <div style={{ display: 'flex', flexDirection: 'column', gap: 0 }}>
            <span style={{ fontSize: 12, fontWeight: 600 }}>{healthLabel(snapshot.health)}</span>
            <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              :{takeover.mixedPort} · {takeover.method === 'tun' ? 'TUN' : '系统代理'}
            </span>
          </div>
          <Button
            variant={takeover.enabled ? 'default' : 'primary'}
            small
            disabled={busy === 'takeover'}
            onClick={() => void setTakeover(!takeover.enabled)}
          >
            {takeover.enabled ? '停止接管' : '开始接管'}
          </Button>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          {entries.map((entry) => (
            <Pill
              key={entry.kind}
              colour={
                entry.status === 'active'
                  ? 'var(--ok)'
                  : entry.status === 'tampered'
                    ? 'var(--warn)'
                    : entry.status === 'error'
                      ? 'var(--danger)'
                      : undefined
              }
              title={entry.detail}
            >
              {entry.label}
            </Pill>
          ))}
          {entries.some((entry) => entry.status === 'tampered') ? (
            <Button
              small
              variant="danger"
              onClick={async () => {
                try {
                  await api.repair()
                  showToast('ok', '已重新接管系统代理')
                } catch (error) {
                  showToast('error', error instanceof Error ? error.message : '修复失败')
                }
              }}
            >
              修复
            </Button>
          ) : null}
          <div
            style={{
              display: 'flex',
              border: '1px solid var(--border)',
              borderRadius: 4,
              overflow: 'hidden',
              marginLeft: 4,
            }}
          >
            {MODES.map((option) => {
              const active = mode === option.value
              return (
                <button
                  key={option.value}
                  type="button"
                  onClick={() => void setMode(option.value)}
                  disabled={busy === `mode:${option.value}`}
                  style={{
                    padding: '2px 9px',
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

        <LiveSpeedStrip paused={paused} />
      </div>

      <ProviderStrip onOpen={() => setTab('providers')} />

      {/* Route matrix: the page's body. */}
      <section style={{ border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface)', overflow: 'hidden' }}>
        <header
          style={{
            display: 'grid',
            gridTemplateColumns: '28px 1fr 74px 66px 132px 1fr 68px',
            gap: 8,
            alignItems: 'center',
            padding: '6px 10px',
            borderBottom: '1px solid var(--border)',
            fontSize: 10.5,
            color: 'var(--text-faint)',
            letterSpacing: '0.03em',
          }}
        >
          <span>#</span>
          <span>路由组</span>
          <span>动作</span>
          <span>策略</span>
          <span>出口锁定</span>
          <span>当前节点</span>
          <span />
        </header>

        {snapshot.routes.length === 0 ? (
          <Empty>还没有路由组。</Empty>
        ) : (
          snapshot.routes.map((route, index) => (
            <div
              key={route.id}
              style={{
                display: 'grid',
                gridTemplateColumns: '28px 1fr 74px 66px 132px 1fr 68px',
                gap: 8,
                alignItems: 'center',
                padding: '5px 10px',
                borderBottom: index === snapshot.routes.length - 1 ? 'none' : '1px solid var(--border)',
              }}
            >
              <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
                {index + 1}
              </span>
              <span
                style={{
                  fontSize: 12,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {route.name}
                {route.builtin ? (
                  <span style={{ marginLeft: 6, fontSize: 10, color: 'var(--text-faint)' }}>内置</span>
                ) : null}
              </span>
              <Pill colour={ACTION_COLOUR[route.action]}>{ACTION_LABEL[route.action]}</Pill>
              <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>{POLICY_LABEL[route.policy]}</span>
              <div>
                <LockPill route={route} />
              </div>
              <RouteLiveCell
                routeId={route.id}
                fallbackNode={route.currentNode}
                fallbackDelay={route.currentDelay}
                fallbackFailed={route.failedNodes}
              />
              <Button
                small
                variant={route.action === 'proxy' ? 'default' : 'ghost'}
                disabled={route.action !== 'proxy'}
                title={route.action === 'proxy' ? '选择出口节点' : '该路由组不经过代理'}
                onClick={() => setPicking(route.id)}
              >
                切换
              </Button>
            </div>
          ))
        )}
      </section>

      {pickingRoute ? <NodePickerDrawer route={pickingRoute} onClose={() => setPicking(null)} /> : null}
    </div>
  )
}
