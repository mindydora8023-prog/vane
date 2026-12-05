/**
 * Pure UI primitives shared across every desktop screen.
 *
 * Deliberately stateless with zero store or API imports so parent pages can
 * enforce the 1Hz tick render budget cleanly.
 */

import {
  forwardRef,
  memo,
  useEffect,
  useId,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
  type SelectHTMLAttributes,
} from 'react'
import { AlertCircle, Check, CheckCircle2, ChevronDown, Loader2, Search, X } from 'lucide-react'
import type { HealthState } from '../api/types'

let modalSeq = 0
const openModalStack: number[] = []

/** Returns true if any Modal/ConfirmDialog is currently mounted. */
export function hasOpenModal(): boolean {
  return openModalStack.length > 0
}

/** Brand mark: sculptural dual-wing wind vane matching Vane's flagship app icon. */
export function VaneLogo({ size = 22 }: { size?: number }) {
  const blueGrad = useId()
  const greenGrad = useId()
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id={blueGrad} x1="4" y1="4" x2="20" y2="12" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#69A3FF" />
          <stop offset="100%" stopColor="#38BDF8" />
        </linearGradient>
        <linearGradient id={greenGrad} x1="10" y1="10" x2="20" y2="20" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#34D399" />
          <stop offset="100%" stopColor="#10B981" />
        </linearGradient>
      </defs>
      <rect
        width="24"
        height="24"
        rx="6.5"
        fill="color-mix(in srgb, var(--surface-raised) 88%, var(--bg))"
        stroke="var(--border-strong)"
      />
      <circle cx="12" cy="12" r="7.5" stroke="var(--border)" strokeWidth="0.75" strokeDasharray="1.5 2.5" />
      <path d="M5.2 10.6L18.4 5.4L12.1 11.7L5.2 10.6Z" fill={`url(#${blueGrad})`} />
      <path d="M18.6 5.6L13.4 18.8L12.3 11.9L18.6 5.6Z" fill={`url(#${greenGrad})`} />
    </svg>
  )
}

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

/** StatusDot is the one status light, with an optional soft pulse halo. */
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

/** Pill is a small semantic badge. */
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
        background: colour ? `color-mix(in srgb, ${colour} 13%, transparent)` : 'var(--surface-raised)',
        border: `1px solid ${colour ? `color-mix(in srgb, ${colour} 28%, transparent)` : 'var(--border)'}`,
      }}
    >
      {icon}
      {children}
    </span>
  )
}

