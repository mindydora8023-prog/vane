import React, { useMemo, useState } from 'react';
import { backend } from '../bridge';
import { MoreMenu, RegionFlag, Select, type SelectOption } from '../components/Primitives';
import type { GroupView, NodeStatusView, RouteView, SnapshotView } from '../types';
import {
  computeActiveSources,
  formatLatency,
  inferMatchTokens,
  latencyTone,
  summarizeRouteMatch,
} from '../utils/format';

export function buildRouteTargetOptions(snap: SnapshotView | undefined): SelectOption[] {
  const opts: SelectOption[] = [{ value: 'auto', label: '自动优选' }];
  const seen = new Set<string>(['auto', 'proxy']);

  for (const g of snap?.groups ?? []) {
    if (!seen.has(g.id)) {
      seen.add(g.id);
      opts.push({ value: g.id, label: g.name || g.id });
    }
  }
  for (const g of snap?.config?.outbounds ?? []) {
    if (!seen.has(g.id)) {
      seen.add(g.id);
      opts.push({ value: g.id, label: g.name || g.id });
    }
  }
  for (const reserved of [
    { value: 'direct', label: '直连' },
    { value: 'block', label: '拦截' },
  ]) {
    if (!seen.has(reserved.value)) {
      seen.add(reserved.value);
      opts.push(reserved);
    }
  }
  for (const n of snap?.nodes ?? []) {
    if (!seen.has(n.tag)) {
      seen.add(n.tag);
      opts.push({ value: n.tag, label: `${n.name} · ${n.sourceBadge}` });
    }
  }
  return opts;
}

function resolveEffectiveMainNode(snap: SnapshotView | undefined): {
  selectedLabel: string;
  node?: NodeStatusView;
  isAuto: boolean;
} {
  if (!snap) {
    return { selectedLabel: '尚未连接核心', isAuto: true };
  }
  const proxyGroup = snap.groups.find((g) => g.id === 'proxy');
  const rawSel = proxyGroup?.selected || snap.local.selected?.proxy || snap.local.mainOutbound || 'auto';
  const isAuto = rawSel === 'auto';

  // Walk group selection chain to resolve leaf node
  let cursor = rawSel;
  const visited = new Set<string>();
  for (let depth = 0; depth < 8; depth++) {
    if (visited.has(cursor)) break;
    visited.add(cursor);
    const leaf = snap.nodes.find((n) => n.tag === cursor || n.id === cursor);
    if (leaf) {
      const grp = snap.groups.find((g) => g.id === rawSel);
      const label = grp && grp.id !== leaf.tag ? `${grp.name} · ${leaf.name}` : leaf.name;
      return { selectedLabel: label, node: leaf, isAuto };
    }
    const nextGrp = snap.groups.find((g) => g.id === cursor);
    if (!nextGrp || !nextGrp.selected) break;
    cursor = nextGrp.selected;
  }

  const grp = snap.groups.find((g) => g.id === rawSel);
  return {
    selectedLabel: grp?.name || (rawSel === 'auto' ? '自动优选' : rawSel),
    isAuto,
  };
}

