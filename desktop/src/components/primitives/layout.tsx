/**
 * Structural containers, setting groups, modal stack, and confirmation dialog.
 */

import { useEffect, useRef, type CSSProperties, type ReactNode } from 'react'
import { X } from 'lucide-react'
import { Button } from './inputs'
import { hasOpenModal, isTopModal, popModal, pushModal } from './modalStack'

export { hasOpenModal }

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
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6, minWidth: 0 }}>
            <h2 className="v-text-cap" style={{ margin: 0, fontSize: 13.5, fontWeight: 600, lineHeight: 1.2, letterSpacing: '0.005em' }}>
              {title}
            </h2>
            {subtitle ? (
              <span className="v-text-cap" style={{ fontSize: 11.5, lineHeight: 1.3, color: 'var(--text-faint)' }}>
                {subtitle}
              </span>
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
    <section style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
      <div
        style={{
          display: 'flex',
          alignItems: subtitle ? 'flex-end' : 'center',
          justifyContent: 'space-between',
          gap: 12,
          padding: '0 2px',
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          <h3 className="v-text-cap" style={{ margin: 0, fontSize: 13, fontWeight: 600, lineHeight: 1.2, color: 'var(--text)' }}>
            {title}
          </h3>
          {subtitle ? (
            <span className="v-text-cap" style={{ fontSize: 11.5, lineHeight: 1.35, color: 'var(--text-faint)' }}>
              {subtitle}
            </span>
          ) : null}
        </div>
        {right ? <div style={{ display: 'flex', alignItems: 'center', gap: 6, flex: 'none' }}>{right}</div> : null}
      </div>
      <div className="v-group-list">{children}</div>
    </section>
  )
}

/** Single row inside SettingGroup: optically symmetric top/bottom padding whether badge is present or not. */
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
      <div style={{ display: 'flex', flexDirection: 'column', gap: 9, minWidth: 0, flex: '1 1 auto' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 7, flexWrap: 'wrap' }}>
          <span className="v-text-cap" style={{ fontSize: 13, fontWeight: 500, lineHeight: 1.2, color: 'var(--text)' }}>
            {label}
          </span>
          {badge ? <span style={{ display: 'inline-flex', alignItems: 'center', marginBlock: -5 }}>{badge}</span> : null}
        </div>
        {hint ? (
          <span className="v-text-cap" style={{ fontSize: 11.5, color: 'var(--text-faint)', lineHeight: 1.4 }}>
            {hint}
          </span>
        ) : null}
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
    const id = pushModal()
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
      if (event.key === 'Escape' && isTopModal(id)) {
        event.preventDefault()
        event.stopPropagation()
        onCloseRef.current()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener('keydown', onKey)
      popModal(id)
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
