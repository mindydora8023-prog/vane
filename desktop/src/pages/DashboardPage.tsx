/**
 * Dashboard: calm Scheme A 2-column Bento overview dedicated to live telemetry,
 * today's counters, provider quotas, takeover/core health, and route policy summaries.
 *
 * 1Hz tick subscriptions are strictly isolated inside `ThroughputCard`,
 * `TodayCountersCard`, and `RouteOverviewLiveRow`.
 */

import { memo, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  ArrowDown,
  ArrowDownUp,
  ArrowUp,
  CheckCircle2,
  ChevronRight,
  Layers,
  Lock,
  RefreshCw,
  ShieldCheck,
  Waypoints,
} from 'lucide-react'
import type { Action, Policy, RouteView, TakeoverMethod } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import { RegionFlag, cleanNodeDisplayName, resolveCountryCode } from '../components/RegionFlag'
import {
  Button,
  DelayBadge,
  EmptyState,
  Pill,
  SegmentedControl,
  Sparkline,
  formatBytes,
  formatExpiry,
  formatRate,
  formatRelativeTime,
  quotaPercent,
} from '../components/primitives'

const POLICY_LABEL: Record<Policy, string> = {
  auto: '自动优选',
  fallback: '故障转移',
  fixed: '固定节点',
}

const ACTION_LABEL: Record<Action, string> = {
  proxy: '代理',
  direct: '直连',
  reject: '拒绝',
}

/** Leaf tick subscriber: live throughput sparkline card. */
const ThroughputCard = memo(function ThroughputCard({ paused: _paused }: { paused: boolean }) {
  const ring = useTickStore((state) => state.speedRing)
  const last = ring.length > 0 ? ring[ring.length - 1] : undefined

  return (
    <section
      className="v-surface"
      style={{
        padding: '16px 18px',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        gap: 12,
      }}
    >
      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 10 }}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4, minWidth: 0 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
            <Activity size={14} style={{ color: 'var(--text-muted)', flex: 'none', display: 'block' }} />
            <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.2, color: 'var(--text)' }}>
              实时吞吐
            </span>
          </div>
          <span style={{ fontSize: 11, color: 'var(--text-faint)' }}>最近 60 秒下行与上行速率</span>
        </div>
        <div className="tnum" style={{ display: 'flex', alignItems: 'center', gap: 12, fontSize: 14.5, fontWeight: 650, flex: 'none' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3, color: 'var(--ok)', whiteSpace: 'nowrap' }}>
            <ArrowDown size={13} style={{ flex: 'none', display: 'block' }} />
            <span className="v-text-cap" style={{ lineHeight: 1.2 }}>{formatRate(last?.downBps ?? 0)}</span>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3, color: 'var(--info)', whiteSpace: 'nowrap' }}>
            <ArrowUp size={13} style={{ flex: 'none', display: 'block' }} />
            <span className="v-text-cap" style={{ lineHeight: 1.2 }}>{formatRate(last?.upBps ?? 0)}</span>
          </span>
        </div>
      </div>
      <Sparkline points={ring} width={360} height={86} fullWidth />
    </section>
  )
})