export const ProxyPage: React.FC<{
  snapshot?: SnapshotView;
  connected: boolean;
  onSnapshot: (next: SnapshotView) => void;
  onOpenYaml: () => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({ snapshot, connected, onSnapshot, onOpenYaml, onToast }) => {
  const [activeGroupId, setActiveGroupId] = useState<string>('proxy');
  const [search, setSearch] = useState<string>('');
  const [sourceFilter, setSourceFilter] = useState<string>('all');
  const [quickInput, setQuickInput] = useState<string>('');
  const [quickTarget, setQuickTarget] = useState<string>('auto');
  const [probingLatency, setProbingLatency] = useState<boolean>(false);
  const [probingExitTag, setProbingExitTag] = useState<string | null>(null);

  const groups = snapshot?.groups ?? [];
  const nodes = snapshot?.nodes ?? [];
  const routes = snapshot?.routes ?? [];
  const providers = snapshot?.providers ?? [];

  const activeGroup: GroupView | undefined = useMemo(
    () => groups.find((g) => g.id === activeGroupId) ?? groups.find((g) => g.id === 'proxy') ?? groups[0],
    [groups, activeGroupId],
  );

  // Enabled sources (>= 2 automatically reveals compact 28px source filter pills)
  const activeSources = useMemo(
    () => computeActiveSources(providers, snapshot?.config, nodes),
    [providers, snapshot?.config, nodes],
  );

  const effectiveSourceFilter = useMemo(() => {
    if (sourceFilter === 'all') return 'all';
    return activeSources.some((s) => s.id === sourceFilter) ? sourceFilter : 'all';
  }, [sourceFilter, activeSources]);

  const targetOptions = useMemo(() => buildRouteTargetOptions(snapshot), [snapshot]);
  const mainResolved = useMemo(() => resolveEffectiveMainNode(snapshot), [snapshot]);

  // Visible nodes for the right-hand panel
  const visibleNodes = useMemo(() => {
    let pool = nodes;
    if (activeGroup && activeGroup.members && activeGroup.members.length > 0 && activeGroup.id !== 'proxy') {
      const memberSet = new Set(activeGroup.members);
      const memberNodes = nodes.filter((n) => memberSet.has(n.tag) || memberSet.has(n.id));
      if (memberNodes.length > 0) {
        pool = memberNodes;
      }
    }
    if (effectiveSourceFilter !== 'all') {
      pool = pool.filter((n) => n.sourceId === effectiveSourceFilter);
    }
    const q = search.trim().toLowerCase();
    if (q) {
      pool = pool.filter(
        (n) =>
          n.name.toLowerCase().includes(q) ||
          n.region.toLowerCase().includes(q) ||
          n.protocol.toLowerCase().includes(q) ||
          n.sourceBadge.toLowerCase().includes(q),
      );
    }
    return pool;
  }, [nodes, activeGroup, effectiveSourceFilter, search]);

  const selectedTargetInActiveGroup =
    activeGroup?.selected ||
    (activeGroup ? snapshot?.local.selected?.[activeGroup.id] : undefined) ||
    (activeGroup?.id === 'proxy' ? 'auto' : '');

  // 0ms Optimistic node / group selection with rollback on RPC error
  const handleSelectTarget = async (groupId: string, targetId: string) => {
    if (!snapshot || !connected) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    optimistic.local.selected = { ...(optimistic.local.selected ?? {}), [groupId]: targetId };
    const grp = optimistic.groups.find((g) => g.id === groupId);
    if (grp) grp.selected = targetId;
    onSnapshot(optimistic);

    try {
      const updated = await backend.selectOutbound(groupId, targetId);
      onSnapshot(updated);
    } catch (err) {
      onSnapshot(prev);
      onToast(`切换节点失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  // 0ms Optimistic route target mutation with rollback
  const handleRouteTargetChange = async (route: RouteView, nextTarget: string) => {
    if (!snapshot || !connected) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    if (optimistic.routes[route.index]) {
      optimistic.routes[route.index].configuredTarget = nextTarget;
      optimistic.routes[route.index].effectiveTarget = nextTarget;
    }
    onSnapshot(optimistic);

    try {
      const updated = await backend.setRouteTarget(route.index, nextTarget);
      onSnapshot(updated);
    } catch (err) {
      onSnapshot(prev);
      onToast(`更新分流规则失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  // 0ms Optimistic route removal with rollback
  const handleRemoveRoute = async (route: RouteView) => {
    if (!snapshot || !connected) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    optimistic.routes = optimistic.routes
      .filter((_, idx) => idx !== route.index)
      .map((r, idx) => ({ ...r, index: idx }));
    onSnapshot(optimistic);

    try {
      const updated = await backend.removeRoute(route.index);
      onSnapshot(updated);
      onToast('已删除分流规则');
    } catch (err) {
      onSnapshot(prev);
      onToast(`删除规则失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  // 0ms Optimistic quick-add route with rollback
  const handleQuickAddRoute = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!snapshot || !connected) return;
    let tokens: string[];
    try {
      tokens = inferMatchTokens(quickInput);
    } catch (err) {
      onToast(err instanceof Error ? err.message : String(err), true);
      return;
    }

    const prev = structuredClone(snapshot);
    const savedInput = quickInput;
    const optimistic = structuredClone(snapshot);
    optimistic.routes = [
      ...optimistic.routes,
      {
        index: optimistic.routes.length,
        match: tokens,
        configuredTarget: quickTarget,
        effectiveTarget: quickTarget,
        action: quickTarget === 'block' ? 'reject' : 'route',
      },
    ];
    setQuickInput('');
    onSnapshot(optimistic);

    try {
      const updated = await backend.upsertRoute(tokens, quickTarget);
      onSnapshot(updated);
      onToast(`已写入 vane.yaml：${tokens.join(', ')} → ${quickTarget}`);
    } catch (err) {
      onSnapshot(prev);
      setQuickInput(savedInput);
      onToast(`新增例外失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleProbeLatency = async () => {
    if (!connected || probingLatency) return;
    setProbingLatency(true);
    try {
      const target = activeGroup?.id && activeGroup.id !== 'proxy' ? activeGroup.id : '';
      const res = await backend.probeLatency(target);
      if (snapshot) {
        const next = structuredClone(snapshot);
        for (const n of next.nodes) {
          if (res[n.tag] !== undefined) {
            n.latencyMs = res[n.tag];
          }
        }
        onSnapshot(next);
      }
      onToast(`已完成 ${Object.keys(res).length} 个节点延迟测速`);
    } catch (err) {
      onToast(`测速失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setProbingLatency(false);
    }
  };

  const handleProbeExit = async (node: NodeStatusView) => {
    if (!connected || probingExitTag) return;
    setProbingExitTag(node.tag);
    try {
      const info = await backend.probeExit(node.tag);
      if (snapshot) {
        const next = structuredClone(snapshot);
        const found = next.nodes.find((n) => n.tag === node.tag);
        if (found) found.exit = info;
        onSnapshot(next);
      }
      onToast(`${node.name} 出口：${info.ip} (${info.country}${info.colo ? ` · ${info.colo}` : ''})`);
    } catch (err) {
      onToast(`探测出口失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setProbingExitTag(null);
    }
  };

  const selectableGroupId = activeGroup?.type === 'selector' ? activeGroup.id : 'proxy';

  return (
    <div className="v-proxy-layout">
      {/* Left Column (284px): Main Outbound Card + Routing Exceptions */}
      <div className="v-proxy-left">
        <div
          className={`v-card v-main-outbound-card ${activeGroup?.id === 'proxy' ? 'is-focused' : ''}`}
          onClick={() => setActiveGroupId('proxy')}
        >
          <div className="v-main-outbound__top">
            <div className="v-main-outbound__title">
              <span
                className={`v-status-dot ${
                  connected && snapshot?.running && snapshot.local.takeoverEnabled ? 'is-online' : ''
                }`}
              />
              <span>主出口</span>
              {snapshot?.local.mode === 'direct' && <span className="v-badge">直连模式</span>}
            </div>
            <button
              type="button"
              className="v-btn v-btn--subtle v-ctl--sm"
              disabled={!connected || mainResolved.isAuto}
              onClick={(e) => {
                e.stopPropagation();
                void handleSelectTarget('proxy', 'auto');
              }}
            >
              <span className="v-text-cap">{mainResolved.isAuto ? '自动优选中' : '切回自动'}</span>
            </button>
          </div>

          <div className="v-main-outbound__active">
            <div className="v-main-outbound__node">
              <RegionFlag region={mainResolved.node?.region || 'OTHER'} />
              <span className="v-main-outbound__name v-ellipsis">{mainResolved.selectedLabel}</span>
              {mainResolved.node?.sourceBadge && (
                <span className="v-badge">{mainResolved.node.sourceBadge}</span>
              )}
            </div>
            <span className={`v-latency tnum v-latency--${latencyTone(mainResolved.node?.latencyMs)}`}>
              {formatLatency(mainResolved.node?.latencyMs)}
            </span>
          </div>
        </div>

        {/* Exception Route Assignments */}
        <div className="v-card v-routes-card">
          <div className="v-routes-card__header">
            <h2 className="v-section-title">例外分流指派</h2>
            <span className="v-badge tnum">{routes.length} 条</span>
          </div>

          <div className="v-routes-list">
            {routes.length === 0 ? (
              <div className="v-empty">暂无自定义分流，可在下方快速添加</div>
            ) : (
              routes.map((route) => {
                const summary = summarizeRouteMatch(route.match);
                return (
                  <div key={`${route.index}-${route.match.join(',')}`} className="v-route-row" title={route.match.join(', ')}>
                    <div className="v-route-row__match">
                      <div className="v-route-row__primary">
                        <span className={`v-ellipsis ${summary.isAscii ? 'mono' : ''}`}>{summary.primary}</span>
                        {summary.extraCount > 0 && (
                          <span className="v-badge tnum">+{summary.extraCount}</span>
                        )}
                      </div>
                      <div className="v-route-row__meta">
                        {summary.kindLabel}
                        {route.degraded ? ` · 已降级至 ${route.effectiveTarget}` : ''}
                      </div>
                    </div>

                    <div className="v-route-row__actions">
                      <Select
                        size="sm"
                        ariaLabel={`分流目标 ${summary.primary}`}
                        className="v-route-select"
                        options={targetOptions}
                        value={route.configuredTarget}
                        disabled={!connected}
                        onChange={(next) => void handleRouteTargetChange(route, next)}
                      />
                      <MoreMenu
                        size="sm"
                        title="规则操作"
                        items={[
                          {
                            key: 'focus',
                            label: '查看目标节点组',
                            disabled: !groups.some((g) => g.id === route.effectiveTarget),
                            onClick: () => setActiveGroupId(route.effectiveTarget),
                          },
                          {
                            key: 'delete',
                            label: '删除此例外规则',
                            danger: true,
                            disabled: !connected,
                            onClick: () => void handleRemoveRoute(route),
                          },
                        ]}
                      />
                    </div>
                  </div>
                );
              })
            )}
          </div>

          <form className="v-route-quickadd" onSubmit={handleQuickAddRoute}>
            <input
              type="text"
              aria-label="快速新增例外规则"
              className="v-input v-ctl--sm"
              placeholder="claude.ai 或 Weixin.exe"
              value={quickInput}
              disabled={!connected}
              onChange={(e) => setQuickInput(e.target.value)}
            />
            <Select
              size="sm"
              ariaLabel="新增例外目标"
              options={targetOptions}
              value={quickTarget}
              disabled={!connected}
              onChange={setQuickTarget}
            />
            <button
              type="submit"
              className="v-btn v-btn--primary v-ctl--sm"
              disabled={!connected || !quickInput.trim()}
            >
              <span className="v-text-cap">添加</span>
            </button>
          </form>
        </div>
      </div>

      {/* Right Column: Current Group Node Pool */}
      <div className="v-card v-proxy-right">
        <div className="v-pool-header">
          <div className="v-group-strip" role="tablist" aria-label="出口策略组">
            {groups.length === 0 ? (
              <button type="button" className="v-group-chip is-active">
                <span className="v-text-cap">主出口</span>
              </button>
            ) : (
              groups.map((grp) => {
                const active = grp.id === activeGroup?.id;
                return (
                  <button
                    key={grp.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    className={`v-group-chip ${active ? 'is-active' : ''}`}
                    onClick={() => setActiveGroupId(grp.id)}
                  >
                    <span className="v-text-cap">{grp.name || grp.id}</span>
                  </button>
                );
              })
            )}
          </div>

          <button type="button" className="v-btn v-btn--subtle v-ctl--sm" onClick={onOpenYaml}>
            <span className="v-text-cap">vane.yaml</span>
          </button>
        </div>

        {/* Single-Row 28px Toolbar: Search + (>=2 Sources Filter Capsules) + Latency Probe */}
        <div className="v-pool-toolbar">
          <div className="v-search-wrap">
            <svg className="v-search-wrap__icon v-svg" width="14" height="14" viewBox="0 0 16 16" fill="none">
              <circle cx="7.2" cy="7.2" r="4.8" stroke="currentColor" strokeWidth="1.5" />
              <path d="M10.8 10.8L13.8 13.8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
            </svg>
            <input
              type="search"
              aria-label="搜索节点名称、地区或来源"
              className="v-input v-ctl--sm"
              placeholder="搜索节点 / 地区 / 协议…"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>

          {activeSources.length >= 2 && (
            <div className="v-source-pills" role="group" aria-label="按节点源筛选">
              <button
                type="button"
                className={`v-filter-pill ${effectiveSourceFilter === 'all' ? 'is-active' : ''}`}
                onClick={() => setSourceFilter('all')}
              >
                <span className="v-text-cap">全部</span>
              </button>
              {activeSources.map((src) => (
                <button
                  key={src.id}
                  type="button"
                  className={`v-filter-pill ${effectiveSourceFilter === src.id ? 'is-active' : ''}`}
                  onClick={() => setSourceFilter(src.id)}
                >
                  <span className="v-text-cap">{src.badge}</span>
                </button>
              ))}
            </div>
          )}

          <button
            type="button"
            className="v-btn v-ctl--sm"
            disabled={!connected || probingLatency || nodes.length === 0}
            onClick={() => void handleProbeLatency()}
          >
            <span className="v-text-cap">{probingLatency ? '测速中…' : '测延迟'}</span>
          </button>
        </div>

        {/* 2-Column Equal-Height Node Cards */}
        <div className="v-node-scroll">
          {visibleNodes.length === 0 ? (
            <div className="v-empty">
              {nodes.length === 0
                ? '当前节点池为空，请前往「配置」页添加订阅源或在 vane.yaml 中添加自建节点'
                : '没有匹配当前筛选条件的节点'}
            </div>
          ) : (
            <div className="v-node-grid">
              {visibleNodes.map((node) => {
                const isSelected =
                  selectedTargetInActiveGroup === node.tag ||
                  selectedTargetInActiveGroup === node.id ||
                  (activeGroup?.type === 'urltest' && activeGroup.selected === node.tag);
                const isProbingThis = probingExitTag === node.tag;

                return (
                  <div
                    key={node.tag}
                    role="button"
                    tabIndex={0}
                    aria-pressed={isSelected}
                    className={`v-node-card ${isSelected ? 'is-selected' : ''}`}
                    onClick={() => void handleSelectTarget(selectableGroupId, node.tag)}
                    onDoubleClick={() => void handleProbeExit(node)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        void handleSelectTarget(selectableGroupId, node.tag);
                      }
                    }}
                  >
                    <RegionFlag region={node.region} />

                    <div className="v-node-card__body">
                      <div className="v-node-card__title-row">
                        <span className="v-node-card__name v-ellipsis" title={node.name}>
                          {node.name}
                        </span>
                        {node.sourceBadge && <span className="v-badge">{node.sourceBadge}</span>}
                      </div>
                      <div className="v-node-card__sub">
                        <span className="mono">{node.protocol}</span>
                        {isProbingThis ? (
                          <span>探测出口中…</span>
                        ) : node.exit ? (
                          <span className="mono v-ellipsis" title={`出口 IP: ${node.exit.ip}`}>
                            {node.exit.ip} · {node.exit.country}
                            {node.exit.colo ? `/${node.exit.colo}` : ''}
                          </span>
                        ) : null}
                      </div>
                    </div>

                    <div className="v-node-card__right">
                      <span className={`v-latency tnum v-latency--${latencyTone(node.latencyMs)}`}>
                        {formatLatency(node.latencyMs)}
                      </span>
                      <MoreMenu
                        size="sm"
                        title={`节点操作 ${node.name}`}
                        items={[
                          {
                            key: 'probe-exit',
                            label: '探测出口 IP / 机房',
                            disabled: !connected || isProbingThis,
                            onClick: () => void handleProbeExit(node),
                          },
                          {
                            key: 'pin-main',
                            label: '设为主出口节点',
                            disabled: !connected,
                            onClick: () => void handleSelectTarget('proxy', node.tag),
                          },
                        ]}
                      />
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
