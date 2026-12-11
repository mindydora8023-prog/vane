/**
 * Stateless visual indicators, charts, empty states, and toast banners.
 */

import { memo, useEffect, useId, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { AlertCircle, CheckCircle2 } from 'lucide-react'
import type { HealthState } from '../../api/types'
import { delayColour, formatRate, healthVar } from './format'

/** Brand mark: Vane signature red-orange (#FF3D00) & white dual-wing V-arrow matching app/tray/Android icon. */
export function VaneLogo({ size = 22 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <rect width="24" height="24" rx="5.8" fill="#FF3D00" />
      <path
        d="M13.35,18.84L12.94,19.04L12.47,19.16L11.79,19.19L11.27,19.11L10.78,18.92L10.41,18.69L10.03,18.34L9.76,17.98L4.26,6L4.19,5.7L4.21,5.46L4.3,5.23L4.51,4.99L4.76,4.84L4.97,4.79L7.83,4.79L8.23,4.94L8.49,5.2L13.82,16.78L14.09,17.13L14.47,17.44L14.31,17.84L14.05,18.23L13.71,18.59Z"
        fill="#FFFFFF"
      />
      <path
        d="M19.75,4.99L19.79,5.13L19.79,10.22L19.72,10.45L19.55,10.58L19.29,10.55L18,9.65L16.05,9.98L15.52,10.16L14.98,10.55L14.57,11.09L13.38,13.66L13.34,13.7L13.19,13.41L12.12,11.04L13.35,8.34L13.81,7.78L14.47,7.27L13.2,6.35L13.11,6.16L13.17,5.93L13.38,5.78L19.27,4.8L19.55,4.8L19.66,4.87Z"
        fill="#FFFFFF"
      />
      <path
        d="M17.2,11.13L17.27,11.27L17.24,11.41L14.84,16.66L14.72,16.6L14.6,16.45L14.03,15.21L14.06,15.07L15.56,11.81L15.73,11.53L15.98,11.32L16.27,11.2L17.04,11.06Z"
        fill="#FFFFFF"
      />
    </svg>
  )
}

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
  const active = pulse && (health === 'ok' || health === 'degraded')
  return (
    <span
      aria-hidden
      className={active ? 'v-pulse' : undefined}
      style={{
        display: 'inline-block',
        width: size,
        height: size,
        borderRadius: '50%',
        background: colour,
        boxShadow: active ? `0 0 0 3px color-mix(in srgb, ${colour} 24%, transparent)` : undefined,
        flex: 'none',
      }}
    />
  )
})

/** Pill is a small semantic tonal badge without heavy borders. */
export function Pill({
  children,
  colour,
  title,
  icon,
}: {
  children: ReactNode
  colour?: string
  title?: string
  icon?: ReactNode
}) {
  return (
    <span
      title={title}
      className="v-pill"
      style={{
        color: colour ?? 'var(--text-muted)',
        background: colour ? `color-mix(in srgb, ${colour} 11%, transparent)` : 'var(--surface-raised)',
      }}
    >
      {icon}
      <span className="v-text-cap">{children}</span>
    </span>
  )
}

/** DelayBadge renders a minimal tabular ms readout (dot + number). */
export function DelayBadge({
  delay,
  failed = false,
  refused = false,
  httpStatus,
}: {
  delay: number
  failed?: boolean
  refused?: boolean
  httpStatus?: number
}) {
  if (refused) {
    return (
      <span
        className="tnum"
        title="站点拒绝该节点位置；节点本身可连通"
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          fontSize: 11.5,
          fontWeight: 550,
          lineHeight: 1.2,
          color: 'var(--warn)',
          whiteSpace: 'nowrap',
        }}
      >
        <span className="v-text-cap">{httpStatus || 403} 拒绝</span>
      </span>
    )
  }
  if (failed) {
    return (
      <span
        className="tnum"
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          fontSize: 11.5,
          fontWeight: 500,
          lineHeight: 1.2,
          color: 'var(--danger)',
          whiteSpace: 'nowrap',
        }}
      >
        <span className="v-text-cap">超时</span>
      </span>
    )
  }
  if (delay <= 0) {
    return (
      <span
        className="tnum"
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          fontSize: 11.5,
          lineHeight: 1.2,
          color: 'var(--text-faint)',
          whiteSpace: 'nowrap',
        }}
      >
        <span className="v-text-cap">—</span>
      </span>
    )
  }
  const c = delayColour(delay)
  return (
    <span
      className="tnum"
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: 5,
        fontSize: 12,
        fontWeight: 550,
        lineHeight: 1.2,
        color: c,
        whiteSpace: 'nowrap',
      }}
    >
      <span style={{ width: 5, height: 5, borderRadius: '50%', background: c, flex: 'none' }} />
      <span className="v-text-cap">{delay}ms</span>
    </span>
  )
}

