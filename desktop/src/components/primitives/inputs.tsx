/**
 * Stateless form controls, buttons, segmented controls, and file dropzone.
 */

import {
  Children,
  forwardRef,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
} from 'react'
import { Check, ChevronDown, Eye, EyeOff, FileUp, Loader2, Search, X } from 'lucide-react'
import { hasOpenModal } from './modalStack'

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
