import React, { useEffect, useRef, useState } from 'react';
import { backend } from '../bridge';
import '../pages/sheets.css';
import type { SnapshotView } from '../types';
import { BottomSheet, VaneButton } from './Primitives';

function cleanBackendDetail(raw?: string): string {
  return (raw ?? '').trim().replace(/[。\s]+$/u, '');
}

/**
 * 1:1 Android RawYamlEditorSheet (ConfigScreen.kt:1485-1619 & VaneViewModel.kt:898-932):
 * - 84vh bottom sheet, padding 0 18px 18px, gap 10px
 * - Header: "vane.yaml 配置文件" (18px/600) + right blue "重新加载" (14px/500 accent)
 * - Status banner: 10px radius, 12x8 padding, 12px/500 accentSoft/accent or dangerSoft/danger
 * - Editor card: 16px radius, sheetSurface bg, 14px padding, pure borderless 12px mono textarea (no line gutter)
 * - Bottom 3 equal VaneButtons: [取消 | 校验 | 保存应用] (保存应用 enabled = loaded && validOk)
 */
export const YamlDrawer: React.FC<{
  open: boolean;
  onClose: () => void;
  onSaved: (snap: SnapshotView) => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({ open, onClose, onSaved, onToast }) => {
  const [yamlText, setYamlText] = useState('');
  const [loaded, setLoaded] = useState(false);
  const [saving, setSaving] = useState(false);
  const [validOk, setValidOk] = useState(true);
  const [validMsg, setValidMsg] = useState('正在加载 vane.yaml…');
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const reqSeqRef = useRef(0);

  const runValidate = async (raw: string) => {
    const seq = ++reqSeqRef.current;
    try {
      const res = await backend.validateYAML(raw);
      if (seq !== reqSeqRef.current) return res;
      if (res.valid) {
        setValidOk(true);
        setValidMsg('语法与 sing-box 编译校验通过');
      } else {
        setValidOk(false);
        setValidMsg(cleanBackendDetail(res.error) || '配置校验未通过');
      }
      return res;
    } catch (err) {
      if (seq === reqSeqRef.current) {
        setValidOk(false);
        setValidMsg(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '配置校验未通过');
      }
      return { valid: false, error: err instanceof Error ? err.message : String(err) };
    }
  };

  const loadRaw = async (isInitial = false) => {
    if (isInitial) {
      setLoaded(false);
      setValidOk(true);
      setValidMsg('正在加载 vane.yaml…');
    }
    try {
      const raw = await backend.getRawYAML();
      setYamlText(raw);
      if (isInitial) {
        setLoaded(true);
        setValidOk(true);
        setValidMsg('语法就绪（保存时完整保留注释）');
      } else {
        setLoaded(true);
        void runValidate(raw);
      }
    } catch (err) {
      const detail = cleanBackendDetail(err instanceof Error ? err.message : String(err));
      onToast(detail || '读取 vane.yaml 失败', true);
    }
  };

  useEffect(() => {
    if (open) {
      void loadRaw(true);
    } else {
      reqSeqRef.current += 1;
    }
  }, [open]);

  // 1:1 ConfigScreen.kt:1506-1513 (320ms debounced live validation)
  useEffect(() => {
    if (!open || !loaded) return;
    const timer = window.setTimeout(() => {
      void runValidate(yamlText);
    }, 320);
    return () => window.clearTimeout(timer);
  }, [yamlText, loaded, open]);

  const handleSave = async () => {
    if (!loaded || !validOk || saving) return;
    setSaving(true);
    try {
      const res = await runValidate(yamlText);
      if (!res.valid) {
        return;
      }
      const snap = await backend.saveRawYAML(yamlText);
      onSaved(snap);
      onToast('已保存 vane.yaml 并重新编译路由');
      onClose();
    } catch (err) {
      const detail = cleanBackendDetail(err instanceof Error ? err.message : String(err));
      onToast(detail || '保存 vane.yaml 失败', true);
    } finally {
      setSaving(false);
    }
  };

  return (
    <BottomSheet
      open={open}
      ariaLabel="vane.yaml 配置文件"
      onClose={onClose}
      heightMode="84vh"
      fixedContent
    >
      <div className="v-sheet-bar">
        <h3 className="v-sheet-bar__title v-ellipsis" style={{ flex: 1 }}>
          vane.yaml 配置文件
        </h3>
        <button
          type="button"
          className="v-sheet-bar__action"
          disabled={saving}
          onClick={() => void loadRaw(false)}
        >
          重新加载
        </button>
      </div>

      <div
        className={`v-yaml-status-banner ${validOk ? 'is-ok' : 'is-err'}`}
        role="status"
      >
        {validMsg}
      </div>

      <div className="v-yaml-card">
        <textarea
          ref={textareaRef}
          spellCheck={false}
          aria-label="vane.yaml 源码内容"
          className="v-yaml-editor"
          value={yamlText}
          onChange={(e) => setYamlText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Tab') {
              e.preventDefault();
              const el = e.currentTarget;
              const start = el.selectionStart;
              const end = el.selectionEnd;
              const next = `${yamlText.slice(0, start)}  ${yamlText.slice(end)}`;
              setYamlText(next);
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

      <div className="v-cfg-grid-3-gap10">
        <VaneButton variant="secondary" onClick={onClose}>
          取消
        </VaneButton>
        <VaneButton
          variant="secondary"
          disabled={saving}
          onClick={() => void runValidate(yamlText)}
        >
          校验
        </VaneButton>
        <VaneButton
          variant="primary"
          disabled={!loaded || !validOk || saving}
          onClick={() => void handleSave()}
        >
          保存应用
        </VaneButton>
      </div>
    </BottomSheet>
  );
};
