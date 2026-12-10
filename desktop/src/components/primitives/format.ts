/**
 * Pure formatting and health/delay color helpers shared across desktop screens.
 */

import type { HealthState } from '../../api/types'

/** The colour for a health state, as a CSS variable name. */
export function healthVar(health: HealthState): string {
  switch (health) {
    case 'ok':
      return 'var(--ok)'
    case 'degraded':
      return 'var(--warn)'
    case 'error':
      return 'var(--danger)'
    default:
      return 'var(--text-faint)'
  }
}

export function healthLabel(health: HealthState): string {
  switch (health) {
    case 'ok':
      return '正常接管'
    case 'degraded':
      return '状态降级'
    case 'error':
      return '运行异常'
    default:
      return '未接管'
  }
}

/** Colour thresholds shared across desktop and Android latency badges. */
export function delayColour(ms: number): string {
  if (ms <= 0) return 'var(--text-faint)'
  if (ms < 150) return 'var(--ok)'
  if (ms < 350) return 'var(--warn)'
  return 'var(--danger)'
}


/** formatBytes renders a byte count the way a person reads it. */
export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = n
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  return `${value >= 100 ? value.toFixed(0) : value.toFixed(1)} ${units[unit]}`
}

/** formatRate renders bytes per second. */
export function formatRate(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 B/s'
  return `${formatBytes(n)}/s`
}

/** formatDelay renders a millisecond delay, with a dash for "not measured". */
export function formatDelay(ms: number): string {
  return ms > 0 ? `${ms}ms` : '—'
}

/** formatExpiry renders a timestamp as "12 天" or "已到期". */
export function formatExpiry(expireAt: number): string {
  if (!expireAt) return '—'
  const delta = expireAt - Date.now()
  if (delta <= 0) return '已到期'
  const days = Math.floor(delta / 86_400_000)
  if (days >= 1) return `${days} 天`
  const hours = Math.floor(delta / 3_600_000)
  return `${hours} 小时`
}

/** formatRelativeTime formats a past epoch ms timestamp for human-scannable feeds. */
export function formatRelativeTime(ts: number, now = Date.now()): string {
  if (!Number.isFinite(ts) || ts <= 0) return '—'
  const sec = Math.max(0, Math.floor((now - ts) / 1000))
  if (sec < 10) return '刚刚'
  if (sec < 60) return `${sec} 秒前`
  const min = Math.floor(sec / 60)
  if (min < 60) return `${min} 分钟前`
  const hour = Math.floor(min / 60)
  if (hour < 24) return `${hour} 小时前`
  const day = Math.floor(hour / 24)
  if (day < 30) return `${day} 天前`
  const d = new Date(ts)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** quotaPercent computes clamped usage percentage. */
export function quotaPercent(used: number, total: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.round((used / total) * 100))
}
