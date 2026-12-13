import React, { useEffect, useMemo, useState } from 'react';
import { backend } from '../bridge';
import {
  SectionHeader,
  Segmented,
  Select,
  type SelectOption,
  SlideSheet,
} from '../components/Primitives';
import type { ConnectionRecord, ConnectionsView, SnapshotView } from '../types';
import {
  formatBytes,
  formatDurationSince,
  formatIpCidrToken,
  humanizeOutboundName,
  humanizeRuleToken,
  inferMatchTokens,
  isPureAscii,
  stripLeadingFlagEmoji,
} from '../utils/format';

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

function cleanConnectionRuleText(rawRule: string): string {
  const arrowIdx = rawRule.indexOf('=>');
  const trimmed = (arrowIdx >= 0 ? rawRule.slice(0, arrowIdx) : rawRule).trim();
  if (!trimmed || trimmed.toLowerCase() === 'final') return '默认路由';
  return trimmed;
}

function buildQuickRouteTargets(snapshot?: SnapshotView): SelectOption[] {
  const opts: SelectOption[] = [{ value: 'proxy', label: '主出口' }];
  const seen = new Set<string>(['proxy', 'auto', 'direct', 'block', 'reject']);
  for (const g of snapshot?.groups ?? []) {
    const id = g.id.trim();
    const lower = id.toLowerCase();
    if (!id || seen.has(lower) || g.builtin) continue;
    const hasMembers =
      g.type === 'detour'
        ? Boolean(g.node || (g.members && g.members.length > 0))
        : (g.members?.length ?? 0) > 0;
    if (!hasMembers) continue;
    seen.add(lower);
    opts.push({
      value: id,
      label: stripLeadingFlagEmoji(g.name || id) || id,
    });
  }
  opts.push({ value: 'direct', label: '直连' });
  opts.push({ value: 'block', label: '拦截' });
  return opts;
}

function buildConnectionMatchCandidates(conn: ConnectionRecord): string[] {
  const candidates: string[] = [];
  if (conn.domain) {
    const cleanDom = conn.domain.trim().toLowerCase().replace(/^\.+|\.+$/g, '');
    if (cleanDom) {
      const root = extractRootSuffix(cleanDom);
      if (root) {
        try {
          candidates.push(...inferMatchTokens(`.${root}`));
        } catch {
          candidates.push(`suffix:${root}`);
        }
      }
      try {
        candidates.push(...inferMatchTokens(cleanDom));
      } catch {
        candidates.push(`domain:${cleanDom}`);
      }
    }
  }
  if (conn.app && conn.app.trim()) {
    candidates.push(`app:${conn.app.trim()}`);
  }
  if (conn.ip && conn.ip.trim()) {
    const ipTok = formatIpCidrToken(conn.ip.trim());
    if (ipTok) {
      candidates.push(ipTok);
    } else {
      try {
        candidates.push(...inferMatchTokens(conn.ip.trim()));
      } catch {
        // Ignore unparseable IP string
      }
    }
  }
  if (candidates.length === 0 && conn.destination.trim()) {
    const rawDest = conn.destination.trim();
    const directIp = formatIpCidrToken(rawDest);
    if (directIp) {
      candidates.push(directIp);
    } else {
      const closeBracket = rawDest.indexOf(']');
      const hostOnly =
        rawDest.startsWith('[') && closeBracket > 1
          ? rawDest.slice(1, closeBracket)
          : rawDest.replace(/:\d+$/, '');
      if (hostOnly) {
        try {
          candidates.push(...inferMatchTokens(hostOnly));
        } catch {
          // Ignore unparseable destination
        }
      }
    }
  }
  return Array.from(new Set(candidates));
}