/** DelayBadge renders a lightweight dot + tabular ms, keeping refused/failed crisp. */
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
      <Pill colour="var(--warn)" title="站点拒绝该节点位置；节点本身可连通">
        {httpStatus || 403} 拒绝
      </Pill>
    )
  }
  if (failed) {
    return (
      <span
        className="tnum"
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          gap: 5,
          fontSize: 11,
          fontWeight: 500,
          color: 'var(--danger)',
        }}
      >
        <span style={{ width: 6, height: 6, borderRadius: '50%', background: 'var(--danger)', flex: 'none' }} />
        超时
      </span>
    )
  }
  if (delay <= 0) {
    return (
      <span className="tnum" style={{ fontSize: 11, color: 'var(--text-faint)' }}>
        —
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
        fontSize: 11.5,
        fontWeight: 500,
        color: c,
      }}
    >
      <span style={{ width: 6, height: 6, borderRadius: '50%', background: c, flex: 'none' }} />
      {delay}ms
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
}: {
  points: { upBps: number; downBps: number }[]
  width?: number
  height?: number
  fullWidth?: boolean
}) {
  const gradId = useId()
  const hostRef = useRef<HTMLDivElement>(null)
  const [measuredW, setMeasuredW] = useState(width)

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
  }, [fullWidth])

  if (points.length < 2) {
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
  const padTop = 5
  const padBot = 3
  const usableH = Math.max(6, height - padTop - padBot)
  const stepX = renderW / (points.length - 1)
  const scaleY = (value: number) => padTop + usableH - (value / peak) * usableH

  const downCoords = points.map((p, i) => ({ x: i * stepX, y: scaleY(p.downBps) }))
  const upCoords = points.map((p, i) => ({ x: i * stepX, y: scaleY(p.upBps) }))
  const downLine = buildSmoothPath(downCoords, padTop, height - padBot)
  const upLine = buildSmoothPath(upCoords, padTop, height - padBot)
  const areaPath = `${downLine} L ${renderW} ${height} L 0 ${height} Z`
  const lastDown = downCoords[downCoords.length - 1]!

  return (
    <div ref={hostRef} style={{ position: 'relative', width: fullWidth ? '100%' : width, height }}>
      <svg
        width="100%"
        height={height}
        viewBox={`0 0 ${renderW} ${height}`}
        style={{ display: 'block', overflow: 'visible' }}
        aria-label="最近一分钟速率曲线"
      >
        <defs>
          <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--accent)" stopOpacity="0.26" />
            <stop offset="85%" stopColor="var(--accent)" stopOpacity="0.02" />
            <stop offset="100%" stopColor="var(--accent)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <line
          x1="0"
          y1={height * 0.5}
          x2={renderW}
          y2={height * 0.5}
          stroke="var(--border)"
          strokeWidth="1"
          strokeDasharray="3 4"
        />
        <line
          x1="0"
          y1={height - 1}
          x2={renderW}
          y2={height - 1}
          stroke="var(--border)"
          strokeWidth="1"
        />
        <path d={areaPath} fill={`url(#${gradId})`} />
        <path
          d={upLine}
          fill="none"
          stroke="var(--ok)"
          strokeOpacity="0.55"
          strokeWidth={1.25}
          strokeDasharray="3 3"
        />
        <path
          d={downLine}
          fill="none"
          stroke="var(--accent)"
          strokeWidth={1.8}
          strokeLinecap="round"
        />
        <circle cx={lastDown.x} cy={lastDown.y} r={3} fill="var(--accent)" />
        <circle cx={lastDown.x} cy={lastDown.y} r={6} fill="var(--accent)" fillOpacity="0.22" />
      </svg>
      <span
        className="tnum"
        style={{
          position: 'absolute',
          top: 0,
          right: 2,
          fontSize: 10,
          color: 'var(--text-faint)',
          pointerEvents: 'none',
        }}
      >
        峰值 {formatRate(peak)}
      </span>
    </div>
  )
})

/** Button with consistent sizes, hover transitions, and optional loading spinner. */
export function Button({
  children,
  onClick,
  variant = 'default',
  disabled = false,
  loading = false,
  title,
  small = false,
  iconOnly = false,
  type = 'button',
  style,
}: {
  children: ReactNode
  onClick?: (event: React.MouseEvent<HTMLButtonElement>) => void
  variant?: 'default' | 'primary' | 'danger' | 'ghost' | 'ok'
  disabled?: boolean
  loading?: boolean
  title?: string
  small?: boolean
  iconOnly?: boolean
  type?: 'button' | 'submit'
  style?: CSSProperties
}) {
  const classes = [
    'v-btn',
    `v-btn-${variant}`,
    small ? 'v-btn-sm' : '',
    iconOnly ? 'v-btn-icon' : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <button type={type} onClick={onClick} disabled={disabled || loading} title={title} className={classes} style={style}>
      {loading ? <Loader2 size={13} className="v-spin" /> : null}
      {children}
    </button>
  )
}

/** Accessible animated toggle switch replacing raw checkboxes. */
export function Switch({
  checked,
  onChange,
  disabled = false,
  tone = 'accent',
  ariaLabel,
}: {
  checked: boolean
  onChange: (next: boolean) => void
  disabled?: boolean
  tone?: 'accent' | 'ok'
  ariaLabel?: string
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={[
        'v-switch',
        checked ? 'v-switch-checked' : '',
        tone === 'ok' ? 'v-switch-ok' : '',
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <span className="v-switch-thumb" />
    </button>
  )
}

/** Accessible styled checkbox for node/list multi-selection. */
export function Checkbox({
  checked,
  onChange,
  disabled = false,
  ariaLabel,
}: {
  checked: boolean
  onChange: (next: boolean) => void
  disabled?: boolean
  ariaLabel?: string
}) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={(event) => {
        event.stopPropagation()
        onChange(!checked)
      }}
      className={`v-checkbox ${checked ? 'v-checkbox-checked' : ''}`}
    >
      {checked ? <Check size={11} strokeWidth={3} /> : null}
    </button>
  )
}

