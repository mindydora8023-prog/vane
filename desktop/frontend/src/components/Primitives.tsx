import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import vaneIconUrl from '../assets/vane-icon.png';
import { getLatestTick, hasWailsRuntime, subscribeTick } from '../bridge';
import type { SpeedSample, TickView } from '../types';
import {
  VALID_ISO_REGION_CODES,
  formatBytes,
  formatRate,
  isPureAscii,
  resolveRegionIsoCode,
} from '../utils/format';

/**
 * Vane 2.0 Interlocking-Rings Brand Mark (24×24 transparent-corner squircle PNG, 1:1 with Android ic_vane_brand).
 */
export const VaneLogo: React.FC<{ active?: boolean; size?: number }> = ({ size = 24 }) => (
  <img
    src={vaneIconUrl}
    alt=""
    width={size}
    height={size}
    draggable={false}
    className="v-brand-icon"
    style={{ width: `${size}px`, height: `${size}px` }}
    aria-hidden="true"
  />
);

/**
 * Crisp SVG Right Chevron for inset-grouped disclosure rows (15px default, 16px on Hero OutboundSummaryRow).
 */
export const ChevronRight: React.FC<{ className?: string; size?: number; color?: string }> = ({
  className = '',
  size = 15,
  color = 'var(--chevron)',
}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    className={`v-svg ${className}`}
    style={{ color }}
    aria-hidden="true"
  >
    <path
      d="M9.5 6.5L15 12L9.5 17.5"
      stroke="currentColor"
      strokeWidth="2.1"
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  </svg>
);

export interface VaneIconProps {
  size?: number;
  color?: string;
  className?: string;
}

/**
 * 1:1 Android VaneIcons.kt (exact 24x24 coordinates & stroke widths from VaneIcons.kt:55-184).
 */
