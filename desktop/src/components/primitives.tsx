/**
 * The small pieces every screen is built from.
 *
 * They are deliberately dumb: no store access, no API calls, props in and markup
 * out. That is what lets a page decide when something repaints, which is the whole
 * render-budget argument.
 */

import { memo, type ReactNode } from 'react'
import type { HealthState } from '../api/types'

/** The colour for a health state, as a CSS variable name. */
function healthVar(health: HealthState): string {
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
      return '正常'
    case 'degraded':
      return '降级'
    case 'error':
      return '异常'
    default:
      return '未接管'
  }
}

/** StatusDot is the one status light, at whatever size the caller needs. */
export const StatusDot = memo(function StatusDot({
  health,
  size = 8,
  pulse = false,
}: {
  health: HealthState
  size?: number
  pulse?: boolean
}) {
  const colour = healthVar(health)
  return (
    <span
      aria-hidden
      style={{
        display: 'inline-block',
        width: size,
        height: size,
        borderRadius: '50%',
        background: colour,
        boxShadow: pulse ? `0 0 0 3px color-mix(in srgb, ${colour} 22%, transparent)` : undefined,
        flex: 'none',
      }}
    />
  )
})

/** Pill is a small label: a status, a badge, a mode. */
export function Pill({
  children,
  colour,
  title,
}: {
  children: ReactNode
  colour?: string
  title?: string
}) {
  return (
    <span
      title={title}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: 4,
        padding: '1px 6px',
        borderRadius: 4,
        fontSize: 11,
        lineHeight: 1.4,
        whiteSpace: 'nowrap',
        color: colour ?? 'var(--text-muted)',
        background: colour ? `color-mix(in srgb, ${colour} 12%, transparent)` : 'var(--surface-raised)',
        border: `1px solid ${colour ? `color-mix(in srgb, ${colour} 28%, transparent)` : 'var(--border)'}`,
      }}
    >
      {children}
    </span>
  )
}

/**
 * Sparkline draws the last minute of throughput.
 *
 * Down is filled, up is a line above zero: the two share an axis so their relative
 * size means something, and each sample is a straight segment rather than a curve,
 * because a smooth curve through one-second samples invents data between them.
 *
 * It takes points as props and is memoized, so a parent re-render that produces the
 * same array does not repaint the SVG.
 */
export const Sparkline = memo(function Sparkline({
  points,
  width = 180,
  height = 34,
}: {
  points: { upBps: number; downBps: number }[]
  width?: number
  height?: number
}) {
  if (points.length < 2) {
    return (
      <div
        style={{
          width,
          height,
          border: '1px dashed var(--border)',
          borderRadius: 4,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          fontSize: 10,
          color: 'var(--text-faint)',
        }}
      >
        等待流量
      </div>
    )
  }

  const peak = Math.max(
    1,
    ...points.map((p) => Math.max(p.upBps, p.downBps)),
  )
  const stepX = width / (points.length - 1)
  const scaleY = (value: number) => height - (value / peak) * (height - 2)

  // The down line is built left to right and the up line right to left, so the
  // filled area between them closes without a gap.
  const down = points.map((p, i) => `${(i * stepX).toFixed(1)},${scaleY(p.downBps).toFixed(1)}`)
  const up = points
    .map((p, i) => `${(i * stepX).toFixed(1)},${scaleY(p.upBps).toFixed(1)}`)
    .reverse()

  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      style={{ display: 'block', overflow: 'visible' }}
      aria-label="最近一分钟的速率"
    >
      <polygon
        points={[...down, ...up].join(' ')}
        fill="color-mix(in srgb, var(--accent) 14%, transparent)"
      />
      <polyline
        points={down.join(' ')}
        fill="none"
        stroke="var(--accent)"
        strokeWidth={1.25}
        vectorEffect="non-scaling-stroke"
        strokeLinejoin="round"
      />
      <polyline
        points={up.join(' ')}
        fill="none"
        stroke="var(--text-faint)"
        strokeWidth={1}
        vectorEffect="non-scaling-stroke"
        strokeLinejoin="round"
        strokeDasharray="2 2"
      />
    </svg>
  )
})