/** Unified segmented control replacing ad-hoc border-joined button bars. */
export function SegmentedControl<T extends string>({
  value,
  options,
  onChange,
  disabled = false,
  fullWidth = false,
  small = false,
}: {
  value: T
  options: { value: T; label: string; title?: string; icon?: ReactNode }[]
  onChange: (next: T) => void
  disabled?: boolean
  fullWidth?: boolean
  small?: boolean
}) {
  return (
    <div className="v-seg" style={fullWidth ? { display: 'flex', width: '100%' } : undefined}>
      {options.map((opt) => {
        const active = value === opt.value
        return (
          <button
            key={opt.value}
            type="button"
            title={opt.title}
            disabled={disabled}
            onClick={() => onChange(opt.value)}
            className={`v-seg-btn ${active ? 'v-seg-btn-active' : ''}`}
            style={{
              ...(fullWidth ? { flex: 1 } : {}),
              ...(small ? { padding: '2px 8px', fontSize: 11.5 } : {}),
            }}
          >
            {opt.icon}
            {opt.label}
          </button>
        )
      })}
    </div>
  )
}

/** SearchInput with magnifying glass icon, clear button, and shortcut hook. */
export const SearchInput = forwardRef<
  HTMLInputElement,
  {
    value: string
    onChange: (value: string) => void
    placeholder?: string
    style?: CSSProperties
    autoFocus?: boolean
    compact?: boolean
    shortcutTarget?: boolean
  }
>(function SearchInput(
  { value, onChange, placeholder = '搜索…', style, autoFocus = false, compact = false, shortcutTarget = true },
  ref,
) {
  return (
    <div style={{ position: 'relative', display: 'flex', alignItems: 'center', minWidth: 0, ...style }}>
      <Search
        size={13}
        style={{
          position: 'absolute',
          left: 9,
          color: 'var(--text-faint)',
          pointerEvents: 'none',
        }}
      />
      <input
        ref={ref}
        type="text"
        value={value}
        autoFocus={autoFocus}
        spellCheck={false}
        data-vane-search={shortcutTarget ? 'true' : undefined}
        placeholder={placeholder}
        onChange={(event) => onChange(event.target.value)}
        className="v-input"
        style={{
          height: compact ? 28 : 32,
          paddingLeft: 29,
          paddingRight: value ? 26 : 10,
          fontSize: compact ? 12 : 12.5,
        }}
      />
      {value ? (
        <button
          type="button"
          aria-label="清空搜索"
          onClick={() => onChange('')}
          style={{
            position: 'absolute',
            right: 6,
            display: 'inline-flex',
            alignItems: 'center',
            justifyContent: 'center',
            width: 18,
            height: 18,
            borderRadius: 4,
            border: 'none',
            background: 'transparent',
            color: 'var(--text-faint)',
            cursor: 'pointer',
          }}
        >
          <X size={12} />
        </button>
      ) : null}
    </div>
  )
})

/** Styled select dropdown matching Vane's token palette. */
export function Select({
  style,
  children,
  ...props
}: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <div style={{ position: 'relative', display: 'inline-flex', alignItems: 'center', ...style }}>
      <select {...props} className="v-select" style={{ width: '100%' }}>
        {children}
      </select>
      <ChevronDown
        size={13}
        style={{
          position: 'absolute',
          right: 8,
          pointerEvents: 'none',
          color: 'var(--text-faint)',
        }}
      />
    </div>
  )
}