export const VaneIcons = {
  Proxy: ({ size = 15, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="9.5" stroke="currentColor" strokeWidth="1.85" />
      <path d="M2.8 12H21.2" stroke="currentColor" strokeWidth="1.85" strokeLinecap="round" />
      <path
        d="M12 2.5Q16.6 12 12 21.5M12 2.5Q7.4 12 12 21.5"
        stroke="currentColor"
        strokeWidth="1.85"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  Bolt: ({ size = 15, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M13 2.5L4.5 13.8H12L11 21.5L19.5 10.2H12L13 2.5Z"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  Direct: ({ size = 15, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M7 17L17 7M8.5 7H17V15.5"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  Block: ({ size = 15, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeWidth="1.9" />
      <path d="M5.7 5.7L18.3 18.3" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
    </svg>
  ),
  Pin: ({ size = 15, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <circle cx="12" cy="10" r="6.5" stroke="currentColor" strokeWidth="1.9" />
      <circle cx="12" cy="10" r="2" stroke="currentColor" strokeWidth="1.9" />
      <path d="M12 16.5V21" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
    </svg>
  ),
  Search: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <circle cx="11" cy="11" r="6.5" stroke="currentColor" strokeWidth="2" />
      <path d="M16 16L20.5 20.5" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  ),
  Refresh: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M18.55 16.59A8 8 0 0 1 4 12A8 8 0 0 1 19.16 8.43"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M19.16 3.8V8.43H14.53"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  Check: ({ size = 16, color = 'var(--accent)', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M19.5 6.5L9.2 17L4.5 12.3"
        stroke="currentColor"
        strokeWidth="2.3"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  ChevronRight: ({ size = 15, color = 'var(--chevron)', className = '' }: VaneIconProps) => (
    <ChevronRight size={size} color={color} className={className} />
  ),
  Plus: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path d="M12 5V19M5 12H19" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  ),
  Close: ({ size = 14, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M17.5 6.5L6.5 17.5M6.5 6.5L17.5 17.5"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
      />
    </svg>
  ),
  Eye: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M2 12Q12 4 22 12Q12 20 2 12Z"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="12" cy="12" r="3" stroke="currentColor" strokeWidth="1.9" />
    </svg>
  ),
  EyeOff: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M2 12Q12 4 22 12Q12 20 2 12Z"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path d="M3 3L21 21" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
    </svg>
  ),
  Edit: ({ size = 15, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M16.5 3.8L20.2 7.5L8.3 19.4L4.2 20.2L5 16.1L16.5 3.8Z"
        stroke="currentColor"
        strokeWidth="1.85"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path d="M14.3 6L18 9.7" stroke="currentColor" strokeWidth="1.85" strokeLinecap="round" />
    </svg>
  ),
  MinusCircle: ({ size = 16, color = 'var(--danger)', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeWidth="2" />
      <path d="M8 12H16" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  ),
  Sync: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M4.5 10A7.5 7.5 0 0 1 18.3 7.3M19.5 14A7.5 7.5 0 0 1 5.7 16.7"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
      />
      <path
        d="M18.6 3.8V7.6H14.8M5.4 20.2V16.4H9.2"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  Upload: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M12 15.5V4.8M7.8 9L12 4.8L16.2 9M4.8 16.8V18.2C4.8 19 5.5 19.6 6.3 19.6H17.7C18.5 19.6 19.2 19 19.2 18.2V16.8"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  Download: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M12 4.8V15.5M7.8 11.3L12 15.5L16.2 11.3M4.8 16.8V18.2C4.8 19 5.5 19.6 6.3 19.6H17.7C18.5 19.6 19.2 19 19.2 18.2V16.8"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
  Trash: ({ size = 16, color = 'currentColor', className = '' }: VaneIconProps) => (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`v-svg ${className}`}
      style={{ color }}
      aria-hidden="true"
    >
      <path
        d="M5.5 7H18.5M9.5 7V5.4C9.5 4.9 9.9 4.5 10.4 4.5H13.6C14.1 4.5 14.5 4.9 14.5 5.4V7M7.2 7L7.9 18.3C8 19.1 8.6 19.7 9.4 19.7H14.6C15.4 19.7 16 19.1 16.1 18.3L16.8 7"
        stroke="currentColor"
        strokeWidth="1.85"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  ),
};

/**
 * 1:1 Android VaneInsetDivider (0.5dp hairline with customizable start/end indents).
 */
export const VaneInsetDivider: React.FC<{ startIndent?: number; endIndent?: number }> = ({
  startIndent = 16,
  endIndent = 16,
}) => (
  <div
    className="v-hairline"
    style={{ marginLeft: `${startIndent}px`, marginRight: `${endIndent}px` }}
    aria-hidden="true"
  />
);

/**
 * Quiet Section Header above an inset-grouped surface block.
 */
export const SectionHeader: React.FC<{
  title: string;
  meta?: string;
  actionLabel?: string;
  onAction?: () => void;
  actionDisabled?: boolean;
  secondaryActionLabel?: string;
  onSecondaryAction?: () => void;
}> = ({
  title,
  meta,
  actionLabel,
  onAction,
  actionDisabled = false,
  secondaryActionLabel,
  onSecondaryAction,
}) => {
  const hasActions = Boolean((actionLabel && onAction) || (secondaryActionLabel && onSecondaryAction));
  return (
    <div className={`v-sec-head ${hasActions ? 'v-sec-head--has-action' : ''}`}>
      <div className="v-sec-head__left">
        <h2 className="v-sec-head__title v-ellipsis">{title}</h2>
        {meta && <span className="v-sec-head__meta tnum">{meta}</span>}
      </div>
      {hasActions && (
        <div className="v-sec-head__right">
          {secondaryActionLabel && onSecondaryAction && (
            <button
              type="button"
              className="v-text-btn v-text-btn--muted"
              onClick={onSecondaryAction}
            >
              {secondaryActionLabel}
            </button>
          )}
          {actionLabel && onAction && (
            <button
              type="button"
              className="v-text-btn"
              disabled={actionDisabled}
              onClick={onAction}
            >
              {actionLabel}
            </button>
          )}
        </div>
      )}
    </div>
  );
};

function useModalSheetLifecycle(open: boolean, onClose: () => void) {
  const [rendered, setRendered] = useState(open);
  const [closing, setClosing] = useState(false);
  const [dragOffsetY, setDragOffsetY] = useState(0);
  const dragStartYRef = useRef<number | null>(null);

  useEffect(() => {
    if (open) {
      setRendered(true);
      setClosing(false);
      setDragOffsetY(0);
      return;
    }
    if (!rendered) return;
    setClosing(true);
    const t = window.setTimeout(() => {
      setRendered(false);
      setClosing(false);
      setDragOffsetY(0);
    }, 170);
    return () => window.clearTimeout(t);
  }, [open, rendered]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  const handleDragPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    dragStartYRef.current = e.clientY;
    e.currentTarget.setPointerCapture(e.pointerId);
  };

  const handleDragPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (dragStartYRef.current === null) return;
    const dy = Math.max(0, e.clientY - dragStartYRef.current);
    setDragOffsetY(dy);
  };

  const handleDragPointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    if (dragStartYRef.current === null) return;
    const dy = e.clientY - dragStartYRef.current;
    dragStartYRef.current = null;
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    if (dy > 56) {
      setDragOffsetY(0);
      onClose();
    } else {
      setDragOffsetY(0);
    }
  };

  return {
    rendered,
    closing,
    dragOffsetY,
    handleDragPointerDown,
    handleDragPointerMove,
    handleDragPointerUp,
  };
}

/**
 * 1:1 Compose ModalBottomSheet without forced header/close chrome:
 * - 24px top corners, var(--bg-sheet), 640px max-width centered on wide windows, full-width at 608px
 * - Top VaneSheetDragHandle (padding 10px 0 6px, 36x4px pill, chevron @ 0.55 alpha) with drag-down dismiss
 * - Scrim click & Escape dismiss
 */
export const BottomSheet: React.FC<{
  open: boolean;
  ariaLabel: string;
  onClose: () => void;
  heightMode?: 'auto' | '84vh' | '86vh' | 'inspector';
  fixedContent?: boolean;
  noPadding?: boolean;
  className?: string;
  children: React.ReactNode;
}> = ({
  open,
  ariaLabel,
  onClose,
  heightMode = 'auto',
  fixedContent = false,
  noPadding = false,
  className = '',
  children,
}) => {
  const {
    rendered,
    closing,
    dragOffsetY,
    handleDragPointerDown,
    handleDragPointerMove,
    handleDragPointerUp,
  } = useModalSheetLifecycle(open, onClose);

  if (!rendered) return null;

  const heightCls =
    heightMode === '84vh'
      ? 'v-sheet--h84'
      : heightMode === '86vh'
        ? 'v-sheet--h86'
        : heightMode === 'inspector'
          ? 'v-sheet--inspector'
          : '';

  return createPortal(
    <div
      className={`v-sheet-scrim ${closing ? 'is-closing' : ''}`}
      onMouseDown={onClose}
    >
      <aside
        className={`v-sheet ${heightCls} ${closing ? 'is-closing' : ''} ${className}`}
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        style={dragOffsetY > 0 ? { transform: `translateY(${Math.round(dragOffsetY)}px)` } : undefined}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div
          className="v-sheet-handle-wrap"
          aria-hidden="true"
          onPointerDown={handleDragPointerDown}
          onPointerMove={handleDragPointerMove}
          onPointerUp={handleDragPointerUp}
          onPointerCancel={handleDragPointerUp}
        >
          <span className="v-sheet-handle" />
        </div>
        <div
          className={`v-bottom-sheet__content ${fixedContent ? 'v-bottom-sheet__content--fixed' : ''} ${
            noPadding ? 'v-bottom-sheet__content--nopad' : ''
          }`}
        >
          {children}
        </div>
      </aside>
    </div>,
    document.body,
  );
};

/**
 * Backward-compatible SlideSheet wrapper over ModalBottomSheet geometry.
 */
export const SlideSheet: React.FC<{
  open: boolean;
  title: string;
  subtitle?: string;
  width?: number;
  closeVariant?: 'cancel' | 'done';
  hideCloseButton?: boolean;
  headerRight?: React.ReactNode;
  footer?: React.ReactNode;
  onClose: () => void;
  children: React.ReactNode;
}> = ({
  open,
  title,
  subtitle,
  closeVariant = 'done',
  hideCloseButton = false,
  headerRight,
  footer,
  onClose,
  children,
}) => {
  const {
    rendered,
    closing,
    dragOffsetY,
    handleDragPointerDown,
    handleDragPointerMove,
    handleDragPointerUp,
  } = useModalSheetLifecycle(open, onClose);

  if (!rendered) return null;

  return createPortal(
    <div
      className={`v-sheet-scrim ${closing ? 'is-closing' : ''}`}
      onMouseDown={onClose}
    >
      <aside
        className={`v-sheet ${closing ? 'is-closing' : ''}`}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        style={dragOffsetY > 0 ? { transform: `translateY(${Math.round(dragOffsetY)}px)` } : undefined}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div
          className="v-sheet-handle-wrap"
          aria-hidden="true"
          onPointerDown={handleDragPointerDown}
          onPointerMove={handleDragPointerMove}
          onPointerUp={handleDragPointerUp}
          onPointerCancel={handleDragPointerUp}
        >
          <span className="v-sheet-handle" />
        </div>
        <div className="v-sheet__head">
          <div className="v-sheet__titles">
            <h3 className="v-sheet__title v-ellipsis">{title}</h3>
            {subtitle && <div className="v-sheet__sub v-ellipsis">{subtitle}</div>}
          </div>
          {(headerRight || !hideCloseButton) && (
            <div className="v-sheet__head-actions">
              {headerRight}
              {!hideCloseButton && (
                <button
                  type="button"
                  className={`v-text-btn ${closeVariant === 'cancel' ? 'v-text-btn--muted' : ''}`}
                  onClick={onClose}
                >
                  {closeVariant === 'cancel' ? '取消' : '完成'}
                </button>
              )}
            </div>
          )}
        </div>
        <div className="v-sheet__body">{children}</div>
        {footer && <div className="v-sheet__foot">{footer}</div>}
      </aside>
    </div>,
    document.body,
  );
};

const H_TRICOLOR_FLAGS: Record<string, [string, string, string]> = {
  DE: ['#1A1A1A', '#DD0000', '#FFCE00'],
  NL: ['#AE1C28', '#FFFFFF', '#21468B'],
  RU: ['#FFFFFF', '#0039A6', '#D52B1E'],
  AT: ['#ED2939', '#FFFFFF', '#ED2939'],
  HU: ['#CD2A3E', '#FFFFFF', '#436F4D'],
  BG: ['#FFFFFF', '#00966E', '#D62612'],
  LU: ['#EF3340', '#FFFFFF', '#00A3E0'],
  EE: ['#0072CE', '#111111', '#FFFFFF'],
  LT: ['#FDB913', '#006A44', '#C1272D'],
  LV: ['#9E3039', '#FFFFFF', '#9E3039'],
  ES: ['#AA151B', '#F1BF00', '#AA151B'],
  AR: ['#74ACDF', '#FFFFFF', '#74ACDF'],
  EG: ['#CE1126', '#FFFFFF', '#111111'],
  CO: ['#FCD116', '#003893', '#CE1126'],
};

const V_TRICOLOR_FLAGS: Record<string, [string, string, string]> = {
  FR: ['#002395', '#FFFFFF', '#ED2939'],
  IT: ['#009246', '#FFFFFF', '#CE2B37'],
  IE: ['#169B62', '#FFFFFF', '#FF883E'],
  BE: ['#1A1A1A', '#FDDA24', '#EF3340'],
  RO: ['#002B7F', '#FCD116', '#CE1126'],
  MX: ['#006847', '#FFFFFF', '#CE1126'],
  NG: ['#008751', '#FFFFFF', '#008751'],
  PE: ['#D91023', '#FFFFFF', '#D91023'],
};

const NORDIC_FLAGS: Record<string, { bg: string; cross: string; inner?: string }> = {
  SE: { bg: '#006AA7', cross: '#FECC02' },
  DK: { bg: '#C8102E', cross: '#FFFFFF' },
  FI: { bg: '#FFFFFF', cross: '#003580' },
  NO: { bg: '#BA0C2F', cross: '#FFFFFF', inner: '#00205B' },
  IS: { bg: '#02529C', cross: '#FFFFFF', inner: '#DC1E35' },
};

const ISO_BADGE_PALETTE = [
  '#334155',
  '#1E40AF',
  '#0F766E',
  '#4338CA',
  '#0369A1',
  '#6D28D9',
  '#1D4ED8',
  '#374151',
];

let flagUidCounter = 0;

function wrapFlagSvg(code: string, children: React.ReactNode): React.ReactElement {
  const clipId = `vf-${code}-${++flagUidCounter}`;
  return (
    <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label={code}>
      <defs>
        <clipPath id={clipId}>
          <rect width="17" height="12" rx="2" />
        </clipPath>
      </defs>
      <g clipPath={`url(#${clipId})`}>{children}</g>
      <rect
        x="0.35"
        y="0.35"
        width="16.3"
        height="11.3"
        rx="1.65"
        fill="none"
        stroke="rgba(100,116,139,0.26)"
        strokeWidth="0.7"
      />
    </svg>
  );
}

/**
 * 17x12px pure inline SVG Region Flag covering all 250+ ISO-3166 alpha-2 codes (zero emoji glyphs).
 */
export const RegionFlag: React.FC<{ region?: string; fallbackName?: string }> = ({
  region,
  fallbackName = '',
}) => {
  const raw = (region || '').trim().toUpperCase();
  const code =
    raw.length === 2 && VALID_ISO_REGION_CODES.has(raw) && raw !== 'AI'
      ? raw
      : resolveRegionIsoCode(raw, fallbackName);

  if (code in H_TRICOLOR_FLAGS) {
    const [top, mid, bot] = H_TRICOLOR_FLAGS[code];
    const isEs = code === 'ES';
    return wrapFlagSvg(
      code,
      <>
        <rect width="17" height="12" fill={bot} />
        <rect width="17" height={isEs ? '9' : '8'} fill={mid} />
        <rect width="17" height={isEs ? '3' : '4'} fill={top} />
        {code === 'AR' && <circle cx="8.5" cy="6" r="1.2" fill="#F6B40E" />}
      </>,
    );
  }

  if (code in V_TRICOLOR_FLAGS) {
    const [left, mid, right] = V_TRICOLOR_FLAGS[code];
    return wrapFlagSvg(
      code,
      <>
        <rect width="17" height="12" fill={right} />
        <rect width="11.34" height="12" fill={mid} />
        <rect width="5.67" height="12" fill={left} />
        {code === 'MX' && <circle cx="8.5" cy="6" r="1.15" fill="#8C5A2B" />}
      </>,
    );
  }

  if (code in NORDIC_FLAGS) {
    const n = NORDIC_FLAGS[code];
    return wrapFlagSvg(
      code,
      <>
        <rect width="17" height="12" fill={n.bg} />
        <rect x="4.8" y="0" width="2.6" height="12" fill={n.cross} />
        <rect x="0" y="4.7" width="17" height="2.6" fill={n.cross} />
        {n.inner && (
          <>
            <rect x="5.45" y="0" width="1.3" height="12" fill={n.inner} />
            <rect x="0" y="5.35" width="17" height="1.3" fill={n.inner} />
          </>
        )}
      </>,
    );
  }

  switch (code) {
    case 'HK':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#DE2910" />
          <circle
            cx="8.5"
            cy="6"
            r="2.7"
            fill="none"
            stroke="#FFFFFF"
            strokeWidth="1.2"
            strokeDasharray="1.8 1.1"
          />
          <circle cx="8.5" cy="6" r="0.9" fill="#FFFFFF" />
        </>,
      );
    case 'MO':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#00785E" />
          <circle cx="8.5" cy="5.7" r="2.3" fill="#FFFFFF" />
          <path d="M5.2 8.7Q8.5 10.1 11.8 8.7" stroke="#FFDE00" strokeWidth="1.1" fill="none" />
        </>,
      );
    case 'CN':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#DE2910" />
          <circle cx="4.2" cy="4.2" r="1.65" fill="#FFDE00" />
          <circle cx="7.4" cy="2.2" r="0.6" fill="#FFDE00" />
          <circle cx="8.4" cy="3.6" r="0.6" fill="#FFDE00" />
          <circle cx="8.2" cy="5.3" r="0.6" fill="#FFDE00" />
          <circle cx="7.1" cy="6.6" r="0.6" fill="#FFDE00" />
        </>,
      );
    case 'TW':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FE0000" />
          <rect width="8.5" height="6" fill="#000095" />
          <circle cx="4.25" cy="3" r="1.55" fill="#FFFFFF" />
        </>,
      );
    case 'JP':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FFFFFF" />
          <circle cx="8.5" cy="6" r="3.1" fill="#BC002D" />
        </>,
      );
    case 'KR':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FFFFFF" />
          <circle cx="8.5" cy="6" r="2.7" fill="#CD2E3A" />
          <path d="M5.8 6A2.7 2.7 0 0 0 11.2 6Z" fill="#0047A0" />
        </>,
      );
    case 'SG':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FFFFFF" />
          <rect width="17" height="6" fill="#EF3340" />
          <circle cx="4.6" cy="3" r="1.7" fill="#FFFFFF" />
          <circle cx="5.4" cy="3" r="1.4" fill="#EF3340" />
        </>,
      );
    case 'US':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#B22234" />
          <path d="M0 2.4H17M0 5.2H17M0 8.0H17M0 10.6H17" stroke="#FFFFFF" strokeWidth="1.25" />
          <rect width="7.6" height="6.4" fill="#3C3B6E" />
          <circle cx="2.4" cy="2.2" r="0.6" fill="#FFFFFF" />
          <circle cx="5.1" cy="2.2" r="0.6" fill="#FFFFFF" />
          <circle cx="3.8" cy="4.2" r="0.6" fill="#FFFFFF" />
        </>,
      );
    case 'CA':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FFFFFF" />
          <rect width="4.3" height="12" fill="#FF0000" />
          <rect x="12.7" width="4.3" height="12" fill="#FF0000" />
          <path d="M8.5 3.1L9.7 5.5H10.7L9.3 7.3L9.8 8.8H7.2L7.7 7.3L6.3 5.5H7.3Z" fill="#FF0000" />
        </>,
      );
    case 'GB':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#012169" />
          <path d="M0 0L17 12M17 0L0 12" stroke="#FFFFFF" strokeWidth="2.2" />
          <path d="M8.5 0V12M0 6H17" stroke="#FFFFFF" strokeWidth="3.2" />
          <path d="M8.5 0V12M0 6H17" stroke="#C8102E" strokeWidth="1.8" />
        </>,
      );
    case 'CH':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#D52B1E" />
          <rect x="7.3" y="2.6" width="2.4" height="6.8" fill="#FFFFFF" />
          <rect x="5.1" y="4.8" width="6.8" height="2.4" fill="#FFFFFF" />
        </>,
      );
    case 'PT':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FF0000" />
          <rect width="6.6" height="12" fill="#006600" />
          <circle cx="6.6" cy="6" r="1.9" fill="#FFCC00" />
        </>,
      );
    case 'PL':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#DC143C" />
          <rect width="17" height="6" fill="#FFFFFF" />
        </>,
      );
    case 'ID':
    case 'MC':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FFFFFF" />
          <rect width="17" height="6" fill="#CE1126" />
        </>,
      );
    case 'UA':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FFD700" />
          <rect width="17" height="6" fill="#0057B7" />
        </>,
      );
    case 'CZ':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#D7141A" />
          <rect width="17" height="6" fill="#FFFFFF" />
          <path d="M0 0L8.2 6L0 12Z" fill="#11457E" />
        </>,
      );
    case 'TR':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#E30A17" />
          <circle cx="7.4" cy="6" r="2.7" fill="#FFFFFF" />
          <circle cx="8.2" cy="6" r="2.15" fill="#E30A17" />
          <circle cx="10.9" cy="6" r="0.85" fill="#FFFFFF" />
        </>,
      );
    case 'IL':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#FFFFFF" />
          <rect y="1.4" width="17" height="1.6" fill="#0038B8" />
          <rect y="9" width="17" height="1.6" fill="#0038B8" />
          <circle cx="8.5" cy="6" r="1.8" fill="none" stroke="#0038B8" strokeWidth="1.1" />
        </>,
      );
    case 'AE':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="4" fill="#00732F" />
          <rect y="4" width="17" height="4" fill="#FFFFFF" />
          <rect y="8" width="17" height="4" fill="#111111" />
          <rect width="4.4" height="12" fill="#FF0000" />
        </>,
      );
    case 'IN':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="4" fill="#FF9933" />
          <rect y="4" width="17" height="4" fill="#FFFFFF" />
          <rect y="8" width="17" height="4" fill="#138808" />
          <circle cx="8.5" cy="6" r="1.25" fill="none" stroke="#000080" strokeWidth="0.9" />
        </>,
      );
    case 'TH':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#A51931" />
          <rect y="2" width="17" height="8" fill="#F4F5F8" />
          <rect y="4" width="17" height="4" fill="#2D2A4A" />
        </>,
      );
    case 'MY':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#CC0001" />
          <path d="M0 2.4H17M0 5.2H17M0 8.0H17M0 10.6H17" stroke="#FFFFFF" strokeWidth="1.2" />
          <rect width="8.5" height="6.4" fill="#010066" />
          <circle cx="4.3" cy="3.2" r="1.5" fill="#FFCC00" />
        </>,
      );
    case 'VN':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#DA251D" />
          <path
            d="M8.5 3.1L9.3 5.3H11.6L9.7 6.7L10.4 8.9L8.5 7.5L6.6 8.9L7.3 6.7L5.4 5.3H7.7Z"
            fill="#FFFF00"
          />
        </>,
      );
    case 'PH':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="6" fill="#0038A8" />
          <rect y="6" width="17" height="6" fill="#CE1126" />
          <path d="M0 0L7.6 6L0 12Z" fill="#FFFFFF" />
          <circle cx="2.7" cy="6" r="1.2" fill="#FCD116" />
        </>,
      );
    case 'AU':
    case 'NZ':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#012169" />
          <rect width="7.8" height="6" fill="#012169" />
          <path d="M0 0L7.8 6M7.8 0L0 6" stroke="#FFFFFF" strokeWidth="1.2" />
          <path d="M3.9 0V6M0 3H7.8" stroke="#FFFFFF" strokeWidth="1.8" />
          <path d="M3.9 0V6M0 3H7.8" stroke="#C8102E" strokeWidth="1" />
          <circle cx="12.5" cy="3.4" r="0.7" fill={code === 'NZ' ? '#CC142B' : '#FFFFFF'} />
          <circle cx="14.2" cy="6.2" r="0.7" fill={code === 'NZ' ? '#CC142B' : '#FFFFFF'} />
          <circle cx="11.8" cy="8.8" r="0.8" fill={code === 'NZ' ? '#CC142B' : '#FFFFFF'} />
          {code === 'AU' && <circle cx="4" cy="9" r="1" fill="#FFFFFF" />}
        </>,
      );
    case 'BR':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#009C3B" />
          <path d="M8.5 1.8L14.8 6L8.5 10.2L2.2 6Z" fill="#FFDF00" />
          <circle cx="8.5" cy="6" r="2.2" fill="#002776" />
        </>,
      );
    case 'CL':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="6" fill="#FFFFFF" />
          <rect y="6" width="17" height="6" fill="#D52B1E" />
          <rect width="6" height="6" fill="#0039A6" />
          <circle cx="3" cy="3" r="1.1" fill="#FFFFFF" />
        </>,
      );
    case 'ZA':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="6" fill="#E03C31" />
          <rect y="6" width="17" height="6" fill="#001489" />
          <path d="M0 0L7.5 6L0 12" stroke="#FFFFFF" strokeWidth="2.8" fill="none" />
          <path d="M0 0L7.5 6L0 12M7.2 6H17" stroke="#007749" strokeWidth="2" fill="none" />
          <path d="M0 2L5 6L0 10Z" fill="#111111" />
        </>,
      );
    case 'EU':
      return wrapFlagSvg(
        code,
        <>
          <rect width="17" height="12" fill="#003399" />
          <circle
            cx="8.5"
            cy="6"
            r="3.2"
            fill="none"
            stroke="#FFCC00"
            strokeWidth="1.2"
            strokeDasharray="1.1 1.4"
          />
        </>,
      );
    default:
      if (code.length === 2 && VALID_ISO_REGION_CODES.has(code)) {
        const hash = (code.charCodeAt(0) * 31 + code.charCodeAt(1)) % ISO_BADGE_PALETTE.length;
        const bg = ISO_BADGE_PALETTE[hash];
        return (
          <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label={code}>
            <rect width="17" height="12" rx="2" fill={bg} />
            <text
              x="8.5"
              y="8.4"
              textAnchor="middle"
              fill="#FFFFFF"
              fontSize="7.2"
              fontWeight="700"
              fontFamily="Segoe UI, system-ui, sans-serif"
              letterSpacing="0.2"
            >
              {code}
            </text>
          </svg>
        );
      }
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="GLOBAL">
          <rect width="17" height="12" rx="2" fill="#64748B" />
          <circle cx="8.5" cy="6" r="3.4" fill="none" stroke="#FFFFFF" strokeWidth="1.1" />
          <path d="M5.2 6H11.8M8.5 2.6V9.4" stroke="#FFFFFF" strokeWidth="1" />
        </svg>
      );
  }
};