/** Leaf tick subscriber: today's totals + active connections symmetrical 2x2 crosshair grid. */
const TodayCountersCard = memo(function TodayCountersCard({ onOpenActivity }: { onOpenActivity: () => void }) {
  const counters = useTickStore((state) => state.counters)
  const runDown = counters?.downRun ?? 0
  const runUp = counters?.upRun ?? 0
  const runTotal = runDown + runUp

  const cellBase = {
    display: 'flex',
    flexDirection: 'column' as const,
    justifyContent: 'space-between',
    gap: 10,
    padding: '15px 18px',
    minWidth: 0,
  }

  const labelRow = {
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 8,
    fontSize: 12,
    color: 'var(--text-muted)',
  }

  const valueStyle = {
    fontSize: 20,
    fontWeight: 650,
    letterSpacing: '-0.02em',
    lineHeight: 1.15,
    color: 'var(--text)',
    whiteSpace: 'nowrap' as const,
  }

  return (
    <section
      className="v-surface"
      style={{
        padding: 0,
        overflow: 'hidden',
        display: 'grid',
        gridTemplateColumns: '1fr 1fr',
        gridTemplateRows: '1fr 1fr',
        gap: 0,
      }}
    >
      {/* Top-Left: Today Download */}
      <div
        style={{
          ...cellBase,
          borderRight: '1px solid var(--border)',
          borderBottom: '1px solid var(--border)',
        }}
      >
        <div style={labelRow}>
          <span className="v-text-cap">今日下行</span>
          <ArrowDown size={13} style={{ color: 'var(--ok)', flex: 'none' }} />
        </div>
        <span className="tnum" style={valueStyle}>
          {formatBytes(counters?.downToday ?? 0)}
        </span>
      </div>

      {/* Top-Right: Today Upload */}
      <div
        style={{
          ...cellBase,
          borderBottom: '1px solid var(--border)',
        }}
      >
        <div style={labelRow}>
          <span className="v-text-cap">今日上行</span>
          <ArrowUp size={13} style={{ color: 'var(--info)', flex: 'none' }} />
        </div>
        <span className="tnum" style={valueStyle}>
          {formatBytes(counters?.upToday ?? 0)}
        </span>
      </div>

      {/* Bottom-Left: Active Connections (Clickable Quadrant) */}
      <button
        type="button"
        onClick={onOpenActivity}
        className="v-row v-hover-transparent"
        title="查看实时连接与日志"
        style={{
          ...cellBase,
          border: 'none',
          borderRight: '1px solid var(--border)',
          borderRadius: 0,
          textAlign: 'left',
          cursor: 'pointer',
        }}
      >
        <div style={labelRow}>
          <span className="v-text-cap">活动连接</span>
          <Activity size={13} style={{ color: 'var(--ok)', flex: 'none' }} />
        </div>
        <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8 }}>
          <span className="tnum" style={valueStyle}>
            {counters?.activeConns ?? 0}
          </span>
          <span style={{ fontSize: 11.5, color: 'var(--ok)', display: 'inline-flex', alignItems: 'center', gap: 1, flex: 'none' }}>
            <span className="v-text-cap">查看</span>
            <ChevronRight size={11} style={{ display: 'block' }} />
          </span>
        </div>
      </button>

      {/* Bottom-Right: Current Session Total */}
      <div
        style={cellBase}
        title={`本次运行下行 ${formatBytes(runDown)} · 上行 ${formatBytes(runUp)}`}
      >
        <div style={labelRow}>
          <span className="v-text-cap">本次运行</span>
          <ArrowDownUp size={13} style={{ color: 'var(--text-muted)', flex: 'none' }} />
        </div>
        <span className="tnum" style={valueStyle}>
          {formatBytes(runTotal)}
        </span>
      </div>
    </section>
  )
})