/** Field is a labelled input, laid out consistently everywhere. */
export function Field({
  label,
  children,
  hint,
  badge,
}: {
  label: string
  children: ReactNode
  hint?: string
  badge?: ReactNode
}) {
  return (
    <label style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
      <span style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12, color: 'var(--text-muted)', fontWeight: 500 }}>
        <span>{label}</span>
        {badge}
      </span>
      {children}
      {hint ? <span style={{ fontSize: 11, color: 'var(--text-faint)', lineHeight: 1.45 }}>{hint}</span> : null}
    </label>
  )
}

/** Legacy inputStyle kept compatible with v-input tokens. */
export const inputStyle: CSSProperties = {
  height: 32,
  padding: '0 10px',
  fontSize: 12.5,
  borderRadius: 7,
  background: 'var(--bg)',
  color: 'var(--text)',
  border: '1px solid var(--border)',
  outline: 'none',
  fontFamily: 'inherit',
  minWidth: 0,
}

/** Section card with subtle header, optional icon/subtitle/action slot. */
export function Section({
  title,
  subtitle,
  icon,
  right,
  children,
  bodyStyle,
  noPadding = false,
}: {
  title: string
  subtitle?: string
  icon?: ReactNode
  right?: ReactNode
  children: ReactNode
  bodyStyle?: CSSProperties
  noPadding?: boolean
}) {
  return (
    <section className="v-surface" style={{ overflow: 'hidden' }}>
      <header
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 10,
          padding: '11px 16px',
          borderBottom: '1px solid var(--border)',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
          {icon ? (
            <span style={{ color: 'var(--text-muted)', display: 'inline-flex', flex: 'none' }}>{icon}</span>
          ) : null}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
            <h2 style={{ margin: 0, fontSize: 13.5, fontWeight: 600, letterSpacing: '0.005em' }}>{title}</h2>
            {subtitle ? (
              <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>{subtitle}</span>
            ) : null}
          </div>
        </div>
        {right ? <div style={{ display: 'flex', alignItems: 'center', gap: 6, flex: 'none' }}>{right}</div> : null}
      </header>
      <div style={{ padding: noPadding ? 0 : 16, ...bodyStyle }}>{children}</div>
    </section>
  )
}

/** OrbStack / macOS style grouped setting list container with external header. */
export function SettingGroup({
  title,
  subtitle,
  right,
  children,
}: {
  title: string
  subtitle?: string
  right?: ReactNode
  children: ReactNode
}) {
  return (
    <section style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
      <div style={{ display: 'flex', alignItems: 'flex-end', justifyContent: 'space-between', gap: 12, padding: '0 4px' }}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
          <h3 style={{ margin: 0, fontSize: 13, fontWeight: 600, color: 'var(--text)' }}>{title}</h3>
          {subtitle ? <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>{subtitle}</span> : null}
        </div>
        {right ? <div style={{ display: 'flex', alignItems: 'center', gap: 6, flex: 'none' }}>{right}</div> : null}
      </div>
      <div className="v-group-list">{children}</div>
    </section>
  )
}

/** Single row inside SettingGroup: label + description on left, aligned control on right. */
export function SettingRow({
  label,
  hint,
  badge,
  children,
}: {
  label: string
  hint?: ReactNode
  badge?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="v-group-row">
      <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0, flex: '1 1 auto' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 7, flexWrap: 'wrap' }}>
          <span style={{ fontSize: 13, fontWeight: 500, color: 'var(--text)' }}>{label}</span>
          {badge}
        </div>
        {hint ? <span style={{ fontSize: 11.5, color: 'var(--text-faint)', lineHeight: 1.45 }}>{hint}</span> : null}
      </div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flex: 'none' }}>{children}</div>
    </div>
  )
}