/**
 * 1:1 Android RegionOrSemanticLead (ProxyScreen.kt:1906-1940):
 * 18x18px slot rendering a crisp 17x12px SVG RegionFlag when ISO country resolves,
 * else a 15x15px semantic stroke vector (auto->Bolt, pin->Pin, direct->Direct, block/reject->Block, default->Proxy).
 */
export const RegionOrSemanticLead: React.FC<{
  codeOrId?: string;
  fallbackName?: string;
  tint?: string;
}> = ({ codeOrId = '', fallbackName = '', tint }) => {
  const iso = resolveRegionIsoCode(codeOrId, fallbackName);
  if (iso !== 'OTHER') {
    return (
      <span className="v-lead-slot">
        <RegionFlag region={iso} fallbackName={fallbackName} />
      </span>
    );
  }
  const lower = codeOrId.trim().toLowerCase();
  if (lower === 'auto') {
    return (
      <span className="v-lead-slot">
        <VaneIcons.Bolt size={15} color={tint ?? 'var(--text-secondary)'} />
      </span>
    );
  }
  if (lower === 'pin') {
    return (
      <span className="v-lead-slot">
        <VaneIcons.Pin size={15} color={tint ?? 'var(--text-secondary)'} />
      </span>
    );
  }
  if (lower === 'direct') {
    return (
      <span className="v-lead-slot">
        <VaneIcons.Direct size={15} color={tint ?? 'var(--text-secondary)'} />
      </span>
    );
  }
  if (lower === 'block' || lower === 'reject') {
    return (
      <span className="v-lead-slot">
        <VaneIcons.Block size={15} color={tint ?? 'var(--danger)'} />
      </span>
    );
  }
  return (
    <span className="v-lead-slot">
      <VaneIcons.Proxy size={15} color={tint ?? 'var(--text-secondary)'} />
    </span>
  );
};

