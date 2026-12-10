/**
 * Pure UI primitives shared across every desktop screen.
 *
 * Deliberately stateless with zero store or API imports so parent pages can
 * enforce the 1Hz tick render budget cleanly.
 */

import {
  Children,
  forwardRef,
  memo,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
} from 'react'
import { AlertCircle, Check, CheckCircle2, ChevronDown, Eye, EyeOff, FileUp, Loader2, Search, X } from 'lucide-react'
import type { HealthState } from '../api/types'

let modalSeq = 0
const openModalStack: number[] = []

/** Returns true if any Modal/ConfirmDialog is currently mounted. */
export function hasOpenModal(): boolean {
  return openModalStack.length > 0
}

/** Brand mark: Vane red-orange (#FF3D00) & white V-arrow mark matching Desktop & Android app icons. */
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
}: {
  points: { upBps: number; downBps: number }[]
  width?: number
  height?: number
  fullWidth?: boolean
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
            <stop offset="0%" stopColor="var(--ok)" stopOpacity="0.22" />
            <stop offset="85%" stopColor="var(--ok)" stopOpacity="0.02" />
            <stop offset="100%" stopColor="var(--ok)" stopOpacity="0" />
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
          stroke="var(--info)"
          strokeOpacity="0.55"
          strokeWidth={1.25}
          strokeDasharray="3 3"
        />
        <path
          d={downLine}
          fill="none"
          stroke="var(--ok)"
          strokeWidth={1.8}
          strokeLinecap="round"
        />
        <circle cx={lastDown.x} cy={lastDown.y} r={3} fill="var(--ok)" />
        <circle cx={lastDown.x} cy={lastDown.y} r={6} fill="var(--ok)" fillOpacity="0.2" />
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
    loading ? 'v-btn-loading' : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <button type={type} onClick={onClick} disabled={disabled || loading} title={title} className={classes} style={style}>
      <span
        className={loading ? 'v-btn-content-hidden' : undefined}
        style={{ display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: small ? 5 : 6 }}
      >
        {Children.map(children, (child) =>
          typeof child === 'string' || typeof child === 'number' ? (
            <span className="v-text-cap">{child}</span>
          ) : (
            child
          ),
        )}
      </span>
      {loading ? (
        <span className="v-btn-spinner" aria-hidden>
          <Loader2 size={13} className="v-spin" />
        </span>
      ) : null}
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
    <div className={`v-seg ${small ? 'v-seg-sm' : ''}`} style={fullWidth ? { display: 'flex', width: '100%' } : undefined}>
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
            style={fullWidth ? { flex: 1 } : undefined}
          >
            {opt.icon ? (
              <span style={{ display: 'inline-flex', alignItems: 'center', flex: 'none' }}>{opt.icon}</span>
            ) : null}
            <span className="v-text-cap">{opt.label}</span>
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
    surface?: boolean
    shortcutTarget?: boolean
  }
>(function SearchInput(
  { value, onChange, placeholder = '搜索…', style, autoFocus = false, compact = false, surface = false, shortcutTarget = true },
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
          ...(surface ? { background: 'var(--surface)', borderColor: 'var(--border-strong)' } : {}),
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
  small = false,
  children,
  ...props
}: SelectHTMLAttributes<HTMLSelectElement> & { small?: boolean }) {
  return (
    <div style={{ position: 'relative', display: 'inline-flex', alignItems: 'center', ...style }}>
      <select {...props} className={`v-select ${small ? 'v-select-sm' : ''}`} style={{ width: '100%' }}>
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
  error,
  badge,
}: {
  label: string
  children: ReactNode
  hint?: string
  error?: string
  badge?: ReactNode
}) {
  return (
    <label style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
      <span style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12, color: 'var(--text-muted)', fontWeight: 500 }}>
        <span>{label}</span>
        {badge}
      </span>
      {children}
      {error ? (
        <span style={{ fontSize: 11, color: 'var(--danger)', lineHeight: 1.45 }}>{error}</span>
      ) : hint ? (
        <span style={{ fontSize: 11, color: 'var(--text-faint)', lineHeight: 1.45 }}>{hint}</span>
      ) : null}
    </label>
  )
}

