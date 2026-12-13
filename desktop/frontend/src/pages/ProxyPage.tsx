import React, { useEffect, useMemo, useState } from 'react';
import { backend } from '../bridge';
import {
  ChevronRight,
  HeroTrafficSubtitleLeaf,
  RegionFlag,
  SectionHeader,
  Segmented,
  Select,
  SlideSheet,
  TrafficSparklineCard,
  VaneSwitch,
  type SelectOption,
} from '../components/Primitives';
import type {
  GroupView,
  NodeStatusView,
  RouteInspectView,
  RouteView,
  RoutingMode,
  SnapshotView,
  TakeoverMethod,
} from '../types';
import {
  computeActiveSources,
  effectiveNodeRegion,
  formatLatency,
  formatStrategyGroupSubtitle,
  humanizeOutboundName,
  humanizeRuleToken,
  inferMatchTokens,
  isPinnedSingleNodeGroup,
  resolveMatchedNodeTags,
  stripLeadingFlagEmoji,
  summarizeRouteMatch,
} from '../utils/format';

/**
 * Builds canonical route target options: "proxy" (主出口) is primary/default;
 * "auto" is intentionally excluded from route targets (matching mobile parity).
 */
export function buildRouteTargetOptions(
  snap: SnapshotView | undefined,
  currentTarget?: string,
): SelectOption[] {
  const opts: SelectOption[] = [{ value: 'proxy', label: '主出口' }];
  const seen = new Set<string>(['proxy', 'auto']);

  if (currentTarget === 'auto') {
    opts.push({ value: 'auto', label: '自动选择' });
  }

  for (const g of snap?.groups ?? []) {
    if (!seen.has(g.id)) {
      seen.add(g.id);
      opts.push({ value: g.id, label: stripLeadingFlagEmoji(g.name || g.id) });
    }
  }
  for (const g of snap?.config?.outbounds ?? []) {
    if (!seen.has(g.id)) {
      seen.add(g.id);
      opts.push({ value: g.id, label: stripLeadingFlagEmoji(g.name || g.id) });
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
      const cleanName = stripLeadingFlagEmoji(n.name);
      opts.push({
        value: n.tag,
        label: n.sourceBadge ? `${cleanName} · ${n.sourceBadge}` : cleanName,
      });
    }
  }
  return opts;
}

interface ResolvedGroupNode {
  /** Selected option label shown directly on Hero OutboundSummaryRow (1:1 Android UiHumanizers.resolveActiveOutboundSummary, e.g. "自动选择", "香港低延迟", or single node name). */
  optionLabel: string;
  /** Resolved concrete landing leaf node name (e.g. "香港 IEPL 01" or "GCP-Reality"). */
  displayLabel: string;
  trailingText: string;
  node?: NodeStatusView;
  rawSelected: string;
}

function resolveWinningLeafNode(
  snap: SnapshotView | undefined,
  startTargetId: string,
): NodeStatusView | undefined {
  if (!snap || !startTargetId) return undefined;
  let cursor = startTargetId;
  const visited = new Set<string>();
  for (let depth = 0; depth < 8; depth++) {
    if (!cursor || visited.has(cursor)) break;
    visited.add(cursor);
    const leaf = snap.nodes.find(
      (n) =>
        n.tag.toLowerCase() === cursor.toLowerCase() ||
        n.id.toLowerCase() === cursor.toLowerCase(),
    );
    if (leaf) return leaf;
    const grp = snap.groups.find((g) => g.id.toLowerCase() === cursor.toLowerCase());
    if (!grp) break;
    cursor = grp.node || grp.selected || grp.members?.[0] || '';
  }
  return undefined;
}

function resolveEffectiveGroupSelection(
  snap: SnapshotView | undefined,
  groupId: string,
): ResolvedGroupNode {
  if (!snap) {
    return {
      optionLabel: '未连接',
      displayLabel: '未连接',
      trailingText: '未连接',
      rawSelected: 'auto',
    };
  }
  if (snap.nodes.length === 0 && snap.groups.length === 0) {
    return {
      optionLabel: '直连',
      displayLabel: '直连',
      trailingText: '直连',
      rawSelected: 'direct',
    };
  }
  const group = snap.groups.find((g) => g.id === groupId);
  const rawSel =
    group?.selected ||
    snap.local.selected?.[groupId] ||
    (groupId === 'proxy' ? snap.local.mainOutbound || 'auto' : group?.members?.[0] || '');

  const optionLabel = humanizeOutboundName(snap, rawSel);
  const winningLeaf =
    resolveWinningLeafNode(snap, rawSel) ??
    (group?.members?.[0] ? resolveWinningLeafNode(snap, group.members[0]) : undefined);

  if (winningLeaf) {
    const cleanLeaf = stripLeadingFlagEmoji(winningLeaf.name);
    const lat =
      winningLeaf.latencyMs && winningLeaf.latencyMs > 0
        ? ` · ${formatLatency(winningLeaf.latencyMs)}`
        : '';
    return {
      optionLabel,
      displayLabel: cleanLeaf,
      trailingText: `${optionLabel}${lat}`,
      node: winningLeaf,
      rawSelected: rawSel,
    };
  }

  return {
    optionLabel,
    displayLabel: optionLabel,
    trailingText: optionLabel,
    rawSelected: rawSel,
  };
}

function latencyTextColor(ms?: number): string {
  if (!ms || ms <= 0) return 'var(--text-muted)';
  if (ms === -1) return 'var(--danger)';
  if (ms < 180) return 'var(--lat-good)';
  if (ms < 380) return 'var(--warning)';
  return 'var(--danger)';
}

const SearchMagnifierIcon: React.FC = () => (
  <svg width="15" height="15" viewBox="0 0 16 16" fill="none" className="v-svg" aria-hidden="true">
    <circle cx="7.2" cy="7.2" r="4.6" stroke="currentColor" strokeWidth="1.5" />
    <path d="M10.7 10.7L13.6 13.6" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
  </svg>
);

const CheckIcon: React.FC<{ size?: number; color?: string }> = ({
  size = 15,
  color = 'var(--accent)',
}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 16 16"
    fill="none"
    className="v-svg"
    style={{ color }}
    aria-hidden="true"
  >
    <path
      d="M3.4 8.3L6.5 11.4L12.6 4.8"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  </svg>
);

const ROUTE_PRESETS: Array<{ token: string; label: string; defaultTarget: string }> = [
  { token: 'ruleset:ai', label: 'AI 服务', defaultTarget: 'proxy' },
  { token: 'ruleset:ads', label: '广告拦截', defaultTarget: 'block' },
  { token: 'ruleset:github', label: 'GitHub', defaultTarget: 'proxy' },
  { token: 'ruleset:telegram', label: 'Telegram', defaultTarget: 'proxy' },
  { token: 'ruleset:google', label: 'Google', defaultTarget: 'proxy' },
  { token: 'ruleset:youtube', label: 'YouTube', defaultTarget: 'proxy' },
  { token: 'ruleset:apple', label: 'Apple', defaultTarget: 'direct' },
  { token: 'ruleset:steam', label: 'Steam', defaultTarget: 'direct' },
];

type GroupEditorScope = 'include' | 'exclude' | 'pin';
type GroupEditorStrategy = 'auto' | 'select';

type PickerState =
  | { open: false }
  | { open: true; kind: 'group'; groupId: string }
  | { open: true; kind: 'route'; routeIndex: number };

