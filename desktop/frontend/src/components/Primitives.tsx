import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { getLatestTick, subscribeTick } from '../bridge';
import type { TickView } from '../types';
import { formatRate } from '../utils/format';

/**
 * Vane Dual-Wing Emblem (crisp 20x20 vector).
 */
export const VaneLogo: React.FC<{ active?: boolean }> = ({ active = false }) => (
  <span className={`v-logo-mark ${active ? 'is-active' : ''}`} aria-hidden="true">
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" className="v-svg">
      <path d="M3.5 6.5H8.2L12.6 17.5H9.6L3.5 6.5Z" fill="currentColor" />
      <path d="M15.8 6.5H20.5L14.4 17.5H11.4L15.8 6.5Z" fill="currentColor" fillOpacity="0.88" />
      <path d="M12.4 5.5H17.8L14.6 10.5H11.2L12.4 5.5Z" fill="currentColor" fillOpacity="0.55" />
    </svg>
  </span>
);

/**
 * 17x12px (20:14 aspect -> 18px exact integer physical height at 150% DPI) inline SVG Region Flag.
 * Eliminates Windows Segoe UI missing country-flag emoji issues while maintaining crisp DPI scaling.
 */
export const RegionFlag: React.FC<{ region?: string }> = ({ region }) => {
  const code = (region || 'OTHER').toUpperCase();
  switch (code) {
    case 'HK':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="HK">
          <rect width="17" height="12" rx="2" fill="#DE2910" />
          <circle cx="8.5" cy="6" r="2.7" fill="none" stroke="#FFFFFF" strokeWidth="1.2" strokeDasharray="1.8 1.1" />
          <circle cx="8.5" cy="6" r="0.9" fill="#FFFFFF" />
        </svg>
      );
    case 'JP':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="JP">
          <rect x="0.5" y="0.5" width="16" height="11" rx="1.5" fill="#FFFFFF" stroke="rgba(120,128,140,0.35)" />
          <circle cx="8.5" cy="6" r="3" fill="#BC002D" />
        </svg>
      );
    case 'US':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="US">
          <rect width="17" height="12" rx="2" fill="#B22234" />
          <path d="M0 2.5H17M0 5.5H17M0 8.5H17M0 11H17" stroke="#FFFFFF" strokeWidth="1.3" />
          <rect width="7.5" height="6.5" rx="1.5" fill="#3C3B6E" />
          <circle cx="2.5" cy="2.3" r="0.65" fill="#FFFFFF" />
          <circle cx="5.1" cy="2.3" r="0.65" fill="#FFFFFF" />
          <circle cx="3.8" cy="4.2" r="0.65" fill="#FFFFFF" />
        </svg>
      );
    case 'SG':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="SG">
          <rect width="17" height="12" rx="2" fill="#FFFFFF" />
          <path d="M0 2C0 0.9 0.9 0 2 0H15C16.1 0 17 0.9 17 2V6H0V2Z" fill="#EF3340" />
          <rect x="0.5" y="0.5" width="16" height="11" rx="1.5" fill="none" stroke="rgba(120,128,140,0.28)" />
          <circle cx="4.6" cy="3" r="1.7" fill="#FFFFFF" />
          <circle cx="5.4" cy="3" r="1.4" fill="#EF3340" />
        </svg>
      );
    case 'TW':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="TW">
          <rect width="17" height="12" rx="2" fill="#FE0000" />
          <rect width="8.5" height="6" rx="1.5" fill="#000095" />
          <circle cx="4.25" cy="3" r="1.5" fill="#FFFFFF" />
        </svg>
      );
    case 'KR':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="KR">
          <rect x="0.5" y="0.5" width="16" height="11" rx="1.5" fill="#FFFFFF" stroke="rgba(120,128,140,0.35)" />
          <circle cx="8.5" cy="6" r="2.7" fill="#CD2E3A" />
          <path d="M5.8 6A2.7 2.7 0 0 0 11.2 6Z" fill="#0047A0" />
        </svg>
      );
    case 'DE':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="DE">
          <rect width="17" height="12" rx="2" fill="#FFCE00" />
          <rect width="17" height="8" rx="1" fill="#DD0000" />
          <rect width="17" height="4" rx="1" fill="#1A1A1A" />
        </svg>
      );
    case 'GB':
      return (
        <svg className="v-flag" width="17" height="12" viewBox="0 0 17 12" aria-label="GB">
          <rect width="17" height="12" rx="2" fill="#012169" />
          <path d="M0 0L17 12M17 0L0 12" stroke="#FFFFFF" strokeWidth="2.2" />
          <path d="M8.5 0V12M0 6H17" stroke="#FFFFFF" strokeWidth="3.2" />
          <path d="M8.5 0V12M0 6H17" stroke="#C8102E" strokeWidth="1.8" />
        </svg>
      );
    default:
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
 * Zero-eccentricity 36x20 Switch using inset box-shadow (no layout border).
 */
export const VaneSwitch: React.FC<{
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
  ariaLabel: string;
}> = ({ checked, onChange, disabled = false, ariaLabel }) => (
  <button
    type="button"
    role="switch"
    aria-checked={checked}
    aria-label={ariaLabel}
    disabled={disabled}
    className={`v-switch ${checked ? 'is-on' : ''}`}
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
  badge?: string;
}

