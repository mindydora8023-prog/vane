import React, { useEffect, useMemo, useState } from 'react';
import { backend } from '../bridge';
import {
  BottomSheet,
  ChevronRight,
  RegionOrSemanticLead,
  Segmented,
  VaneInsetDivider,
  VaneSearchBar,
} from '../components/Primitives';
import type { ConnectionRecord, ConnectionsView, SnapshotView } from '../types';
import {
  displayConnectionHost,
  formatBytes,
  formatConnectionChain,
  humanizeRuleToken,
  resolveConnectionLeafOutbound,
  stripLeadingFlagEmoji,
} from '../utils/format';
import './sheets.css';

function extractRootSuffix(domain: string): string {
  const clean = domain.trim().replace(/^\.+|\.+$/g, '').toLowerCase();
  const parts = clean.split('.').filter(Boolean);
  if (parts.length <= 2) return clean;
  const multiPart = new Set([
    'co.uk',
    'org.uk',
    'com.cn',
    'net.cn',
    'org.cn',
    'com.hk',
    'com.tw',
    'co.jp',
  ]);
  const lastTwo = `${parts[parts.length - 2]}.${parts[parts.length - 1]}`;
  if (multiPart.has(lastTwo) && parts.length >= 3) {
    return `${parts[parts.length - 3]}.${lastTwo}`;
  }
  return lastTwo;
}

/** Match granularity options (1:1 Android ConnectionActionSheet): 域名 (root) | 子域 | 此应用 | 此 IP. */
function buildMatchOptions(conn: ConnectionRecord): Array<{ value: string; label: string }> {
  const opts: Array<{ value: string; label: string }> = [];
  const rawDomain = (conn.domain ?? '').trim();
  const lowerDomain = rawDomain.toLowerCase();
  if (rawDomain) {
    const root = extractRootSuffix(rawDomain);
    if (root) opts.push({ value: `suffix:${root}`, label: `域名 (${root})` });
    if (lowerDomain !== root.toLowerCase()) {
      opts.push({ value: `domain:${rawDomain}`, label: '子域' });
    }
  }
  const app = (conn.app ?? '').trim();
  if (app) opts.push({ value: `app:${app}`, label: '此应用' });
  const ip = (conn.ip ?? '').trim();
  if (ip && !rawDomain) {
    opts.push({ value: `cidr:${ip}${ip.includes(':') ? '/128' : '/32'}`, label: '此 IP' });
  }
  return opts;
}

function buildTargetOptions(snapshot?: SnapshotView): Array<{ value: string; label: string }> {
  const opts = [{ value: 'proxy', label: '主出口' }];
  const seen = new Set(['proxy', 'auto', 'direct', 'block', 'reject']);
  for (const g of snapshot?.groups ?? []) {
    const lower = g.id.trim().toLowerCase();
    if (!lower || seen.has(lower) || (g.members?.length ?? 0) === 0) continue;
    seen.add(lower);
    opts.push({ value: g.id, label: stripLeadingFlagEmoji(g.name || g.id) || g.id });
  }
  opts.push({ value: 'direct', label: '直连' }, { value: 'block', label: '拦截' });
  return opts;
}