export const ProxyPage: React.FC<{
  snapshot?: SnapshotView;
  connected: boolean;
  onSnapshot: (next: SnapshotView) => void;
  onToggleTakeover?: (next: boolean) => void;
  onChangeMethod?: (next: TakeoverMethod) => void;
  onChangeMode?: (next: RoutingMode) => void;
  onOpenYaml: () => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({
  snapshot,
  connected,
  onSnapshot,
  onToggleTakeover,
  onChangeMethod,
  onChangeMode,
  onToast,
}) => {
  // Unified Outbound & Node Picker SlideSheet state
  const [picker, setPicker] = useState<PickerState>({ open: false });
  const [pickerSearch, setPickerSearch] = useState<string>('');
  const [pickerSource, setPickerSource] = useState<string>('all');
  const [probingLatency, setProbingLatency] = useState<boolean>(false);
  const [probingExitTag, setProbingExitTag] = useState<string | null>(null);

  // Add Route SlideSheet state
  const [addRouteOpen, setAddRouteOpen] = useState<boolean>(false);
  const [quickInput, setQuickInput] = useState<string>('');
  const [quickTarget, setQuickTarget] = useState<string>('proxy');
  const [domainMatchMode, setDomainMatchMode] = useState<'suffix' | 'domain'>('suffix');

  // Pure-Checklist Strategy Group Editor SlideSheet state
  const [groupEditor, setGroupEditor] = useState<{
    open: boolean;
    editingGroup: GroupView | null;
    name: string;
    scope: GroupEditorScope;
    strategy: GroupEditorStrategy;
    selectedTags: Set<string>;
    search: string;
    source: string;
    saving: boolean;
  }>({
    open: false,
    editingGroup: null,
    name: '',
    scope: 'include',
    strategy: 'auto',
    selectedTags: new Set(),
    search: '',
    source: 'all',
    saving: false,
  });

  // White-Box Rule Inspector SlideSheet state
  const [inspectingRouteIdx, setInspectingRouteIdx] = useState<number | null>(null);
  const [inspectQuery, setInspectQuery] = useState<string>('');
  const [inspectSourceFilter, setInspectSourceFilter] = useState<string>('all');
  const [inspectView, setInspectView] = useState<RouteInspectView | null>(null);
  const [inspectLoading, setInspectLoading] = useState<boolean>(false);
  const [manualOverrideMode, setManualOverrideMode] = useState<'add' | 'exclude'>('add');
  const [manualOverrideInput, setManualOverrideInput] = useState<string>('');

  const groups = snapshot?.groups ?? [];
  const nodes = snapshot?.nodes ?? [];
  const routes = snapshot?.routes ?? [];
  const providers = snapshot?.providers ?? [];

  const takeoverEnabled = snapshot?.local.takeoverEnabled ?? false;
  const takeoverMethod: TakeoverMethod = snapshot?.local.takeoverMethod ?? 'system-proxy';
  const routingMode: RoutingMode = snapshot?.local.mode ?? 'rule';
  const mixedPort = snapshot?.local.mixedPort ?? 17890;

  const mainResolved = useMemo(
    () => resolveEffectiveGroupSelection(snapshot, 'proxy'),
    [snapshot],
  );

  // Custom strategy groups surfaced on Hero Connection Block (manual selectors first, max 2 rows for 620px viewport)
  const heroCustomGroups = useMemo(() => {
    const custom = groups.filter(
      (g) => !g.builtin && g.id !== 'proxy' && g.id !== 'auto' && !isPinnedSingleNodeGroup(g),
    );
    const selectors = custom.filter((g) => g.type === 'selector' || g.type === 'select');
    if (selectors.length > 0) {
      return selectors.slice(0, 2);
    }
    return custom.slice(0, 1);
  }, [groups]);

  const allCustomGroups = useMemo(
    () => groups.filter((g) => !g.builtin && g.id !== 'proxy' && g.id !== 'auto'),
    [groups],
  );

  const activeSources = useMemo(
    () => computeActiveSources(providers, snapshot?.config, nodes),
    [providers, snapshot?.config, nodes],
  );

  const effectivePickerSource = useMemo(() => {
    if (pickerSource === 'all') return 'all';
    return activeSources.some((s) => s.id === pickerSource) ? pickerSource : 'all';
  }, [pickerSource, activeSources]);

  const pickerGroup: GroupView | undefined = useMemo(() => {
    if (!picker.open || picker.kind !== 'group') return undefined;
    return (
      groups.find((g) => g.id === picker.groupId) ??
      groups.find((g) => g.id === 'proxy') ??
      groups[0]
    );
  }, [picker, groups]);

  const pickerRoute: RouteView | undefined = useMemo(() => {
    if (!picker.open || picker.kind !== 'route') return undefined;
    return routes[picker.routeIndex];
  }, [picker, routes]);

  const visiblePickerNodes = useMemo(() => {
    let pool = nodes;
    if (
      picker.open &&
      picker.kind === 'group' &&
      pickerGroup &&
      pickerGroup.id !== 'proxy' &&
      pickerGroup.members &&
      pickerGroup.members.length > 0
    ) {
      const memberSet = new Set(pickerGroup.members);
      const memberNodes = nodes.filter((n) => memberSet.has(n.tag) || memberSet.has(n.id));
      if (memberNodes.length > 0) {
        pool = memberNodes;
      }
    }
    if (effectivePickerSource !== 'all') {
      pool = pool.filter((n) => n.sourceId === effectivePickerSource);
    }
    const q = pickerSearch.trim().toLowerCase();
    if (q) {
      pool = pool.filter((n) => {
        const effReg = effectiveNodeRegion(n).toLowerCase();
        return (
          n.name.toLowerCase().includes(q) ||
          effReg.includes(q) ||
          n.protocol.toLowerCase().includes(q) ||
          n.sourceBadge.toLowerCase().includes(q)
        );
      });
    }
    return pool;
  }, [nodes, picker, pickerGroup, effectivePickerSource, pickerSearch]);

  // Active route being inspected in the White-Box Rule Inspector
  const inspectingRoute: RouteView | undefined =
    inspectingRouteIdx !== null ? routes[inspectingRouteIdx] : undefined;

  useEffect(() => {
    if (inspectingRouteIdx === null || !inspectingRoute || !connected) {
      setInspectView(null);
      return;
    }
    let cancelled = false;
    const q = inspectQuery.trim();
    const delayMs = q && inspectView ? 120 : 0;
    const timer = window.setTimeout(() => {
      setInspectLoading(true);
      void backend
        .inspectRoute(inspectingRoute.index, q, 120)
        .then((res) => {
          if (!cancelled) setInspectView(res);
        })
        .catch(() => {})
        .finally(() => {
          if (!cancelled) setInspectLoading(false);
        });
    }, delayMs);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [
    inspectingRouteIdx,
    inspectingRoute?.match.join(','),
    (inspectingRoute?.exclude ?? []).join(','),
    inspectQuery,
    connected,
  ]);

  const filteredBuiltinItems = useMemo(() => {
    const items = inspectView?.builtinItems ?? [];
    if (inspectSourceFilter === 'all') return items;
    return items.filter((it) => it.source === inspectSourceFilter);
  }, [inspectView?.builtinItems, inspectSourceFilter]);

  // --- Openers ---

  const openPickerForGroup = (groupId: string) => {
    setPickerSearch('');
    setPickerSource('all');
    setPicker({ open: true, kind: 'group', groupId });
  };

  const openPickerForRoute = (route: RouteView) => {
    setPickerSearch('');
    setPickerSource('all');
    setPicker({ open: true, kind: 'route', routeIndex: route.index });
  };

  const openAddRouteSheet = () => {
    setQuickInput('');
    setQuickTarget('proxy');
    setAddRouteOpen(true);
  };

  // --- Backend Actions ---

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

  const handleRouteTargetChange = async (route: RouteView, nextTarget: string) => {
    if (!snapshot || !connected) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    if (optimistic.routes[route.index]) {
      optimistic.routes[route.index].configuredTarget = nextTarget;
      optimistic.routes[route.index].effectiveTarget = nextTarget;
      optimistic.routes[route.index].degraded = false;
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

  const handleRemoveRoute = async (route: RouteView) => {
    if (!snapshot || !connected) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    optimistic.routes = optimistic.routes
      .filter((_, idx) => idx !== route.index)
      .map((r, idx) => ({ ...r, index: idx }));
    if (inspectingRouteIdx === route.index) {
      setInspectingRouteIdx(null);
    }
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

  const handleQuickAddRoute = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    if (!snapshot || !connected) return;
    let tokens: string[];
    try {
      tokens = inferMatchTokens(quickInput, { bareDomainMode: domainMatchMode });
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
    setAddRouteOpen(false);
    onSnapshot(optimistic);

    try {
      const updated = await backend.upsertRoute(tokens, quickTarget);
      onSnapshot(updated);
      const targetName = humanizeOutboundName(updated, quickTarget);
      onToast(`已写入 vane.yaml：${tokens.join(', ')} → ${targetName}`);
    } catch (err) {
      onSnapshot(prev);
      setQuickInput(savedInput);
      onToast(`新增例外失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleProbeLatency = async (targetGroupId?: string) => {
    if (!connected || probingLatency) return;
    setProbingLatency(true);
    try {
      const target = targetGroupId && targetGroupId !== 'proxy' ? targetGroupId : '';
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
        if (found) {
          found.exit = info;
          if ((!found.region || found.region === 'OTHER') && info.country) {
            found.region = info.country.toUpperCase();
          }
        }
        onSnapshot(next);
      }
      onToast(
        `${stripLeadingFlagEmoji(node.name)} 出口：${info.ip} (${info.country}${info.colo ? ` · ${info.colo}` : ''})`,
      );
    } catch (err) {
      onToast(`探测出口失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setProbingExitTag(null);
    }
  };

  // --- Pure-Checklist Strategy Group Editor handlers ---

  const openCreateGroupSheet = () => {
    setGroupEditor({
      open: true,
      editingGroup: null,
      name: '',
      scope: 'include',
      strategy: 'auto',
      selectedTags: new Set(),
      search: '',
      source: 'all',
      saving: false,
    });
  };

  const openEditGroupSheet = (grp: GroupView) => {
    const pinned = isPinnedSingleNodeGroup(grp);
    const scope: GroupEditorScope = pinned
      ? 'pin'
      : (grp.mode ?? '').toLowerCase() === 'exclude'
        ? 'exclude'
        : 'include';
    const strategy: GroupEditorStrategy =
      grp.type === 'selector' || grp.type === 'select' ? 'select' : 'auto';
    const refs =
      grp.configuredNodes && grp.configuredNodes.length > 0
        ? grp.configuredNodes
        : (grp.members ?? []);
    const matched = resolveMatchedNodeTags(nodes, refs);
    const initialTags =
      pinned && matched.size > 1 ? new Set([Array.from(matched)[0]]) : matched;

    setGroupEditor({
      open: true,
      editingGroup: grp,
      name: stripLeadingFlagEmoji(grp.name || grp.id),
      scope,
      strategy,
      selectedTags: initialTags,
      search: '',
      source: 'all',
      saving: false,
    });
  };

  const editorFilteredNodes = useMemo(() => {
    let pool = nodes;
    if (groupEditor.source !== 'all') {
      pool = pool.filter((n) => n.sourceId === groupEditor.source);
    }
    const q = groupEditor.search.trim().toLowerCase();
    if (q) {
      pool = pool.filter(
        (n) =>
          n.name.toLowerCase().includes(q) ||
          effectiveNodeRegion(n).toLowerCase().includes(q) ||
          n.sourceBadge.toLowerCase().includes(q),
      );
    }
    return pool;
  }, [nodes, groupEditor.source, groupEditor.search]);

  const editorExcludesAll =
    groupEditor.scope === 'exclude' &&
    nodes.length > 0 &&
    nodes.every((n) => groupEditor.selectedTags.has(n.tag));

  const canSaveGroup =
    groupEditor.name.trim().length > 0 &&
    groupEditor.selectedTags.size > 0 &&
    !editorExcludesAll &&
    !groupEditor.saving;

  const handleSaveGroupEditor = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    if (!connected || !canSaveGroup) return;
    const orderedTags = nodes
      .filter((n) => groupEditor.selectedTags.has(n.tag))
      .map((n) => n.tag);
    const isPin = groupEditor.scope === 'pin';
    const finalType = isPin ? 'select' : groupEditor.strategy;
    const finalMode = isPin ? 'include' : groupEditor.scope;
    const finalNodes = isPin ? orderedTags.slice(0, 1) : orderedTags;

    setGroupEditor((prev) => ({ ...prev, saving: true }));
    try {
      const prevGroupIds = new Set(groups.map((g) => g.id));
      const updated = await backend.upsertOutboundGroup({
        id: groupEditor.editingGroup?.id ?? '',
        name: groupEditor.name.trim(),
        type: finalType,
        mode: finalMode,
        nodes: finalNodes,
      });
      onSnapshot(updated);
      const created = updated.groups.find((g) => !prevGroupIds.has(g.id));
      if (created && picker.open && picker.kind === 'group') {
        setPicker({ open: true, kind: 'group', groupId: created.id });
      }
      setGroupEditor((prev) => ({ ...prev, open: false, saving: false }));
      onToast(groupEditor.editingGroup ? '已更新策略组并保留注释' : '已新建策略组并保留注释');
    } catch (err) {
      setGroupEditor((prev) => ({ ...prev, saving: false }));
      onToast(`保存策略组失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleDeleteGroup = async (grp: GroupView) => {
    if (!connected || grp.builtin) return;
    setGroupEditor((prev) => ({ ...prev, saving: true }));
    try {
      const updated = await backend.removeOutboundGroup(grp.id);
      onSnapshot(updated);
      if (picker.open && picker.kind === 'group' && picker.groupId === grp.id) {
        setPicker({ open: true, kind: 'group', groupId: 'proxy' });
      }
      setGroupEditor((prev) => ({ ...prev, open: false, saving: false }));
      onToast(`已删除策略组「${stripLeadingFlagEmoji(grp.name)}」`);
    } catch (err) {
      setGroupEditor((prev) => ({ ...prev, saving: false }));
      onToast(`删除策略组失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  // --- White-Box Rule Inspector handlers ---

  const openRuleInspector = (route: RouteView) => {
    setInspectingRouteIdx(route.index);
    setInspectQuery('');
    setInspectSourceFilter('all');
    setManualOverrideInput('');
  };

  const applyRouteRulesMutation = async (
    route: RouteView,
    nextMatch: string[],
    nextExclude: string[],
    toastMsg: string,
  ) => {
    if (!connected || !snapshot || nextMatch.length === 0) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    if (optimistic.routes[route.index]) {
      optimistic.routes[route.index].match = nextMatch;
      optimistic.routes[route.index].exclude = nextExclude.length > 0 ? nextExclude : undefined;
    }
    onSnapshot(optimistic);
    try {
      const updated = await backend.updateRouteRules(route.index, nextMatch, nextExclude);
      onSnapshot(updated);
      onToast(toastMsg);
    } catch (err) {
      onSnapshot(prev);
      onToast(`更新规则失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleAddSupplement = (route: RouteView, rawToken: string) => {
    const tok = rawToken.trim();
    if (!tok) return;
    const exists = route.match.some((m) => m.toLowerCase() === tok.toLowerCase());
    const nextMatch = exists ? route.match : [...route.match, tok];
    const nextExclude = (route.exclude ?? []).filter(
      (ex) => ex.toLowerCase() !== tok.toLowerCase(),
    );
    void applyRouteRulesMutation(
      route,
      nextMatch,
      nextExclude,
      `已补充规则：${humanizeRuleToken(tok).display}`,
    );
  };

  const handleRemoveSupplement = (route: RouteView, rawToken: string) => {
    if (route.match.length <= 1) {
      onToast('至少需保留 1 条匹配条件，如需删除整条规则请点击底部删除按钮', true);
      return;
    }
    const nextMatch = route.match.filter((m) => m.toLowerCase() !== rawToken.toLowerCase());
    if (nextMatch.length === 0) return;
    void applyRouteRulesMutation(
      route,
      nextMatch,
      route.exclude ?? [],
      `已移除条件：${humanizeRuleToken(rawToken).display}`,
    );
  };

  const handleExemptToken = (route: RouteView, rawToken: string) => {
    const tok = rawToken.split(' (')[0].trim();
    if (!tok) return;
    const isUserAdded = route.match.some(
      (m) => !m.toLowerCase().startsWith('ruleset:') && m.toLowerCase() === tok.toLowerCase(),
    );
    if (isUserAdded && route.match.length > 1) {
      handleRemoveSupplement(route, tok);
      return;
    }
    const curEx = route.exclude ?? [];
    if (curEx.some((ex) => ex.toLowerCase() === tok.toLowerCase())) return;
    void applyRouteRulesMutation(
      route,
      route.match,
      [...curEx, tok],
      `已加入豁免：${humanizeRuleToken(tok).display}`,
    );
  };

  const handleRestoreExempt = (route: RouteView, rawToken: string) => {
    const clean = rawToken.split(' (')[0].trim().toLowerCase();
    const curEx = route.exclude ?? [];
    const nextExclude = curEx.filter((ex) => ex.toLowerCase() !== clean);
    if (nextExclude.length === curEx.length) return;
    void applyRouteRulesMutation(
      route,
      route.match,
      nextExclude,
      `已恢复命中：${humanizeRuleToken(clean).display}`,
    );
  };

  const handleManualOverrideSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!inspectingRoute || !manualOverrideInput.trim()) return;
    let tokens: string[];
    try {
      tokens = inferMatchTokens(manualOverrideInput, { bareDomainMode: 'suffix' });
    } catch (err) {
      onToast(err instanceof Error ? err.message : String(err), true);
      return;
    }
    if (manualOverrideMode === 'add') {
      const seen = new Set(inspectingRoute.match.map((m) => m.toLowerCase()));
      const nextMatch = [...inspectingRoute.match];
      for (const t of tokens) {
        if (!seen.has(t.toLowerCase())) {
          seen.add(t.toLowerCase());
          nextMatch.push(t);
        }
      }
      const addSet = new Set(tokens.map((t) => t.toLowerCase()));
      const nextEx = (inspectingRoute.exclude ?? []).filter(
        (ex) => !addSet.has(ex.toLowerCase()),
      );
      setManualOverrideInput('');
      void applyRouteRulesMutation(inspectingRoute, nextMatch, nextEx, '已补充进此分流规则');
    } else {
      const curEx = inspectingRoute.exclude ?? [];
      const seen = new Set(curEx.map((ex) => ex.toLowerCase()));
      const nextEx = [...curEx];
      for (const t of tokens) {
        if (!seen.has(t.toLowerCase())) {
          seen.add(t.toLowerCase());
          nextEx.push(t);
        }
      }
      setManualOverrideInput('');
      void applyRouteRulesMutation(
        inspectingRoute,
        inspectingRoute.match,
        nextEx,
        '已加入此分流豁免',
      );
    }
  };

  // --- Derived Hero Copy & Picker Metadata ---

  const heroTitle = !connected ? '核心未连接' : takeoverEnabled ? '已连接' : '未连接';
  const mainSummaryLabel = mainResolved.optionLabel;
  const autoWinningNode = useMemo(() => resolveWinningLeafNode(snapshot, 'auto'), [snapshot]);

  const inspectingSummary = useMemo(
    () =>
      inspectingRoute
        ? summarizeRouteMatch(inspectingRoute.match, inspectingRoute.exclude)
        : null,
    [inspectingRoute],
  );

  const inspectingDirectTokens = useMemo(
    () =>
      (inspectingRoute?.match ?? []).filter((m) => !m.toLowerCase().startsWith('ruleset:')),
    [inspectingRoute?.match],
  );

  const pickerTitle = useMemo(() => {
    if (!picker.open) return '选择出口';
    if (picker.kind === 'route') {
      if (!pickerRoute) return '分流目标出口';
      const s = summarizeRouteMatch(pickerRoute.match, pickerRoute.exclude);
      return `指派出口 · ${s.primary}`;
    }
    if (!pickerGroup || pickerGroup.id === 'proxy') return '主出口与策略组';
    return stripLeadingFlagEmoji(pickerGroup.name || pickerGroup.id);
  }, [picker, pickerRoute, pickerGroup]);

  const pickerSubtitle = useMemo(() => {
    if (!picker.open) return undefined;
    if (picker.kind === 'route' && pickerRoute) {
      return `当前走 ${humanizeOutboundName(snapshot, pickerRoute.configuredTarget)}`;
    }
    if (picker.kind === 'group' && pickerGroup && pickerGroup.id !== 'proxy') {
      return formatStrategyGroupSubtitle(pickerGroup, snapshot);
    }
    return `${nodes.length} 个节点 · ${allCustomGroups.length} 个策略组`;
  }, [picker, pickerRoute, pickerGroup, snapshot, nodes.length, allCustomGroups.length]);

  const pickerGroupSelectedTarget =
    pickerGroup?.selected ||
    (pickerGroup ? snapshot?.local.selected?.[pickerGroup.id] : undefined) ||
    (pickerGroup?.id === 'proxy' ? 'auto' : '');

  const pickerActiveProbeNode: NodeStatusView | undefined = useMemo(() => {
    if (!picker.open) return undefined;
    if (picker.kind === 'route' && pickerRoute) {
      const direct = nodes.find((n) => n.tag === pickerRoute.configuredTarget);
      if (direct) return direct;
      return resolveEffectiveGroupSelection(snapshot, pickerRoute.configuredTarget).node;
    }
    const gid = pickerGroup?.id || 'proxy';
    return resolveEffectiveGroupSelection(snapshot, gid).node ?? visiblePickerNodes[0];
  }, [picker, pickerRoute, pickerGroup, nodes, snapshot, visiblePickerNodes]);

  const pickerCanSelectInGroup =
    !pickerGroup ||
    pickerGroup.id === 'proxy' ||
    pickerGroup.type === 'selector' ||
    pickerGroup.type === 'select';

  const singleNodeSelectOptions: SelectOption[] = useMemo(() => {
    const opts: SelectOption[] = [{ value: '', label: '或直接固定到单个节点…' }];
    for (const n of nodes) {
      const clean = stripLeadingFlagEmoji(n.name);
      opts.push({
        value: n.tag,
        label: n.sourceBadge ? `${clean} · ${n.sourceBadge}` : clean,
      });
    }
    return opts;
  }, [nodes]);

  const quickTargetIsSingleNode = useMemo(
    () => nodes.some((n) => n.tag === quickTarget),
    [nodes, quickTarget],
  );

  const existingRulesetTokens = useMemo(
    () => new Set(routes.flatMap((r) => r.match.map((m) => m.trim().toLowerCase()))),
    [routes],
  );

  return (
    <div className="v-page-col">
      {/* Card 1: HeroConnectionCard (1:1 ProxyScreen.kt:447-600) */}
      <div className="v-surface v-hero-card">
        <div className="v-hero-head">
          <div style={{ minWidth: 0, flex: 1 }}>
            <h1
              className={`v-hero-title v-ellipsis ${
                connected && takeoverEnabled ? 'is-connected' : ''
              }`}
            >
              {heroTitle}
            </h1>
            <HeroTrafficSubtitleLeaf
              takeoverEnabled={takeoverEnabled}
              connected={connected}
              takeoverMethod={takeoverMethod}
              mixedPort={mixedPort}
              initialUp={snapshot?.traffic.upBps ?? 0}
              initialDown={snapshot?.traffic.downBps ?? 0}
            />
          </div>
          <VaneSwitch
            size="hero"
            checked={connected && takeoverEnabled}
            disabled={!connected}
            ariaLabel="代理总开关"
            onChange={(next) => onToggleTakeover?.(next)}
          />
        </div>

        <div className="v-hairline v-hairline--inset20" aria-hidden="true" />
        <button
          type="button"
          className="v-outbound-row"
          onClick={() => openPickerForGroup('proxy')}
        >
          <span className="v-outbound-row__title">主出口</span>
          <span className="v-outbound-row__right">
            <RegionFlag
              region={effectiveNodeRegion(mainResolved.node)}
              fallbackName={mainResolved.displayLabel}
            />
            <span className="v-outbound-row__target v-ellipsis">{mainSummaryLabel}</span>
            {mainResolved.node?.latencyMs && mainResolved.node.latencyMs > 0 ? (
              <span
                className="v-outbound-row__lat tnum"
                style={{ color: latencyTextColor(mainResolved.node.latencyMs) }}
              >
                {`· ${formatLatency(mainResolved.node.latencyMs)}`}
              </span>
            ) : null}
            <span className="v-outbound-row__chev">
              <ChevronRight size={16} />
            </span>
          </span>
        </button>

        {heroCustomGroups.map((grp) => {
          const resolved = resolveEffectiveGroupSelection(snapshot, grp.id);
          return (
            <React.Fragment key={grp.id}>
              <div className="v-hairline v-hairline--inset20" aria-hidden="true" />
              <button
                type="button"
                className="v-outbound-row"
                onClick={() => openPickerForGroup(grp.id)}
              >
                <span className="v-outbound-row__title v-ellipsis">
                  {stripLeadingFlagEmoji(grp.name || grp.id)}
                </span>
                <span className="v-outbound-row__right">
                  <RegionFlag
                    region={effectiveNodeRegion(resolved.node)}
                    fallbackName={resolved.displayLabel || grp.name}
                  />
                  <span className="v-outbound-row__target v-ellipsis">
                    {resolved.optionLabel}
                  </span>
                  {resolved.node?.latencyMs && resolved.node.latencyMs > 0 ? (
                    <span
                      className="v-outbound-row__lat tnum"
                      style={{ color: latencyTextColor(resolved.node.latencyMs) }}
                    >
                      {`· ${formatLatency(resolved.node.latencyMs)}`}
                    </span>
                  ) : null}
                  <span className="v-outbound-row__chev">
                    <ChevronRight size={16} />
                  </span>
                </span>
              </button>
            </React.Fragment>
          );
        })}

        <div className="v-hairline v-hairline--inset20" aria-hidden="true" />
        <div className="v-outbound-row v-outbound-row--static">
          <span className="v-outbound-row__title">接入方式</span>
          <Segmented<TakeoverMethod>
            size="sm"
            inCard
            ariaLabel="接入方式"
            value={takeoverMethod}
            disabled={!connected}
            onChange={(m) => onChangeMethod?.(m)}
            options={[
              { value: 'system-proxy', label: '系统代理' },
              { value: 'tun', label: 'TUN' },
            ]}
          />
        </div>

        <div className="v-hero-mode-box">
          <Segmented<RoutingMode>
            size="md"
            inCard
            fullWidth
            ariaLabel="路由分流模式"
            value={routingMode}
            disabled={!connected}
            onChange={(m) => onChangeMode?.(m)}
            options={[
              { value: 'rule', label: '规则' },
              { value: 'global', label: '全局' },
              { value: 'direct', label: '直连' },
            ]}
          />
        </div>
      </div>

      {/* Card 2: Praised Smooth Edge-Bleeding 60s Throughput Sparkline Card */}
      <TrafficSparklineCard
        initialHistory={snapshot?.traffic.history}
        initialTodayUp={snapshot?.traffic.todayUp ?? 0}
        initialTodayDown={snapshot?.traffic.todayDown ?? 0}
        initialSessionUp={snapshot?.traffic.sessionUp ?? 0}
        initialSessionDown={snapshot?.traffic.sessionDown ?? 0}
        initialActiveConns={snapshot?.traffic.activeConns ?? 0}
      />

      {/* Card 3: RouteAssignmentsSection (1:1 ProxyScreen.kt:609-735 — NO leading icons) */}
      <section className="v-group-block" aria-label="分流指派">
        <SectionHeader
          title="分流指派"
          actionLabel="+ 添加"
          actionDisabled={!connected}
          onAction={openAddRouteSheet}
        />

        <div className="v-surface">
          {routes.length === 0 ? (
            <div className="v-empty">
              暂无自定义分流指派，轻触右上角「+ 添加」按域名、规则集或应用指派出口
            </div>
          ) : (
            routes.map((route, idx) => {
              const summary = summarizeRouteMatch(route.match, route.exclude);
              const displayTargetId =
                route.action.toLowerCase() === 'reject'
                  ? 'block'
                  : route.degraded
                    ? route.effectiveTarget || route.configuredTarget
                    : route.configuredTarget || route.effectiveTarget;
              const targetLabel = humanizeOutboundName(snapshot, displayTargetId);
              const targetLower = displayTargetId.toLowerCase();
              const targetColor =
                targetLower === 'block' || targetLower === 'reject'
                  ? 'var(--danger)'
                  : targetLower === 'direct'
                    ? 'var(--text-secondary)'
                    : 'var(--text-primary)';

              const titleText =
                summary.extraCount > 0
                  ? `${summary.primary} 等 ${route.match.length} 项`
                  : summary.primary;

              return (
                <React.Fragment key={`${route.index}-${route.match.join(',')}`}>
                  {idx > 0 && (
                    <div className="v-hairline v-hairline--inset16" aria-hidden="true" />
                  )}
                  <div className="v-split-row">
                    <button
                      type="button"
                      className="v-split-row__main"
                      title="展开白盒规则探测与豁免明细"
                      onClick={() => openRuleInspector(route)}
                    >
                      <span className="v-route-inline">
                        <span
                          className={`v-route-inline__title ${
                            summary.isAscii && summary.extraCount === 0 ? 'mono' : ''
                          }`}
                        >
                          {titleText}
                        </span>
                        {summary.kindLabel && (
                          <span className="v-route-inline__kind tnum">{summary.kindLabel}</span>
                        )}
                        {route.degraded && (
                          <span
                            className="v-route-inline__kind"
                            style={{ color: 'var(--warning)' }}
                          >
                            已降级
                          </span>
                        )}
                      </span>
                    </button>

                    <button
                      type="button"
                      className="v-split-row__target"
                      disabled={!connected}
                      title="切换此分流规则的目标出口"
                      onClick={() => openPickerForRoute(route)}
                    >
                      <span className="v-route-target-label" style={{ color: targetColor }}>
                        {targetLabel}
                      </span>
                      <ChevronRight size={15} />
                    </button>
                  </div>
                </React.Fragment>
              );
            })
          )}
        </div>
      </section>

      {/* SlideSheet 1: Unified Outbound & Node Picker (serves both Hero Outbounds and Route Targets) */}
      <SlideSheet
        open={picker.open}
        title={pickerTitle}
        subtitle={pickerSubtitle}
        width={460}
        closeVariant="done"
        onClose={() => setPicker({ open: false })}
        headerRight={
          <>
            <button
              type="button"
              className="v-text-btn v-text-btn--muted"
              disabled={!connected || probingLatency}
              onClick={() =>
                void handleProbeLatency(
                  picker.open && picker.kind === 'group' ? pickerGroup?.id : '',
                )
              }
            >
              {probingLatency ? '测速中…' : '测延迟'}
            </button>
            {pickerActiveProbeNode && (
              <button
                type="button"
                className="v-text-btn v-text-btn--muted"
                disabled={!connected || probingExitTag !== null}
                title={`探测当前出口（${stripLeadingFlagEmoji(pickerActiveProbeNode.name)}）的真实落地 IP 与国家`}
                onClick={() => void handleProbeExit(pickerActiveProbeNode)}
              >
                {probingExitTag ? '探测中…' : '查出口'}
              </button>
            )}
          </>
        }
      >
        {/* Navigation strip when inspecting a custom strategy group */}
        {picker.open && picker.kind === 'group' && pickerGroup && pickerGroup.id !== 'proxy' && (
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: '0 4px',
            }}
          >
            <button
              type="button"
              className="v-text-btn v-text-btn--muted"
              onClick={() => setPicker({ open: true, kind: 'group', groupId: 'proxy' })}
            >
              ← 返回主出口
            </button>
            {!pickerGroup.builtin && (
              <button
                type="button"
                className="v-text-btn"
                disabled={!connected}
                onClick={() => openEditGroupSheet(pickerGroup)}
              >
                编辑此策略组
              </button>
            )}
          </div>
        )}

        {/* Search & Multi-Source Filter */}
        <div className="v-search-slot">
          <SearchMagnifierIcon />
          <input
            type="search"
            aria-label="搜索节点或策略"
            className="v-search-slot__input"
            placeholder="搜索节点名称、地区、协议或来源…"
            value={pickerSearch}
            onChange={(e) => setPickerSearch(e.target.value)}
          />
        </div>

        {activeSources.length >= 2 && (
          <Segmented<string>
            size="sm"
            fullWidth={activeSources.length <= 3}
            ariaLabel="按来源筛选节点"
            value={effectivePickerSource}
            onChange={setPickerSource}
            options={[
              { value: 'all', label: '全部', badge: nodes.length },
              ...activeSources.map((src) => ({
                value: src.id,
                label: src.badge,
                badge: src.count,
              })),
            ]}
          />
        )}

        {/* Strategy & Built-in Targets Section (Group Mode on 'proxy') */}
        {picker.open &&
          picker.kind === 'group' &&
          pickerGroup?.id === 'proxy' &&
          !pickerSearch.trim() && (
            <div>
              <SectionHeader
                title="自动与自定义策略组"
                actionLabel="+ 新建组"
                actionDisabled={!connected}
                onAction={openCreateGroupSheet}
              />
              <div className="v-surface">
                <button
                  type="button"
                  className="v-row"
                  disabled={!connected}
                  onClick={() => void handleSelectTarget('proxy', 'auto')}
                >
                  <span className="v-row__body">
                    <span className="v-row__title">自动选择</span>
                    <span className="v-row__sub">
                      {autoWinningNode
                        ? `当前自动选定：${stripLeadingFlagEmoji(autoWinningNode.name)}`
                        : '按实时测速自动优选最低延迟节点'}
                    </span>
                  </span>
                  <span
                    className="v-row__trail"
                    style={{ width: '16px', justifyContent: 'center' }}
                  >
                    {pickerGroupSelectedTarget === 'auto' && <CheckIcon />}
                  </span>
                </button>

                {allCustomGroups.map((grp) => {
                  const selected = pickerGroupSelectedTarget === grp.id;
                  const isManual = grp.type === 'selector' || grp.type === 'select';
                  const grpWinning = resolveWinningLeafNode(snapshot, grp.id);
                  const baseSub = formatStrategyGroupSubtitle(grp, snapshot);
                  const grpSub =
                    grpWinning && !isPinnedSingleNodeGroup(grp)
                      ? `${baseSub} · 当前：${stripLeadingFlagEmoji(grpWinning.name)}`
                      : baseSub;
                  return (
                    <React.Fragment key={grp.id}>
                      <div className="v-hairline" aria-hidden="true" />
                      <div className="v-split-row">
                        <button
                          type="button"
                          className="v-split-row__main"
                          disabled={!connected}
                          onClick={() => void handleSelectTarget('proxy', grp.id)}
                        >
                          <span className="v-row__body">
                            <span className="v-row__title v-ellipsis">
                              {stripLeadingFlagEmoji(grp.name || grp.id)}
                            </span>
                            <span className="v-row__sub v-ellipsis">{grpSub}</span>
                          </span>
                        </button>
                        <div
                          style={{
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: '6px',
                            paddingRight: '16px',
                            flexShrink: 0,
                          }}
                        >
                          {isManual && !isPinnedSingleNodeGroup(grp) && (
                            <button
                              type="button"
                              className="v-text-btn v-text-btn--muted"
                              style={{ fontSize: '12px' }}
                              onClick={() =>
                                setPicker({ open: true, kind: 'group', groupId: grp.id })
                              }
                            >
                              选节点
                            </button>
                          )}
                          <button
                            type="button"
                            className="v-text-btn v-text-btn--muted"
                            style={{ fontSize: '12px' }}
                            disabled={!connected}
                            onClick={() => openEditGroupSheet(grp)}
                          >
                            编辑
                          </button>
                          <span
                            style={{
                              width: '16px',
                              display: 'inline-flex',
                              alignItems: 'center',
                              justifyContent: 'center',
                            }}
                          >
                            {selected && <CheckIcon />}
                          </span>
                        </div>
                      </div>
                    </React.Fragment>
                  );
                })}
              </div>
            </div>
          )}

        {/* Strategy & Built-in Targets Section (Route Target Mode — "proxy" primary, "auto" excluded) */}
        {picker.open && picker.kind === 'route' && pickerRoute && !pickerSearch.trim() && (
          <div>
            <SectionHeader
              title="策略组与内置出口"
              actionLabel="+ 新建组"
              actionDisabled={!connected}
              onAction={openCreateGroupSheet}
            />
            <div className="v-surface">
              <button
                type="button"
                className="v-row"
                disabled={!connected}
                onClick={() => {
                  void handleRouteTargetChange(pickerRoute, 'proxy');
                  setPicker({ open: false });
                }}
              >
                <span className="v-row__body">
                  <span className="v-row__title">主出口</span>
                  <span className="v-row__sub">跟随全局主出口（当前：{mainResolved.trailingText}）</span>
                </span>
                <span className="v-row__trail" style={{ width: '16px', justifyContent: 'center' }}>
                  {pickerRoute.configuredTarget === 'proxy' && <CheckIcon />}
                </span>
              </button>

              {allCustomGroups.map((grp) => {
                const selected = pickerRoute.configuredTarget === grp.id;
                return (
                  <React.Fragment key={grp.id}>
                    <div className="v-hairline" aria-hidden="true" />
                    <div className="v-split-row">
                      <button
                        type="button"
                        className="v-split-row__main"
                        disabled={!connected}
                        onClick={() => {
                          void handleRouteTargetChange(pickerRoute, grp.id);
                          setPicker({ open: false });
                        }}
                      >
                        <span className="v-row__body">
                          <span className="v-row__title v-ellipsis">
                            {stripLeadingFlagEmoji(grp.name || grp.id)}
                          </span>
                          <span className="v-row__sub v-ellipsis">
                            {formatStrategyGroupSubtitle(grp, snapshot)}
                          </span>
                        </span>
                      </button>
                      <div
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: '6px',
                          paddingRight: '16px',
                          flexShrink: 0,
                        }}
                      >
                        <button
                          type="button"
                          className="v-text-btn v-text-btn--muted"
                          style={{ fontSize: '12px' }}
                          disabled={!connected}
                          onClick={() => openEditGroupSheet(grp)}
                        >
                          编辑
                        </button>
                        <span
                          style={{
                            width: '16px',
                            display: 'inline-flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                          }}
                        >
                          {selected && <CheckIcon />}
                        </span>
                      </div>
                    </div>
                  </React.Fragment>
                );
              })}

              <div className="v-hairline" aria-hidden="true" />
              <button
                type="button"
                className="v-row"
                disabled={!connected}
                onClick={() => {
                  void handleRouteTargetChange(pickerRoute, 'direct');
                  setPicker({ open: false });
                }}
              >
                <span className="v-row__body">
                  <span className="v-row__title">直连</span>
                  <span className="v-row__sub">绕过代理由本机网卡直接发起连接</span>
                </span>
                <span className="v-row__trail" style={{ width: '16px', justifyContent: 'center' }}>
                  {pickerRoute.configuredTarget === 'direct' && <CheckIcon />}
                </span>
              </button>

              <div className="v-hairline" aria-hidden="true" />
              <button
                type="button"
                className="v-row"
                disabled={!connected}
                onClick={() => {
                  void handleRouteTargetChange(pickerRoute, 'block');
                  setPicker({ open: false });
                }}
              >
                <span className="v-row__body">
                  <span className="v-row__title" style={{ color: 'var(--danger)' }}>
                    拦截
                  </span>
                  <span className="v-row__sub">直接阻断匹配的域名、IP 或追踪请求</span>
                </span>
                <span className="v-row__trail" style={{ width: '16px', justifyContent: 'center' }}>
                  {pickerRoute.configuredTarget === 'block' && <CheckIcon />}
                </span>
              </button>
            </div>
          </div>
        )}

        {/* Pool Nodes List */}
        <div>
          <SectionHeader
            title={
              picker.open && picker.kind === 'group' && pickerGroup && pickerGroup.id !== 'proxy'
                ? pickerCanSelectInGroup
                  ? '组内候选节点'
                  : '自动测速候选池（自动优选）'
                : '指定单节点'
            }
            meta={`${visiblePickerNodes.length} 个`}
          />
          <div className="v-surface" role="listbox" aria-label="可选节点列表">
            {visiblePickerNodes.length === 0 ? (
              <div className="v-empty">没有匹配的节点</div>
            ) : (
              visiblePickerNodes.map((node, idx) => {
                const isSelected =
                  picker.open && picker.kind === 'route'
                    ? pickerRoute?.configuredTarget === node.tag
                    : pickerGroupSelectedTarget === node.tag;

                const metaParts = [
                  node.sourceBadge,
                  node.protocol ? node.protocol.toUpperCase() : '',
                ].filter(Boolean);
                if (node.exit?.ip) {
                  metaParts.push(
                    `出口 ${node.exit.ip}${node.exit.country ? ` (${node.exit.country})` : ''}`,
                  );
                }

                const latColor =
                  node.latencyMs && node.latencyMs > 0 && node.latencyMs < 180
                    ? 'var(--lat-good)'
                    : node.latencyMs === -1
                      ? 'var(--danger)'
                      : 'var(--text-muted)';

                const isGroupResolvedLanding =
                  picker.open &&
                  picker.kind === 'group' &&
                  pickerGroup?.id === 'proxy' &&
                  !isSelected &&
                  mainResolved.node?.tag === node.tag;

                return (
                  <React.Fragment key={node.tag}>
                    {idx > 0 && <div className="v-hairline v-hairline--icon" aria-hidden="true" />}
                    <div
                      role="option"
                      tabIndex={0}
                      aria-selected={isSelected}
                      className="v-row"
                      style={
                        !connected ||
                        (picker.open && picker.kind === 'group' && !pickerCanSelectInGroup)
                          ? { opacity: 0.5, pointerEvents: 'none' }
                          : undefined
                      }
                      onClick={() => {
                        if (!picker.open) return;
                        if (picker.kind === 'route' && pickerRoute) {
                          void handleRouteTargetChange(pickerRoute, node.tag);
                          setPicker({ open: false });
                        } else if (picker.kind === 'group') {
                          const targetGrp = pickerGroup?.id || 'proxy';
                          void handleSelectTarget(targetGrp, node.tag);
                        }
                      }}
                      onKeyDown={(e) => {
                        if (e.key !== 'Enter' && e.key !== ' ') return;
                        e.preventDefault();
                        if (!picker.open) return;
                        if (picker.kind === 'route' && pickerRoute) {
                          void handleRouteTargetChange(pickerRoute, node.tag);
                          setPicker({ open: false });
                        } else if (picker.kind === 'group') {
                          const targetGrp = pickerGroup?.id || 'proxy';
                          void handleSelectTarget(targetGrp, node.tag);
                        }
                      }}
                    >
                      <RegionFlag
                        region={effectiveNodeRegion(node)}
                        fallbackName={node.name}
                      />
                      <span className="v-row__body">
                        <span className="v-row__title v-ellipsis">
                          {stripLeadingFlagEmoji(node.name)}
                        </span>
                        <span className="v-row__sub v-ellipsis tnum">
                          {metaParts.join(' · ')}
                        </span>
                      </span>
                      <span className="v-row__trail">
                        {isGroupResolvedLanding && (
                          <span style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                            当前落地
                          </span>
                        )}
                        <span className="tnum" style={{ fontSize: '12.5px', color: latColor }}>
                          {formatLatency(node.latencyMs)}
                        </span>
                        <span
                          style={{
                            width: '16px',
                            display: 'inline-flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                          }}
                        >
                          {isSelected && <CheckIcon />}
                        </span>
                      </span>
                    </div>
                  </React.Fragment>
                );
              })
            )}
          </div>
        </div>
      </SlideSheet>

      {/* SlideSheet 2: Pure-Checklist Strategy Group Editor */}
      <SlideSheet
        open={groupEditor.open}
        title={groupEditor.editingGroup ? '编辑策略组' : '新建策略组'}
        subtitle="纯勾选节点配置，保存时完整保留 vane.yaml 手写注释"
        width={440}
        closeVariant="cancel"
        onClose={() => setGroupEditor((prev) => ({ ...prev, open: false }))}
        footer={
          <div style={{ display: 'flex', flexDirection: 'column', gap: '8px', width: '100%' }}>
            <button
              type="button"
              className="v-primary-btn"
              style={{ width: '100%' }}
              disabled={!connected || !canSaveGroup}
              onClick={() => void handleSaveGroupEditor()}
            >
              {groupEditor.saving ? '保存中…' : '保存策略组'}
            </button>
            {groupEditor.editingGroup && !groupEditor.editingGroup.builtin && (
              <button
                type="button"
                className="v-text-btn v-text-btn--danger"
                style={{ alignSelf: 'center' }}
                disabled={!connected || groupEditor.saving}
                onClick={() => void handleDeleteGroup(groupEditor.editingGroup!)}
              >
                删除此策略组
              </button>
            )}
          </div>
        }
      >
        <div className="v-field">
          <label className="v-field__label" htmlFor="v-grp-name-input">
            策略组名称
          </label>
          <input
            id="v-grp-name-input"
            className="v-slot-input"
            placeholder="例如：AI 美区优选 / 香港低延迟"
            value={groupEditor.name}
            onChange={(e) => setGroupEditor((prev) => ({ ...prev, name: e.target.value }))}
          />
        </div>

        <div className="v-field">
          <span className="v-field__label">节点范围</span>
          <Segmented<GroupEditorScope>
            size="sm"
            fullWidth
            ariaLabel="节点范围模式"
            value={groupEditor.scope}
            onChange={(nextScope) =>
              setGroupEditor((prev) => {
                let nextTags = prev.selectedTags;
                if (nextScope === 'pin' && prev.selectedTags.size > 1) {
                  nextTags = new Set([Array.from(prev.selectedTags)[0]]);
                }
                return { ...prev, scope: nextScope, selectedTags: nextTags };
              })
            }
            options={[
              { value: 'include', label: '仅选定节点' },
              { value: 'exclude', label: '排除选定节点' },
              { value: 'pin', label: '固定单节点' },
            ]}
          />
        </div>

        {groupEditor.scope !== 'pin' && (
          <div className="v-field">
            <span className="v-field__label">组内调度策略</span>
            <Segmented<GroupEditorStrategy>
              size="sm"
              fullWidth
              ariaLabel="组内调度策略"
              value={groupEditor.strategy}
              onChange={(st) => setGroupEditor((prev) => ({ ...prev, strategy: st }))}
              options={[
                { value: 'auto', label: '自动测速' },
                { value: 'select', label: '手动选择' },
              ]}
            />
          </div>
        )}

        <div className="v-search-slot">
          <SearchMagnifierIcon />
          <input
            type="search"
            aria-label="筛选候选节点"
            className="v-search-slot__input"
            placeholder="搜索要勾选的节点…"
            value={groupEditor.search}
            onChange={(e) => setGroupEditor((prev) => ({ ...prev, search: e.target.value }))}
          />
        </div>

        {activeSources.length >= 2 && (
          <Segmented<string>
            size="sm"
            fullWidth={activeSources.length <= 3}
            ariaLabel="按来源筛选候选节点"
            value={groupEditor.source}
            onChange={(src) => setGroupEditor((prev) => ({ ...prev, source: src }))}
            options={[
              { value: 'all', label: '全部' },
              ...activeSources.map((src) => ({ value: src.id, label: src.badge })),
            ]}
          />
        )}

        <div>
          <SectionHeader
            title={
              groupEditor.scope === 'exclude'
                ? `已排除 ${groupEditor.selectedTags.size} 个节点`
                : `已选定 ${groupEditor.selectedTags.size} 个节点`
            }
            secondaryActionLabel={groupEditor.selectedTags.size > 0 ? '清空' : undefined}
            onSecondaryAction={() =>
              setGroupEditor((prev) => ({ ...prev, selectedTags: new Set() }))
            }
            actionLabel={groupEditor.scope !== 'pin' ? '全选当前' : undefined}
            onAction={() =>
              setGroupEditor((prev) => {
                const next = new Set(prev.selectedTags);
                for (const n of editorFilteredNodes) {
                  next.add(n.tag);
                }
                return { ...prev, selectedTags: next };
              })
            }
          />

          {editorExcludesAll && (
            <div style={{ padding: '0 14px 8px', fontSize: '12px', color: 'var(--danger)' }}>
              不能排除全部节点，请至少保留 1 个可用节点
            </div>
          )}

          <div className="v-surface">
            {editorFilteredNodes.length === 0 ? (
              <div className="v-empty">没有符合筛选条件的节点</div>
            ) : (
              editorFilteredNodes.map((node, idx) => {
                const checked = groupEditor.selectedTags.has(node.tag);
                return (
                  <React.Fragment key={node.tag}>
                    {idx > 0 && <div className="v-hairline v-hairline--icon" aria-hidden="true" />}
                    <button
                      type="button"
                      className="v-row"
                      onClick={() =>
                        setGroupEditor((prev) => {
                          if (prev.scope === 'pin') {
                            return { ...prev, selectedTags: new Set([node.tag]) };
                          }
                          const next = new Set(prev.selectedTags);
                          if (next.has(node.tag)) {
                            next.delete(node.tag);
                          } else {
                            next.add(node.tag);
                          }
                          return { ...prev, selectedTags: next };
                        })
                      }
                    >
                      <span
                        className={`v-check-indicator ${
                          groupEditor.scope === 'pin' ? 'is-radio' : ''
                        } ${checked ? 'is-on' : ''}`}
                      >
                        {checked && <CheckIcon size={12} color="#FFFFFF" />}
                      </span>
                      <RegionFlag
                        region={effectiveNodeRegion(node)}
                        fallbackName={node.name}
                      />
                      <span className="v-row__body">
                        <span className="v-row__title v-ellipsis">
                          {stripLeadingFlagEmoji(node.name)}
                        </span>
                        <span className="v-row__sub v-ellipsis">
                          {node.sourceBadge} · {node.protocol.toUpperCase()}
                        </span>
                      </span>
                      <span className="v-row__trail">{formatLatency(node.latencyMs)}</span>
                    </button>
                  </React.Fragment>
                );
              })
            )}
          </div>
        </div>
      </SlideSheet>

      {/* SlideSheet 3: White-Box Rule Inspector & Live Hit/Exempt Probe */}
      <SlideSheet
        open={Boolean(inspectingRoute)}
        title={inspectingSummary ? inspectingSummary.primary : '规则明细'}
        subtitle={
          inspectingRoute && inspectingSummary
            ? `${inspectingSummary.kindLabel} · 当前走 ${humanizeOutboundName(
                snapshot,
                inspectingRoute.configuredTarget,
              )}`
            : undefined
        }
        width={460}
        onClose={() => setInspectingRouteIdx(null)}
        headerRight={
          inspectingRoute ? (
            <button
              type="button"
              className="v-text-btn"
              disabled={!connected}
              onClick={() => openPickerForRoute(inspectingRoute)}
            >
              切换出口
            </button>
          ) : undefined
        }
        footer={
          inspectingRoute ? (
            <>
              <button
                type="button"
                className="v-text-btn v-text-btn--danger"
                disabled={!connected}
                onClick={() => void handleRemoveRoute(inspectingRoute)}
              >
                删除此分流规则
              </button>
              <span className="tnum" style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                修改即时写入 vane.yaml（保留注释）
              </span>
            </>
          ) : undefined
        }
      >
        {inspectingRoute && (
          <>
            {/* Live Domain / IP / App Hit Probe */}
            <div className="v-search-slot">
              <SearchMagnifierIcon />
              <input
                type="search"
                aria-label="探测域名或 IP 是否命中此规则"
                className="v-search-slot__input"
                placeholder="输入域名、IP 或进程名即时探测命中状态…"
                value={inspectQuery}
                onChange={(e) => setInspectQuery(e.target.value)}
              />
            </div>

            {inspectQuery.trim().length > 0 && inspectView?.probe && (
              <div
                className={`v-probe-banner ${
                  inspectView.probe.status === 'matched'
                    ? 'is-matched'
                    : inspectView.probe.status === 'excluded'
                      ? 'is-excluded'
                      : ''
                }`}
              >
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontSize: '13px', color: 'var(--text-primary)' }}>
                    {inspectView.probe.status === 'matched'
                      ? '已命中当前规则'
                      : inspectView.probe.status === 'excluded'
                        ? '已被当前规则豁免'
                        : '未命中当前规则'}
                  </div>
                  <div
                    className="v-ellipsis"
                    style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '2px' }}
                  >
                    {inspectView.probe.matchedToken
                      ? `依据：${humanizeRuleToken(inspectView.probe.matchedToken).display}`
                      : inspectView.probe.suggestedToken
                        ? `建议条件：${humanizeRuleToken(inspectView.probe.suggestedToken).display}`
                        : '不属于此规则范围'}
                  </div>
                </div>

                {inspectView.probe.status === 'matched' && inspectView.probe.matchedToken && (
                  <button
                    type="button"
                    className="v-text-btn"
                    disabled={!connected}
                    onClick={() =>
                      handleExemptToken(inspectingRoute, inspectView.probe!.matchedToken!)
                    }
                  >
                    豁免此项
                  </button>
                )}
                {inspectView.probe.status === 'excluded' && inspectView.probe.matchedToken && (
                  <button
                    type="button"
                    className="v-text-btn"
                    disabled={!connected}
                    onClick={() =>
                      handleRestoreExempt(inspectingRoute, inspectView.probe!.matchedToken!)
                    }
                  >
                    恢复命中
                  </button>
                )}
                {inspectView.probe.status !== 'matched' &&
                  inspectView.probe.status !== 'excluded' &&
                  inspectView.probe.suggestedToken && (
                    <button
                      type="button"
                      className="v-text-btn"
                      disabled={!connected}
                      onClick={() =>
                        handleAddSupplement(inspectingRoute, inspectView.probe!.suggestedToken!)
                      }
                    >
                      + 补充
                    </button>
                  )}
              </div>
            )}

            {/* Custom Supplements & Exemptions */}
            <div>
              <SectionHeader
                title="自定义条件与豁免"
                meta={`${inspectingDirectTokens.length + (inspectingRoute.exclude?.length ?? 0)} 项`}
              />

              <form
                onSubmit={handleManualOverrideSubmit}
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: '8px',
                  marginBottom: '10px',
                }}
              >
                <Segmented<'add' | 'exclude'>
                  size="sm"
                  ariaLabel="新增条件类型"
                  value={manualOverrideMode}
                  onChange={setManualOverrideMode}
                  options={[
                    { value: 'add', label: '补充' },
                    { value: 'exclude', label: '豁免' },
                  ]}
                />
                <input
                  className="v-slot-input"
                  style={{ flex: 1, height: '34px', minHeight: '34px' }}
                  placeholder={
                    manualOverrideMode === 'add'
                      ? '输入域名 / IP / 进程名补充…'
                      : '输入需豁免的域名 / IP…'
                  }
                  value={manualOverrideInput}
                  onChange={(e) => setManualOverrideInput(e.target.value)}
                />
                <button
                  type="submit"
                  className="v-soft-btn"
                  disabled={!connected || !manualOverrideInput.trim()}
                >
                  添加
                </button>
              </form>

              {(inspectingDirectTokens.length > 0 ||
                (inspectingRoute.exclude && inspectingRoute.exclude.length > 0)) && (
                <div className="v-surface">
                  {inspectingDirectTokens.map((tok, idx) => {
                    const parsed = humanizeRuleToken(tok);
                    return (
                      <React.Fragment key={`m-${tok}`}>
                        {idx > 0 && <div className="v-hairline" aria-hidden="true" />}
                        <div className="v-row v-row--static" style={{ minHeight: '44px' }}>
                          <span className="v-row__body">
                            <span
                              className={`v-row__title v-ellipsis ${parsed.isAscii ? 'mono' : ''}`}
                            >
                              {parsed.display}
                            </span>
                            <span className="v-row__sub">{parsed.kindLabel} · 命中条件</span>
                          </span>
                          {inspectingRoute.match.length > 1 && (
                            <button
                              type="button"
                              className="v-text-btn v-text-btn--danger"
                              disabled={!connected}
                              onClick={() => handleRemoveSupplement(inspectingRoute, tok)}
                            >
                              移除
                            </button>
                          )}
                        </div>
                      </React.Fragment>
                    );
                  })}

                  {(inspectingRoute.exclude ?? []).map((ex, idx) => {
                    const parsed = humanizeRuleToken(ex);
                    const needHairline = inspectingDirectTokens.length > 0 || idx > 0;
                    return (
                      <React.Fragment key={`ex-${ex}`}>
                        {needHairline && <div className="v-hairline" aria-hidden="true" />}
                        <div className="v-row v-row--static" style={{ minHeight: '44px' }}>
                          <span className="v-row__body">
                            <span
                              className={`v-row__title v-ellipsis ${parsed.isAscii ? 'mono' : ''}`}
                              style={{
                                textDecoration: 'line-through',
                                color: 'var(--text-muted)',
                              }}
                            >
                              {parsed.display}
                            </span>
                            <span className="v-row__sub">{parsed.kindLabel} · 已豁免</span>
                          </span>
                          <button
                            type="button"
                            className="v-text-btn"
                            disabled={!connected}
                            onClick={() => handleRestoreExempt(inspectingRoute, ex)}
                          >
                            恢复
                          </button>
                        </div>
                      </React.Fragment>
                    );
                  })}
                </div>
              )}
            </div>

            {/* Unpacked Built-in Ruleset Entries */}
            {inspectView &&
              (inspectView.builtinTotal > 0 || (inspectView.sources?.length ?? 0) > 0) && (
                <div>
                  <SectionHeader
                    title="内置规则集明细"
                    meta={`共 ${inspectView.builtinTotal.toLocaleString()} 条${
                      inspectLoading ? ' · 更新中…' : ''
                    }`}
                  />

                  {(inspectView.sources?.length ?? 0) > 1 && (
                    <div className="v-pill-strip v-pill-strip--groove" style={{ marginBottom: '10px' }}>
                      <button
                        type="button"
                        className={`v-pill ${inspectSourceFilter === 'all' ? 'is-active' : ''}`}
                        onClick={() => setInspectSourceFilter('all')}
                      >
                        全部 {inspectView.builtinTotal}
                      </button>
                      {(inspectView.sources ?? []).map((src) => (
                        <button
                          key={src.name}
                          type="button"
                          className={`v-pill ${
                            inspectSourceFilter === src.name ? 'is-active' : ''
                          }`}
                          onClick={() => setInspectSourceFilter(src.name)}
                        >
                          {src.name} {src.count}
                        </button>
                      ))}
                    </div>
                  )}

                  <div className="v-surface">
                    {filteredBuiltinItems.length === 0 ? (
                      <div className="v-empty">没有匹配的内置条目</div>
                    ) : (
                      filteredBuiltinItems.map((item, idx) => {
                        const parsed = humanizeRuleToken(item.token);
                        return (
                          <React.Fragment key={`${item.source}-${item.token}`}>
                            {idx > 0 && <div className="v-hairline" aria-hidden="true" />}
                            <div className="v-row v-row--static" style={{ minHeight: '42px' }}>
                              <span className="v-row__body">
                                <span
                                  className={`v-row__title v-ellipsis ${
                                    parsed.isAscii ? 'mono' : ''
                                  }`}
                                  style={
                                    item.excluded
                                      ? {
                                          textDecoration: 'line-through',
                                          color: 'var(--text-muted)',
                                        }
                                      : undefined
                                  }
                                >
                                  {parsed.display}
                                </span>
                                <span className="v-row__sub v-ellipsis">
                                  {parsed.kindLabel}
                                  {item.source ? ` · ${item.source}` : ''}
                                </span>
                              </span>

                              {item.excluded ? (
                                <button
                                  type="button"
                                  className="v-text-btn"
                                  disabled={!connected}
                                  onClick={() => handleRestoreExempt(inspectingRoute, item.token)}
                                >
                                  恢复
                                </button>
                              ) : (
                                <button
                                  type="button"
                                  className="v-text-btn v-text-btn--muted"
                                  disabled={!connected}
                                  onClick={() => handleExemptToken(inspectingRoute, item.token)}
                                >
                                  豁免
                                </button>
                              )}
                            </div>
                          </React.Fragment>
                        );
                      })
                    )}
                  </div>
                </div>
              )}
          </>
        )}
      </SlideSheet>

      {/* SlideSheet 4: Add Exception Route */}
      <SlideSheet
        open={addRouteOpen}
        title="添加例外分流"
        subtitle="指派特定规则集、域名、IP 网段或桌面进程走指定出口"
        width={420}
        closeVariant="cancel"
        onClose={() => setAddRouteOpen(false)}
        footer={
          <button
            type="button"
            className="v-primary-btn"
            style={{ width: '100%' }}
            disabled={!connected || !quickInput.trim()}
            onClick={() => void handleQuickAddRoute()}
          >
            添加分流规则
          </button>
        }
      >
        <div className="v-field">
          <span className="v-field__label">常用规则集快捷填入</span>
          <div className="v-pill-strip">
            {ROUTE_PRESETS.map((preset) => {
              const alreadyAdded = existingRulesetTokens.has(preset.token.toLowerCase());
              const active = quickInput
                .split(/[\s,，;；]+/)
                .some((t) => t.toLowerCase() === preset.token);
              return (
                <button
                  key={preset.token}
                  type="button"
                  disabled={alreadyAdded}
                  className={`v-pill ${active ? 'is-active' : ''}`}
                  onClick={() => {
                    const hadInput = quickInput.trim().length > 0;
                    setQuickInput((prev) => {
                      const parts = prev
                        .split(/[\s,，;；]+/)
                        .map((s) => s.trim())
                        .filter(Boolean);
                      if (parts.some((p) => p.toLowerCase() === preset.token)) {
                        return parts.filter((p) => p.toLowerCase() !== preset.token).join(', ');
                      }
                      return [...parts, preset.token].join(', ');
                    });
                    if (!hadInput) {
                      setQuickTarget(preset.defaultTarget);
                    }
                  }}
                >
                  {alreadyAdded ? `${preset.label} · 已添加` : preset.label}
                </button>
              );
            })}
          </div>
        </div>

        <form onSubmit={(e) => void handleQuickAddRoute(e)} className="v-field">
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: '8px',
            }}
          >
            <label className="v-field__label" htmlFor="v-add-route-input">
              匹配条件（域名 / IP / 进程.exe）
            </label>
            <Segmented<'suffix' | 'domain'>
              size="sm"
              ariaLabel="裸域名匹配范围"
              value={domainMatchMode}
              onChange={setDomainMatchMode}
              options={[
                { value: 'suffix', label: '含子域名' },
                { value: 'domain', label: '仅精确域名' },
              ]}
            />
          </div>
          <input
            id="v-add-route-input"
            className="v-slot-input"
            placeholder="例如：cursor.com, 1.1.1.1, Weixin.exe"
            value={quickInput}
            onChange={(e) => setQuickInput(e.target.value)}
          />
        </form>

        <div>
          <SectionHeader title="指派目标出口" />
          <div className="v-surface">
            <button
              type="button"
              className="v-row"
              style={{ minHeight: '40px', padding: '7px 16px 7px 18px' }}
              onClick={() => setQuickTarget('proxy')}
            >
              <span className="v-row__title">主出口</span>
              <span className="v-row__trail">
                <span>跟随全局</span>
                {quickTarget === 'proxy' && <CheckIcon />}
              </span>
            </button>

            {allCustomGroups.map((grp) => (
              <React.Fragment key={grp.id}>
                <div className="v-hairline" aria-hidden="true" />
                <button
                  type="button"
                  className="v-row"
                  style={{ minHeight: '40px', padding: '7px 16px 7px 18px' }}
                  onClick={() => setQuickTarget(grp.id)}
                >
                  <span className="v-row__title v-ellipsis">
                    {stripLeadingFlagEmoji(grp.name || grp.id)}
                  </span>
                  <span className="v-row__trail">
                    <span>{grp.type === 'selector' || grp.type === 'select' ? '手动组' : '自动组'}</span>
                    {quickTarget === grp.id && <CheckIcon />}
                  </span>
                </button>
              </React.Fragment>
            ))}

            <div className="v-hairline" aria-hidden="true" />
            <button
              type="button"
              className="v-row"
              style={{ minHeight: '40px', padding: '7px 16px 7px 18px' }}
              onClick={() => setQuickTarget('direct')}
            >
              <span className="v-row__title">直连</span>
              <span className="v-row__trail">
                <span>绕过代理</span>
                {quickTarget === 'direct' && <CheckIcon />}
              </span>
            </button>

            <div className="v-hairline" aria-hidden="true" />
            <button
              type="button"
              className="v-row"
              style={{ minHeight: '40px', padding: '7px 16px 7px 18px' }}
              onClick={() => setQuickTarget('block')}
            >
              <span className="v-row__title" style={{ color: 'var(--danger)' }}>
                拦截
              </span>
              <span className="v-row__trail">
                <span>阻断请求</span>
                {quickTarget === 'block' && <CheckIcon />}
              </span>
            </button>
          </div>
        </div>

        {nodes.length > 0 && (
          <div className="v-field">
            <Select
              ariaLabel="指定单个落地节点"
              value={quickTargetIsSingleNode ? quickTarget : ''}
              options={singleNodeSelectOptions}
              onChange={(val) => {
                if (val) setQuickTarget(val);
              }}
            />
          </div>
        )}
      </SlideSheet>
    </div>
  );
};