/**
 * Concentric integer-radius SegmentedControl (28px compact or 32px standard).
 */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  size = 'sm',
  ariaLabel,
  disabled = false,
}: {
  options: Array<SegmentOption<T>>;
  value: T;
  onChange: (next: T) => void;
  size?: 'sm' | 'md';
  ariaLabel: string;
  disabled?: boolean;
}) {
  return (
    <div className={`v-seg ${size === 'md' ? 'v-seg--md' : 'v-seg--sm'}`} role="tablist" aria-label={ariaLabel}>
      {options.map((opt) => {
        const active = opt.value === value;
        return (
          <button
            key={opt.value}
            type="button"
            role="tab"
            aria-selected={active}
            disabled={disabled}
            className={`v-seg__item ${active ? 'is-active' : ''}`}
            onClick={() => {
              if (!disabled && opt.value !== value) onChange(opt.value);
            }}
          >
            <span className="v-text-cap">{opt.label}</span>
            {opt.badge !== undefined && <span className="v-seg__count tnum">{opt.badge}</span>}
          </button>
        );
      })}
    </div>
  );
}

export interface SelectOption {
  value: string;
  label: string;
  group?: string;
}

/**
 * Custom encapsulated <Select> (strictly zero bare <select> anywhere in DOM).
 * Renders dropdown via portal with automatic viewport flip so 620px window never clips or overflows.
 */
export const Select: React.FC<{
  options: SelectOption[];
  value: string;
  onChange: (next: string) => void;
  size?: 'sm' | 'md';
  ariaLabel: string;
  disabled?: boolean;
  className?: string;
  minMenuWidth?: number;
}> = ({
  options,
  value,
  onChange,
  size = 'sm',
  ariaLabel,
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
    const estHeight = Math.min(248, options.length * 30 + 10);
    const spaceBelow = window.innerHeight - rect.bottom - 8;
    const flipUp = spaceBelow < estHeight && rect.top > spaceBelow;
    const maxHeight = Math.max(120, Math.min(248, flipUp ? rect.top - 12 : spaceBelow));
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
    window.addEventListener('mousedown', handlePointer);
    window.addEventListener('keydown', handleKey);
    window.addEventListener('resize', () => setOpen(false));
    return () => {
      window.removeEventListener('mousedown', handlePointer);
      window.removeEventListener('keydown', handleKey);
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
        className={`v-select ${size === 'md' ? 'v-ctl--md' : 'v-ctl--sm'} ${open ? 'is-open' : ''} ${className}`}
        onClick={(e) => {
          e.stopPropagation();
          if (!disabled) setOpen((prev) => !prev);
        }}
      >
        <span className="v-select__label v-text-cap-ellipsis">{displayLabel}</span>
        <svg className="v-select__arrow v-svg" width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path d="M4 6.25L8 10.25L12 6.25" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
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
                  <span className="v-dropdown-item__text v-text-cap-ellipsis">{opt.label}</span>
                  {selected && (
                    <svg width="14" height="14" viewBox="0 0 16 16" fill="none" className="v-svg">
                      <path d="M3.5 8.2L6.6 11.3L12.5 4.8" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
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

/**
 * Pure Icon Square Button (.v-icon-btn) with guaranteed SVG >= 14px (16x16px).
 */
export const IconButton: React.FC<{
  onClick: (e: React.MouseEvent) => void;
  title: string;
  size?: 'sm' | 'md';
  disabled?: boolean;
  className?: string;
  children: React.ReactNode;
}> = ({ onClick, title, size = 'sm', disabled = false, className = '', children }) => (
  <button
    type="button"
    title={title}
    aria-label={title}
    disabled={disabled}
    className={`v-icon-btn ${size === 'md' ? 'v-icon-btn--md' : 'v-icon-btn--sm'} ${className}`}
    onClick={onClick}
  >
    {children}
  </button>
);

/**
 * Overflow "⋯" menu using solid-fill circles (<circle fill="currentColor" />, 16x16 SVG >= 14px)
 * so low-frequency / destructive actions never cause card footer line wraps.
 */
export const MoreMenu: React.FC<{
  items: MenuActionItem[];
  title?: string;
  size?: 'sm' | 'md';
}> = ({ items, title = '更多操作', size = 'sm' }) => {
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<{ top: number; left: number }>({ top: 0, left: 0 });

  useLayoutEffect(() => {
    if (!open || !btnRef.current) return;
    const rect = btnRef.current.getBoundingClientRect();
    const menuWidth = 152;
    const estHeight = items.length * 30 + 10;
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
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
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
        className={`v-icon-btn ${size === 'md' ? 'v-icon-btn--md' : 'v-icon-btn--sm'}`}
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
            style={{ top: `${Math.round(pos.top)}px`, left: `${Math.round(pos.left)}px`, width: '152px' }}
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
                <span className="v-dropdown-item__text v-text-cap">{item.label}</span>
              </button>
            ))}
          </div>,
          document.body,
        )}
    </>
  );
};

/**
 * Strictly isolated 1Hz leaf component for TopBar live upload/download speed readout.
 * Fixed width, tabular-nums, zero horizontal jitter, zero parent tree re-renders.
 */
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
        <span className="v-speed-leaf__arrow">↑</span>
        <span className="v-speed-leaf__val">{formatRate(tick.upBps)}</span>
      </div>
      <div className="v-speed-leaf__row is-down">
        <span className="v-speed-leaf__arrow">↓</span>
        <span className="v-speed-leaf__val">{formatRate(tick.downBps)}</span>
      </div>
    </div>
  );
};

/**
 * Clean centered Modal dialog rendered via portal.
 */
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
          <IconButton title="关闭" size="sm" onClick={onClose}>
            <svg className="v-svg" width="16" height="16" viewBox="0 0 16 16" fill="none">
              <path d="M4.2 4.2L11.8 11.8M11.8 4.2L4.2 11.8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
            </svg>
          </IconButton>
        </div>
        <div className="v-modal__body">{children}</div>
      </div>
    </div>,
    document.body,
  );
};