function connectionSubtitle(conn: ConnectionRecord): string {
  return [conn.app?.trim(), conn.network ? conn.network.toUpperCase() : '']
    .filter(Boolean)
    .join(' · ');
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

  const [selectedConn, setSelectedConn] = useState<ConnectionRecord | null>(null);
  const [selectedMatch, setSelectedMatch] = useState<string>('');
  const [savingRule, setSavingRule] = useState<boolean>(false);

  const refreshConnections = async () => {
    if (!connected) return;
    try {
      const res = await backend.getConnections();
      setView({ active: res.active ?? [], closed: res.closed ?? [] });
    } catch {
      // Preserve last known connection snapshot on transient poll errors
    }
  };

  useEffect(() => {
    void refreshConnections();
    const timer = window.setInterval(() => {
      void refreshConnections();
    }, 1000);
    return () => window.clearInterval(timer);
  }, [connected]);

  const activeList = view.active;
  const closedList = view.closed;
  const targetOptions = useMemo(() => buildTargetOptions(snapshot), [snapshot]);

  const filteredList = useMemo(() => {
    const raw = mode === 'active' ? activeList : closedList;
    const q = search.trim().toLowerCase();
    if (!q) return raw;
    return raw.filter((c) =>
      [
        displayConnectionHost(c),
        c.destination ?? '',
        c.domain ?? '',
        c.ip ?? '',
        c.app ?? '',
        c.outbound ?? '',
        resolveConnectionLeafOutbound(snapshot, c).label,
      ].some((field) => field.toLowerCase().includes(q)),
    );
  }, [activeList, closedList, mode, search, snapshot]);

  // Keep the open sheet synchronized with live 1Hz byte/active updates.
  const liveSelectedConn = useMemo(() => {
    if (!selectedConn) return null;
    return (
      activeList.find((c) => c.id === selectedConn.id) ??
      closedList.find((c) => c.id === selectedConn.id) ??
      selectedConn
    );
  }, [selectedConn, activeList, closedList]);

  const matchOptions = useMemo(
    () => (selectedConn ? buildMatchOptions(selectedConn) : []),
    [selectedConn],
  );

  const sheetLeaf = useMemo(
    () => (liveSelectedConn ? resolveConnectionLeafOutbound(snapshot, liveSelectedConn) : null),
    [liveSelectedConn, snapshot],
  );

  const sheetChainText = useMemo(
    () => (liveSelectedConn ? formatConnectionChain(snapshot, liveSelectedConn) : ''),
    [liveSelectedConn, snapshot],
  );

  const sheetChainColor =
    sheetLeaf?.tone === 'block'
      ? 'var(--danger)'
      : sheetLeaf?.tone === 'direct'
        ? 'var(--text-secondary)'
        : 'var(--text-primary)';

  const openConnectionSheet = (conn: ConnectionRecord) => {
    setSelectedConn(conn);
    setSelectedMatch(buildMatchOptions(conn)[0]?.value ?? '');
  };

  const handleCloseOne = async (id: string) => {
    try {
      await backend.closeConnection(id);
      await refreshConnections();
      setSelectedConn(null);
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

  const handleAssignRoute = async (target: string) => {
    if (!connected || !selectedMatch || savingRule) return;
    setSavingRule(true);
    try {
      const updated = await backend.upsertRoute([selectedMatch], target);
      onSnapshot(updated);
      onToast('已写入分流规则并保留注释');
      setSelectedConn(null);
    } catch (err) {
      onToast(`写入分流失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setSavingRule(false);
    }
  };

  const sheetMeta = liveSelectedConn
    ? [liveSelectedConn.app?.trim(), liveSelectedConn.destination?.trim()]
        .filter(Boolean)
        .join(' · ')
    : '';

  return (
    <div className="v-page-col v-page-col--tight v-page-col--connections">
      {/* Top Bar: 36px VaneSearchBar + 10px + 148x36 Segmented + 8px + "清空" (ConnectionsScreen.kt:116-159) */}
      <div className="v-conn-topbar">
        <div style={{ flex: 1, minWidth: 0 }}>
          <VaneSearchBar
            query={search}
            onQueryChange={setSearch}
            placeholder="搜索域名、IP 或应用"
            height={36}
          />
        </div>

        <div style={{ width: '10px', flexShrink: 0 }} />

        <div className="v-conn-mode">
          <Segmented<'active' | 'closed'>
            height={36}
            fullWidth
            ariaLabel="连接列表视图切换"
            value={mode}
            onChange={setMode}
            options={[
              { value: 'active', label: `活动 ${activeList.length}` },
              { value: 'closed', label: `近期 ${closedList.length}` },
            ]}
          />
        </div>

        <div style={{ width: '8px', flexShrink: 0 }} />

        <button
          type="button"
          className="v-conn-clear-btn"
          disabled={!connected || activeList.length === 0}
          onClick={() => void handleCloseAll()}
        >
          清空
        </button>
      </div>

      <div className="v-surface">
        {filteredList.length === 0 ? (
          <div style={{ padding: '22px 18px' }}>
            <div style={{ fontSize: '15px', fontWeight: 500, color: 'var(--text-primary)' }}>
              {mode === 'closed' ? '暂无近期连接记录' : '当前无活动连接'}
            </div>
            <div style={{ fontSize: '13px', color: 'var(--text-secondary)', marginTop: '4px' }}>
              {search.trim()
                ? '未找到匹配的域名或应用'
                : '开启接管后访问网络，实时连接与所属应用将显示于此'}
            </div>
          </div>
        ) : (
          filteredList.map((conn, idx) => {
            const sub = connectionSubtitle(conn);
            const leaf = resolveConnectionLeafOutbound(snapshot, conn);
            const leafColor =
              leaf.tone === 'block'
                ? 'var(--danger)'
                : leaf.tone === 'direct'
                  ? 'var(--text-secondary)'
                  : 'var(--text-primary)';
            return (
              <React.Fragment key={conn.id}>
                {idx > 0 && <VaneInsetDivider startIndent={16} endIndent={16} />}
                <button
                  type="button"
                  className="v-row v-row--tall"
                  onClick={() => openConnectionSheet(conn)}
                >
                  <span className="v-row__body">
                    <span className="v-row__title v-ellipsis">{displayConnectionHost(conn)}</span>
                    {sub && <span className="v-row__sub v-ellipsis">{sub}</span>}
                  </span>
                  <span
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      alignItems: 'flex-end',
                      gap: '3px',
                      flexShrink: 0,
                    }}
                  >
                    <span
                      className="v-ellipsis"
                      style={{ maxWidth: '168px', fontSize: '13px', fontWeight: 500, color: leafColor }}
                    >
                      {leaf.label}
                    </span>
                    <span className="tnum" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                      ↓ {formatBytes(conn.download)} · ↑ {formatBytes(conn.upload)}
                    </span>
                  </span>
                </button>
              </React.Fragment>
            );
          })
        )}
      </div>

      {/* Screen 05: ConnectionActionSheet (ConnectionsScreen.kt:322-548) */}
      <BottomSheet
        open={Boolean(liveSelectedConn)}
        ariaLabel={liveSelectedConn ? displayConnectionHost(liveSelectedConn) : '连接详情'}
        onClose={() => setSelectedConn(null)}
        noPadding
      >
        {liveSelectedConn && (
          <div className="v-cfg-sheet-body v-cfg-sheet-body--gap14">
            <div>
              <h3 className="v-sheet-bar__title v-ellipsis">
                {displayConnectionHost(liveSelectedConn)}
              </h3>
              {sheetMeta && (
                <div
                  className="tnum v-ellipsis"
                  style={{ marginTop: '2px', fontSize: '12px', color: 'var(--text-muted)' }}
                >
                  {sheetMeta}
                </div>
              )}
            </div>

            <div className="v-cfg-sheet-card">
              <div className="v-conn-kv-row">
                <span className="v-conn-kv-label">出站链路</span>
                <span
                  className="v-conn-kv-chain"
                  style={{ color: sheetChainColor }}
                  title={sheetChainText}
                >
                  {sheetChainText}
                </span>
              </div>
              <VaneInsetDivider startIndent={16} endIndent={16} />
              <div className="v-conn-kv-row">
                <span className="v-conn-kv-label">流量</span>
                <span className="v-conn-kv-val v-ellipsis">
                  ↓ {formatBytes(liveSelectedConn.download)} · ↑ {formatBytes(liveSelectedConn.upload)}
                </span>
              </div>
            </div>

            {matchOptions.length >= 2 && (
              <Segmented<string>
                height={34}
                fullWidth
                ariaLabel="分流匹配粒度"
                value={selectedMatch}
                onChange={setSelectedMatch}
                options={matchOptions}
              />
            )}

            {selectedMatch && (
              <div>
                <div className="v-conn-assign-label v-ellipsis">
                  将「{humanizeRuleToken(selectedMatch).display}」设为分流指派
                </div>
                <div className="v-cfg-sheet-card">
                  {targetOptions.map((opt, idx) => {
                    const isBlock = opt.value === 'block';
                    return (
                      <React.Fragment key={opt.value}>
                        {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                        <button
                          type="button"
                          className="v-conn-target-row"
                          disabled={!connected || savingRule}
                          onClick={() => void handleAssignRoute(opt.value)}
                        >
                          <RegionOrSemanticLead
                            codeOrId={opt.value}
                            fallbackName={opt.label}
                            tint={isBlock ? 'var(--danger)' : 'var(--text-secondary)'}
                          />
                          <span
                            className={`v-conn-target-title v-ellipsis ${isBlock ? 'is-danger' : ''}`}
                          >
                            {opt.label}
                          </span>
                          <ChevronRight size={15} />
                        </button>
                      </React.Fragment>
                    );
                  })}
                </div>
              </div>
            )}

            {liveSelectedConn.active && (
              <div className="v-cfg-sheet-card">
                <button
                  type="button"
                  className="v-sheet-danger-card-btn"
                  onClick={() => void handleCloseOne(liveSelectedConn.id)}
                >
                  断开此连接
                </button>
              </div>
            )}
          </div>
        )}
      </BottomSheet>
    </div>
  );
};
