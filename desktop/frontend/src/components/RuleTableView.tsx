import React, { useEffect, useMemo, useRef, useState } from 'react';
import { VaneInsetDivider, VaneSearchBar, VaneTextField } from './Primitives';
import type { RuleRow, RuleTablePage, RuleTableSummary } from '../types';
import { adaptiveRulePageSize, humanizeRuleToken } from '../utils/format';

type RuleKind = 'suffix' | 'domain' | 'keyword' | 'regex' | 'app' | 'cidr';
const KIND_OPTIONS: Array<{ value: RuleKind; label: string }> = [
  { value: 'suffix', label: '后缀' },
  { value: 'domain', label: '域名' },
  { value: 'keyword', label: '关键词' },
  { value: 'regex', label: '正则' },
  { value: 'app', label: '应用' },
  { value: 'cidr', label: '网段' },
];

function inputToValue(raw: string, kind: RuleKind): string {
  const item = raw.trim();
  if (!item) return '';
  const sep = item.indexOf(':');
  if (sep > 0) {
    const prefix = item.slice(0, sep).toLowerCase();
    if (['domain', 'suffix', 'keyword', 'regex', 'cidr', 'ruleset', 'app'].includes(prefix)) return item;
  }
  if (kind === 'suffix') return `suffix:${item.replace(/^[+*]?\.+/, '').toLowerCase()}`;
  if (kind === 'domain') return `domain:${item.toLowerCase()}`;
  return `${kind}:${item}`;
}

export interface RuleTableTargetOption {
  id: string;
  label: string;
}

export interface RuleTableMutationResult {
  ruleTable?: RuleTableSummary;
}

/**
 * Platform-neutral bridge consumed by the one shared rule-table UI. Desktop
 * implements it with Wails backend calls; Android implements the exact same
 * interface with a WebView JavascriptInterface backed by the Go core RPC.
 */
export interface RuleTableTransport {
  page(query: string, target: string, offset: number, limit: number): Promise<RuleTablePage>;
  add(value: string, to: string): Promise<RuleTableMutationResult>;
  remove(index: number, value: string): Promise<RuleTableMutationResult>;
  setTarget(index: number, to: string): Promise<RuleTableMutationResult>;
  move(index: number, delta: number): Promise<RuleTableMutationResult>;
}

export interface RuleTableViewProps {
  transport: RuleTableTransport;
  targets: RuleTableTargetOption[];
  summary?: RuleTableSummary | null;
  /** Full host viewport. Embedded WebViews pass their device posture here. */
  viewport?: { width: number; height: number } | null;
  connected: boolean;
  onToast: (text: string, isError?: boolean) => void;
}

/**
 * The only rule surface: one ordered table. Every row owns its target, can be
 * moved, retargeted or deleted; imported snapshots and later additions are
 * indistinguishable rows.
 */
