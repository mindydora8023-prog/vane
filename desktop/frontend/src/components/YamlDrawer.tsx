import React, { useEffect, useMemo, useRef, useState } from 'react';
import { backend } from '../bridge';
import type { SnapshotView, YAMLCheckResult } from '../types';
import { SlideSheet } from './Primitives';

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
    if (!open || loading) return;
    const timer = window.setTimeout(() => {
      void backend.validateYAML(content).then(setCheck).catch(() => {});
    }, 180);
    return () => window.clearTimeout(timer);
  }, [content, open, loading]);

  const lineCount = useMemo(() => Math.max(1, content.split('\n').length), [content]);
  const lineNumbers = useMemo(
    () => Array.from({ length: lineCount }, (_, idx) => idx + 1).join('\n'),
    [lineCount],
  );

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

  const subtitle = check.valid
    ? `共 ${lineCount} 行 · 校验通过，保存时完整保留手写注释`
    : '语法或结构校验未通过';

  return (
    <SlideSheet
      open={open}
      title="vane.yaml"
      subtitle={subtitle}
      width={520}
      closeVariant="cancel"
      onClose={onClose}
      headerRight={
        <button
          type="button"
          className="v-text-btn v-text-btn--muted"
          disabled={loading || saving}
          onClick={() => void loadRaw()}
        >
          重新加载
        </button>
      }
      footer={
        <div style={{ display: 'flex', flexDirection: 'column', gap: '8px', width: '100%' }}>
          <span
            className="tnum v-ellipsis"
            style={{
              fontSize: '12px',
              color: check.valid ? 'var(--text-muted)' : 'var(--danger)',
            }}
          >
            {check.valid
              ? dirty
                ? '已修改 · 保存后自动热重建路由并保留全部注释'
                : '当前内容与磁盘配置一致'
              : check.error || '配置校验未通过'}
          </span>
          <button
            type="button"
            className="v-primary-btn"
            style={{ width: '100%' }}
            disabled={loading || saving || !check.valid || !dirty}
            onClick={() => void handleSave()}
          >
            {saving ? '保存中…' : '保存配置（保留注释）'}
          </button>
        </div>
      }
    >
      <div className="v-yaml-surface">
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
    </SlideSheet>
  );
};