/** Convert a point series to a smooth cubic Bezier SVG path, clamping y to prevent overshoot. */
function buildSmoothPath(
  coords: { x: number; y: number }[],
  minY: number,
  maxY: number,
): string {
  if (coords.length === 0) return ''
  if (coords.length === 1) return `M ${coords[0]!.x.toFixed(1)} ${coords[0]!.y.toFixed(1)}`

  const clampY = (y: number) => Math.max(minY, Math.min(maxY, y))
  let d = `M ${coords[0]!.x.toFixed(1)} ${coords[0]!.y.toFixed(1)}`

  for (let i = 0; i < coords.length - 1; i += 1) {
    const p0 = coords[Math.max(0, i - 1)]!
    const p1 = coords[i]!
    const p2 = coords[i + 1]!
    const p3 = coords[Math.min(coords.length - 1, i + 2)]!

    const cp1x = p1.x + (p2.x - p0.x) / 6
    const cp1y = clampY(p1.y + (p2.y - p0.y) / 6)
    const cp2x = p2.x - (p3.x - p1.x) / 6
    const cp2y = clampY(p2.y - (p3.y - p1.y) / 6)

    d += ` C ${cp1x.toFixed(1)} ${cp1y.toFixed(1)}, ${cp2x.toFixed(1)} ${cp2y.toFixed(1)}, ${p2.x.toFixed(1)} ${p2.y.toFixed(1)}`
  }
  return d
}

/**
 * Sparkline draws the last minute of throughput using smooth cubic curves
 * and soft gradient area fills. Memoized to honor the 1Hz render budget.
 */