/** Leaf tick subscriber for one proxy route row in the overview table. */
const RouteOverviewLiveRow = memo(function RouteOverviewLiveRow({
  route,
  onClick,
}: {
  route: RouteView
  onClick: () => void
}) {
  const live = useTickStore((state) => state.routeNodes[route.id])
  const nodeName = live?.node ?? route.currentNode
  const delay = live?.delay ?? route.currentDelay
  const matchedNode = route.nodes.find((n) => n.name === nodeName)
  const code = matchedNode ? resolveCountryCode(matchedNode) : nodeName ? resolveCountryCode({ name: nodeName }) : ''

  return (
    <button
      type="button"
      onClick={onClick}
      className="v-group-row v-group-row-interactive"
      style={{
        width: '100%',
        borderLeft: 'none',
        borderRight: 'none',
        borderTop: 'none',
        background: 'transparent',
        textAlign: 'left',
        cursor: 'pointer',
        minHeight: 46,
        padding: '9px 18px',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: '0 0 auto' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 76, flex: 'none' }}>
          <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.2, color: 'var(--text)' }}>
            {route.name}
          </span>
          {route.locked ? (
            <span
              title={route.lockEffective ? '出口锁定已生效' : route.lockWarning || '出口锁定告警'}
              style={{ display: 'inline-flex', alignItems: 'center', color: route.lockEffective ? 'var(--ok)' : 'var(--warn)' }}
            >
              <Lock size={11} />
            </span>
          ) : null}
        </span>
        <span
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            height: 20,
            padding: '0 7px',
            borderRadius: 6,
            background: 'var(--surface-raised)',
            fontSize: 11,
            fontWeight: 500,
            lineHeight: 1.2,
            color: 'var(--text-muted)',
          }}
        >
          <span className="v-text-cap">{POLICY_LABEL[route.policy]}</span>
        </span>
      </div>

      <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flex: '1 1 auto', justifyContent: 'flex-end' }}>
        <div style={{ display: 'inline-flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
          {nodeName ? <RegionFlag code={code} size={17} /> : null}
          <span
            className="v-text-cap-ellipsis"
            style={{
              fontSize: 12.5,
              lineHeight: 1.2,
              color: nodeName ? 'var(--text-muted)' : 'var(--text-faint)',
            }}
          >
            {nodeName ? cleanNodeDisplayName(nodeName) : '待选择节点'}
          </span>
        </div>
        <span style={{ minWidth: 56, display: 'inline-flex', alignItems: 'center', justifyContent: 'flex-end', flex: 'none' }}>
          <DelayBadge delay={delay} />
        </span>
        <ChevronRight size={13} style={{ color: 'var(--text-faint)', flex: 'none' }} />
      </div>
    </button>
  )
})