/**
 * Apple-green zero-border tactile Switch (`44x26px` md | `48x28px` hero).
 */
export const VaneSwitch: React.FC<{
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
  ariaLabel?: string;
  size?: 'md' | 'hero';
}> = ({ checked, onChange, disabled = false, ariaLabel = '开关', size = 'md' }) => (
  <button
    type="button"
    role="switch"
    aria-checked={checked}
    aria-label={ariaLabel}
    disabled={disabled}
    className={`v-switch ${size === 'hero' ? 'v-switch--hero' : ''} ${checked ? 'is-on' : ''}`}
    onClick={(e) => {
      e.stopPropagation();
      if (!disabled) onChange(!checked);
    }}
  >
    <span className="v-switch__thumb" />
  </button>
);

export interface SegmentOption<T extends string> {
  value: T;
  label: string;
  badge?: React.ReactNode;
}

/**
 * Zero-border recessed Segmented groove (`30px` sm | `34px` md | `36px` lg) with sliding active thumb.
 */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  size = 'sm',
  height,
  inCard = false,
  fullWidth = false,
  ariaLabel = '分段切换',
  disabled = false,
}: {
  options: Array<SegmentOption<T>>;
  value: T;
  onChange: (next: T) => void;
  size?: 'sm' | '32' | 'md' | 'lg';
  height?: 30 | 32 | 34 | 36;
  inCard?: boolean;
  fullWidth?: boolean;
  ariaLabel?: string;
  disabled?: boolean;
}) {
  const trackRef = useRef<HTMLDivElement | null>(null);
  const btnRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const [thumb, setThumb] = useState<{ left: number; width: number; ready: boolean }>({
    left: 0,
    width: 0,
    ready: false,
  });
  const [canAnimate, setCanAnimate] = useState(false);

  const activeIdx = Math.max(
    0,
    options.findIndex((o) => o.value === value),
  );

  useLayoutEffect(() => {
    const measure = () => {
      const btn = btnRefs.current[activeIdx];
      if (!btn) return;
      setThumb({
        left: btn.offsetLeft,
        width: btn.offsetWidth,
        ready: btn.offsetWidth > 0,
      });
    };
    measure();
    const ro =
      typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => measure()) : null;
    if (ro && trackRef.current) {
      ro.observe(trackRef.current);
      for (const b of btnRefs.current) {
        if (b) ro.observe(b);
      }
    }
    return () => ro?.disconnect();
  }, [activeIdx, options.length]);

  useEffect(() => {
    const id = requestAnimationFrame(() => setCanAnimate(true));
    return () => cancelAnimationFrame(id);
  }, []);

  const effectiveSizeClass =
    height === 36 || size === 'lg'
      ? 'v-seg--md v-seg--36'
      : height === 34 || size === 'md'
        ? 'v-seg--md'
        : height === 32 || size === '32'
          ? 'v-seg--32'
          : 'v-seg--sm';

  return (
    <div
      ref={trackRef}
      className={`v-seg ${effectiveSizeClass} ${inCard ? 'v-seg--in-card' : ''} ${fullWidth ? 'v-seg--full' : ''}`}
      role="tablist"
      aria-label={ariaLabel}
    >
      {thumb.ready && (
        <span
          aria-hidden="true"
          className={`v-seg__thumb ${canAnimate ? 'is-animated' : ''}`}
          style={{
            width: `${thumb.width}px`,
            transform: `translateX(${thumb.left}px)`,
          }}
        />
      )}
      {options.map((opt, idx) => {
        const active = opt.value === value;
        return (
          <button
            key={opt.value}
            ref={(el) => {
              btnRefs.current[idx] = el;
            }}
            type="button"
            role="tab"
            aria-selected={active}
            disabled={disabled}
            className={`v-seg__item ${active ? 'is-active' : ''} ${active && !thumb.ready ? 'is-fallback-bg' : ''}`}
            onClick={() => {
              if (!disabled && opt.value !== value) onChange(opt.value);
            }}
          >
            <span>{opt.label}</span>
            {opt.badge !== undefined && opt.badge !== null && (
              typeof opt.badge === 'string' || typeof opt.badge === 'number' ? (
                <span className="v-seg__count tnum">{opt.badge}</span>
              ) : (
                opt.badge
              )
            )}
          </button>
        );
      })}
    </div>
  );
}