export const Sparkline = memo(function Sparkline({
  points,
  width = 240,
  height = 56,
  fullWidth = false,
  minimal = false,
}: {
  points: { upBps: number; downBps: number }[]
  width?: number
  height?: number
  fullWidth?: boolean
  minimal?: boolean
}) {
  const gradId = useId()
  const hostRef = useRef<HTMLDivElement>(null)
  const [measuredW, setMeasuredW] = useState(width)
  const hasChart = points.length >= 2

  useEffect(() => {
    if (!fullWidth || !hostRef.current || typeof ResizeObserver === 'undefined') return
    const el = hostRef.current
    const update = () => {
      const next = Math.round(el.clientWidth)
      if (next > 0) setMeasuredW(next)
    }
    update()
    const obs = new ResizeObserver(update)
    obs.observe(el)
    return () => obs.disconnect()
  }, [fullWidth, hasChart])

  if (!hasChart) {
    return (
      <div
        ref={hostRef}
        style={{
          width: fullWidth ? '100%' : width,
          height,
          border: '1px dashed var(--border)',
          borderRadius: 9,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          fontSize: 11,
          color: 'var(--text-faint)',
          background: 'color-mix(in srgb, var(--bg) 45%, transparent)',
        }}
      >
        等待流量采样…
      </div>
    )
  }

  const renderW = fullWidth ? Math.max(120, measuredW) : width
  const peak = Math.max(1024, ...points.map((p) => Math.max(p.upBps, p.downBps)))
  const headerH = minimal ? 0 : 14
  const svgH = Math.max(16, height - headerH)
  const padTop = 4
  const padBot = 3
  const usableH = Math.max(6, svgH - padTop - padBot)
  const stepX = renderW / (points.length - 1)
  const scaleY = (value: number) => padTop + usableH - (value / peak) * usableH

  const downCoords = points.map((p, i) => ({ x: i * stepX, y: scaleY(p.downBps) }))
  const upCoords = points.map((p, i) => ({ x: i * stepX, y: scaleY(p.upBps) }))
  const downLine = buildSmoothPath(downCoords, padTop, svgH - padBot)
  const upLine = buildSmoothPath(upCoords, padTop, svgH - padBot)
  const areaPath = `${downLine} L ${renderW} ${svgH} L 0 ${svgH} Z`
  const lastDown = downCoords[downCoords.length - 1]!

  return (
    <div
      ref={hostRef}
      style={{
        width: fullWidth ? '100%' : width,
        height,
        display: 'flex',
        flexDirection: 'column',
      }}
    >
      {!minimal ? (
        <div
          className="tnum"
          style={{
            height: headerH,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            fontSize: 10,
            lineHeight: 1,
            color: 'var(--text-faint)',
            flex: 'none',
          }}
        >
          <span className="v-text-cap">60s 速率</span>
          <span className="v-text-cap">峰值 {formatRate(peak)}</span>
        </div>
      ) : null}
      <svg
        width="100%"
        height={svgH}
        viewBox={`0 0 ${renderW} ${svgH}`}
        style={{ display: 'block', overflow: 'visible', flex: 'none' }}
        aria-label="最近一分钟速率曲线"
      >
        <defs>
          <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--ok)" stopOpacity="0.2" />
            <stop offset="85%" stopColor="var(--ok)" stopOpacity="0.02" />
            <stop offset="100%" stopColor="var(--ok)" stopOpacity="0" />
          </linearGradient>
        </defs>
        {!minimal ? (
          <>
            <line
              x1="0"
              y1={svgH * 0.5}
              x2={renderW}
              y2={svgH * 0.5}
              stroke="var(--border)"
              strokeWidth="1"
              strokeDasharray="3 4"
            />
            <line
              x1="0"
              y1={svgH - 1}
              x2={renderW}
              y2={svgH - 1}
              stroke="var(--border)"
              strokeWidth="1"
            />
          </>
        ) : null}
        <path d={areaPath} fill={`url(#${gradId})`} />
        {!minimal ? (
          <path
            d={upLine}
            fill="none"
            stroke="var(--info)"
            strokeOpacity="0.55"
            strokeWidth={1.25}
            strokeDasharray="3 3"
          />
        ) : null}
        <path
          d={downLine}
          fill="none"
          stroke="var(--ok)"
          strokeWidth={minimal ? 1.5 : 1.7}
          strokeLinecap="round"
        />
        <circle cx={lastDown.x} cy={lastDown.y} r={minimal ? 2.2 : 2.6} fill="var(--ok)" />
        {!minimal ? <circle cx={lastDown.x} cy={lastDown.y} r={5} fill="var(--ok)" fillOpacity="0.18" /> : null}
      </svg>
    </div>
  )
})

/** Middle-truncates long hostnames, paths, or rules so start and tail stay readable. */
export function MiddleTruncate({
  text,
  tailChars = 14,
  className,
  style,
  title,
}: {
  text: string
  tailChars?: number
  className?: string
  style?: CSSProperties
  title?: string
}) {
  if (text.length <= tailChars + 6) {
    return (
      <span
        className={className}
        style={{
          display: 'inline-block',
          maxWidth: '100%',
          minWidth: 0,
          overflow: 'hidden',
          textOverflow: 'ellipsis',
          whiteSpace: 'nowrap',
          verticalAlign: 'bottom',
          ...style,
        }}
        title={title ?? text}
      >
        {text}
      </span>
    )
  }
  const head = text.slice(0, text.length - tailChars)
  const tail = text.slice(-tailChars)
  return (
    <span
      className={className}
      title={title ?? text}
      style={{
        display: 'inline-flex',
        alignItems: 'baseline',
        minWidth: 0,
        maxWidth: '100%',
        ...style,
      }}
    >
      <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: '0 1 auto', minWidth: 0 }}>
        {head}
      </span>
      <span style={{ flex: '0 0 auto', whiteSpace: 'nowrap' }}>{tail}</span>
    </span>
  )
}

/** Styled inline code pill for commands, tool names, and key=value params. */
export function InlineCode({ children, title }: { children: ReactNode; title?: string }) {
  return (
    <code className="v-inline-code selectable" title={title}>
      {children}
    </code>
  )
}