/** Button, with the two weights the app actually uses. */
export function Button({
  children,
  onClick,
  variant = 'default',
  disabled = false,
  title,
  small = false,
  type = 'button',
}: {
  children: ReactNode
  onClick?: () => void
  variant?: 'default' | 'primary' | 'danger' | 'ghost'
  disabled?: boolean
  title?: string
  small?: boolean
  type?: 'button' | 'submit'
}) {
  const palette: Record<string, { bg: string; fg: string; border: string }> = {
    default: { bg: 'var(--surface-raised)', fg: 'var(--text)', border: 'var(--border)' },
    primary: { bg: 'var(--accent)', fg: '#fff', border: 'transparent' },
    danger: { bg: 'var(--danger-soft)', fg: 'var(--danger)', border: 'color-mix(in srgb, var(--danger) 30%, transparent)' },
    ghost: { bg: 'transparent', fg: 'var(--text-muted)', border: 'transparent' },
  }
  const p = palette[variant]!
  return (
    <button
      type={type}
      onClick={onClick}
      disabled={disabled}
      title={title}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: 4,
        padding: small ? '2px 7px' : '4px 10px',
        fontSize: small ? 11 : 12,
        borderRadius: 4,
        background: p.bg,
        color: p.fg,
        border: `1px solid ${p.border}`,
        cursor: disabled ? 'not-allowed' : 'pointer',
        opacity: disabled ? 0.5 : 1,
        whiteSpace: 'nowrap',
      }}
    >
      {children}
    </button>
  )
}

/** Field is a labelled input, laid out the same way everywhere. */
export function Field({
  label,
  children,
  hint,
}: {
  label: string
  children: ReactNode
  hint?: string
}) {
  return (
    <label style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
      <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>{label}</span>
      {children}
      {hint ? <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>{hint}</span> : null}
    </label>
  )
}

/** inputStyle is the one input look. */
export const inputStyle: React.CSSProperties = {
  padding: '4px 8px',
  fontSize: 12,
  borderRadius: 4,
  background: 'var(--bg)',
  color: 'var(--text)',
  border: '1px solid var(--border)',
  outline: 'none',
  fontFamily: 'inherit',
  minWidth: 0,
}

/** Section is a titled block with a hairline, not a card with a shadow. */
export function Section({
  title,
  right,
  children,
  bodyStyle,
}: {
  title: string
  right?: ReactNode
  children: ReactNode
  bodyStyle?: React.CSSProperties
}) {
  return (
    <section style={{ border: '1px solid var(--border)', borderRadius: 6, background: 'var(--surface)' }}>
      <header
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
          padding: '6px 10px',
          borderBottom: '1px solid var(--border)',
        }}
      >
        <h2 style={{ margin: 0, fontSize: 12, fontWeight: 600, letterSpacing: '0.02em' }}>{title}</h2>
        {right}
      </header>
      <div style={{ padding: 10, ...bodyStyle }}>{children}</div>
    </section>
  )
}

/** Empty is what a list says when there is nothing wrong. */
export function Empty({ children }: { children: ReactNode }) {
  return (
    <div style={{ padding: '18px 10px', textAlign: 'center', color: 'var(--text-faint)', fontSize: 12 }}>
      {children}
    </div>
  )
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
  return ms > 0 ? `${ms} ms` : '—'
}

/** formatExpiry renders a timestamp as "还有 12 天" or a date. */
export function formatExpiry(expireAt: number): string {
  if (!expireAt) return '—'
  const delta = expireAt - Date.now()
  if (delta <= 0) return '已到期'
  const days = Math.floor(delta / 86_400_000)
  if (days >= 1) return `${days} 天`
  const hours = Math.floor(delta / 3_600_000)
  return `${hours} 小时`
}

/** formatPercentChange is for a quota bar's label. */
export function quotaPercent(used: number, total: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.round((used / total) * 100))
}