/** Modal dialog with topmost Esc-to-close, focus restoration, and backdrop dismissal. */
export function Modal({
  open,
  onClose,
  title,
  subtitle,
  children,
  footer,
  width = 480,
}: {
  open: boolean
  onClose: () => void
  title: string
  subtitle?: string
  children: ReactNode
  footer?: ReactNode
  width?: number
}) {
  const panelRef = useRef<HTMLDivElement>(null)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose

  useEffect(() => {
    if (!open) return
    const id = ++modalSeq
    openModalStack.push(id)
    const prevFocus = document.activeElement as HTMLElement | null

    const timer = window.setTimeout(() => {
      const panel = panelRef.current
      if (!panel) return
      const autoTarget = panel.querySelector<HTMLElement>(
        '[autofocus], input, textarea, select, button',
      )
      autoTarget?.focus()
    }, 0)

    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && openModalStack[openModalStack.length - 1] === id) {
        event.preventDefault()
        event.stopPropagation()
        onCloseRef.current()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener('keydown', onKey)
      const idx = openModalStack.lastIndexOf(id)
      if (idx >= 0) openModalStack.splice(idx, 1)
      if (prevFocus && typeof prevFocus.focus === 'function') {
        prevFocus.focus()
      }
    }
  }, [open])

  if (!open) return null

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 60,
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 16,
      }}
    >
      <div
        className="v-drawer-backdrop"
        onClick={onClose}
        style={{ position: 'absolute', inset: 0 }}
        aria-hidden
      />
      <div
        ref={panelRef}
        className="v-modal-panel"
        style={{
          position: 'relative',
          width,
          maxWidth: '100%',
          maxHeight: '88vh',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        }}
      >
        <header
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 10,
            padding: '12px 16px',
            borderBottom: '1px solid var(--border)',
          }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
            <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>{title}</h3>
            {subtitle ? <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>{subtitle}</span> : null}
          </div>
          <Button small iconOnly variant="ghost" onClick={onClose} title="关闭 (Esc)">
            <X size={15} />
          </Button>
        </header>
        <div style={{ padding: 16, overflowY: 'auto', flex: '1 1 auto' }}>{children}</div>
        {footer ? (
          <footer
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'flex-end',
              gap: 8,
              padding: '10px 16px',
              borderTop: '1px solid var(--border)',
              background: 'var(--bg)',
            }}
          >
            {footer}
          </footer>
        ) : null}
      </div>
    </div>
  )
}

/** ConfirmDialog replaces window.confirm with a themed modal confirmation. */
export function ConfirmDialog({
  open,
  title,
  message,
  confirmLabel = '确认',
  danger = true,
  busy = false,
  onConfirm,
  onCancel,
}: {
  open: boolean
  title: string
  message: string
  confirmLabel?: string
  danger?: boolean
  busy?: boolean
  onConfirm: () => void
  onCancel: () => void
}) {
  return (
    <Modal
      open={open}
      onClose={onCancel}
      title={title}
      width={400}
      footer={
        <>
          <Button variant="ghost" onClick={onCancel} disabled={busy}>
            取消
          </Button>
          <Button variant={danger ? 'danger' : 'primary'} loading={busy} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <p style={{ margin: 0, fontSize: 13, lineHeight: 1.6, color: 'var(--text-muted)' }}>{message}</p>
    </Modal>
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

/** quotaPercent computes clamped usage percentage. */
export function quotaPercent(used: number, total: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.round((used / total) * 100))
}

/** Shared stateless toast banner usable in both MainWindow and TrayPanel. */
export function ToastBanner({
  toast,
  onClear,
  compact = false,
}: {
  toast: { kind: 'ok' | 'error'; text: string } | null
  onClear: () => void
  compact?: boolean
}) {
  useEffect(() => {
    if (!toast) return
    const timer = window.setTimeout(onClear, 3200)
    return () => window.clearTimeout(timer)
  }, [toast, onClear])

  if (!toast) return null
  const ok = toast.kind === 'ok'
  const colour = ok ? 'var(--ok)' : 'var(--danger)'

  return (
    <div
      role="status"
      onClick={onClear}
      className="v-toast selectable"
      style={{
        position: 'fixed',
        right: compact ? 10 : 20,
        left: compact ? 10 : undefined,
        bottom: compact ? 48 : 20,
        zIndex: 95,
        maxWidth: compact ? undefined : 420,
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
      <span style={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' }}>{toast.text}</span>
    </div>
  )
}
