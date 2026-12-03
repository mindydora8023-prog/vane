/**
 * Activity: what the engine is doing, second by second.
 *
 * This page is the only one that polls, and it polls only while it is the visible
 * page in a visible window. That single condition is the difference between a proxy
 * client that costs nothing when minimised and one that costs a connection list every
 * second forever.
 *
 * The filter language is deliberately tiny - `app:`, `route:`, `host:` or a plain
 * substring - because a search box with a query grammar nobody can remember is a
 * search box people stop using.
 */

import { useCallback, useEffect, useMemo, useState } from 'react'
import type { ConnectionItem, LogEntry, RuleView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Empty, Pill, formatBytes, inputStyle } from '../components/primitives'

type SubTab = 'connections' | 'logs'

const LOG_LEVELS = ['all', 'debug', 'info', 'warning', 'error'] as const

/** matches applies the filter language to one connection. */
function matches(item: ConnectionItem, query: string): boolean {
  const trimmed = query.trim().toLowerCase()
  if (!trimmed) return true

  const field = /^(app|route|host):(.*)$/.exec(trimmed)
  if (field) {
    const [, scope, value] = field
    const needle = (value ?? '').trim()
    if (!needle) return true
    switch (scope) {
      case 'app':
        return (item.process ?? '').toLowerCase().includes(needle)
      case 'route':
        return (item.routeGroup ?? '').toLowerCase().includes(needle) || item.chains.join(' ').toLowerCase().includes(needle)
      case 'host':
        return item.host.toLowerCase().includes(needle)
      default:
        return true
    }
  }

  return (
    item.host.toLowerCase().includes(trimmed) ||
    (item.process ?? '').toLowerCase().includes(trimmed) ||
    (item.routeGroup ?? '').toLowerCase().includes(trimmed) ||
    item.chains.join(' ').toLowerCase().includes(trimmed) ||
    item.rule.toLowerCase().includes(trimmed)
  )
}

