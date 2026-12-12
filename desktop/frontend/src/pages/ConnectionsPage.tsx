import React, { useEffect, useMemo, useState } from 'react';
import { backend } from '../bridge';
import { IconButton, Modal, Segmented, Select } from '../components/Primitives';
import type { ConnectionRecord, ConnectionsView, SnapshotView } from '../types';
import { formatBytes, formatDurationSince, isPureAscii } from '../utils/format';
import { buildRouteTargetOptions } from './ProxyPage';

function extractRootSuffix(domain: string): string {
  const parts = domain.toLowerCase().split('.').filter(Boolean);
  if (parts.length <= 2) return domain.toLowerCase();
  return parts.slice(-2).join('.');
}

export const ConnectionsPage: React.FC<{
  snapshot?: SnapshotView;
  connected: boolean;
  onSnapshot: (next: SnapshotView) => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({ snapshot, connected, onSnapshot, onToast }) => {
  const [mode, setMode] = useState<'active' | 'closed'>('active');
  const [search, setSearch] = useState<string>('');
  const [view, setView] = useState<ConnectionsView>({ active: [], closed: [] });
  const [ruleDraft, setRuleDraft] = useState<{ token: string; candidates: string[]; target: string } | null>(null);

  const refreshConnections = async () => {
    if (!connected) return;
    try {
      const res = await backend.getConnections();
      setView({
        active: res.active ?? [],
        closed: res.closed ?? [],
      });
    } catch {
      // Keep last known view on transient poll errors
    }
  };

  useEffect(() => {
    void refreshConnections();
    const timer = window.setInterval(() => {
      void refreshConnections();
    }, 1000);
    return () => window.clearInterval(timer);
  }, [connected]);

  const targetOptions = useMemo(() => buildRouteTargetOptions(snapshot), [snapshot]);

  const filteredList = useMemo(() => {
    const raw = mode === 'active' ? view.active : view.closed;
    const q = search.trim().toLowerCase();
    if (!q) return raw;
    return raw.filter(
      (c) =>
        (c.domain && c.domain.toLowerCase().includes(q)) ||
        c.destination.toLowerCase().includes(q) ||
        (c.app && c.app.toLowerCase().includes(q)) ||
        c.rule.toLowerCase().includes(q) ||
        c.outbound.toLowerCase().includes(q),
    );
  }, [view, mode, search]);

  const handleCloseOne = async (id: string) => {
    try {
      await backend.closeConnection(id);
      await refreshConnections();
    } catch (err) {
      onToast(`断开连接失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleCloseAll = async () => {
    try {
      const count = await backend.closeAllConnections();
      await refreshConnections();
      onToast(`已断开 ${count} 条活动连接`);
    } catch (err) {
      onToast(`断开全部连接失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const openQuickRuleForHost = (conn: ConnectionRecord) => {
    const candidates: string[] = [];
    if (conn.domain) {
      const root = extractRootSuffix(conn.domain);
      candidates.push(`suffix:${root}`);
      candidates.push(`domain:${conn.domain.toLowerCase()}`);
    }
    if (conn.ip) {
      candidates.push(`cidr:${conn.ip}/32`);
    }
    if (candidates.length === 0) {
      const host = conn.destination.split(':')[0];
      if (host) candidates.push(`domain:${host}`);
    }
    if (candidates.length === 0) return;
    setRuleDraft({
      token: candidates[0],
      candidates,
      target: 'auto',
    });
  };

  const openQuickRuleForApp = (conn: ConnectionRecord) => {
    if (!conn.app) return;
    const tok = `app:${conn.app}`;
    setRuleDraft({
      token: tok,
      candidates: [tok],
      target: 'direct',
    });
  };

  const handleConfirmQuickRule = async () => {
    if (!ruleDraft || !connected) return;
    try {
      const updated = await backend.upsertRoute([ruleDraft.token], ruleDraft.target);
      onSnapshot(updated);
      onToast(`已写入例外分流：${ruleDraft.token} → ${ruleDraft.target}`);
      setRuleDraft(null);
    } catch (err) {
      onToast(`写入分流失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  return (
    <div className="v-card v-conn-card">
      {/* Single 16px Left/Right Axis Toolbar (all controls strictly 28px) */}
      <div className="v-conn-toolbar">
        <div className="v-search-wrap">
          <svg className="v-search-wrap__icon v-svg" width="14" height="14" viewBox="0 0 16 16" fill="none">
            <circle cx="7.2" cy="7.2" r="4.8" stroke="currentColor" strokeWidth="1.5" />
            <path d="M10.8 10.8L13.8 13.8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
          </svg>
          <input
            type="search"
            aria-label="筛选连接域名、进程或规则"
            className="v-input v-ctl--sm"
            placeholder="筛选域名、IP、进程名或出站…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>

        <Segmented
          size="sm"
          ariaLabel="连接列表视图切换"
          value={mode}
          onChange={setMode}
          options={[
            { value: 'active', label: '活动', badge: String(view.active.length) },
            { value: 'closed', label: '近期', badge: String(view.closed.length) },
          ]}
        />

        <div className="v-conn-toolbar__spacer">
          <span className="v-conn-summary tnum">
            会话 ↑ {formatBytes(snapshot?.traffic.sessionUp ?? 0)} · ↓ {formatBytes(snapshot?.traffic.sessionDown ?? 0)}
          </span>
          <button
            type="button"
            className="v-btn v-ctl--sm"
            disabled={!connected || view.active.length === 0}
            onClick={() => void handleCloseAll()}
          >
            <span className="v-text-cap">断开全部</span>
          </button>
        </div>
      </div>

      {/* Connections Table sharing exact 16px left/right padding */}
      <div className="v-conn-table-wrap">
        {filteredList.length === 0 ? (
          <div className="v-empty">
            {mode === 'active' ? '当前暂无活动连接' : '暂无近期已关闭连接'}
          </div>
        ) : (
          <table className="v-conn-table">
            <thead>
              <tr>
                <th style={{ width: '32%' }}>目标地址（点击加分流）</th>
                <th style={{ width: '18%' }}>进程 / 应用</th>
                <th style={{ width: '24%' }}>命中规则与出站</th>
                <th style={{ width: '16%' }}>上下行流量</th>
                <th style={{ width: '10%' }}>时长</th>
              </tr>
            </thead>
            <tbody>
              {filteredList.map((conn) => {
                const hostDisplay = conn.domain || conn.destination;
                const hostAscii = isPureAscii(hostDisplay);
                const appDisplay = conn.app || '';

                return (
                  <tr key={conn.id}>
                    <td>
                      <button
                        type="button"
                        title="点击将此域名或 IP 加入 vane.yaml 例外分流"
                        className="v-conn-link-btn v-ctl--sm"
                        onClick={() => openQuickRuleForHost(conn)}
                      >
                        <span className="v-badge mono">{conn.network}</span>
                        <span className={`v-ellipsis ${hostAscii ? 'mono' : ''}`}>{hostDisplay}</span>
                      </button>
                    </td>

                    <td>
                      {appDisplay ? (
                        <button
                          type="button"
                          title="点击将此进程加入 vane.yaml 例外分流"
                          className="v-conn-link-btn v-ctl--sm"
                          onClick={() => openQuickRuleForApp(conn)}
                        >
                          <span className={`v-ellipsis ${isPureAscii(appDisplay) ? 'mono' : ''}`}>
                            {appDisplay}
                          </span>
                        </button>
                      ) : (
                        <span style={{ color: 'var(--text-muted)' }}>系统套接字</span>
                      )}
                    </td>

                    <td>
                      <div className="v-ellipsis" title={`${conn.rule} → ${conn.chains?.join(' → ') || conn.outbound}`}>
                        <span className="v-badge v-badge--accent" style={{ marginRight: 6 }}>
                          {conn.outbound}
                        </span>
                        <span style={{ color: 'var(--text-muted)', fontSize: '11.5px' }}>{conn.rule}</span>
                      </div>
                    </td>

                    <td className="tnum" style={{ whiteSpace: 'nowrap', color: 'var(--text-secondary)' }}>
                      ↑ {formatBytes(conn.upload)} / ↓ {formatBytes(conn.download)}
                    </td>

                    <td>
                      <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                        <span className="tnum" style={{ color: 'var(--text-muted)', fontSize: '11.5px' }}>
                          {formatDurationSince(conn.startedAt, conn.active ? undefined : conn.closedAt)}
                        </span>
                        {conn.active && (
                          <IconButton
                            size="sm"
                            title={`断开连接 ${hostDisplay}`}
                            onClick={() => void handleCloseOne(conn.id)}
                          >
                            <svg className="v-svg" width="16" height="16" viewBox="0 0 16 16" fill="none">
                              <path
                                d="M4.5 4.5L11.5 11.5M11.5 4.5L4.5 11.5"
                                stroke="currentColor"
                                strokeWidth="1.5"
                                strokeLinecap="round"
                              />
                            </svg>
                          </IconButton>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>

      {/* One-Click Add Connection Target to vane.yaml Exception Modal */}
      <Modal
        open={Boolean(ruleDraft)}
        title="加入例外分流指派"
        onClose={() => setRuleDraft(null)}
        width={392}
      >
        {ruleDraft && (
          <>
            <div className="v-field">
              <span className="v-field__label">匹配条件</span>
              {ruleDraft.candidates.length > 1 ? (
                <Select
                  size="md"
                  ariaLabel="选择匹配粒度"
                  options={ruleDraft.candidates.map((c) => ({ value: c, label: c }))}
                  value={ruleDraft.token}
                  onChange={(tok) => setRuleDraft({ ...ruleDraft, token: tok })}
                />
              ) : (
                <input
                  type="text"
                  className="v-input v-ctl--md mono"
                  value={ruleDraft.token}
                  onChange={(e) => setRuleDraft({ ...ruleDraft, token: e.target.value })}
                />
              )}
            </div>

            <div className="v-field">
              <span className="v-field__label">指派目标出口</span>
              <Select
                size="md"
                ariaLabel="选择分流目标"
                options={targetOptions}
                value={ruleDraft.target}
                onChange={(target) => setRuleDraft({ ...ruleDraft, target })}
              />
            </div>

            <div className="v-modal__footer">
              <button type="button" className="v-btn v-ctl--sm" onClick={() => setRuleDraft(null)}>
                <span className="v-text-cap">取消</span>
              </button>
              <button
                type="button"
                className="v-btn v-btn--primary v-ctl--sm"
                onClick={() => void handleConfirmQuickRule()}
              >
                <span className="v-text-cap">保注释写入 vane.yaml</span>
              </button>
            </div>
          </>
        )}
      </Modal>
    </div>
  );
};