/**
 * Isolated 1Hz leaf badge for TopBar "连接 <N>" nav tab count (hidden when 0).
 */
export const ActiveConnCountLeaf: React.FC<{ initialCount?: number; active?: boolean }> = ({
  initialCount = 0,
  active = false,
}) => {
  const [count, setCount] = useState<number>(() => {
    const cur = getLatestTick();
    return cur.activeConns > 0 ? cur.activeConns : initialCount;
  });

  useEffect(() => {
    return subscribeTick((next) => {
      setCount(next.activeConns);
    });
  }, []);

  if (count <= 0) return null;
  return <span className={`v-nav-count${active ? ' is-active' : ''}`}>{count}</span>;
};

/**
 * Isolated 1Hz leaf subtitle inside ProxyPage HeroConnectionCard (1:1 ProxyScreen.kt:478-487).
 */
export const HeroTrafficSubtitleLeaf: React.FC<{
  takeoverEnabled: boolean;
  connected: boolean;
  takeoverMethod?: 'system-proxy' | 'tun' | string;
  mixedPort: number;
  initialUp?: number;
  initialDown?: number;
}> = ({
  takeoverEnabled,
  connected,
  mixedPort,
  initialUp = 0,
  initialDown = 0,
}) => {
  const [rates, setRates] = useState<{ up: number; down: number }>(() => {
    const cur = getLatestTick();
    if (cur.upBps > 0 || cur.downBps > 0) {
      return { up: cur.upBps, down: cur.downBps };
    }
    return { up: initialUp, down: initialDown };
  });

  useEffect(() => {
    return subscribeTick((next) => {
      setRates({ up: next.upBps, down: next.downBps });
    });
  }, []);

  if (!connected) {
    return (
      <div className="v-hero-sub tnum">
        本地核心未连接 · 端口 <span className="mono">{mixedPort}</span>
      </div>
    );
  }

  if (!takeoverEnabled) {
    return <div className="v-hero-sub">轻触右侧开关启动网络接管</div>;
  }

  return (
    <div className="v-hero-sub v-hero-sub--speed tnum">
      ↓ {formatRate(rates.down)}&nbsp;&nbsp;·&nbsp;&nbsp;↑ {formatRate(rates.up)}
    </div>
  );
};

const SEED_SPARKLINE_RATIOS = [
  0.14, 0.16, 0.22, 0.19, 0.25, 0.34, 0.48, 0.42, 0.31, 0.28,
  0.33, 0.56, 0.64, 0.52, 0.38, 0.41, 0.72, 0.84, 0.68, 0.49,
  0.44, 0.53, 0.78, 0.91, 0.74, 0.59, 0.63, 0.71, 0.65, 0.69,
];

const SPARKLINE_CAPACITY = 300;
const SPARKLINE_MAX_BEZIER_POINTS = 60;