/** shortTime renders a timestamp as HH:MM:SS, which is all a live log needs. */
function shortTime(ts: number): string {
  const date = new Date(ts)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

const LOG_COLOUR: Record<string, string> = {
  error: 'var(--danger)',
  warning: 'var(--warn)',
  warn: 'var(--warn)',
  info: 'var(--text-muted)',
  debug: 'var(--text-faint)',
}

export function ActivityPage() {
  const visible = useUIStore((state) => state.visible)
  const showToast = useUIStore((state) => state.showToast)
  const connected = useSnapshotStore((state) => state.connected)
  const routes = useSnapshotStore((state) => state.snapshot?.routes ?? [])

  const [subTab, setSubTab] = useState<SubTab>('connections')
  const [paused, setPaused] = useState(false)
  const [query, setQuery] = useState('')
  const [connections, setConnections] = useState<ConnectionItem[]>([])
  const [upTotal, setUpTotal] = useState(0)
  const [downTotal, setDownTotal] = useState(0)
  const [selected, setSelected] = useState<ConnectionItem | null>(null)
  const [targetGroup, setTargetGroup] = useState('')
  const [logs, setLogs] = useState<LogEntry[]>([])
  const [level, setLevel] = useState<(typeof LOG_LEVELS)[number]>('all')
  const [error, setError] = useState<string | null>(null)

  // Polling runs only when the page is on screen. `paused` is the user's own hold,
  // `visible` is the window's, and `connected` is the socket's: three reasons to
  // stop, and any one of them is enough.
  const polling = visible && !paused && connected

  const refreshConnections = useCallback(async () => {
    try {
      const view = await api.connections()
      setConnections(view.items)
      setUpTotal(view.upTotal)
      setDownTotal(view.downTotal)
      setError(null)
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '读取连接失败')
    }
  }, [])

  const refreshLogs = useCallback(async () => {
    try {
      const view = await api.logs(level === 'all' ? undefined : level)
      // A log ring that grows without bound is a memory leak with a friendly name.
      setLogs(view.items.slice(-500))
      setError(null)
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '读取日志失败')
    }
  }, [level])

  useEffect(() => {
    if (!polling) return
    if (subTab === 'connections') {
      void refreshConnections()
      const timer = window.setInterval(() => void refreshConnections(), 1000)
      return () => window.clearInterval(timer)
    }
    void refreshLogs()
    const timer = window.setInterval(() => void refreshLogs(), 2000)
    return () => window.clearInterval(timer)
  }, [polling, subTab, refreshConnections, refreshLogs])

  // A selection that has since closed should not keep an action bar on screen.
  const selectedLive = useMemo(
    () => (selected ? connections.find((item) => item.id === selected.id) ?? null : null),
    [selected, connections],
  )

  const filtered = useMemo(
    () => connections.filter((item) => matches(item, query)),
    [connections, query],
  )

  const filteredLogs = useMemo(() => {
    const needle = query.trim().toLowerCase()
    if (!needle) return logs
    return logs.filter((entry) => entry.payload.toLowerCase().includes(needle))
  }, [logs, query])

  const closeOne = async (id: string) => {
    try {
      await api.closeConnection(id)
      setConnections((items) => items.filter((item) => item.id !== id))
      if (selected?.id === id) setSelected(null)
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '关闭连接失败')
    }
  }

  const closeAll = async () => {
    try {
      await api.closeAllConnections()
      setConnections([])
      setSelected(null)
      showToast('ok', '已关闭全部连接')
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '关闭全部连接失败')
    }
  }

  const routeTo = async () => {
    if (!selectedLive) return
    const groupId = targetGroup || routes.find((route) => route.action === 'proxy')?.id
    if (!groupId) {
      showToast('error', '没有可用的代理路由组')
      return
    }
    // The host, not the URL: a rule matches an address, and a connection carries
    // exactly one.
    const host = selectedLive.host || selectedLive.destIp
    if (!host) {
      showToast('error', '这条连接没有可用的域名')
      return
    }
    try {
      const rule: RuleView = await api.addRule(groupId, `DOMAIN,${host}`)
      showToast('ok', `已添加规则：${rule.text}`)
      setSelected(null)
    } catch (failure) {
      showToast('error', failure instanceof Error ? failure.message : '添加规则失败')
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8, height: '100%', minHeight: 0 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        <div style={{ display: 'flex', border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}>
          {(
            [
              { value: 'connections' as SubTab, label: '连接' },
              { value: 'logs' as SubTab, label: '日志' },
            ]
          ).map((option) => {
            const active = subTab === option.value
            return (
              <button
                key={option.value}
                type="button"
                onClick={() => {
                  setSubTab(option.value)
                  setQuery('')
                }}
                style={{
                  padding: '2px 10px',
                  fontSize: 11.5,
                  cursor: 'pointer',
                  background: active ? 'var(--accent-soft)' : 'transparent',
                  color: active ? 'var(--accent)' : 'var(--text-muted)',
                  border: 'none',
                  borderRight: option.value === 'logs' ? 'none' : '1px solid var(--border)',
                  fontWeight: active ? 600 : 400,
                }}
              >
                {option.label}
              </button>
            )
          })}
        </div>

        {subTab === 'logs' ? (
          <select
            value={level}
            onChange={(event) => setLevel(event.target.value as (typeof LOG_LEVELS)[number])}
            style={{ ...inputStyle, padding: '3px 6px' }}
          >
            {LOG_LEVELS.map((value) => (
              <option key={value} value={value}>
                {value === 'all' ? '全部级别' : value}
              </option>
            ))}
          </select>
        ) : null}

        <input
          style={{ ...inputStyle, flex: '1 1 220px', maxWidth: 380 }}
          placeholder={subTab === 'connections' ? '筛选：host:  app:  route:  或关键词' : '筛选日志内容…'}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
        />

        <Button small onClick={() => setPaused((value) => !value)}>
          {paused ? '继续' : '暂停'}
        </Button>

        {subTab === 'connections' ? (
          <>
            <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              {filtered.length} / {connections.length} · ↑ {formatBytes(upTotal)} ↓ {formatBytes(downTotal)}
            </span>
            <Button small variant="danger" onClick={() => void closeAll()} disabled={connections.length === 0}>
              关闭全部
            </Button>
          </>
        ) : (
          <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
            {filteredLogs.length} 条
          </span>
        )}

        {!polling ? (
          <Pill colour="var(--warn)">
            {!visible ? '窗口已隐藏，暂停轮询' : !connected ? '未连接核心' : '已暂停'}
          </Pill>
        ) : null}
      </div>

      {error ? (
        <div style={{ fontSize: 11.5, color: 'var(--danger)' }} className="selectable">
          {error}
        </div>
      ) : null}

      <div
        style={{
          flex: '1 1 auto',
          minHeight: 0,
          overflowY: 'auto',
          border: '1px solid var(--border)',
          borderRadius: 6,
          background: 'var(--surface)',
        }}
      >
        {subTab === 'connections' ? (
          filtered.length === 0 ? (
            <Empty>{connections.length === 0 ? '没有活动连接。' : '没有匹配的连接。'}</Empty>
          ) : (
            <>
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: '1fr 116px 152px 128px 84px 62px 26px',
                  gap: 8,
                  padding: '5px 10px',
                  borderBottom: '1px solid var(--border)',
                  fontSize: 10.5,
                  color: 'var(--text-faint)',
                  position: 'sticky',
                  top: 0,
                  background: 'var(--surface)',
                  zIndex: 1,
                }}
              >
                <span>目标</span>
                <span>进程</span>
                <span>路由 / 链路</span>
                <span>规则</span>
                <span style={{ textAlign: 'right' }}>流量</span>
                <span>开始</span>
                <span />
              </div>
              {filtered.map((item) => (
                <div
                  key={item.id}
                  onClick={() => setSelected(selected?.id === item.id ? null : item)}
                  style={{
                    display: 'grid',
                    gridTemplateColumns: '1fr 116px 152px 128px 84px 62px 26px',
                    gap: 8,
                    alignItems: 'center',
                    padding: '4px 10px',
                    borderBottom: '1px solid var(--border)',
                    cursor: 'pointer',
                    background: selected?.id === item.id ? 'var(--accent-soft)' : 'transparent',
                  }}
                >
                  <span
                    className="tnum selectable"
                    style={{ fontSize: 11.5, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                    title={`${item.host}${item.destPort ? `:${item.destPort}` : ''} ${item.network}`}
                  >
                    {item.host}
                    {item.destPort ? `:${item.destPort}` : ''}
                  </span>
                  <span
                    style={{
                      fontSize: 11,
                      color: 'var(--text-muted)',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={item.process}
                  >
                    {item.process ?? '—'}
                  </span>
                  <span
                    style={{
                      fontSize: 11,
                      color: 'var(--text-muted)',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={item.chains.join(' → ')}
                  >
                    {item.routeGroup ?? (item.chains.slice(0, 2).join(' → ') || '—')}
                  </span>
                  <span
                    className="selectable"
                    style={{
                      fontSize: 10.5,
                      color: 'var(--text-faint)',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={`${item.rule} ${item.rulePayload}`.trim()}
                  >
                    {item.rule}
                    {item.rulePayload ? `,${item.rulePayload}` : ''}
                  </span>
                  <span className="tnum" style={{ fontSize: 10.5, textAlign: 'right', color: 'var(--text-muted)' }}>
                    {formatBytes(item.upload)} ↑
                    <br />
                    {formatBytes(item.download)} ↓
                  </span>
                  <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
                    {shortTime(item.started)}
                  </span>
                  <button
                    type="button"
                    title="关闭这条连接"
                    onClick={(event) => {
                      event.stopPropagation()
                      void closeOne(item.id)
                    }}
                    style={{
                      border: 'none',
                      background: 'transparent',
                      color: 'var(--text-faint)',
                      cursor: 'pointer',
                      fontSize: 13,
                      lineHeight: 1,
                      padding: 0,
                    }}
                  >
                    ×
                  </button>
                </div>
              ))}
            </>
          )
        ) : filteredLogs.length === 0 ? (
          <Empty>{logs.length === 0 ? '还没有日志。' : '没有匹配的日志。'}</Empty>
        ) : (
          <div style={{ padding: '4px 0' }}>
            {filteredLogs.map((entry, index) => (
              <div
                key={`${entry.ts}-${index}`}
                style={{
                  display: 'grid',
                  gridTemplateColumns: '58px 52px 1fr',
                  gap: 8,
                  padding: '1px 10px',
                  fontSize: 11,
                }}
              >
                <span className="tnum" style={{ color: 'var(--text-faint)' }}>
                  {shortTime(entry.ts)}
                </span>
                <span
                  style={{
                    color: LOG_COLOUR[entry.level.toLowerCase()] ?? 'var(--text-muted)',
                    textTransform: 'lowercase',
                  }}
                >
                  {entry.level}
                </span>
                <span className="mono selectable" style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                  {entry.payload}
                </span>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* The rule editor for a live connection. It sits below the list rather than in
          a dialog, so the connection it acts on stays in view. */}
      {subTab === 'connections' && selectedLive ? (
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 8,
            padding: '7px 10px',
            border: '1px solid var(--border-strong)',
            borderRadius: 6,
            background: 'var(--surface-raised)',
            flexWrap: 'wrap',
          }}
        >
          <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>让</span>
          <span className="tnum selectable" style={{ fontSize: 11.5, fontWeight: 600 }}>
            {selectedLive.host}
          </span>
          <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>走</span>
          <select
            value={targetGroup || routes.find((route) => route.action === 'proxy')?.id || ''}
            onChange={(event) => setTargetGroup(event.target.value)}
            style={{ ...inputStyle, padding: '3px 6px' }}
          >
            {routes
              .filter((route) => route.action === 'proxy')
              .map((route) => (
                <option key={route.id} value={route.id}>
                  {route.name}
                </option>
              ))}
          </select>
          <Button small variant="primary" onClick={() => void routeTo()}>
            添加规则
          </Button>
          <Button small variant="ghost" onClick={() => setSelected(null)}>
            取消
          </Button>
        </div>
      ) : null}
    </div>
  )
}