function describeCandidateToken(token: string): string {
  const parsed = humanizeRuleToken(token);
  switch (parsed.kind) {
    case 'suffix':
      return '域名后缀匹配（含子域名）';
    case 'domain':
      return '精确域名匹配';
    case 'app':
      return '本地桌面进程匹配';
    case 'cidr':
      return token.includes(':') && token.endsWith('/128')
        ? 'IPv6 单地址网段匹配'
        : 'IP 地址与网段匹配';
    default:
      return `${parsed.kindLabel}匹配`;
  }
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
  const [tokenCandidates, setTokenCandidates] = useState<string[]>([]);
  const [routeToken, setRouteToken] = useState<string>('');
  const [routeTarget, setRouteTarget] = useState<string>('proxy');
  const [savingRule, setSavingRule] = useState<boolean>(false);

  const refreshConnections = async () => {
    if (!connected) return;
    try {
      const res = await backend.getConnections();
      setView({
        active: res.active ?? [],
        closed: res.closed ?? [],
      });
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
  const targetOptions = useMemo(() => buildQuickRouteTargets(snapshot), [snapshot]);

  const filteredList = useMemo(() => {
    const raw = mode === 'active' ? activeList : closedList;
    const q = search.trim().toLowerCase();
    if (!q) return raw;
    return raw.filter((c) => {
      const friendlyOut = humanizeOutboundName(snapshot, c.outbound).toLowerCase();
      const cleanedRule = cleanConnectionRuleText(c.rule).toLowerCase();
      return (
        (c.domain && c.domain.toLowerCase().includes(q)) ||
        c.destination.toLowerCase().includes(q) ||
        (c.ip && c.ip.toLowerCase().includes(q)) ||
        (c.app && c.app.toLowerCase().includes(q)) ||
        c.rule.toLowerCase().includes(q) ||
        cleanedRule.includes(q) ||
        c.outbound.toLowerCase().includes(q) ||
        friendlyOut.includes(q)
      );
    });
  }, [activeList, closedList, mode, search, snapshot]);

  // Keep open SlideSheet synchronized with live 1Hz byte/duration/active updates.
  const liveSelectedConn = useMemo(() => {
    if (!selectedConn) return null;
    return (
      activeList.find((c) => c.id === selectedConn.id) ??
      closedList.find((c) => c.id === selectedConn.id) ??
      selectedConn
    );
  }, [selectedConn, activeList, closedList]);

  const openConnectionSheet = (conn: ConnectionRecord) => {
    const cands = buildConnectionMatchCandidates(conn);
    setSelectedConn(conn);
    setTokenCandidates(cands);
    setRouteToken(cands[0] ?? '');
    setRouteTarget('proxy');
  };

  const handleCloseOne = async (id: string) => {
    try {
      await backend.closeConnection(id);
      await refreshConnections();
      onToast('已断开该连接');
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

  const handleConfirmQuickRule = async () => {
    if (!connected || !routeToken.trim() || savingRule) return;
    setSavingRule(true);
    try {
      const normalized = inferMatchTokens(routeToken.trim());
      const updated = await backend.upsertRoute(normalized, routeTarget);
      onSnapshot(updated);
      const targetName = humanizeOutboundName(updated, routeTarget);
      onToast(`已写入例外分流：${normalized.join(', ')} → ${targetName}`);
      setSelectedConn(null);
    } catch (err) {
      onToast(`写入分流失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setSavingRule(false);
    }
  };

  const sheetPrimaryHost = liveSelectedConn
    ? liveSelectedConn.domain || liveSelectedConn.ip || liveSelectedConn.destination
    : '';
  const sheetSubtitle = liveSelectedConn
    ? liveSelectedConn.app
      ? `${liveSelectedConn.app} · ${liveSelectedConn.destination}`
      : liveSelectedConn.destination
    : undefined;
  const sheetChainsText = useMemo(() => {
    if (!liveSelectedConn) return '';
    if (liveSelectedConn.chains && liveSelectedConn.chains.length > 0) {
      return liveSelectedConn.chains
        .map((c) => humanizeOutboundName(snapshot, c))
        .join(' → ');
    }
    return humanizeOutboundName(snapshot, liveSelectedConn.outbound);
  }, [liveSelectedConn, snapshot]);

  return (
    <div className="v-page-col v-page-col--tight">
      {/* Top Control Strip (1:1 ConnectionsScreen.kt INNER_PORTRAIT: 36px search + 148px 活动/近期 groove + 清空) */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          gap: '10px',
          flexShrink: 0,
        }}
      >
        <div className="v-search-slot" style={{ flex: 1, minWidth: 0 }}>
          <svg
            width="15"
            height="15"
            viewBox="0 0 16 16"
            fill="none"
            aria-hidden="true"
            style={{ flexShrink: 0, color: 'var(--text-muted)' }}
          >
            <circle cx="7.2" cy="7.2" r="4.8" stroke="currentColor" strokeWidth="1.5" />
            <path
              d="M10.8 10.8L13.8 13.8"
              stroke="currentColor"
              strokeWidth="1.5"
              strokeLinecap="round"
            />
          </svg>
          <input
            type="search"
            aria-label="搜索域名、IP 或应用"
            className="v-search-slot__input"
            placeholder="搜索域名、IP 或应用"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>

        <div style={{ width: '148px', flexShrink: 0 }}>
          <Segmented<'active' | 'closed'>
            size="md"
            fullWidth
            ariaLabel="连接列表视图切换"
            value={mode}
            onChange={setMode}
            options={[
              { value: 'active', label: '活动', badge: String(activeList.length) },
              { value: 'closed', label: '近期', badge: String(closedList.length) },
            ]}
          />
        </div>

        <button
          type="button"
          className="v-text-btn"
          style={{ fontSize: '14px' }}
          disabled={!connected || activeList.length === 0}
          onClick={() => void handleCloseAll()}
        >
          清空
        </button>
      </div>

      {/* Single Inset-Grouped Surface Card (1:1 ConnectionsScreen.kt:244-317 — NO leading [>_] icon box) */}
      <div className="v-surface">
        {filteredList.length === 0 ? (
          <div style={{ padding: '22px 18px' }}>
            <div style={{ fontSize: '15px', fontWeight: 500, color: 'var(--text-primary)' }}>
              {mode === 'closed' ? '暂无近期连接记录' : '当前无活动连接'}
            </div>
            <div style={{ fontSize: '13px', color: 'var(--text-secondary)', marginTop: '4px' }}>
              {search.trim()
                ? '未找到匹配的域名或应用进程'
                : '开启接管后访问网络，实时连接与所属应用将显示于此'}
            </div>
          </div>
        ) : (
          filteredList.map((conn, idx) => {
            const primaryHost = conn.domain || conn.ip || conn.destination;
            const hostAscii = isPureAscii(primaryHost);
            const subText = [
              conn.app,
              conn.network ? conn.network.toUpperCase() : '',
              cleanConnectionRuleText(conn.rule),
            ]
              .filter(Boolean)
              .join(' · ');
            const outboundLabel = humanizeOutboundName(snapshot, conn.outbound);
            const outboundColor =
              outboundLabel === '拦截'
                ? 'var(--danger)'
                : outboundLabel === '直连'
                  ? 'var(--text-secondary)'
                  : 'var(--text-primary)';
            const durationText = formatDurationSince(
              conn.startedAt,
              conn.active ? undefined : conn.closedAt,
            );

            return (
              <React.Fragment key={conn.id}>
                {idx > 0 && <div className="v-hairline v-hairline--inset16" />}
                <button
                  type="button"
                  className="v-row v-row--tall"
                  onClick={() => openConnectionSheet(conn)}
                >
                  <span className="v-row__body">
                    <span className={`v-row__title v-ellipsis ${hostAscii ? 'mono' : ''}`}>
                      {primaryHost}
                    </span>
                    {subText && <span className="v-row__sub v-ellipsis">{subText}</span>}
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
                      style={{
                        maxWidth: '168px',
                        fontSize: '13px',
                        fontWeight: 400,
                        color: outboundColor,
                      }}
                    >
                      {outboundLabel}
                    </span>
                    <span
                      className="tnum"
                      style={{
                        fontSize: '12px',
                        fontWeight: 400,
                        color: 'var(--text-muted)',
                      }}
                    >
                      ↓ {formatBytes(conn.download)} · {durationText}
                    </span>
                  </span>
                </button>
              </React.Fragment>
            );
          })
        )}
      </div>

      {/* Connection Detail & One-Click Quick-Route SlideSheet */}
      <SlideSheet
        open={Boolean(liveSelectedConn)}
        title={sheetPrimaryHost}
        subtitle={sheetSubtitle}
        onClose={() => setSelectedConn(null)}
      >
        {liveSelectedConn && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
            <div>
              <SectionHeader title="连接详情" />
              <div className="v-surface">
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <span className="v-row__title">目标地址</span>
                    {liveSelectedConn.ip && liveSelectedConn.domain && (
                      <span className="v-row__sub mono">
                        {liveSelectedConn.ip}:{liveSelectedConn.port}
                      </span>
                    )}
                  </div>
                  <span
                    className={`v-row__trail ${isPureAscii(liveSelectedConn.destination) ? 'mono' : ''}`}
                  >
                    {liveSelectedConn.destination}
                  </span>
                </div>

                <div className="v-hairline" />
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <span className="v-row__title">本地进程</span>
                    {liveSelectedConn.processPath && (
                      <span
                        className={`v-row__sub v-ellipsis ${isPureAscii(liveSelectedConn.processPath) ? 'mono' : ''}`}
                        title={liveSelectedConn.processPath}
                      >
                        {liveSelectedConn.processPath}
                      </span>
                    )}
                  </div>
                  <span
                    className={`v-row__trail ${liveSelectedConn.app && isPureAscii(liveSelectedConn.app) ? 'mono' : ''}`}
                  >
                    {liveSelectedConn.app || '系统套接字'}
                  </span>
                </div>

                <div className="v-hairline" />
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <span className="v-row__title">出站链路</span>
                  </div>
                  <span className="v-row__trail">{sheetChainsText}</span>
                </div>

                <div className="v-hairline" />
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <span className="v-row__title">命中规则</span>
                  </div>
                  <span className="v-row__trail">
                    {cleanConnectionRuleText(liveSelectedConn.rule)} ·{' '}
                    {(liveSelectedConn.protocol || liveSelectedConn.network || 'tcp').toUpperCase()}
                  </span>
                </div>

                <div className="v-hairline" />
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <span className="v-row__title">上下行流量</span>
                  </div>
                  <span className="v-row__trail tnum">
                    ↑ {formatBytes(liveSelectedConn.upload)} · ↓{' '}
                    {formatBytes(liveSelectedConn.download)}
                  </span>
                </div>

                <div className="v-hairline" />
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <span className="v-row__title">持续时长</span>
                  </div>
                  <span className="v-row__trail tnum">
                    {formatDurationSince(
                      liveSelectedConn.startedAt,
                      liveSelectedConn.active ? undefined : liveSelectedConn.closedAt,
                    )}{' '}
                    · {liveSelectedConn.active ? '活动中' : '已关闭'}
                  </span>
                </div>

                {liveSelectedConn.active && (
                  <>
                    <div className="v-hairline" />
                    <button
                      type="button"
                      className="v-row v-row--action"
                      style={{ color: 'var(--danger)' }}
                      onClick={() => void handleCloseOne(liveSelectedConn.id)}
                    >
                      断开此连接
                    </button>
                  </>
                )}
              </div>
            </div>

            <div>
              <SectionHeader title="一键写入例外分流" />
              <div className="v-surface">
                {tokenCandidates.map((cand, idx) => {
                  const selected = routeToken === cand;
                  return (
                    <React.Fragment key={cand}>
                      {idx > 0 && <div className="v-hairline" />}
                      <button
                        type="button"
                        className="v-row"
                        onClick={() => setRouteToken(cand)}
                      >
                        <span className="v-row__body">
                          <span
                            className={`v-row__title v-ellipsis ${isPureAscii(cand) ? 'mono' : ''}`}
                          >
                            {cand}
                          </span>
                          <span className="v-row__sub">{describeCandidateToken(cand)}</span>
                        </span>
                        <span className="v-row__trail" style={{ color: 'var(--accent)' }}>
                          {selected && (
                            <svg width="16" height="16" viewBox="0 0 16 16" fill="none">
                              <path
                                d="M3.4 8.2L6.6 11.4L12.6 4.8"
                                stroke="currentColor"
                                strokeWidth="1.75"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                              />
                            </svg>
                          )}
                        </span>
                      </button>
                    </React.Fragment>
                  );
                })}

                {tokenCandidates.length === 0 && (
                  <div style={{ padding: '12px 18px' }}>
                    <div className="v-field">
                      <span className="v-field__label">匹配条件</span>
                      <input
                        type="text"
                        className="v-slot-input"
                        placeholder="domain:example.com 或 app:Weixin.exe"
                        value={routeToken}
                        onChange={(e) => setRouteToken(e.target.value)}
                      />
                    </div>
                  </div>
                )}

                <div className="v-hairline" />
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <span className="v-row__title">指派目标出口</span>
                    <span className="v-row__sub">保留 vane.yaml 手写注释原位写入</span>
                  </div>
                  <Select
                    size="md"
                    ariaLabel="选择分流目标"
                    options={targetOptions}
                    value={routeTarget}
                    onChange={setRouteTarget}
                  />
                </div>

                <div style={{ padding: '10px 18px 16px' }}>
                  <button
                    type="button"
                    className="v-primary-btn"
                    style={{ width: '100%' }}
                    disabled={!connected || !routeToken.trim() || savingRule}
                    onClick={() => void handleConfirmQuickRule()}
                  >
                    {savingRule ? '写入中…' : '写入分流规则'}
                  </button>
                </div>
              </div>
            </div>
          </div>
        )}
      </SlideSheet>
    </div>
  );
};