/** Input with fixed muted prefix/suffix slots and inline error state. */
export const AffixedInput = forwardRef<
  HTMLInputElement,
  {
    prefix?: ReactNode
    suffix?: ReactNode
    error?: boolean
    small?: boolean
    containerStyle?: CSSProperties
    inputClassName?: string
  } & Omit<InputHTMLAttributes<HTMLInputElement>, 'prefix'>
>(function AffixedInput(
  { prefix, suffix, error = false, small = false, containerStyle, inputClassName, className, disabled, ...props },
  ref,
) {
  return (
    <div
      className={`v-affix-wrap ${small ? 'v-affix-wrap-sm' : ''} ${error ? 'v-input-error' : ''} ${className ?? ''}`}
      data-disabled={disabled ? 'true' : undefined}
      style={containerStyle}
    >
      {prefix ? (
        <span className="v-affix-slot v-affix-prefix mono">
          {typeof prefix === 'string' ? <span className="v-text-cap">{prefix}</span> : prefix}
        </span>
      ) : null}
      <input
        ref={ref}
        disabled={disabled}
        {...props}
        className={[
          'v-affix-input',
          prefix ? 'v-affix-input-has-prefix' : '',
          suffix ? 'v-affix-input-has-suffix' : '',
          inputClassName ?? '',
        ]
          .filter(Boolean)
          .join(' ')}
      />
      {suffix ? (
        <span className="v-affix-slot v-affix-suffix">
          {typeof suffix === 'string' ? <span className="v-text-cap">{suffix}</span> : suffix}
        </span>
      ) : null}
    </div>
  )
})

/** Masked secret input with inline reveal toggle. */
export function SecretInput({
  containerStyle,
  inputClassName,
  ...props
}: {
  containerStyle?: CSSProperties
  inputClassName?: string
  error?: boolean
} & Omit<InputHTMLAttributes<HTMLInputElement>, 'type'>) {
  const [revealed, setRevealed] = useState(false)
  const hasValue = typeof props.value === 'string' ? props.value.length > 0 : Boolean(props.value)
  useEffect(() => {
    if (!hasValue && revealed) setRevealed(false)
  }, [hasValue, revealed])

  return (
    <AffixedInput
      {...props}
      type={revealed && hasValue ? 'text' : 'password'}
      containerStyle={containerStyle}
      inputClassName={inputClassName}
      suffix={
        hasValue ? (
          <button
            type="button"
            className="v-affix-icon-btn"
            aria-label={revealed ? '隐藏内容' : '显示内容'}
            title={revealed ? '隐藏' : '显示'}
            onClick={() => setRevealed((v) => !v)}
          >
            {revealed ? <EyeOff size={13} /> : <Eye size={13} />}
          </button>
        ) : undefined
      }
    />
  )
}

export interface SplitButtonItem {
  id: string
  label: string
  icon?: ReactNode
  disabled?: boolean
  loading?: boolean
  onClick: () => void
}