/** Peak-preserving downsample (1:1 Android TelemetryLeaves): each bucket = (avg * 7 + max * 3) / 10. */
function downsampleSparkline(samples: number[], maxPoints = SPARKLINE_MAX_BEZIER_POINTS): number[] {
  if (samples.length <= maxPoints) return samples;
  const out: number[] = [];
  const step = samples.length / maxPoints;
  for (let i = 0; i < maxPoints; i++) {
    const start = Math.floor(i * step);
    const end = Math.min(samples.length, Math.max(start + 1, Math.floor((i + 1) * step)));
    let sum = 0;
    let max = 0;
    for (let j = start; j < end; j++) {
      sum += samples[j];
      if (samples[j] > max) max = samples[j];
    }
    const avg = sum / Math.max(1, end - start);
    out.push((avg * 7 + max * 3) / 10);
  }
  return out;
}

function buildSmoothSparklinePaths(values: number[], width: number, height: number): {
  linePath: string;
  areaPath: string;
} {
  const padTop = 6;
  const padBot = 5;
  const padX = 1;
  const usableW = Math.max(2, width - padX * 2);
  const usableH = height - padTop - padBot;
  const maxVal = Math.max(64 * 1024, ...values);
  const pts = values.map((v, idx) => {
    const x = values.length <= 1 ? padX : padX + (idx / (values.length - 1)) * usableW;
    const norm = Math.min(1, Math.max(0, v / maxVal));
    const y = padTop + usableH * (1 - norm);
    return { x, y };
  });

  if (pts.length === 0) {
    const flatY = height - padBot;
    return {
      linePath: `M${padX},${flatY} L${width - padX},${flatY}`,
      areaPath: `M${padX},${flatY} L${width - padX},${flatY} L${width - padX},${height} L${padX},${height} Z`,
    };
  }

  let d = `M${pts[0].x.toFixed(1)},${pts[0].y.toFixed(1)}`;
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[i];
    const p1 = pts[i + 1];
    const midX = ((p0.x + p1.x) / 2).toFixed(1);
    d += ` C${midX},${p0.y.toFixed(1)} ${midX},${p1.y.toFixed(1)} ${p1.x.toFixed(1)},${p1.y.toFixed(1)}`;
  }
  const last = pts[pts.length - 1];
  const first = pts[0];
  const area = `${d} L${last.x.toFixed(1)},${height} L${first.x.toFixed(1)},${height} Z`;
  return { linePath: d, areaPath: area };
}

/**
 * Isolated 1Hz 5-Minute (300-Sample) Throughput Sparkline Card aligned to 20px inner horizontal padding.
 */
