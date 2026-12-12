import React, { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { backend } from '../bridge';
import type { SnapshotView, YAMLCheckResult } from '../types';
import { IconButton } from './Primitives';

export const YamlDrawer: React.FC<{
  open: boolean;
  onClose: () => void;
  onSaved: (snap: SnapshotView) => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({ open, onClose, onSaved, onToast }) => {
  const [content, setContent] = useState('');
  const [initialContent, setInitialContent] = useState('');
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [check, setCheck] = useState<YAMLCheckResult>({ valid: true });
  const gutterRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  const loadRaw = async () => {
    setLoading(true);
    try {
      const raw = await backend.getRawYAML();
      setContent(raw);
      setInitialContent(raw);
      const res = await backend.validateYAML(raw);
      setCheck(res);
    } catch (err) {
      onToast(`读取 vane.yaml 失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (open) {
      void loadRaw();
    }
  }, [open]);

  // Debounced live yaml.validate check
  useEffect(() => {
    if (!open) return;
    const timer = window.setTimeout(() => {
      void backend.validateYAML(content).then(setCheck);
    }, 200);
    return () => window.clearTimeout(timer);
  }, [content, open]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  const lineCount = useMemo(() => Math.max(1, content.split('\n').length), [content]);
  const lineNumbers = useMemo(
    () => Array.from({ length: lineCount }, (_, idx) => idx + 1).join('\n'),
    [lineCount],
  );

  if (!open) return null;

  const dirty = content !== initialContent;

  const handleSave = async () => {
    setSaving(true);
    try {
      const validation = await backend.validateYAML(content);
      setCheck(validation);
      if (!validation.valid) {
        onToast(validation.error || 'YAML 校验未通过', true);
        return;
      }
      const snap = await backend.saveRawYAML(content);
      setInitialContent(content);
      onSaved(snap);
      onToast('已保存 vane.yaml 并完成热重载');
      onClose();
    } catch (err) {
      onToast(`保存失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setSaving(false);
    }
  };

  return createPortal(
    <div className="v-drawer-backdrop" onMouseDown={onClose}>
      <aside
        className="v-drawer"
        aria-label="vane.yaml 代码编辑器"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="v-drawer__header">
          <div className="v-drawer__title-group">
            <strong className="mono">vane.yaml</strong>
            <span className={`v-badge ${check.valid ? 'v-badge--accent' : ''}`}>
              {check.valid ? '校验通过' : '语法错误'}
            </span>
          </div>
          <div className="v-drawer__actions">
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={loading || saving}
              onClick={() => void loadRaw()}
            >
              <span className="v-text-cap">重新加载</span>
            </button>
            <button
              type="button"
              className="v-btn v-btn--primary v-ctl--sm"
              disabled={loading || saving || !check.valid || !dirty}
              onClick={() => void handleSave()}
            >
              <span className="v-text-cap">{saving ? '保存中…' : '保注释保存'}</span>
            </button>
            <IconButton title="关闭编辑器" size="sm" onClick={onClose}>
              <svg className="v-svg" width="16" height="16" viewBox="0 0 16 16" fill="none">
                <path d="M4.2 4.2L11.8 11.8M11.8 4.2L4.2 11.8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </IconButton>
          </div>
        </div>

        <div className="v-yaml-editor-wrap">
          <div ref={gutterRef} className="v-yaml-gutter mono tnum" aria-hidden="true">
            <pre style={{ margin: 0 }}>{lineNumbers}</pre>
          </div>
          <textarea
            ref={textareaRef}
            spellCheck={false}
            aria-label="vane.yaml 源码内容"
            className="v-yaml-textarea mono"
            value={content}
            onChange={(e) => setContent(e.target.value)}
            onScroll={(e) => {
              if (gutterRef.current) {
                gutterRef.current.scrollTop = e.currentTarget.scrollTop;
              }
            }}
            onKeyDown={(e) => {
              if (e.key === 'Tab') {
                e.preventDefault();
                const el = e.currentTarget;
                const start = el.selectionStart;
                const end = el.selectionEnd;
                const next = `${content.slice(0, start)}  ${content.slice(end)}`;
                setContent(next);
                requestAnimationFrame(() => {
                  if (textareaRef.current) {
                    textareaRef.current.selectionStart = start + 2;
                    textareaRef.current.selectionEnd = start + 2;
                  }
                });
              }
            }}
          />
        </div>

        <div className={`v-drawer__status ${check.valid ? '' : 'is-error'}`}>
          {check.valid
            ? `共 ${lineCount} 行 · 结构化校验合法，保存后保留全部手写注释并自动热重建路由`
            : check.error || '配置校验未通过'}
        </div>
      </aside>
    </div>,
    document.body,
  );
};