/** Primary action paired with a viewport-aware secondary dropdown menu. */
export function SplitButton({
  label,
  icon,
  loading = false,
  disabled = false,
  small = false,
  variant = 'primary',
  title,
  onClick,
  items,
}: {
  label: string
  icon?: ReactNode
  loading?: boolean
  disabled?: boolean
  small?: boolean
  variant?: 'primary' | 'default'
  title?: string
  onClick: () => void
  items: SplitButtonItem[]
}) {
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ left: number; top: number; origin: string }>({
    left: 0,
    top: 0,
    origin: 'top right',
  })
  const triggerRef = useRef<HTMLDivElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const close = () => setOpen(false)
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !hasOpenModal()) {
        event.stopPropagation()
        setOpen(false)
      }
    }
    window.addEventListener('click', close)
    window.addEventListener('blur', close)
    window.addEventListener('scroll', close, true)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('click', close)
      window.removeEventListener('blur', close)
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('keydown', onKey)
    }
  }, [open])

  useLayoutEffect(() => {
    if (!open || !triggerRef.current || !menuRef.current) return
    const rect = triggerRef.current.getBoundingClientRect()
    const menuW = menuRef.current.offsetWidth || 180
    const menuH = menuRef.current.offsetHeight || 88
    const flipX = rect.right - menuW < 8
    const left = flipX
      ? Math.min(window.innerWidth - menuW - 8, Math.max(8, rect.left))
      : Math.max(8, rect.right - menuW)
    const flipY = rect.bottom + 6 + menuH > window.innerHeight - 8 && rect.top - 6 - menuH >= 8
    const top = flipY ? rect.top - menuH - 6 : Math.min(window.innerHeight - menuH - 8, rect.bottom + 6)
    setPos({
      left,
      top,
      origin: `${flipY ? 'bottom' : 'top'} ${flipX ? 'left' : 'right'}`,
    })
  }, [open])

  const anyItemBusy = items.some((it) => it.loading)

  return (
    <div ref={triggerRef} className="v-split-group" onClick={(e) => e.stopPropagation()}>
      <Button
        small={small}
        variant={variant}
        loading={loading}
        disabled={disabled}
        title={title}
        onClick={() => {
          setOpen(false)
          onClick()
        }}
        style={{ borderTopRightRadius: 0, borderBottomRightRadius: 0 }}
      >
        {icon}
        {label}
      </Button>
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label="更多操作"
        title="更多操作"
        disabled={items.every((it) => it.disabled)}
        onClick={() => setOpen((v) => !v)}
        className={`v-btn v-btn-${variant} ${small ? 'v-btn-sm' : ''} v-split-caret`}
      >
        {anyItemBusy ? <Loader2 size={11} className="v-spin" /> : <ChevronDown size={12} />}
      </button>
      {open ? (
        <div
          ref={menuRef}
          role="menu"
          className="v-popover-menu"
          style={{
            left: pos.left,
            top: pos.top,
            transformOrigin: pos.origin,
          }}
        >
          {items.map((item) => (
            <button
              key={item.id}
              type="button"
              role="menuitem"
              disabled={item.disabled || item.loading}
              onClick={() => {
                setOpen(false)
                item.onClick()
              }}
              className="v-context-item"
              style={item.disabled || item.loading ? { opacity: 0.5, cursor: 'not-allowed' } : undefined}
            >
              {item.loading ? <Loader2 size={13} className="v-spin" /> : item.icon}
              <span>{item.label}</span>
            </button>
          ))}
        </div>
      ) : null}
    </div>
  )
}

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

/** Dashed drag-and-drop file target clarifying supported formats and size limits. */
export function Dropzone({
  accept,
  hint,
  busy = false,
  onFile,
}: {
  accept: string
  hint: string
  busy?: boolean
  onFile: (file: File) => void
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const [dragging, setDragging] = useState(false)

  return (
    <div
      role="button"
      tabIndex={0}
      onClick={() => !busy && inputRef.current?.click()}
      onKeyDown={(e) => {
        if ((e.key === 'Enter' || e.key === ' ') && !busy) {
          e.preventDefault()
          inputRef.current?.click()
        }
      }}
      onDragEnter={(e) => {
        e.preventDefault()
        setDragging(true)
      }}
      onDragOver={(e) => {
        e.preventDefault()
        if (!dragging) setDragging(true)
      }}
      onDragLeave={(e) => {
        if (e.currentTarget.contains(e.relatedTarget as Node | null)) return
        setDragging(false)
      }}
      onDrop={(e) => {
        e.preventDefault()
        setDragging(false)
        if (busy) return
        const file = e.dataTransfer.files?.[0]
        if (file) onFile(file)
      }}
      className={`v-dropzone ${dragging ? 'v-dropzone-active' : ''}`}
      style={busy ? { opacity: 0.65, cursor: 'wait' } : undefined}
    >
      <input
        ref={inputRef}
        type="file"
        accept={accept}
        style={{ display: 'none' }}
        onChange={(event) => {
          const file = event.target.files?.[0]
          event.target.value = ''
          if (file) onFile(file)
        }}
      />
      {busy ? <Loader2 size={16} className="v-spin" /> : <FileUp size={16} />}
      <span style={{ fontSize: 11.5, lineHeight: 1.45 }}>{hint}</span>
    </div>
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
      <div style={{ display: 'flex', alignItems: 'flex-end', justifyContent: 'space-between', gap: 12, padding: '0 16px' }}>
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
