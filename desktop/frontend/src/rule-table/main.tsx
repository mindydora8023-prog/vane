import React, { useEffect, useRef, useState } from 'react';
import ReactDOM from 'react-dom/client';
import { RuleTableView, type RuleTableMutationResult, type RuleTableTargetOption, type RuleTableTransport } from '../components/RuleTableView';
import type { RuleTableSummary } from '../types';
import '../styles.css';
import './rule-table-host.css';
import './rule-table-entry.css';

interface NativeEnvelope {
  ok: boolean;
  resultJson: string;
  error?: string;
}

declare global {
  interface Window {
    VaneRuleTable: {
      request(method: string, payloadJson: string): string;
    };
  }
}

function nativeRequest<T>(method: string, args: Record<string, unknown> = {}): T {
  const raw = window.VaneRuleTable.request(method, JSON.stringify(args));
  const envelope = JSON.parse(raw) as NativeEnvelope;
  if (!envelope.ok) throw new Error(envelope.error || '原生规则接口调用失败');
  return JSON.parse(envelope.resultJson) as T;
}

interface BootstrapPayload {
  summary: RuleTableSummary | null;
  targets: RuleTableTargetOption[];
  viewport: { width: number; height: number };
}

/**
 * Android transport for the SAME RuleTableView component bundled into the
 * desktop app. The JavascriptInterface is a thin adapter to the existing Go
 * core RPCs; there is no Android-specific rule table implementation.
 */
const androidTransport: RuleTableTransport = {
  page: (query, target, offset, limit) => Promise.resolve(nativeRequest('ruleList', { query, target, offset, limit })),
  add: (value, to) => Promise.resolve(nativeRequest<RuleTableMutationResult>('ruleAdd', { value, to })),
  remove: (index, value) => Promise.resolve(nativeRequest<RuleTableMutationResult>('ruleRemove', { index, value })),
  setTarget: (index, to) => Promise.resolve(nativeRequest<RuleTableMutationResult>('ruleSetTarget', { index, to })),
  move: (index, delta) => Promise.resolve(nativeRequest<RuleTableMutationResult>('ruleMove', { index, delta })),
};

const RuleTableHostApp: React.FC = () => {
  const [boot, setBoot] = useState<BootstrapPayload>(() => nativeRequest('ruleBootstrap'));
  const [toast, setToast] = useState<{ text: string; error: boolean } | null>(null);
  const timer = useRef<number | null>(null);
  const notify = (text: string, isError = false) => {
    setToast({ text, error: Boolean(isError) });
    if (timer.current !== null) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setToast(null), isError ? 3600 : 2200);
  };
  useEffect(() => () => { if (timer.current !== null) window.clearTimeout(timer.current); }, []);
  useEffect(() => {
    if (boot.summary) return;
    const id = window.setInterval(() => {
      try {
        const next = nativeRequest<BootstrapPayload>('ruleBootstrap');
        if (next.summary) {
          setBoot((prev) => ({ ...prev, summary: next.summary }));
          window.clearInterval(id);
        }
      } catch {
        // Native service still binding; the next tick retries.
      }
    }, 500);
    return () => window.clearInterval(id);
  }, [boot.summary]);
  return (
    <div className="v-rule-host">
      <RuleTableView transport={androidTransport} targets={boot.targets} summary={boot.summary} viewport={boot.viewport} connected onToast={notify} />
      {toast && <div className={`v-rule-host__toast ${toast.error ? 'is-error' : ''}`} role="status">{toast.text}</div>}
    </div>
  );
};

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <RuleTableHostApp />
  </React.StrictMode>,
);