/** Two-column aligned key-value row without inline colons. */
export function KeyValueRow({
  label,
  value,
  labelWidth = 84,
}: {
  label: string
  value: ReactNode
  labelWidth?: number
}) {
  return (
    <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 12, padding: '4px 0' }}>
      <span style={{ width: labelWidth, flex: 'none', fontSize: 11.5, color: 'var(--text-faint)' }}>{label}</span>
      <div style={{ flex: '1 1 auto', minWidth: 0, textAlign: 'right', fontSize: 12, color: 'var(--text)' }}>
        {value}
      </div>
    </div>
  )
}


/** Empty is a clean one-line placeholder. */
export function Empty({ children }: { children: ReactNode }) {
  return (
    <div style={{ padding: '26px 14px', textAlign: 'center', color: 'var(--text-faint)', fontSize: 12.5 }}>
      {children}
    </div>
  )
}

/** EmptyState provides a guided empty state with icon, title, description, and actions. */
export function EmptyState({
  icon,
  title,
  description,
  action,
}: {
  icon?: ReactNode
  title: string
  description?: string
  action?: ReactNode
}) {
  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        textAlign: 'center',
        padding: '38px 20px',
        gap: 8,
      }}
    >
      {icon ? (
        <div
          style={{
            width: 40,
            height: 40,
            borderRadius: 10,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            background: 'var(--surface-raised)',
            border: '1px solid var(--border)',
            color: 'var(--text-muted)',
            marginBottom: 4,
          }}
        >
          {icon}
        </div>
      ) : null}
      <div style={{ fontSize: 13.5, fontWeight: 600, color: 'var(--text)' }}>{title}</div>
      {description ? (
        <div style={{ fontSize: 12, color: 'var(--text-faint)', maxWidth: 360, lineHeight: 1.5 }}>{description}</div>
      ) : null}
      {action ? <div style={{ marginTop: 8, display: 'flex', gap: 8 }}>{action}</div> : null}
    </div>
  )
}

/** Shared stateless toast banner usable in both MainWindow and TrayPanel. */
export function ToastBanner({
  toast,
  onClear,
  compact = false,
}: {
  toast: { kind: 'ok' | 'error'; text: string; action?: { label: string; onClick: () => void | Promise<void> } } | null
  onClear: () => void
  compact?: boolean
}) {
  const [hovered, setHovered] = useState(false)

  useEffect(() => {
    if (!toast || hovered) return
    const timer = window.setTimeout(onClear, toast.action ? 5200 : 3200)
    return () => window.clearTimeout(timer)
  }, [toast, hovered, onClear])

  if (!toast) return null
  const ok = toast.kind === 'ok'
  const colour = ok ? 'var(--ok)' : 'var(--danger)'

  return (
    <div
      role="status"
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      onClick={onClear}
      className="v-toast selectable"
      style={{
        position: 'fixed',
        right: compact ? 10 : 20,
        left: compact ? 10 : undefined,
        bottom: compact ? 48 : 20,
        zIndex: 95,
        maxWidth: compact ? undefined : 460,
        display: 'flex',
        alignItems: 'center',
        gap: 8,
        padding: compact ? '7px 11px' : '9px 14px',
        fontSize: compact ? 11.5 : 12.5,
        borderRadius: 10,
        background: 'var(--surface)',
        color: 'var(--text)',
        border: `1px solid color-mix(in srgb, ${colour} 44%, var(--border-strong))`,
        boxShadow: 'var(--highlight-top), var(--shadow-lg)',
        cursor: 'pointer',
      }}
    >
      {ok ? (
        <CheckCircle2 size={14} style={{ color: colour, flex: 'none' }} />
      ) : (
        <AlertCircle size={14} style={{ color: colour, flex: 'none' }} />
      )}
      <span style={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', flex: '1 1 auto' }}>{toast.text}</span>
      {toast.action ? (
        <button
          type="button"
          onClick={(event) => {
            event.stopPropagation()
            const act = toast.action!
            onClear()
            void Promise.resolve(act.onClick()).catch(() => {})
          }}
          className="v-btn v-btn-sm v-toggle-pill-active"
          style={{ height: 28, padding: '0 10px', fontSize: 11.5, flex: 'none' }}
        >
          <span className="v-text-cap">{toast.action.label}</span>
        </button>
      ) : null}
    </div>
  )
}