export const RuleTableView: React.FC<RuleTableViewProps> = ({ transport, targets, summary: summaryProp, viewport, connected, onToast }) => {
  const [summary, setSummary] = useState<RuleTableSummary | null>(summaryProp ?? null);
  const [query, setQuery] = useState('');
  const [targetFilter, setTargetFilter] = useState('');
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<RuleTablePage | null>(null);
  const [loading, setLoading] = useState(true);
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState<string | null>(null);
  const [showAdd, setShowAdd] = useState(false);
  const [kind, setKind] = useState<RuleKind>('suffix');
  const [input, setInput] = useState('');
  const [addTarget, setAddTarget] = useState('proxy');
  const [pageSize, setPageSize] = useState(() => adaptiveRulePageSize(viewport?.width ?? window.innerWidth, viewport?.height ?? window.innerHeight));
  const seq = useRef(0);

  useEffect(() => {
    if (viewport) {
      setPageSize(adaptiveRulePageSize(viewport.width, viewport.height));
      return;
    }
    const onResize = () => setPageSize(adaptiveRulePageSize(window.innerWidth, window.innerHeight));
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, [viewport?.width, viewport?.height]);

  useEffect(() => {
    setOffset(0);
  }, [pageSize]);

  useEffect(() => {
    setSummary(summaryProp ?? null);
  }, [summaryProp?.total, summaryProp?.enabled]);

  const targetIds = useMemo(() => targets.map((t) => t.id), [targets]);
  const targetLabel = (id: string) => targets.find((t) => t.id === id)?.label ?? id;

  useEffect(() => {
    if (!connected) {
      setPage(null);
      setLoading(false);
      return;
    }
    const id = ++seq.current;
    const timer = window.setTimeout(() => {
      setLoading(true);
      void transport
        .page(query.trim(), targetFilter, offset, pageSize)
        .then((res) => {
          if (seq.current === id) setPage(res);
        })
        .catch((err) => {
          if (seq.current === id) onToast(err instanceof Error ? err.message : String(err), true);
        })
        .finally(() => {
          if (seq.current === id) setLoading(false);
        });
    }, query.trim() ? 110 : 0);
    return () => window.clearTimeout(timer);
  }, [connected, query, targetFilter, offset, revision, pageSize, onToast, transport]);

  const total = page?.total ?? summary?.total ?? 0;
  const rows = page?.rules ?? [];
  const matched = page?.matched ?? 0;
  const searching = query.trim().length > 0 || targetFilter !== '';
  const hasPrev = offset > 0;
  const hasNext = page ? page.offset + rows.length < matched : false;

  const applyResult = (result: RuleTableMutationResult) => {
    if (result.ruleTable) setSummary(result.ruleTable);
  };

  const runMutation = async (key: string, action: () => Promise<RuleTableMutationResult>, toast: string) => {
    if (busy || !connected) return;
    setBusy(key);
    try {
      applyResult(await action());
      onToast(toast);
      setRevision((v) => v + 1);
    } catch (err) {
      onToast(err instanceof Error ? err.message : String(err), true);
    } finally {
      setBusy(null);
    }
  };

  const addRule = async () => {
    const value = inputToValue(input, kind);
    if (!value || busy) return;
    setBusy('add');
    try {
      applyResult(await transport.add(value, addTarget));
      setInput('');
      setShowAdd(false);
      setOffset(0);
      onToast(`已追加 ${humanizeRuleToken(value).display} → ${targetLabel(addTarget)}`);
      setRevision((v) => v + 1);
    } catch (err) {
      onToast(err instanceof Error ? err.message : String(err), true);
    } finally {
      setBusy(null);
    }
  };

  const renderRow = (row: RuleRow, localIdx: number) => {
    const parsed = humanizeRuleToken(row.value);
    const rowBusy = busy !== null;
    return (
      <React.Fragment key={`${row.index}-${row.value}`}>
        {localIdx > 0 && <VaneInsetDivider startIndent={16} endIndent={16} />}
        <div
          className="v-rule-row"
          style={{
            minHeight: '54px',
            display: 'flex',
            alignItems: 'center',
            gap: '8px',
            padding: '6px 12px 6px 16px',
          }}
        >
          <span
            className="v-rule-index tnum"
            style={{ width: '48px', flexShrink: 0, fontSize: '11px', color: 'var(--text-muted)' }}
            title={`第 ${row.index + 1} 行，越靠前优先级越高`}
          >
            #{row.index + 1}
          </span>
          <div className="v-rule-value" style={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'center' }}>
            <span className="v-ellipsis tnum" style={{ fontSize: '14px', color: 'var(--text-primary)' }} title={row.value}>
              {parsed.display}
            </span>
            <span
              className="tnum"
              style={{ marginLeft: '6px', fontSize: '11px', color: 'var(--text-muted)', whiteSpace: 'nowrap', flexShrink: 0 }}
            >
              {parsed.kindLabel}
            </span>
          </div>
          <span className="v-rule-gap" style={{ width: '8px' }} aria-hidden="true" />
          <button
            type="button"
            className="v-chip-btn v-rule-up"
            aria-label={`上移规则 ${row.index + 1}`}
            title="上移（提高优先级）"
            disabled={!connected || rowBusy || row.index === 0}
            onClick={() =>
              void runMutation(`up-${row.index}`, () => transport.move(row.index, -1), `已上移 #${row.index + 1}`)
            }
          >
            ↑
          </button>
          <button
            type="button"
            className="v-chip-btn v-rule-down"
            aria-label={`下移规则 ${row.index + 1}`}
            title="下移（降低优先级）"
            disabled={!connected || rowBusy || row.index >= total - 1}
            onClick={() =>
              void runMutation(`down-${row.index}`, () => transport.move(row.index, 1), `已下移 #${row.index + 1}`)
            }
          >
            ↓
          </button>
          <select
            className="v-rule-target"
            aria-label={`规则 ${row.index + 1} 的目标`}
            value={row.to}
            disabled={!connected || rowBusy}
            onChange={(e) =>
              void runMutation(
                `target-${row.index}`,
                () => transport.setTarget(row.index, e.target.value),
                `#${row.index + 1} 目标改为 ${targetLabel(e.target.value)}`,
              )
            }
            style={{
              height: '30px',
              borderRadius: '8px',
              background: 'var(--bg-groove)',
              color: row.to === 'block' ? 'var(--danger)' : row.to === 'direct' ? 'var(--text-secondary)' : 'var(--accent)',
              fontSize: '12px',
              fontWeight: 500,
              padding: '0 6px',
              maxWidth: '118px',
            }}
          >
            {(targetIds.includes(row.to) ? targetIds : [row.to, ...targetIds]).map((id) => (
              <option key={id} value={id}>
                {targetLabel(id)}
              </option>
            ))}
          </select>
          <button
            type="button"
            className="v-chip-btn v-rule-delete"
            aria-label={`删除规则 ${row.index + 1}`}
            disabled={!connected || rowBusy}
            style={{ color: 'var(--danger)' }}
            onClick={() =>
              void runMutation(
                `remove-${row.index}`,
                () => transport.remove(row.index, row.value),
                `已删除 ${parsed.display}`,
              )
            }
          >
            {busy === `remove-${row.index}` ? '…' : '删除'}
          </button>
        </div>
      </React.Fragment>
    );
  };

  return (
    <>
      <div
        style={{
          display: 'flex',
          alignItems: 'baseline',
          justifyContent: 'space-between',
          padding: '0 6px 8px',
        }}
      >
        <div>
          <div style={{ fontSize: '15px', fontWeight: 600, color: 'var(--text-primary)' }}>有序规则表</div>
          <div className="tnum" style={{ marginTop: '2px', fontSize: '12px', color: 'var(--text-muted)' }}>
            共 {total} 条{summary ? `，启用 ${summary.enabled} 条` : ''} · 每页 {pageSize} 条
            <span className="v-rule-table__hint"> · 自上而下首条命中，未命中走主出口</span>
          </div>
        </div>
        <button
          type="button"
          className="v-sheet-sec-head__action"
          disabled={!connected}
          onClick={() => setShowAdd((v) => !v)}
        >
          {showAdd ? '收起' : '+ 添加规则'}
        </button>
      </div>

      {showAdd && (
        <>
          <div className="v-surface" style={{ padding: '12px 14px', display: 'flex', flexDirection: 'column', gap: '8px' }}>
            <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
              <select
                aria-label="新规则类型"
                value={kind}
                onChange={(e) => setKind(e.target.value as RuleKind)}
                style={{ height: '36px', borderRadius: '8px', background: 'var(--bg-groove)', padding: '0 8px', color: 'var(--text-primary)' }}
              >
                {KIND_OPTIONS.map((k) => (
                  <option key={k.value} value={k.value}>{k.label}</option>
                ))}
              </select>
              <VaneTextField
                value={input}
                onValueChange={setInput}
                placeholder="一条规则值，例如 ads.example.com 或 ruleset:steam-cn 或 regex:^ads?\\d+\\."
                height={40}
                horizontalPadding={12}
                asciiMono
                borderless
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && input.trim()) {
                    e.preventDefault();
                    void addRule();
                  }
                }}
              />
              <select
                aria-label="新规则目标"
                value={addTarget}
                onChange={(e) => setAddTarget(e.target.value)}
                style={{ height: '36px', borderRadius: '8px', background: 'var(--bg-groove)', padding: '0 8px', color: 'var(--accent)', maxWidth: '116px' }}
              >
                {targetIds.map((id) => <option key={id} value={id}>{targetLabel(id)}</option>)}
              </select>
            </div>
            <div style={{ fontSize: '11px', color: 'var(--text-muted)', lineHeight: 1.6 }}>
              每次只添加一条规则并自带目标。输入 ruleset: 只在添加时展开为独立快照；之后与手加规则一样逐条增删、改目标、调顺序，不跟随上游更新。
            </div>
            <button
              type="button"
              className="v-chip-btn is-filled-accent"
              disabled={!connected || !input.trim() || busy !== null}
              onClick={() => void addRule()}
            >
              {busy === 'add' ? '导入 / 添加中…' : '添加到规则表末尾'}
            </button>
          </div>
          <div style={{ height: '10px' }} aria-hidden="true" />
        </>
      )}

      <div className="v-surface" style={{ padding: '10px 12px', display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '10px' }}>
        <div style={{ flex: 1, minWidth: 0 }}>
          <VaneSearchBar
            query={query}
            onQueryChange={(v) => { setQuery(v); setOffset(0); }}
            placeholder="搜索规则值"
            height={38}
          />
        </div>
        <select
          aria-label="按目标筛选"
          value={targetFilter}
          onChange={(e) => { setTargetFilter(e.target.value); setOffset(0); }}
          style={{ height: '38px', borderRadius: '10px', background: 'var(--bg-groove)', padding: '0 8px', color: 'var(--text-primary)' }}
        >
          <option value="">全部目标</option>
          {targetIds.map((id) => <option key={id} value={id}>{targetLabel(id)}</option>)}
        </select>
      </div>

      <div className="v-surface">
        {loading && !page ? (
          <div style={{ padding: '16px', fontSize: '13px', color: 'var(--text-muted)' }}>正在读取规则表…</div>
        ) : rows.length === 0 ? (
          <div style={{ padding: '16px', fontSize: '13px', color: 'var(--text-muted)' }}>
            {searching ? '没有符合条件的规则' : '规则表为空；未命中主出口的流量都走默认代理'}
          </div>
        ) : (
          rows.map(renderRow)
        )}
      </div>

      {(hasPrev || hasNext) && (
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', gap: '14px', padding: '10px 0 0' }}>
          <button type="button" className="v-chip-btn" disabled={!hasPrev} onClick={() => setOffset(Math.max(0, offset - pageSize))}>
            上一页
          </button>
          <span className="tnum" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
            {matched === 0 ? '0 条' : `${page!.offset + 1}–${page!.offset + rows.length} / ${matched}`} · 每页 {pageSize} 条
          </span>
          <button type="button" className="v-chip-btn" disabled={!hasNext} onClick={() => setOffset(offset + pageSize)}>
            下一页
          </button>
        </div>
      )}
    </>
  );
};