export const TrafficSparklineCard: React.FC<{
  initialHistory?: SpeedSample[];
  initialTodayUp?: number;
  initialTodayDown?: number;
  initialSessionUp?: number;
  initialSessionDown?: number;
  initialActiveConns?: number;
}> = ({
  initialHistory = [],
  initialTodayUp = 0,
  initialTodayDown = 0,
  initialSessionUp = 0,
  initialSessionDown = 0,
}) => {
  const [state, setState] = useState<{
    samples: number[];
    todayTotal: number;
    sessionTotal: number;
  }>(() => {
    const cur = getLatestTick();
    const isRealWails = hasWailsRuntime();
    const histValues =
      initialHistory.length >= 2
        ? initialHistory.slice(-SPARKLINE_CAPACITY).map((s) => s.downBps)
        : !isRealWails && cur.downBps > 0
          ? [
              ...SEED_SPARKLINE_RATIOS.slice(0, -1).map((r) =>
                Math.round(r * cur.downBps * 1.35),
              ),
              cur.downBps,
            ]
          : new Array(60).fill(0);

    const todayTotal =
      cur.todayUp + cur.todayDown > 0
        ? cur.todayUp + cur.todayDown
        : initialTodayUp + initialTodayDown;
    const sessionTotal =
      cur.sessionUp + cur.sessionDown > 0
        ? cur.sessionUp + cur.sessionDown
        : initialSessionUp + initialSessionDown;

    return {
      samples: histValues,
      todayTotal,
      sessionTotal,
    };
  });

  useEffect(() => {
    if (initialHistory.length >= 2) {
      setState((prev) => ({
        ...prev,
        samples: initialHistory.slice(-SPARKLINE_CAPACITY).map((s) => s.downBps),
      }));
    }
  }, [initialHistory]);

  useEffect(() => {
    const isRealWails = hasWailsRuntime();
    return subscribeTick((next) => {
      setState((prev) => {
        const allZero = prev.samples.every((v) => v === 0);
        const nextSamples =
          !isRealWails && allZero && next.downBps > 0 && initialHistory.length === 0
            ? [
                ...SEED_SPARKLINE_RATIOS.slice(0, -1).map((r) =>
                  Math.round(r * next.downBps * 1.35),
                ),
                next.downBps,
              ]
            : [...prev.samples.slice(-(SPARKLINE_CAPACITY - 1)), next.downBps];
        return {
          samples: nextSamples,
          todayTotal: next.todayUp + next.todayDown,
          sessionTotal: next.sessionUp + next.sessionDown,
        };
      });
    });
  }, [initialHistory.length]);

  const peakDown = useMemo(() => Math.max(0, ...state.samples), [state.samples]);
  const bezierSamples = useMemo(() => downsampleSparkline(state.samples), [state.samples]);
  const { linePath, areaPath } = useMemo(
    () => buildSmoothSparklinePaths(bezierSamples, 500, 56),
    [bezierSamples],
  );

  return (
    <div className="v-surface v-pulse-card">
      <div className="v-pulse-head tnum">
        <span>实时吞吐</span>
        <span className="v-pulse-head__meta">
          今日 {formatBytes(state.todayTotal)} · 会话 {formatBytes(state.sessionTotal)}
        </span>
      </div>

      <svg
        className="v-pulse-chart"
        viewBox="0 0 500 56"
        preserveAspectRatio="none"
        aria-label="近 5 分钟实时吞吐曲线"
      >
        <defs>
          <linearGradient
            id="vanePulseFill"
            gradientUnits="userSpaceOnUse"
            x1="0"
            y1="4"
            x2="0"
            y2="48"
          >
            <stop offset="0%" stopColor="var(--accent-chart)" stopOpacity="0.16" />
            <stop offset="50%" stopColor="var(--accent-chart)" stopOpacity="0.045" />
            <stop offset="88%" stopColor="var(--accent-chart)" stopOpacity="0" />
            <stop offset="100%" stopColor="var(--accent-chart)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path d={areaPath} fill="url(#vanePulseFill)" />
        <path
          d={linePath}
          fill="none"
          stroke="var(--accent-chart)"
          strokeWidth="1.8"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>

      <div className="v-pulse-foot tnum">
        <span>近 5 分钟</span>
        <span>峰值 {formatRate(peakDown)}</span>
      </div>
    </div>
  );
};

export interface SelectOption {
  value: string;
  label: string;
  group?: string;
}

/**
 * Custom encapsulated zero-border <Select> rendered via portal.
 */
export const Select: React.FC<{
  options: SelectOption[];
  value: string;
  onChange: (next: string) => void;
  size?: 'sm' | 'md';
  ariaLabel?: string;
  disabled?: boolean;
  className?: string;
  minMenuWidth?: number;
}> = ({
  options,
  value,
  onChange,
  ariaLabel = '选择项',
  disabled = false,
  className = '',
  minMenuWidth = 148,
}) => {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<{ top: number; left: number; width: number; maxHeight: number }>({
    top: 0,
    left: 0,
    width: minMenuWidth,
    maxHeight: 240,
  });

  const current = options.find((o) => o.value === value);
  const displayLabel = current ? current.label : value || '请选择';

  useLayoutEffect(() => {
    if (!open || !triggerRef.current) return;
    const rect = triggerRef.current.getBoundingClientRect();
    const width = Math.max(rect.width, minMenuWidth);
    const estHeight = Math.min(256, options.length * 32 + 12);
    const spaceBelow = window.innerHeight - rect.bottom - 8;
    const flipUp = spaceBelow < estHeight && rect.top > spaceBelow;
    const maxHeight = Math.max(120, Math.min(256, flipUp ? rect.top - 12 : spaceBelow));
    const top = flipUp ? Math.max(8, rect.top - Math.min(estHeight, maxHeight) - 4) : rect.bottom + 4;
    const left = Math.min(Math.max(8, rect.left), Math.max(8, window.innerWidth - width - 8));
    setPos({ top, left, width, maxHeight });
  }, [open, options.length, minMenuWidth]);

  useEffect(() => {
    if (!open) return;
    const handlePointer = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) {
        return;
      }
      setOpen(false);
    };
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    const handleResize = () => setOpen(false);
    window.addEventListener('mousedown', handlePointer);
    window.addEventListener('keydown', handleKey);
    window.addEventListener('resize', handleResize);
    return () => {
      window.removeEventListener('mousedown', handlePointer);
      window.removeEventListener('keydown', handleKey);
      window.removeEventListener('resize', handleResize);
    };
  }, [open]);

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-expanded={open}
        aria-label={ariaLabel}
        disabled={disabled}
        className={`v-select ${className}`}
        onClick={(e) => {
          e.stopPropagation();
          if (!disabled) setOpen((prev) => !prev);
        }}
      >
        <span className="v-select__label v-ellipsis">{displayLabel}</span>
        <svg
          className="v-select__arrow v-svg"
          width="14"
          height="14"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M4 6.25L8 10.25L12 6.25"
            stroke="currentColor"
            strokeWidth="1.5"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </button>

      {open &&
        createPortal(
          <div
            ref={menuRef}
            role="listbox"
            className="v-dropdown-menu"
            style={{
              top: `${Math.round(pos.top)}px`,
              left: `${Math.round(pos.left)}px`,
              width: `${Math.round(pos.width)}px`,
              maxHeight: `${Math.round(pos.maxHeight)}px`,
            }}
          >
            {options.map((opt) => {
              const selected = opt.value === value;
              return (
                <button
                  key={opt.value}
                  type="button"
                  role="option"
                  aria-selected={selected}
                  className={`v-dropdown-item ${selected ? 'is-selected' : ''}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    setOpen(false);
                    if (opt.value !== value) onChange(opt.value);
                  }}
                >
                  <span className="v-dropdown-item__text v-ellipsis">{opt.label}</span>
                  {selected && (
                    <svg width="14" height="14" viewBox="0 0 16 16" fill="none" className="v-svg">
                      <path
                        d="M3.5 8.2L6.6 11.3L12.5 4.8"
                        stroke="currentColor"
                        strokeWidth="1.6"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                      />
                    </svg>
                  )}
                </button>
              );
            })}
          </div>,
          document.body,
        )}
    </>
  );
};

export interface MenuActionItem {
  key: string;
  label: string;
  danger?: boolean;
  disabled?: boolean;
  onClick: () => void;
}

export const IconButton: React.FC<{
  onClick: (e: React.MouseEvent) => void;
  title: string;
  size?: 'sm' | 'md';
  disabled?: boolean;
  className?: string;
  children: React.ReactNode;
}> = ({ onClick, title, disabled = false, className = '', children }) => (
  <button
    type="button"
    title={title}
    aria-label={title}
    disabled={disabled}
    className={`v-icon-btn ${className}`}
    onClick={onClick}
  >
    {children}
  </button>
);

export const MoreMenu: React.FC<{
  items: MenuActionItem[];
  title?: string;
  size?: 'sm' | 'md';
}> = ({ items, title = '更多操作' }) => {
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<{ top: number; left: number }>({ top: 0, left: 0 });

  useLayoutEffect(() => {
    if (!open || !btnRef.current) return;
    const rect = btnRef.current.getBoundingClientRect();
    const menuWidth = 160;
    const estHeight = items.length * 32 + 12;
    const flipUp = window.innerHeight - rect.bottom < estHeight + 8;
    const top = flipUp ? Math.max(8, rect.top - estHeight - 4) : rect.bottom + 4;
    const left = Math.max(8, Math.min(rect.right - menuWidth, window.innerWidth - menuWidth - 8));
    setPos({ top, left });
  }, [open, items.length]);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (btnRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    const onResize = () => setOpen(false);
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    window.addEventListener('resize', onResize);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', onResize);
    };
  }, [open]);

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        title={title}
        aria-label={title}
        aria-expanded={open}
        className="v-icon-btn"
        onClick={(e) => {
          e.stopPropagation();
          setOpen((v) => !v);
        }}
      >
        <svg className="v-svg" width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <circle cx="3.25" cy="8" r="1.35" fill="currentColor" />
          <circle cx="8" cy="8" r="1.35" fill="currentColor" />
          <circle cx="12.75" cy="8" r="1.35" fill="currentColor" />
        </svg>
      </button>
      {open &&
        createPortal(
          <div
            ref={menuRef}
            role="menu"
            className="v-dropdown-menu"
            style={{
              top: `${Math.round(pos.top)}px`,
              left: `${Math.round(pos.left)}px`,
              width: '160px',
            }}
          >
            {items.map((item) => (
              <button
                key={item.key}
                type="button"
                role="menuitem"
                disabled={item.disabled}
                className={`v-dropdown-item ${item.danger ? 'is-danger' : ''}`}
                onClick={(e) => {
                  e.stopPropagation();
                  setOpen(false);
                  item.onClick();
                }}
              >
                <span className="v-dropdown-item__text v-ellipsis">{item.label}</span>
              </button>
            ))}
          </div>,
          document.body,
        )}
    </>
  );
};

export const SpeedReadout: React.FC<{ initialUp?: number; initialDown?: number }> = ({
  initialUp = 0,
  initialDown = 0,
}) => {
  const [tick, setTick] = useState<TickView>(() => {
    const cur = getLatestTick();
    if (cur.upBps > 0 || cur.downBps > 0) return cur;
    return { ...cur, upBps: initialUp, downBps: initialDown };
  });

  useEffect(() => {
    return subscribeTick((next) => {
      setTick(next);
    });
  }, []);

  return (
    <div className="v-speed-leaf tnum" aria-label="实时上下行速率">
      <div className="v-speed-leaf__row">
        <span>↑</span>
        <span>{formatRate(tick.upBps)}</span>
      </div>
      <div className="v-speed-leaf__row">
        <span>↓</span>
        <span>{formatRate(tick.downBps)}</span>
      </div>
    </div>
  );
};

export const SessionTrafficLeaf: React.FC<{
  initialSessionUp?: number;
  initialSessionDown?: number;
}> = ({ initialSessionUp = 0, initialSessionDown = 0 }) => {
  const [totals, setTotals] = useState<{ up: number; down: number }>(() => {
    const cur = getLatestTick();
    if (cur.sessionUp > 0 || cur.sessionDown > 0) {
      return { up: cur.sessionUp, down: cur.sessionDown };
    }
    return { up: initialSessionUp, down: initialSessionDown };
  });

  useEffect(() => {
    return subscribeTick((next) => {
      setTotals({ up: next.sessionUp, down: next.sessionDown });
    });
  }, []);

  return (
    <span className="v-conn-summary tnum">
      会话 ↑ {formatBytes(totals.up)} · ↓ {formatBytes(totals.down)}
    </span>
  );
};

/**
 * 1:1 Android VaneSearchBar (38px default height, 10px radius, groove bg, 16px Search icon, 34px circular Close button).
 */
export const VaneSearchBar: React.FC<{
  query: string;
  onQueryChange: (next: string) => void;
  placeholder: string;
  height?: number;
  ariaLabel?: string;
  className?: string;
}> = ({
  query,
  onQueryChange,
  placeholder,
  height = 38,
  ariaLabel,
  className = '',
}) => (
  <div
    className={`v-search-bar ${query.length > 0 ? 'has-clear' : ''} ${className}`}
    style={height !== 38 ? { height: `${height}px`, minHeight: `${height}px` } : undefined}
  >
    <VaneIcons.Search size={16} color="var(--text-muted)" />
    <input
      type="text"
      aria-label={ariaLabel ?? placeholder}
      className="v-search-bar__input"
      placeholder={placeholder}
      value={query}
      onChange={(e) => onQueryChange(e.target.value)}
    />
    {query.length > 0 && (
      <button
        type="button"
        className="v-search-bar__clear"
        aria-label="清除搜索"
        title="清除搜索"
        onClick={() => onQueryChange('')}
      >
        <VaneIcons.Close size={14} color="var(--text-secondary)" />
      </button>
    )}
  </div>
);

/**
 * 1:1 Android VaneButton (42px height, 12px radius, 14px SemiBold, groove disabled state without faded opacity).
 */
export const VaneButton: React.FC<{
  text?: string;
  children?: React.ReactNode;
  onClick?: (e: React.MouseEvent<HTMLButtonElement>) => void;
  type?: 'button' | 'submit';
  variant?: 'primary' | 'secondary' | 'danger';
  disabled?: boolean;
  icon?: React.ReactNode;
  fullWidth?: boolean;
  className?: string;
  style?: React.CSSProperties;
}> = ({
  text,
  children,
  onClick,
  type = 'button',
  variant = 'secondary',
  disabled = false,
  icon,
  fullWidth = false,
  className = '',
  style,
}) => (
  <button
    type={type}
    disabled={disabled}
    className={`v-btn v-btn--${variant} ${fullWidth ? 'v-btn--full' : ''} ${className}`}
    style={style}
    onClick={onClick}
  >
    {icon}
    {text ?? children}
  </button>
);

/**
 * 1:1 Android VaneTextField (40px default height, sheetSurface bg, 12px Medium label, strict non-ASCII placeholder font guard).
 */
export const VaneTextField: React.FC<{
  value: string;
  onValueChange: (next: string) => void;
  label?: string;
  placeholder?: string;
  asciiMono?: boolean;
  height?: number;
  horizontalPadding?: number;
  borderless?: boolean;
  type?: 'text' | 'number' | 'url';
  inputMode?: React.HTMLAttributes<HTMLInputElement>['inputMode'];
  id?: string;
  disabled?: boolean;
  readOnly?: boolean;
  autoFocus?: boolean;
  className?: string;
  onKeyDown?: React.KeyboardEventHandler<HTMLInputElement>;
}> = ({
  value,
  onValueChange,
  label,
  placeholder = '',
  asciiMono = false,
  height = 40,
  horizontalPadding = 12,
  borderless = false,
  type = 'text',
  inputMode,
  id,
  disabled = false,
  readOnly = false,
  autoFocus = false,
  className = '',
  onKeyDown,
}) => {
  const useMonoPlaceholder = asciiMono && placeholder.length > 0 && isPureAscii(placeholder);
  const useMonoInput =
    asciiMono && (value.length > 0 ? isPureAscii(value) : placeholder.length === 0 || useMonoPlaceholder);
  return (
    <div className={`v-text-field ${className}`}>
      {label && (
        <label className="v-text-field__label" htmlFor={id}>
          {label}
        </label>
      )}
      <div
        className={`v-text-field__box ${borderless ? 'is-borderless' : ''}`}
        style={
          height !== 40 || horizontalPadding !== 12
            ? {
                height: `${height}px`,
                minHeight: `${height}px`,
                paddingLeft: `${horizontalPadding}px`,
                paddingRight: `${horizontalPadding}px`,
              }
            : undefined
        }
      >
        <input
          id={id}
          type={type}
          inputMode={inputMode}
          disabled={disabled}
          readOnly={readOnly}
          autoFocus={autoFocus}
          className={`v-text-field__input ${useMonoInput ? 'is-mono' : ''} ${
            useMonoPlaceholder ? 'is-mono-placeholder' : 'is-sans-placeholder'
          }`}
          placeholder={placeholder}
          value={value}
          onChange={(e) => onValueChange(e.target.value)}
          onKeyDown={onKeyDown}
        />
      </div>
    </div>
  );
};

/**
 * 1:1 Android VaneSecretField (40px height, sheetSurface bg, 36px circular Eye/EyeOff toggle).
 */
export const VaneSecretField: React.FC<{
  value: string;
  onValueChange: (next: string) => void;
  label?: string;
  placeholder?: string;
  id?: string;
  disabled?: boolean;
  className?: string;
}> = ({ value, onValueChange, label, placeholder = '', id, disabled = false, className = '' }) => {
  const [visible, setVisible] = useState(false);
  const useMonoPlaceholder = placeholder.length > 0 && isPureAscii(placeholder);
  return (
    <div className={`v-text-field ${className}`}>
      {label && (
        <label className="v-text-field__label" htmlFor={id}>
          {label}
        </label>
      )}
      <div className="v-text-field__box is-secret">
        <input
          id={id}
          type={visible ? 'text' : 'password'}
          disabled={disabled}
          className={`v-text-field__input ${value.length > 0 ? 'is-mono' : ''} ${
            useMonoPlaceholder ? 'is-mono-placeholder' : 'is-sans-placeholder'
          }`}
          placeholder={placeholder}
          value={value}
          onChange={(e) => onValueChange(e.target.value)}
        />
        <button
          type="button"
          className="v-secret-field__toggle"
          aria-label={visible ? '隐藏密钥' : '显示密钥'}
          title={visible ? '隐藏密钥' : '显示密钥'}
          onClick={() => setVisible((v) => !v)}
        >
          {visible ? <VaneIcons.EyeOff size={16} /> : <VaneIcons.Eye size={16} />}
        </button>
      </div>
    </div>
  );
};

/**
 * 1:1 Android AlertDialog (e.g. SyncConflictDialog: surface bg, 17px SemiBold title, 14px body, right-aligned VaneButtons).
 */
export const VaneDialog: React.FC<{
  open: boolean;
  title: string;
  onClose: () => void;
  actions?: React.ReactNode;
  children: React.ReactNode;
}> = ({ open, title, onClose, actions, children }) => {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;
  return createPortal(
    <div className="v-dialog-scrim" onMouseDown={onClose}>
      <div
        className="v-dialog"
        role="alertdialog"
        aria-modal="true"
        aria-label={title}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <h3 className="v-dialog__title">{title}</h3>
        <div className="v-dialog__body">{children}</div>
        {actions && <div className="v-dialog__actions">{actions}</div>}
      </div>
    </div>,
    document.body,
  );
};

export const VaneAlertDialog = VaneDialog;
export const EditIcon = VaneIcons.Edit;
export const MinusCircleIcon = VaneIcons.MinusCircle;
export const BoltIcon = VaneIcons.Bolt;
export const CheckIcon = VaneIcons.Check;

export const Modal: React.FC<{
  open: boolean;
  title: string;
  onClose: () => void;
  width?: number;
  children: React.ReactNode;
}> = ({ open, title, onClose, width = 420, children }) => {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;
  return createPortal(
    <div className="v-modal-backdrop" onMouseDown={onClose}>
      <div
        className="v-modal"
        role="dialog"
        aria-modal="true"
        aria-label={title}
        style={{ width: `${width}px`, maxWidth: 'calc(100vw - 32px)' }}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="v-modal__header">
          <h3 className="v-modal__title">{title}</h3>
          <button type="button" className="v-text-btn" onClick={onClose}>
            关闭
          </button>
        </div>
        <div className="v-modal__body">{children}</div>
      </div>
    </div>,
    document.body,
  );
};