export function DashboardPage() {
  const snapshot = useSnapshotStore((state) => state.snapshot)
  const visible = useUIStore((state) => state.visible)
  const tab = useUIStore((state) => state.tab)
  const setTab = useUIStore((state) => state.setTab)
  const setFocusRouteId = useUIStore((state) => state.setFocusRouteId)
  const setSelectedRouteId = useUIStore((state) => state.setSelectedRouteId)
  const showToast = useUIStore((state) => state.showToast)

  const [busyMethod, setBusyMethod] = useState(false)
  const [repairing, setRepairing] = useState(false)

  if (!snapshot) {
    return (
      <EmptyState
        icon={<Waypoints size={18} />}
        title="正在读取核心状态…"
        description="如果长时间未响应，请检查 vane-core 是否正常运行。"
      />
    )
  }

  const paused = !visible || tab !== 'dashboard'
  const enabledProviders = snapshot.providers.filter((p) => p.enabled)
  const proxyRoutes = snapshot.routes.filter((r) => r.action === 'proxy')
  const otherRoutes = snapshot.routes.filter((r) => r.action !== 'proxy')

  const switchMethod = async (next: TakeoverMethod) => {
    if (next === snapshot.takeover.method || busyMethod) return
    setBusyMethod(true)
    try {
      await api.setTakeover(snapshot.takeover.enabled, next)
      showToast('ok', next === 'tun' ? '已切换为 TUN 虚拟网卡' : '已切换为系统代理')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换接管方式失败')
    } finally {
      setBusyMethod(false)
    }
  }

  const repairProxy = async () => {
    setRepairing(true)
    try {
      await api.repair()
      showToast('ok', '已重新接管系统代理')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修复失败')
    } finally {
      setRepairing(false)
    }
  }

  const methodOptions: { value: TakeoverMethod; label: string; title?: string }[] = [
    { value: 'system-proxy', label: '系统代理', title: '仅接管系统 HTTP/SOCKS 代理' },
    {
      value: 'tun',
      label: 'TUN',
      title: snapshot.service.pipeReady ? '虚拟网卡全流量接管' : 'TUN 服务尚未运行，可在设置中安装/启动',
    },
  ]

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Row 1: Live Throughput + Today Counters (strict 1fr:1fr center axis aligned with Row 2) */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'minmax(280px, 1fr) minmax(280px, 1fr)',
          gap: 14,
        }}
      >
        <ThroughputCard paused={paused} />
        <TodayCountersCard onOpenActivity={() => setTab('activity')} />
      </div>

      {/* Row 2: Providers Quota + Takeover & Core Health */}
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'minmax(280px, 1fr) minmax(280px, 1fr)',
          gap: 14,
        }}
      >
        {/* Providers Quota Card */}
        <section className="v-surface" style={{ padding: '15px 18px', display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
              <Layers size={14} style={{ color: 'var(--text-muted)', flex: 'none', display: 'block' }} />
              <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.2 }}>订阅源配额</span>
            </div>
            <Button small variant="ghost" style={{ marginRight: -10 }} onClick={() => setTab('providers')}>
              管理订阅 <ChevronRight size={12} />
            </Button>
          </div>

          {enabledProviders.length === 0 ? (
            <div
              style={{
                flex: 1,
                display: 'flex',
                flexDirection: 'column',
                justifyContent: 'center',
                gap: 8,
                padding: '10px 0',
              }}
            >
              <span style={{ fontSize: 12, color: 'var(--text-faint)' }}>
                尚未启用任何订阅源，添加订阅或本地节点文件后即可使用。
              </span>
              <div>
                <Button small variant="primary" onClick={() => setTab('providers')}>
                  添加订阅源
                </Button>
              </div>
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 11 }}>
              {enabledProviders.slice(0, 3).map((provider) => {
                const percent = quotaPercent(provider.usage.used, provider.usage.total)
                const barColour =
                  percent >= 90 ? 'var(--danger)' : percent >= 75 ? 'var(--warn)' : 'var(--ok)'
                return (
                  <div key={provider.id} style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                      <span
                        style={{
                          fontSize: 12.5,
                          fontWeight: 600,
                          color: 'var(--text)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {provider.name}
                      </span>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flex: 'none' }}>
                        {provider.lastError ? <Pill colour="var(--danger)">拉取失败</Pill> : null}
                        <span className="tnum" style={{ fontSize: 11, color: 'var(--text-faint)' }}>
                          {provider.nodeCount} 节点
                        </span>
                      </div>
                    </div>
                    {provider.usage.total > 0 ? (
                      <div
                        style={{
                          width: '100%',
                          height: 4,
                          borderRadius: 999,
                          background: 'var(--surface-raised)',
                          overflow: 'hidden',
                        }}
                      >
                        <div style={{ width: `${percent}%`, height: '100%', background: barColour, borderRadius: 999 }} />
                      </div>
                    ) : null}
                    <div
                      className="tnum"
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        fontSize: 11,
                        color: 'var(--text-faint)',
                      }}
                    >
                      <span>
                        {provider.usage.total > 0
                          ? `${formatBytes(provider.usage.used)} / ${formatBytes(provider.usage.total)}`
                          : '未报告流量配额'}
                      </span>
                      <span>{provider.usage.expireAt ? `剩余 ${formatExpiry(provider.usage.expireAt)}` : '长期'}</span>
                    </div>
                  </div>
                )
              })}
              {enabledProviders.length > 3 ? (
                <button
                  type="button"
                  onClick={() => setTab('providers')}
                  style={{
                    alignSelf: 'flex-start',
                    padding: 0,
                    border: 'none',
                    background: 'transparent',
                    fontSize: 11.5,
                    color: 'var(--accent)',
                    cursor: 'pointer',
                  }}
                >
                  另有 {enabledProviders.length - 3} 个已启用订阅源 →
                </button>
              ) : null}
            </div>
          )}
        </section>

        {/* Takeover & Core Health Card */}
        <section className="v-surface" style={{ padding: '15px 18px', display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
              <ShieldCheck size={14} style={{ color: 'var(--text-muted)', flex: 'none', display: 'block' }} />
              <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.2 }}>接管与内核健康</span>
            </div>
            <SegmentedControl
              small
              value={snapshot.takeover.method}
              options={methodOptions}
              disabled={busyMethod}
              onChange={(next) => void switchMethod(next)}
            />
          </div>

          <div style={{ flex: 1, display: 'flex', flexDirection: 'column' }}>
            {snapshot.entries.map((entry, idx) => {
              const ok = entry.status === 'active'
              const tampered = entry.status === 'tampered'
              const err = entry.status === 'error'
              return (
                <div
                  key={entry.kind}
                  style={{
                    flex: 1,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 10,
                    padding: '8px 0',
                    borderTop: idx === 0 ? 'none' : '1px solid var(--border)',
                    fontSize: 12,
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                    <span style={{ width: 14, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flex: 'none' }}>
                      {ok ? (
                        <CheckCircle2 size={13} style={{ color: 'var(--ok)' }} />
                      ) : tampered || err ? (
                        <AlertTriangle size={13} style={{ color: err ? 'var(--danger)' : 'var(--warn)' }} />
                      ) : (
                        <span
                          style={{
                            width: 6,
                            height: 6,
                            borderRadius: '50%',
                            background: 'var(--text-faint)',
                          }}
                        />
                      )}
                    </span>
                    <span className="v-text-cap" style={{ fontWeight: 500, lineHeight: 1.2, color: 'var(--text)' }}>
                      {entry.label}
                    </span>
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                    <span
                      title={entry.detail}
                      className="v-text-cap-ellipsis"
                      style={{
                        fontSize: 11.5,
                        lineHeight: 1.2,
                        color: err ? 'var(--danger)' : tampered ? 'var(--warn)' : 'var(--text-faint)',
                      }}
                    >
                      {entry.detail}
                    </span>
                    {tampered ? (
                      <Button small variant="danger" loading={repairing} onClick={() => void repairProxy()}>
                        修复
                      </Button>
                    ) : null}
                  </div>
                </div>
              )
            })}

            <div
              style={{
                flex: 1,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 10,
                padding: '8px 0',
                borderTop: snapshot.entries.length > 0 ? '1px solid var(--border)' : 'none',
                fontSize: 12,
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                <span style={{ width: 14, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flex: 'none' }}>
                  <RefreshCw
                    size={12.5}
                    className={snapshot.ruleAssets.updating ? 'v-spin' : undefined}
                    style={{ color: 'var(--text-muted)' }}
                  />
                </span>
                <span className="v-text-cap" style={{ fontWeight: 500, lineHeight: 1.2, color: 'var(--text)' }}>
                  内置规则库（{snapshot.ruleAssets.totalCount} 项）
                </span>
              </div>
              <button
                type="button"
                disabled={snapshot.ruleAssets.updating}
                onClick={() => {
                  void api.updateRuleAssets().then(
                    (res) =>
                      showToast(
                        'ok',
                        res.updated > 0 ? `内置规则库已更新 ${res.updated} 项` : '内置规则库已是最新',
                      ),
                    (err) => showToast('error', err instanceof Error ? err.message : '更新规则库失败'),
                  )
                }}
                title="点击立即检查并更新内置规则库"
                className="tnum"
                style={{
                  border: 'none',
                  background: 'transparent',
                  padding: 0,
                  cursor: snapshot.ruleAssets.updating ? 'wait' : 'pointer',
                  fontSize: 11.5,
                  lineHeight: 1.2,
                  color: snapshot.ruleAssets.lastError ? 'var(--warn)' : 'var(--accent)',
                  flex: 'none',
                }}
              >
                <span className="v-text-cap">
                  {snapshot.ruleAssets.updating
                    ? '更新中…'
                    : snapshot.ruleAssets.lastUpdatedAt
                      ? `同步于 ${formatRelativeTime(snapshot.ruleAssets.lastUpdatedAt)} · 检查更新`
                      : '内置就绪 · 检查更新'}
                </span>
              </button>
            </div>

            <div
              style={{
                flex: 1,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 10,
                padding: '8px 0',
                borderTop: '1px solid var(--border)',
                fontSize: 12,
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                <span style={{ width: 14, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flex: 'none' }}>
                  {snapshot.service.pipeReady ? (
                    <CheckCircle2 size={13} style={{ color: 'var(--ok)' }} />
                  ) : snapshot.service.installed ? (
                    <AlertTriangle size={13} style={{ color: 'var(--warn)' }} />
                  ) : (
                    <span style={{ width: 6, height: 6, borderRadius: '50%', background: 'var(--text-faint)' }} />
                  )}
                </span>
                <span className="v-text-cap" style={{ fontWeight: 500, lineHeight: 1.2, color: 'var(--text)' }}>
                  TUN 系统服务
                </span>
              </div>
              {snapshot.service.pipeReady ? (
                <span
                  className="v-text-cap"
                  style={{
                    fontSize: 11.5,
                    lineHeight: 1.2,
                    color: 'var(--ok)',
                    flex: 'none',
                  }}
                >
                  {`就绪${snapshot.service.version ? ` (${snapshot.service.version})` : ''}`}
                </span>
              ) : (
                <button
                  type="button"
                  onClick={() => useUIStore.getState().openSettingsCategory('network')}
                  style={{
                    border: 'none',
                    background: 'transparent',
                    padding: 0,
                    cursor: 'pointer',
                    fontSize: 11.5,
                    lineHeight: 1.2,
                    color: snapshot.service.installed ? 'var(--warn)' : 'var(--accent)',
                    flex: 'none',
                  }}
                >
                  <span className="v-text-cap">
                    {snapshot.service.installed ? '已安装未运行 · 前往设置' : '未安装 · 前往设置'}
                  </span>
                </button>
              )}
            </div>
          </div>
        </section>
      </div>

      {/* Row 3: Route Policy Groups Quick Overview */}
      <section className="v-surface" style={{ overflow: 'hidden' }}>
        <header
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            padding: '12px 18px',
            borderBottom: '1px solid var(--border)',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Waypoints size={14} style={{ color: 'var(--text-muted)', flex: 'none', display: 'block' }} />
            <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.2 }}>路由策略组速览</span>
            <span className="tnum v-text-cap" style={{ fontSize: 11, lineHeight: 1.2, color: 'var(--text-faint)' }}>
              {proxyRoutes.length} 组
            </span>
          </div>
          <Button small variant="ghost" style={{ marginRight: -10 }} onClick={() => setTab('proxies')}>
            前往节点页 <ChevronRight size={12} />
          </Button>
        </header>

        {proxyRoutes.length === 0 ? (
          <EmptyState
            icon={<Waypoints size={18} />}
            title="还没有代理路由组"
            description="请先前往「订阅源」添加订阅，或检查核心配置。"
            action={
              <Button small variant="primary" onClick={() => setTab('providers')}>
                前往订阅源
              </Button>
            }
          />
        ) : (
          <div>
            {proxyRoutes.map((route) => (
              <RouteOverviewLiveRow
                key={route.id}
                route={route}
                onClick={() => {
                  setFocusRouteId(route.id)
                  setTab('proxies')
                }}
              />
            ))}
          </div>
        )}

        {otherRoutes.length > 0 ? (
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 8,
              flexWrap: 'wrap',
              padding: '10px 18px',
              background: 'color-mix(in srgb, var(--bg) 55%, var(--surface))',
            }}
          >
            <span className="v-text-cap" style={{ fontSize: 11.5, lineHeight: 1.2, color: 'var(--text-faint)' }}>
              其他分流动作
            </span>
            {otherRoutes.map((route) => {
              const actionText = ACTION_LABEL[route.action]
              const sameLabel = actionText === route.name
              return (
                <button
                  key={route.id}
                  type="button"
                  onClick={() => {
                    setSelectedRouteId(route.id)
                    setTab('routes')
                  }}
                  className="v-route-pill"
                  style={{ height: 24, padding: '0 9px', gap: 5, fontSize: 11 }}
                >
                  {sameLabel ? (
                    <span
                      className="v-text-cap"
                      style={{ color: route.action === 'reject' ? 'var(--danger)' : 'var(--text)' }}
                    >
                      {route.name}
                    </span>
                  ) : (
                    <>
                      <span
                        className="v-text-cap"
                        style={{ color: route.action === 'reject' ? 'var(--danger)' : 'var(--text-muted)' }}
                      >
                        {actionText}
                      </span>
                      <span className="v-text-cap" style={{ color: 'var(--text)' }}>
                        {route.name}
                      </span>
                    </>
                  )}
                  <span className="tnum v-text-cap" style={{ color: 'var(--text-faint)', fontSize: 10 }}>
                    {route.ruleCount}
                  </span>
                </button>
              )
            })}
          </div>
        ) : null}
      </section>
    </div>
  )
}
