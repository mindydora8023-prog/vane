import React, { useEffect, useMemo, useRef, useState } from 'react';
import { backend } from '../bridge';
import {
  BottomSheet,
  ChevronRight,
  HeroTrafficSubtitleLeaf,
  RegionFlag,
  RegionOrSemanticLead,
  SectionHeader,
  Segmented,
  TrafficSparklineCard,
  VaneButton,
  VaneIcons,
  VaneInsetDivider,
  VaneSearchBar,
  VaneSwitch,
  VaneTextField,
  type SelectOption,
} from '../components/Primitives';
import type {
  GroupView,
  NodeStatusView,
  RouteInspectView,
  RouteProbeVerdict,
  RouteView,
  RoutingMode,
  SnapshotView,
  TakeoverMethod,
} from '../types';
import {
  computeActiveSources,
  effectiveNodeRegion,
  formatIpCidrToken,
  formatLatency,
  formatStrategyGroupSubtitle,
  humanizeOutboundName,
  humanizeRuleToken,
  isPinnedSingleNodeGroup,
  resolveMatchedNodeTags,
  resolveRegionIsoCode,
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

interface ResolvedGroupSummary {
  optionLabel: string;
  flagIso: string;
  latencyMs: number;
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
    if (!cursor || visited.has(cursor.toLowerCase())) break;
    visited.add(cursor.toLowerCase());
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

/**
 * 1:1 Android UiHumanizers.resolveActiveOutboundSummary (UiHumanizers.kt:281-317).
 */
function resolveActiveOutboundSummary(
  snap: SnapshotView | undefined,
  groupId: string,
): ResolvedGroupSummary {
  if (!snap) {
    return { optionLabel: '未连接', flagIso: 'OTHER', latencyMs: 0, rawSelected: 'auto' };
  }
  if (snap.nodes.length === 0 && snap.groups.length === 0) {
    return { optionLabel: '直连', flagIso: 'OTHER', latencyMs: 0, rawSelected: 'direct' };
  }
  const selectorGroup = snap.groups.find((g) => g.id.toLowerCase() === groupId.toLowerCase());
  const rawSel =
    selectorGroup?.selected ||
    snap.local.selected?.[groupId] ||
    (groupId === 'proxy' ? snap.local.mainOutbound || 'auto' : selectorGroup?.members?.[0] || '');

  const optionLabel = humanizeOutboundName(snap, rawSel);

  const directNode = snap.nodes.find(
    (n) =>
      n.tag.toLowerCase() === rawSel.toLowerCase() || n.id.toLowerCase() === rawSel.toLowerCase(),
  );
  if (directNode) {
    const providerName = snap.providers.find((p) => p.id === directNode.sourceId)?.name ?? '';
    const flagIso = resolveRegionIsoCode(
      effectiveNodeRegion(directNode),
      `${directNode.name} ${directNode.sourceBadge} ${providerName}`,
    );
    return {
      optionLabel,
      flagIso,
      latencyMs: directNode.latencyMs ?? 0,
      rawSelected: rawSel,
    };
  }

  const targetGroup = snap.groups.find((g) => g.id.toLowerCase() === rawSel.toLowerCase());
  const winningLeaf = resolveWinningLeafNode(snap, rawSel);
  const winningProviderName = winningLeaf
    ? (snap.providers.find((p) => p.id === winningLeaf.sourceId)?.name ?? '')
    : '';
  const groupIso = resolveRegionIsoCode(rawSel, targetGroup?.name ?? '');
  const leafIso = winningLeaf
    ? resolveRegionIsoCode(
        effectiveNodeRegion(winningLeaf),
        `${winningLeaf.name} ${winningLeaf.sourceBadge} ${winningProviderName}`,
      )
    : 'OTHER';

  return {
    optionLabel,
    flagIso: groupIso !== 'OTHER' ? groupIso : leafIso,
    latencyMs: winningLeaf?.latencyMs ?? 0,
    rawSelected: rawSel,
  };
}

/**
 * 1:1 Android ProxyScreen.kt:1938-1946 latencyTextColor.
 */
function latencyTextColor(ms?: number): string {
  if (!ms || ms <= 0) return 'color-mix(in srgb, var(--text-muted) 55%, transparent)';
  // End-to-end proxied probes: chained ISP exits routinely take 500–1500 ms.
  if (ms <= 800) return 'var(--lat-good)';
  if (ms <= 1500) return 'var(--warning)';
  return 'var(--danger)';
}

/** Appends a node to a visual proxy chain once; order is entry → … → exit. */
export function appendChainNode(chain: readonly string[], tag: string): string[] {
  const clean = tag.trim();
  if (!clean || chain.some((item) => item.toLowerCase() === clean.toLowerCase())) {
    return [...chain];
  }
  return [...chain, clean];
}

/** Moves an existing chain hop to another index, returning a new array. */
export function moveChainNode(chain: readonly string[], from: number, to: number): string[] {
  const next = [...chain];
  if (from === to || from < 0 || to < 0 || from >= next.length || to >= next.length) {
    return next;
  }
  const [moved] = next.splice(from, 1);
  next.splice(to, 0, moved);
  return next;
}

/** Removes a hop from the visual chain. */
export function removeChainNode(chain: readonly string[], tag: string): string[] {
  return chain.filter((item) => item.toLowerCase() !== tag.toLowerCase());
}

/** Allocates a stable, readable ID for a newly created visual chain group. */
export function nextChainGroupId(existingIds: Iterable<string>): string {
  const taken = new Set(Array.from(existingIds, (id) => id.toLowerCase()));
  for (let seq = 1; ; seq++) {
    const candidate = `chain-${seq}`;
    if (!taken.has(candidate)) return candidate;
  }
}

type RouteKind = 'suffix' | 'domain' | 'ruleset' | 'app' | 'cidr';
type ManualOverrideKind = 'suffix' | 'domain' | 'app' | 'cidr';

const ROUTE_KIND_OPTIONS: Array<{ value: RouteKind; label: string; placeholder: string }> = [
  { value: 'suffix', label: '后缀', placeholder: '例如 claude.ai' },
  { value: 'domain', label: '域名', placeholder: '例如 api.anthropic.com' },
  { value: 'ruleset', label: '规则集', placeholder: '例如 ai、ads、steam-cn、telegram' },
  { value: 'app', label: '应用', placeholder: '例如 org.telegram.messenger' },
  { value: 'cidr', label: '网段', placeholder: '例如 160.79.104.0/21' },
];

const MANUAL_KIND_OPTIONS: Array<{
  value: ManualOverrideKind;
  label: string;
  placeholder: string;
}> = [
  { value: 'suffix', label: '后缀', placeholder: '例如 new-ai.com' },
  { value: 'domain', label: '域名', placeholder: '例如 api.example.com' },
  { value: 'app', label: '应用', placeholder: '例如 com.openai.chatgpt' },
  { value: 'cidr', label: '网段', placeholder: '例如 160.79.104.0/21' },
];

const EXPLICIT_MATCH_KINDS = new Set(['domain', 'suffix', 'keyword', 'cidr', 'ruleset', 'app']);

function buildRouteTokens(raw: string, kind: RouteKind | ManualOverrideKind): string[] {
  return raw
    .split(/[\s,，;；]+/)
    .map((s) => s.trim())
    .filter(Boolean)
    .map((item) => {
      const sep = item.indexOf(':');
      if (sep > 0 && EXPLICIT_MATCH_KINDS.has(item.slice(0, sep).toLowerCase())) return item;
      switch (kind) {
        case 'cidr':
          return formatIpCidrToken(item) ?? `cidr:${item}`;
        case 'suffix':
          return `suffix:${item.replace(/^[+*]?\.+/, '').toLowerCase()}`;
        case 'domain':
          return `domain:${item.toLowerCase()}`;
        default:
          return `${kind}:${item}`;
      }
    });
}

/**
 * 1:1 Android StrategySheetRow (ProxyScreen.kt:1347-1421).
 */
const StrategySheetRow: React.FC<{
  targetId: string;
  label: string;
  selected: boolean;
  subtitle?: string;
  leadCodeOrId?: string;
  leadFallbackName?: string;
  disabled?: boolean;
  onClick: () => void;
  onEdit?: () => void;
}> = ({
  targetId,
  label,
  selected,
  subtitle,
  leadCodeOrId = targetId,
  leadFallbackName = label,
  disabled = false,
  onClick,
  onEdit,
}) => {
  const isBlock = targetId.toLowerCase() === 'block' || targetId.toLowerCase() === 'reject';
  const titleColor = isBlock ? 'var(--danger)' : 'var(--text-primary)';
  const rowStyle: React.CSSProperties = {
    minHeight: subtitle ? '54px' : '48px',
    padding: `8px ${onEdit ? '10px' : '16px'} 8px 16px`,
    display: 'flex',
    alignItems: 'center',
    width: '100%',
    gap: 0,
  };

  return (
    <div className="v-row" style={rowStyle} role="button" tabIndex={0} onClick={() => !disabled && onClick()} onKeyDown={(e) => {
      if ((e.key === 'Enter' || e.key === ' ') && !disabled) {
        e.preventDefault();
        onClick();
      }
    }}>
      <RegionOrSemanticLead
        codeOrId={leadCodeOrId}
        fallbackName={leadFallbackName}
        tint={isBlock ? 'var(--danger)' : 'var(--text-secondary)'}
      />
      <span style={{ width: '12px', flexShrink: 0 }} aria-hidden="true" />
      <span
        style={{
          flex: 1,
          minWidth: 0,
          display: 'flex',
          flexDirection: 'column',
          gap: subtitle ? '2px' : 0,
        }}
      >
        <span
          className="v-ellipsis tnum"
          style={{
            fontSize: '15px',
            fontWeight: selected ? 500 : 400,
            color: titleColor,
            lineHeight: 1.3,
          }}
        >
          {label}
        </span>
        {subtitle && (
          <span
            className="v-ellipsis tnum"
            style={{
              fontSize: '12px',
              fontWeight: 400,
              color: 'var(--text-muted)',
              lineHeight: 1.32,
            }}
          >
            {subtitle}
          </span>
        )}
      </span>
      {selected && (
        <>
          <span style={{ width: '8px', flexShrink: 0 }} aria-hidden="true" />
          <VaneIcons.Check size={17} color="var(--accent)" />
        </>
      )}
      {onEdit && (
        <>
          <span style={{ width: '6px', flexShrink: 0 }} aria-hidden="true" />
          <button
            type="button"
            className="v-edit-circle-btn"
            aria-label="编辑策略组"
            title="编辑策略组"
            disabled={disabled}
            onClick={(e) => {
              e.stopPropagation();
              onEdit();
            }}
          >
            <VaneIcons.Edit size={15} color="var(--text-secondary)" />
          </button>
        </>
      )}
    </div>
  );
};

/**
 * 1:1 Android PureNodeSheetRow (ProxyScreen.kt:1844-1935) with both >=450ms long-press and right-click exit IP probing.
 */
const PureNodeSheetRow: React.FC<{
  node: NodeStatusView;
  providerHint: string;
  selected: boolean;
  probingExit: boolean;
  disabled?: boolean;
  rowRef?: (el: HTMLDivElement | null) => void;
  onSelect: () => void;
  onProbeExit: () => void;
}> = ({
  node,
  providerHint,
  selected,
  probingExit,
  disabled = false,
  rowRef,
  onSelect,
  onProbeExit,
}) => {
  const cleanName = stripLeadingFlagEmoji(node.name);
  const timerRef = useRef<number | null>(null);
  const startPosRef = useRef<{ x: number; y: number } | null>(null);
  const longPressedRef = useRef(false);

  const clearPressTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  useEffect(() => clearPressTimer, []);

  return (
    <div
      ref={rowRef}
      role="option"
      tabIndex={0}
      aria-selected={selected}
      className="v-row"
      style={{
        height: '48px',
        minHeight: '48px',
        padding: '0 16px',
        gap: 0,
        opacity: disabled ? 0.55 : 1,
      }}
      onPointerDown={(e) => {
        if (disabled || e.button !== 0) return;
        longPressedRef.current = false;
        startPosRef.current = { x: e.clientX, y: e.clientY };
        clearPressTimer();
        timerRef.current = window.setTimeout(() => {
          longPressedRef.current = true;
          timerRef.current = null;
          onProbeExit();
        }, 450);
      }}
      onPointerMove={(e) => {
        if (!startPosRef.current || timerRef.current === null) return;
        const dx = Math.abs(e.clientX - startPosRef.current.x);
        const dy = Math.abs(e.clientY - startPosRef.current.y);
        if (dx > 8 || dy > 8) {
          clearPressTimer();
        }
      }}
      onPointerUp={clearPressTimer}
      onPointerCancel={clearPressTimer}
      onPointerLeave={clearPressTimer}
      onContextMenu={(e) => {
        e.preventDefault();
        clearPressTimer();
        if (!disabled) onProbeExit();
      }}
      onClick={() => {
        if (disabled) return;
        if (longPressedRef.current) {
          longPressedRef.current = false;
          return;
        }
        onSelect();
      }}
      onKeyDown={(e) => {
        if (disabled) return;
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onSelect();
        }
      }}
    >
      <RegionOrSemanticLead
        codeOrId={effectiveNodeRegion(node)}
        fallbackName={`${node.name} ${node.sourceBadge} ${providerHint}`}
      />
      <span style={{ width: '12px', flexShrink: 0 }} aria-hidden="true" />
      <span
        style={{
          flex: 1,
          minWidth: 0,
          display: 'flex',
          alignItems: 'center',
        }}
      >
        <span
          className="v-ellipsis tnum"
          style={{
            fontSize: '15px',
            fontWeight: selected ? 500 : 400,
            color: 'var(--text-primary)',
          }}
        >
          {cleanName}
        </span>
        {node.sourceBadge && (
          <span
            className="tnum"
            style={{
              marginLeft: '6px',
              fontSize: '11px',
              color: 'var(--text-muted)',
              whiteSpace: 'nowrap',
              flexShrink: 0,
            }}
          >
            {node.sourceBadge}
          </span>
        )}
        {probingExit ? (
          <span
            className="tnum"
            style={{
              marginLeft: '6px',
              fontSize: '11px',
              color: 'var(--accent)',
              whiteSpace: 'nowrap',
              flexShrink: 0,
            }}
          >
            查询出口…
          </span>
        ) : node.exit?.country ? (
          <span
            className="tnum"
            style={{
              marginLeft: '6px',
              fontSize: '11px',
              fontWeight: 500,
              color: 'var(--accent)',
              whiteSpace: 'nowrap',
              flexShrink: 0,
            }}
          >
            {node.exit.country}
          </span>
        ) : null}
      </span>
      <span style={{ width: '10px', flexShrink: 0 }} aria-hidden="true" />
      <span
        className="tnum"
        style={{
          fontSize: '13px',
          fontWeight: 400,
          color: latencyTextColor(node.latencyMs),
          whiteSpace: 'nowrap',
          flexShrink: 0,
        }}
      >
        {formatLatency(node.latencyMs)}
      </span>
      {selected && (
        <>
          <span style={{ width: '6px', flexShrink: 0 }} aria-hidden="true" />
          <VaneIcons.Check size={16} color="var(--accent)" />
        </>
      )}
    </div>
  );
};

/**
 * Visual proxy-chain builder modeled on Clash Verge's chain mode:
 * tap nodes in order (entry first, exit last), see the ordered hop list,
 * reorder by drag or arrows, remove hops, then save as a reusable Vane group.
 */
const ChainBuilderSheet: React.FC<{
  open: boolean;
  connected: boolean;
  nodes: NodeStatusView[];
  chainTags: string[];
  name: string;
  editing: boolean;
  saving: boolean;
  probingExitTag: string | null;
  onNameChange: (next: string) => void;
  onChainChange: (next: string[]) => void;
  onSave: () => void;
  onDelete: () => void;
  onClose: () => void;
  onProbeExit: (node: NodeStatusView) => void;
}> = ({
  open,
  connected,
  nodes,
  chainTags,
  name,
  editing,
  saving,
  probingExitTag,
  onNameChange,
  onChainChange,
  onSave,
  onDelete,
  onClose,
  onProbeExit,
}) => {
  const [search, setSearch] = useState('');
  const [sourceBadge, setSourceBadge] = useState('__all__');
  const [dragIndex, setDragIndex] = useState<number | null>(null);

  useEffect(() => {
    if (open) {
      setSearch('');
      setSourceBadge('__all__');
      setDragIndex(null);
    }
  }, [open]);

  const nodeByTag = useMemo(() => {
    const map = new Map<string, NodeStatusView>();
    for (const node of nodes) map.set(node.tag.toLowerCase(), node);
    return map;
  }, [nodes]);

  const sourceBadges = useMemo(() => {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const node of nodes) {
      const badge = node.sourceBadge.trim();
      if (badge && !seen.has(badge.toLowerCase())) {
        seen.add(badge.toLowerCase());
        out.push(badge);
      }
    }
    return out;
  }, [nodes]);

  const effectiveSource =
    sourceBadge === '__all__'
      ? '__all__'
      : sourceBadges.find((b) => b.toLowerCase() === sourceBadge.toLowerCase()) ?? '__all__';

  const filteredNodes = useMemo(() => {
    const q = search.trim().toLowerCase();
    return nodes.filter((node) => {
      if (effectiveSource !== '__all__' && node.sourceBadge.toLowerCase() !== effectiveSource.toLowerCase()) {
        return false;
      }
      if (!q) return true;
      return (
        node.name.toLowerCase().includes(q) ||
        node.sourceBadge.toLowerCase().includes(q) ||
        effectiveNodeRegion(node).toLowerCase().includes(q) ||
        node.protocol.toLowerCase().includes(q)
      );
    });
  }, [nodes, search, effectiveSource]);

  const canSave = connected && !saving && chainTags.length >= 2;

  return (
    <BottomSheet
      open={open}
      ariaLabel={editing ? '编辑链式代理' : '链式代理'}
      heightMode="86vh"
      fixedContent
      noPadding
      onClose={onClose}
    >
      <div style={{ padding: '0 18px', flexShrink: 0 }}>
        <div className="v-sheet-bar">
          <h3 className="v-sheet-bar__title v-ellipsis" style={{ flex: 1, minWidth: 0 }}>
            {editing ? '编辑链式代理' : '链式代理'}
          </h3>
          {editing && (
            <button
              type="button"
              className="v-chain-head-btn"
              aria-label="删除链式代理"
              title="删除链式代理"
              disabled={!connected || saving}
              onClick={onDelete}
            >
              <VaneIcons.Trash size={16} color="var(--danger)" />
            </button>
          )}
        </div>

        <div style={{ height: '10px' }} aria-hidden="true" />
        <VaneTextField
          value={name}
          onValueChange={onNameChange}
          label="名称（选填）"
          placeholder="例如：VPS → ISP 家宽"
          height={40}
          disabled={saving}
        />
        <div style={{ height: '10px' }} aria-hidden="true" />
        <div className="v-chain-guide" role="note">
          <span className="v-chain-guide__badge" aria-hidden="true">i</span>
          <div className="v-chain-guide__copy">
            <strong>按顺序点选节点</strong>
            <span>入口在最上，出口在最下。本机 → 入口 → … → 出口 → 目标</span>
          </div>
        </div>
      </div>

      <div className="v-sheet-scroll v-chain-scroll">
        <div className="v-chain-sec-head">
          <span>代理链配置</span>
          <span className="v-chain-sec-hint tnum">{chainTags.length} 个节点</span>
        </div>

        {chainTags.length === 0 ? (
          <div className="v-chain-empty">
            <span>尚未配置代理链</span>
            <span>在下方依次点选入口和出口节点</span>
          </div>
        ) : (
          <div className="v-chain-list" role="list" aria-label="代理链顺序">
            {chainTags.map((tag, idx) => {
              const node = nodeByTag.get(tag.toLowerCase());
              const displayName = node ? stripLeadingFlagEmoji(node.name) : tag;
              return (
                <div
                  key={tag}
                  role="listitem"
                  className={`v-chain-row ${dragIndex === idx ? 'is-dragging' : ''}`}
                  draggable={!saving}
                  onDragStart={(e) => {
                    setDragIndex(idx);
                    e.dataTransfer.effectAllowed = 'move';
                    e.dataTransfer.setData('text/plain', String(idx));
                  }}
                  onDragOver={(e) => {
                    if (dragIndex !== null) e.preventDefault();
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    const raw = e.dataTransfer.getData('text/plain');
                    const from = raw === '' ? dragIndex : Number.parseInt(raw, 10);
                    if (from !== null && Number.isInteger(from)) {
                      onChainChange(moveChainNode(chainTags, from, idx));
                    }
                    setDragIndex(null);
                  }}
                  onDragEnd={() => setDragIndex(null)}
                >
                  <span className="v-chain-handle" title="拖动调整顺序" aria-hidden="true">⋮⋮</span>
                  <span className="v-chain-index tnum" aria-hidden="true">{idx + 1}</span>
                  {node && <RegionFlag region={effectiveNodeRegion(node)} fallbackName={node.name} />}
                  <span className="v-chain-row__main">
                    <span className="v-chain-row__name v-ellipsis">{displayName}</span>
                    <span className="v-chain-row__meta">
                      {node?.protocol && <span className="v-chain-pill">{node.protocol}</span>}
                      {node && node.latencyMs !== undefined && node.latencyMs > 0 && (
                        <span className="tnum" style={{ color: latencyTextColor(node.latencyMs) }}>
                          {formatLatency(node.latencyMs)}
                        </span>
                      )}
                    </span>
                  </span>
                  <span className="v-chain-row__actions">
                    <button
                      type="button"
                      className="v-chain-icon-btn"
                      aria-label={`上移 ${displayName}`}
                      title="上移"
                      disabled={saving || idx === 0}
                      onClick={() => onChainChange(moveChainNode(chainTags, idx, idx - 1))}
                    >
                      ↑
                    </button>
                    <button
                      type="button"
                      className="v-chain-icon-btn"
                      aria-label={`下移 ${displayName}`}
                      title="下移"
                      disabled={saving || idx === chainTags.length - 1}
                      onClick={() => onChainChange(moveChainNode(chainTags, idx, idx + 1))}
                    >
                      ↓
                    </button>
                    <button
                      type="button"
                      className="v-chain-icon-btn v-chain-icon-btn--danger"
                      aria-label={`移除 ${displayName}`}
                      title="移除"
                      disabled={saving}
                      onClick={() => onChainChange(removeChainNode(chainTags, tag))}
                    >
                      <VaneIcons.Trash size={14} color="var(--danger)" />
                    </button>
                  </span>
                </div>
              );
            })}
          </div>
        )}

        <div className="v-chain-status" role="status">
          {chainTags.length < 2
            ? '至少选择 2 个节点：先点入口，再点出口；可继续添加中间跳。'
            : editing
              ? '保存修改后立即重编译核心；顺序为入口 → 中间 → 出口。'
              : '保存后将自动设为当前主出口；需要至少 2 个不同节点。'}
        </div>

        <div className="v-chain-sec-head" style={{ marginTop: '16px' }}>
          <span>点选节点</span>
          <span className="v-chain-sec-hint tnum">{filteredNodes.length} 个可用</span>
        </div>
        <VaneSearchBar
          query={search}
          onQueryChange={setSearch}
          placeholder="搜索节点名称、地区、协议或来源"
          height={38}
        />
        {sourceBadges.length >= 2 && (
          <>
            <div style={{ height: '10px' }} aria-hidden="true" />
            <Segmented<string>
              height={32}
              fullWidth
              ariaLabel="链式代理按来源筛选节点"
              value={effectiveSource}
              onChange={setSourceBadge}
              options={[
                { value: '__all__', label: '全部' },
                ...sourceBadges.map((b) => ({ value: b, label: b })),
              ]}
            />
          </>
        )}
        <div style={{ height: '10px' }} aria-hidden="true" />
        <div className="v-surface" role="listbox" aria-label="链式代理可选节点列表">
          {filteredNodes.length === 0 ? (
            <div style={{ padding: '18px', fontSize: '13px', color: 'var(--text-secondary)' }}>
              {nodes.length > 0 ? '未找到匹配节点，请调整搜索词或来源筛选' : '尚未配置节点源，请先在「配置」中添加并更新订阅'}
            </div>
          ) : (
            filteredNodes.map((node, idx) => {
              const selected = chainTags.some((tag) => tag.toLowerCase() === node.tag.toLowerCase());
              const providerName = node.sourceBadge;
              return (
                <React.Fragment key={node.tag}>
                  {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                  <PureNodeSheetRow
                    node={node}
                    providerHint={providerName}
                    selected={selected}
                    probingExit={probingExitTag === node.tag}
                    disabled={!connected || saving}
                    onProbeExit={() => onProbeExit(node)}
                    onSelect={() => {
                      if (selected) return;
                      onChainChange(appendChainNode(chainTags, node.tag));
                    }}
                  />
                </React.Fragment>
              );
            })
          )}
        </div>
      </div>

      <div className="v-chain-footer">
        <div className="v-chain-actions">
          <VaneButton text="取消" variant="secondary" disabled={saving} onClick={onClose} />
          <VaneButton
            text={saving ? '保存中…' : editing ? '保存修改' : '保存并启用'}
            variant="primary"
            disabled={!canSave}
            onClick={onSave}
          />
        </div>
      </div>
    </BottomSheet>
  );
};

/**
 * 1:1 Android InspectorCompactActionChip (ProxyScreen.kt:2909-2938: 30px height, 8px radius, cardGroove/accent).
 */
const InspectorCompactActionChip: React.FC<{
  text: string;
  tint?: string;
  enabled?: boolean;
  filledAccent?: boolean;
  onClick: () => void;
}> = ({ text, tint = 'var(--text-secondary)', enabled = true, filledAccent = false, onClick }) => (
  <button
    type="button"
    disabled={!enabled}
    className={`v-chip-btn ${filledAccent ? 'is-filled-accent' : ''}`}
    style={filledAccent ? undefined : { color: tint }}
    onClick={onClick}
  >
    {text}
  </button>
);

/**
 * 1:1 Android ProbeVerdictCard (ProxyScreen.kt:2688-2826).
 */
export const ProbeVerdictCard: React.FC<{
  probe: RouteProbeVerdict;
  canRemoveLastMatch: boolean;
  addedRules: string[];
  disabled?: boolean;
  onAddSupplement: (token: string) => void;
  onExempt: (token: string) => void;
  onRestore: (token: string) => void;
}> = ({
  probe,
  canRemoveLastMatch,
  addedRules,
  disabled = false,
  onAddSupplement,
  onExempt,
  onRestore,
}) => {
  const rawMatched = (probe.matchedToken ?? '').split(' (')[0].trim();
  const parenIdx = (probe.matchedToken ?? '').indexOf(' (');
  const sourceTag =
    parenIdx >= 0
      ? (probe.matchedToken ?? '')
          .slice(parenIdx + 2)
          .replace(/\)$/, '')
          .trim()
      : '';

  const matchedLabel = useMemo(() => {
    if (!rawMatched) return '';
    if (rawMatched.includes(':')) {
      const parsed = humanizeRuleToken(rawMatched);
      return sourceTag
        ? `${parsed.display} (${parsed.kindLabel} · ${sourceTag})`
        : `${parsed.display} (${parsed.kindLabel})`;
    }
    return probe.matchedToken ?? '';
  }, [rawMatched, sourceTag, probe.matchedToken]);

  const suggestedRaw = (probe.suggestedToken ?? '').trim();
  const suggestedLabel = useMemo(() => {
    if (!suggestedRaw) return '';
    if (suggestedRaw.includes(':')) {
      const parsed = humanizeRuleToken(suggestedRaw);
      return `${parsed.display} (${parsed.kindLabel})`;
    }
    return suggestedRaw;
  }, [suggestedRaw]);

  const exemptTargetTok = suggestedRaw || rawMatched;
  const isOnlyCustomMatch =
    !canRemoveLastMatch &&
    addedRules.some((r) => r.toLowerCase() === exemptTargetTok.toLowerCase());
  const restoreTargetTok = rawMatched || suggestedRaw;

  return (
    <div className="v-surface">
      <div
        style={{
          minHeight: '54px',
          padding: '10px 12px 10px 16px',
          display: 'flex',
          alignItems: 'center',
          gap: '10px',
        }}
      >
        <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: '2px' }}>
          {probe.status === 'matched' ? (
            <>
              <div
                className="tnum"
                style={{ fontSize: '14px', fontWeight: 500, color: 'var(--connected-text)' }}
              >
                已包含在本规则内
              </div>
              {matchedLabel && (
                <div
                  className="v-ellipsis tnum"
                  style={{ fontSize: '12px', color: 'var(--text-muted)' }}
                >
                  {`命中 ${matchedLabel}`}
                </div>
              )}
            </>
          ) : probe.status === 'excluded' ? (
            <>
              <div
                className="tnum"
                style={{ fontSize: '14px', fontWeight: 500, color: 'var(--warning)' }}
              >
                已从本规则豁免
              </div>
              {matchedLabel && (
                <div
                  className="v-ellipsis tnum"
                  style={{ fontSize: '12px', color: 'var(--text-muted)' }}
                >
                  {`豁免项 ${matchedLabel}`}
                </div>
              )}
            </>
          ) : (
            <>
              <div
                className="tnum"
                style={{ fontSize: '14px', fontWeight: 500, color: 'var(--text-primary)' }}
              >
                未包含在本规则内
              </div>
              <div
                className="v-ellipsis tnum"
                style={{ fontSize: '12px', color: 'var(--text-muted)' }}
              >
                {suggestedLabel
                  ? `可按 ${suggestedLabel} 补充进本组`
                  : '输入完整域名、网段或包名即可补充'}
              </div>
            </>
          )}
        </div>

        {probe.status === 'matched' && exemptTargetTok && !isOnlyCustomMatch && (
          <InspectorCompactActionChip
            text="豁免"
            tint="var(--warning)"
            enabled={!disabled}
            onClick={() => onExempt(exemptTargetTok)}
          />
        )}
        {probe.status === 'excluded' && restoreTargetTok && (
          <InspectorCompactActionChip
            text="恢复"
            tint="var(--accent)"
            enabled={!disabled}
            onClick={() => onRestore(restoreTargetTok)}
          />
        )}
        {probe.status !== 'matched' && probe.status !== 'excluded' && suggestedRaw && (
          <InspectorCompactActionChip
            text="+ 补充"
            filledAccent
            enabled={!disabled}
            onClick={() => onAddSupplement(suggestedRaw)}
          />
        )}
      </div>
    </div>
  );
};

type GroupEditorScope = 'include' | 'exclude' | 'pin';

type PickerState =
  | { open: false }
  | { open: true; kind: 'group'; groupId: string }
  | { open: true; kind: 'route'; routeIndex: number };

interface StrategyRowOption {
  id: string;
  label: string;
  subtitle?: string;
  editableGroup?: GroupView;
  leadCodeOrId: string;
  leadFallbackName: string;
}

export const ProxyPage: React.FC<{
  snapshot?: SnapshotView;
  connected: boolean;
  takeoverTransitioning?: boolean;
  onSnapshot: (next: SnapshotView) => void;
  onToggleTakeover?: (next: boolean) => void;
  onChangeMethod?: (next: TakeoverMethod) => void;
  onChangeMode?: (next: RoutingMode) => void;
  onOpenYaml: () => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({
  snapshot,
  connected,
  takeoverTransitioning = false,
  onSnapshot,
  onToggleTakeover,
  onChangeMethod,
  onChangeMode,
  onToast,
}) => {
  // OutboundSelectionSheet state (Screens 03 & 11 & C2)
  const [picker, setPicker] = useState<PickerState>({ open: false });
  const [pickerSearch, setPickerSearch] = useState<string>('');
  const [pickerSourceBadge, setPickerSourceBadge] = useState<string>('__all__');
  const [probingLatency, setProbingLatency] = useState<boolean>(false);
  const [probingExitTag, setProbingExitTag] = useState<string | null>(null);
  const nodesHeaderRef = useRef<HTMLDivElement | null>(null);
  const nodeRowRefs = useRef<Map<string, HTMLDivElement>>(new Map());

  // AddRouteBottomSheet state (Screen 04)
  const [addRouteOpen, setAddRouteOpen] = useState<boolean>(false);
  const [quickInput, setQuickInput] = useState<string>('');
  const [quickTarget, setQuickTarget] = useState<string>('proxy');
  const [routeKind, setRouteKind] = useState<RouteKind>('suffix');

  // OutboundGroupEditorSheet state (Screens 06 & 07 & C3)
  const [groupEditor, setGroupEditor] = useState<{
    open: boolean;
    editingGroup: GroupView | null;
    name: string;
    scope: GroupEditorScope;
    selectedTags: Set<string>;
    sourceBadge: string;
    saving: boolean;
  }>({
    open: false,
    editingGroup: null,
    name: '',
    scope: 'include',
    selectedTags: new Set(),
    sourceBadge: '__all__',
    saving: false,
  });

  // Visual chain builder (Clash Verge-style ordered entry → … → exit picker).
  const [chainEditor, setChainEditor] = useState<{
    open: boolean;
    editingGroup: GroupView | null;
    name: string;
    tags: string[];
    saving: boolean;
  }>({
    open: false,
    editingGroup: null,
    name: '',
    tags: [],
    saving: false,
  });

  // RuleInspectorSheet state (Screens 08, 09, 18 & C4)
  const [inspectingRouteIdx, setInspectingRouteIdx] = useState<number | null>(null);
  const [inspectQuery, setInspectQuery] = useState<string>('');
  const [inspectView, setInspectView] = useState<RouteInspectView | null>(null);
  const [inspectLoading, setInspectLoading] = useState<boolean>(false);
  const [showManualAdd, setShowManualAdd] = useState<boolean>(false);
  const [manualMode, setManualMode] = useState<'add' | 'exclude'>('add');
  const [manualKind, setManualKind] = useState<ManualOverrideKind>('suffix');
  const [manualInput, setManualInput] = useState<string>('');

  const groups = snapshot?.groups ?? [];
  const nodes = snapshot?.nodes ?? [];
  const routes = snapshot?.routes ?? [];
  const providers = snapshot?.providers ?? [];
  const warnings = snapshot?.warnings ?? [];

  const takeoverEnabled = snapshot?.local.takeoverEnabled ?? false;
  const takeoverMethod: TakeoverMethod = snapshot?.local.takeoverMethod ?? 'system-proxy';
  const routingMode: RoutingMode = snapshot?.local.mode ?? 'rule';
  const mixedPort = snapshot?.local.mixedPort ?? 17890;

  const mainSummary = useMemo(
    () => resolveActiveOutboundSummary(snapshot, 'proxy'),
    [snapshot],
  );

  // Extra manual selector groups surfaced on HeroConnectionCard (1:1 Android extraSelectorGroups)
  const heroCustomGroups = useMemo(
    () =>
      groups.filter(
        (g) =>
          g.id !== 'proxy' &&
          (g.type === 'selector' || g.type === 'select') &&
          !isPinnedSingleNodeGroup(g),
      ),
    [groups],
  );

  const activeSources = useMemo(
    () => computeActiveSources(providers, snapshot?.config, nodes),
    [providers, snapshot?.config, nodes],
  );

  const activeSourceBadges = useMemo(() => {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const s of activeSources) {
      const b = s.badge.trim();
      if (b && !seen.has(b.toLowerCase())) {
        seen.add(b.toLowerCase());
        out.push(b);
      }
    }
    return out;
  }, [activeSources]);

  const effectivePickerSourceBadge = useMemo(() => {
    if (pickerSourceBadge === '__all__') return '__all__';
    return (
      activeSourceBadges.find((b) => b.toLowerCase() === pickerSourceBadge.toLowerCase()) ??
      '__all__'
    );
  }, [pickerSourceBadge, activeSourceBadges]);

  const pickerSelectorGroup: GroupView | undefined = useMemo(() => {
    if (!picker.open || picker.kind !== 'group') return undefined;
    return (
      groups.find((g) => g.id.toLowerCase() === picker.groupId.toLowerCase()) ??
      groups.find((g) => g.id.toLowerCase() === 'proxy')
    );
  }, [picker, groups]);

  const pickerRoute: RouteView | undefined = useMemo(() => {
    if (!picker.open || picker.kind !== 'route') return undefined;
    return routes[picker.routeIndex];
  }, [picker, routes]);

  const pickerCurrentSelectedId = useMemo(() => {
    if (!picker.open) return 'auto';
    if (picker.kind === 'route') {
      if (!pickerRoute) return 'proxy';
      if (pickerRoute.action.toLowerCase() === 'reject') return 'block';
      return pickerRoute.configuredTarget || 'proxy';
    }
    const gid = pickerSelectorGroup?.id ?? picker.groupId;
    return (
      pickerSelectorGroup?.selected ||
      snapshot?.local.selected?.[gid] ||
      (gid === 'proxy' ? snapshot?.local.mainOutbound || 'auto' : pickerSelectorGroup?.members?.[0] || '')
    );
  }, [picker, pickerRoute, pickerSelectorGroup, snapshot]);

  const pickerSheetTitle = useMemo(() => {
    if (!picker.open) return '选择主出口';
    if (picker.kind === 'route') return '选择分流目标';
    const gName = stripLeadingFlagEmoji(pickerSelectorGroup?.name || '主出口') || '主出口';
    return gName.startsWith('选择') ? gName : `选择${gName}`;
  }, [picker, pickerSelectorGroup]);

  const pickerCustomGroupOptions: StrategyRowOption[] = useMemo(() => {
    if (!picker.open) return [];
    const selectorMembers =
      picker.kind === 'group' ? new Set(pickerSelectorGroup?.members ?? []) : new Set<string>();
    const restrict = picker.kind === 'group' && selectorMembers.size > 0;
    const selGroupIdLower = (pickerSelectorGroup?.id ?? '').toLowerCase();

    const seen = new Set<string>();
    const out: StrategyRowOption[] = [];
    for (const g of groups) {
      const idLower = g.id.toLowerCase();
      if (g.builtin || idLower === 'proxy' || idLower === 'auto' || idLower === selGroupIdLower) {
        continue;
      }
      if (restrict && selGroupIdLower !== 'proxy' && !selectorMembers.has(g.id)) {
        continue;
      }
      if (seen.has(idLower)) continue;
      seen.add(idLower);

      const pinnedTag = isPinnedSingleNodeGroup(g)
        ? g.members?.[0]?.trim() || g.configuredNodes?.[0]?.trim() || ''
        : '';
      const pinnedNode = pinnedTag
        ? nodes.find(
            (n) =>
              n.tag.toLowerCase() === pinnedTag.toLowerCase() ||
              n.id.toLowerCase() === pinnedTag.toLowerCase(),
          )
        : undefined;
      const pinnedProvName = pinnedNode
        ? (providers.find((p) => p.id === pinnedNode.sourceId)?.name ?? '')
        : '';

      out.push({
        id: g.id,
        label: stripLeadingFlagEmoji(g.name || g.id),
        subtitle: formatStrategyGroupSubtitle(g, snapshot),
        editableGroup: g,
        leadCodeOrId: pinnedNode ? effectiveNodeRegion(pinnedNode) : g.id,
        leadFallbackName: pinnedNode
          ? `${pinnedNode.name} ${pinnedNode.sourceBadge} ${pinnedProvName}`
          : g.name,
      });
    }
    return out;
  }, [picker, pickerSelectorGroup, groups, nodes, providers, snapshot]);

  const pickerIsAutoSelected = pickerCurrentSelectedId.toLowerCase() === 'auto';
  const pickerIsCustomGroupSelected = useMemo(
    () =>
      pickerCustomGroupOptions.some(
        (opt) => opt.id.toLowerCase() === pickerCurrentSelectedId.toLowerCase(),
      ),
    [pickerCustomGroupOptions, pickerCurrentSelectedId],
  );

  const pickerPinnedSingleNode: NodeStatusView | undefined = useMemo(() => {
    if (!picker.open || picker.kind !== 'group' || pickerIsAutoSelected || pickerIsCustomGroupSelected) {
      return undefined;
    }
    return nodes.find(
      (n) =>
        n.tag.toLowerCase() === pickerCurrentSelectedId.toLowerCase() ||
        n.id.toLowerCase() === pickerCurrentSelectedId.toLowerCase(),
    );
  }, [picker, pickerIsAutoSelected, pickerIsCustomGroupSelected, nodes, pickerCurrentSelectedId]);

  const pickerPrimaryFlowOptions: StrategyRowOption[] = useMemo(() => {
    if (!picker.open) return [];
    if (picker.kind === 'route') {
      return [
        { id: 'proxy', label: '主出口', leadCodeOrId: 'proxy', leadFallbackName: '主出口' },
        { id: 'direct', label: '直连', leadCodeOrId: 'direct', leadFallbackName: '直连' },
        { id: 'block', label: '拦截', leadCodeOrId: 'block', leadFallbackName: '拦截' },
      ];
    }

    const members = new Set(pickerSelectorGroup?.members ?? []);
    const restrict = members.size > 0 && (pickerSelectorGroup?.id ?? '').toLowerCase() !== 'proxy';
    const items: StrategyRowOption[] = [];

    if (!restrict || members.has('auto')) {
      const autoGrp = groups.find((g) => g.id.toLowerCase() === 'auto');
      const autoWinTag = autoGrp?.node || autoGrp?.selected || '';
      const autoWinLabel = autoWinTag ? humanizeOutboundName(snapshot, autoWinTag) : '';
      items.push({
        id: 'auto',
        label: '自动选择',
        subtitle:
          autoWinLabel && autoWinLabel !== '自动选择'
            ? `按延迟自动切换 · 当前 ${autoWinLabel}`
            : '按延迟在可用节点间自动切换',
        leadCodeOrId: 'auto',
        leadFallbackName: '自动选择',
      });
    }

    const pinnedProvName = pickerPinnedSingleNode
      ? (providers.find((p) => p.id === pickerPinnedSingleNode.sourceId)?.name ?? '')
      : '';
    const pinSubtitle = pickerPinnedSingleNode
      ? `当前锁定：${stripLeadingFlagEmoji(pickerPinnedSingleNode.name)}${
          pickerPinnedSingleNode.latencyMs && pickerPinnedSingleNode.latencyMs > 0
            ? ` · ${Math.round(pickerPinnedSingleNode.latencyMs)} ms`
            : ''
        }`
      : '在下方列表点选任意节点即可锁定';

    items.push({
      id: 'pin',
      label: '固定单节点',
      subtitle: pinSubtitle,
      leadCodeOrId: pickerPinnedSingleNode ? effectiveNodeRegion(pickerPinnedSingleNode) : 'pin',
      leadFallbackName: pickerPinnedSingleNode
        ? `${pickerPinnedSingleNode.name} ${pickerPinnedSingleNode.sourceBadge} ${pinnedProvName}`
        : '',
    });

    return items;
  }, [picker, pickerSelectorGroup, groups, snapshot, pickerPinnedSingleNode, providers]);

  const filteredPickerNodes = useMemo(() => {
    const allowedSet =
      picker.open &&
      picker.kind === 'group' &&
      pickerSelectorGroup &&
      pickerSelectorGroup.id.toLowerCase() !== 'proxy' &&
      (pickerSelectorGroup.members?.length ?? 0) > 0
        ? new Set(pickerSelectorGroup.members)
        : null;

    const q = pickerSearch.trim().toLowerCase();
    return nodes.filter((node) => {
      const inGroup = !allowedSet || allowedSet.has(node.tag) || allowedSet.has(node.id);
      const matchesSource =
        effectivePickerSourceBadge === '__all__' ||
        node.sourceBadge.toLowerCase() === effectivePickerSourceBadge.toLowerCase();
      const matchesQuery =
        !q ||
        node.name.toLowerCase().includes(q) ||
        node.sourceBadge.toLowerCase().includes(q) ||
        effectiveNodeRegion(node).toLowerCase().includes(q);
      return inGroup && matchesSource && matchesQuery;
    });
  }, [nodes, picker, pickerSelectorGroup, effectivePickerSourceBadge, pickerSearch]);

  // RuleInspectorSheet active route & 80-item unpacked inspection (ProxyScreen.kt:2150)
  const inspectingRoute: RouteView | undefined =
    inspectingRouteIdx !== null ? routes[inspectingRouteIdx] : undefined;

  useEffect(() => {
    if (inspectingRouteIdx === null || !inspectingRoute || !connected) {
      setInspectView(null);
      setInspectLoading(false);
      return;
    }
    let cancelled = false;
    const q = inspectQuery.trim();
    const delayMs = q && inspectView ? 110 : 0;
    const timer = window.setTimeout(() => {
      setInspectLoading((prev) => prev || inspectView === null);
      void backend
        .inspectRoute(inspectingRoute.index, q, 80)
        .then((res) => {
          if (!cancelled && res) setInspectView(res);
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

  const routeCustomGroups = useMemo(
    () =>
      groups.filter(
        (g) =>
          !g.builtin &&
          g.id.toLowerCase() !== 'proxy' &&
          g.id.toLowerCase() !== 'auto' &&
          (g.members?.length ?? 0) > 0,
      ),
    [groups],
  );

  // --- Sheet Openers ---

  const openPickerForGroup = (groupId: string) => {
    setInspectingRouteIdx(null);
    setPickerSearch('');
    setPickerSourceBadge('__all__');
    setPicker({ open: true, kind: 'group', groupId });
  };

  const openPickerForRoute = (route: RouteView) => {
    setInspectingRouteIdx(null);
    setPickerSearch('');
    setPickerSourceBadge('__all__');
    setPicker({ open: true, kind: 'route', routeIndex: route.index });
  };

  const openRuleInspector = (route: RouteView) => {
    setPicker({ open: false });
    setInspectingRouteIdx(route.index);
    setInspectQuery('');
    setInspectView(null);
    setInspectLoading(true);
    setShowManualAdd(false);
    setManualMode('add');
    setManualKind('suffix');
    setManualInput('');
  };

  const openAddRouteSheet = () => {
    setQuickInput('');
    setQuickTarget('proxy');
    setRouteKind('suffix');
    setAddRouteOpen(true);
  };

  // --- Backend Actions (1:1 VaneViewModel.kt Toast & Sheet Dismissal Contracts) ---

  const handleSelectTarget = async (groupId: string, targetId: string) => {
    if (!snapshot || !connected) return;
    setPicker({ open: false });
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
      onToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleRouteTargetChange = async (route: RouteView, nextTarget: string) => {
    if (!snapshot || !connected) return;
    setPicker({ open: false });
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    if (optimistic.routes[route.index]) {
      optimistic.routes[route.index].configuredTarget = nextTarget;
      optimistic.routes[route.index].effectiveTarget = nextTarget;
      optimistic.routes[route.index].action = nextTarget === 'block' ? 'reject' : 'route';
      optimistic.routes[route.index].degraded = false;
    }
    onSnapshot(optimistic);

    try {
      const updated = await backend.setRouteTarget(route.index, nextTarget);
      onSnapshot(updated);
    } catch (err) {
      onSnapshot(prev);
      onToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleRemoveRoute = async (routeIndex: number) => {
    if (!snapshot || !connected) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    optimistic.routes = optimistic.routes
      .filter((_, idx) => idx !== routeIndex)
      .map((r, idx) => ({ ...r, index: idx }));
    setPicker({ open: false });
    if (inspectingRouteIdx === routeIndex) {
      setInspectingRouteIdx(null);
    }
    onSnapshot(optimistic);

    try {
      const updated = await backend.removeRoute(routeIndex);
      onSnapshot(updated);
    } catch (err) {
      onSnapshot(prev);
      onToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleQuickAddRoute = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    if (!snapshot || !connected) return;
    const tokens = buildRouteTokens(quickInput, routeKind);
    if (tokens.length === 0) {
      onToast('请填写匹配规则（如 domain:claude.ai）', true);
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
      onToast('已写入分流规则并保留注释');
    } catch (err) {
      onSnapshot(prev);
      setQuickInput(savedInput);
      onToast(err instanceof Error ? err.message : String(err), true);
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
    } catch (err) {
      onToast(err instanceof Error ? err.message : String(err), true);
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
      if (info.ip) {
        const loc = [info.country, info.colo].filter(Boolean).join(' · ');
        onToast(`出口 ${info.ip}${loc ? ` (${loc})` : ''}`);
      }
    } catch (err) {
      onToast(err instanceof Error ? err.message : String(err), true);
    } finally {
      setProbingExitTag(null);
    }
  };

  // --- OutboundGroupEditorSheet Handlers (Screens 06 & 07) ---

  const openCreateChainSheet = () => {
    setPicker({ open: false });
    setChainEditor({
      open: true,
      editingGroup: null,
      name: '',
      tags: [],
      saving: false,
    });
  };

  const openEditChainSheet = (grp: GroupView) => {
    const refs =
      grp.members && grp.members.length > 0
        ? grp.members
        : grp.configuredNodes && grp.configuredNodes.length > 0
          ? grp.configuredNodes
          : [];
    const resolved: string[] = [];
    for (const ref of refs) {
      const lower = ref.trim().toLowerCase();
      if (!lower) continue;
      const node = nodes.find(
        (n) =>
          n.tag.toLowerCase() === lower ||
          n.id.toLowerCase() === lower ||
          n.name.toLowerCase() === lower,
      );
      const tag = node?.tag ?? ref.trim();
      if (!resolved.some((item) => item.toLowerCase() === tag.toLowerCase())) {
        resolved.push(tag);
      }
    }
    const rawName = stripLeadingFlagEmoji(grp.name || '');
    setPicker({ open: false });
    setChainEditor({
      open: true,
      editingGroup: grp,
      name: rawName && rawName !== grp.id ? rawName : '',
      tags: resolved,
      saving: false,
    });
  };

  const openCreateGroupSheet = () => {
    setGroupEditor({
      open: true,
      editingGroup: null,
      name: '',
      scope: 'include',
      selectedTags: new Set(),
      sourceBadge: '__all__',
      saving: false,
    });
  };

  const openEditGroupSheet = (grp: GroupView) => {
    if ((grp.type ?? '').toLowerCase() === 'chain') {
      openEditChainSheet(grp);
      return;
    }
    const pinned = isPinnedSingleNodeGroup(grp);
    const scope: GroupEditorScope = pinned
      ? 'pin'
      : (grp.mode ?? '').toLowerCase() === 'exclude'
        ? 'exclude'
        : 'include';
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
      selectedTags: initialTags,
      sourceBadge: '__all__',
      saving: false,
    });
  };

  const effectiveEditorSourceBadge = useMemo(() => {
    if (groupEditor.sourceBadge === '__all__') return '__all__';
    return (
      activeSourceBadges.find(
        (b) => b.toLowerCase() === groupEditor.sourceBadge.toLowerCase(),
      ) ?? '__all__'
    );
  }, [groupEditor.sourceBadge, activeSourceBadges]);

  const editorFilteredNodes = useMemo(() => {
    if (effectiveEditorSourceBadge === '__all__') return nodes;
    return nodes.filter(
      (n) => n.sourceBadge.toLowerCase() === effectiveEditorSourceBadge.toLowerCase(),
    );
  }, [nodes, effectiveEditorSourceBadge]);

  const editorExcludesAll =
    groupEditor.scope === 'exclude' &&
    nodes.length > 0 &&
    nodes.every((n) => groupEditor.selectedTags.has(n.tag));

  const canSaveGroup =
    connected &&
    groupEditor.name.trim().length > 0 &&
    groupEditor.selectedTags.size > 0 &&
    !editorExcludesAll &&
    !groupEditor.saving;

  const handleSaveGroupEditor = async () => {
    if (!canSaveGroup) return;
    const cleanName = groupEditor.name.trim();
    const orderedTags = nodes
      .filter((n) => groupEditor.selectedTags.has(n.tag))
      .map((n) => n.tag);
    const isPin = groupEditor.scope === 'pin';
    const finalType = isPin ? 'select' : 'auto';
    const finalMode = isPin ? 'include' : groupEditor.scope;
    const finalNodes = isPin ? orderedTags.slice(0, 1) : orderedTags;

    setGroupEditor((prev) => ({ ...prev, saving: true }));
    try {
      const updated = await backend.upsertOutboundGroup({
        id: groupEditor.editingGroup?.id ?? '',
        name: cleanName,
        type: finalType,
        mode: finalMode,
        nodes: finalNodes,
      });
      onSnapshot(updated);
      setGroupEditor((prev) => ({ ...prev, open: false, saving: false }));
      onToast(`已保存策略组「${cleanName}」`);
    } catch (err) {
      setGroupEditor((prev) => ({ ...prev, saving: false }));
      onToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleDeleteGroup = async (grp: GroupView) => {
    if (!connected || grp.builtin || groupEditor.saving) return;
    setGroupEditor((prev) => ({ ...prev, saving: true }));
    try {
      const updated = await backend.removeOutboundGroup(grp.id);
      onSnapshot(updated);
      if (picker.open && picker.kind === 'group' && picker.groupId === grp.id) {
        setPicker({ open: true, kind: 'group', groupId: 'proxy' });
      }
      setGroupEditor((prev) => ({ ...prev, open: false, saving: false }));
      onToast('已删除策略组');
    } catch (err) {
      setGroupEditor((prev) => ({ ...prev, saving: false }));
      onToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleSaveChainEditor = async () => {
    if (!connected || chainEditor.saving || chainEditor.tags.length < 2) return;
    const snapshotAtSave = chainEditor;
    const nodeByTag = new Map(nodes.map((node) => [node.tag, node]));
    const derivedName = snapshotAtSave.tags
      .map((tag) => {
        const node = nodeByTag.get(tag);
        return stripLeadingFlagEmoji(node?.name || tag);
      })
      .join(' → ')
      .slice(0, 80);
    const cleanName = snapshotAtSave.name.trim() || derivedName || '链式代理';
    const id =
      snapshotAtSave.editingGroup?.id ||
      nextChainGroupId([
        ...groups.map((group) => group.id),
        ...(snapshot?.config.outbounds ?? []).map((group) => group.id),
      ]);
    setChainEditor((prev) => ({ ...prev, saving: true }));
    try {
      const saved = await backend.upsertOutboundGroup({
        id,
        name: cleanName,
        type: 'chain',
        nodes: [...snapshotAtSave.tags],
      });
      if (!snapshotAtSave.editingGroup) {
        try {
          const activated = await backend.selectOutbound('proxy', id);
          onSnapshot(activated);
          onToast('已保存并启用链式代理');
        } catch (activateErr) {
          onSnapshot(saved);
          onToast(
            `链式代理已保存，但切换主出口失败：${activateErr instanceof Error ? activateErr.message : String(activateErr)}`,
            true,
          );
        }
      } else {
        onSnapshot(saved);
        onToast('已保存链式代理');
      }
      setChainEditor((prev) => ({ ...prev, open: false, saving: false }));
    } catch (err) {
      setChainEditor((prev) => ({ ...prev, saving: false }));
      onToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleDeleteChainGroup = async () => {
    const grp = chainEditor.editingGroup;
    if (!connected || !grp || grp.builtin || chainEditor.saving) return;
    setChainEditor((prev) => ({ ...prev, saving: true }));
    try {
      const updated = await backend.removeOutboundGroup(grp.id);
      onSnapshot(updated);
      setChainEditor((prev) => ({ ...prev, open: false, saving: false }));
      onToast('已删除链式代理');
    } catch (err) {
      setChainEditor((prev) => ({ ...prev, saving: false }));
      onToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  // --- RuleInspectorSheet Mutations (Screens 08, 09, 18) ---

  const inspectingAddedRules = useMemo(
    () =>
      (inspectingRoute?.match ?? []).filter((raw) => {
        const k = raw.split(':')[0]?.trim().toLowerCase() ?? '';
        return k !== 'ruleset' && k !== 'geosite' && k !== 'geoip';
      }),
    [inspectingRoute?.match],
  );

  const inspectingExcludedRules = inspectingRoute?.exclude ?? [];

  const applyRouteRulesMutation = async (
    route: RouteView,
    nextMatch: string[],
    nextExclude: string[],
    toastMsg: string,
  ) => {
    if (!connected || !snapshot) return;
    if (nextMatch.length === 0) {
      onToast('至少需要保留 1 项匹配条件', true);
      return;
    }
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
      if (toastMsg) onToast(toastMsg);
    } catch (err) {
      onSnapshot(prev);
      onToast(err instanceof Error ? err.message : String(err), true);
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
    const friendly = humanizeRuleToken(tok).display;
    void applyRouteRulesMutation(route, nextMatch, nextExclude, `已补充 ${friendly}`);
  };

  const handleRemoveSupplement = (route: RouteView, rawToken: string) => {
    if (route.match.length <= 1) return;
    const nextMatch = route.match.filter((m) => m.toLowerCase() !== rawToken.toLowerCase());
    if (nextMatch.length === 0) return;
    const friendly = humanizeRuleToken(rawToken).display;
    void applyRouteRulesMutation(
      route,
      nextMatch,
      route.exclude ?? [],
      `已移除补充项 ${friendly}`,
    );
  };

  const handleExemptToken = (route: RouteView, rawToken: string) => {
    const tok = rawToken.split(' (')[0].trim();
    if (!tok) return;
    const isAdded = inspectingAddedRules.some((m) => m.toLowerCase() === tok.toLowerCase());
    if (isAdded && route.match.length > 1) {
      handleRemoveSupplement(route, tok);
      return;
    }
    const curEx = route.exclude ?? [];
    if (curEx.some((ex) => ex.toLowerCase() === tok.toLowerCase())) return;
    const friendly = humanizeRuleToken(tok).display;
    void applyRouteRulesMutation(route, route.match, [...curEx, tok], `已豁免 ${friendly}`);
  };

  const handleRestoreExempt = (route: RouteView, rawToken: string) => {
    const tok = rawToken.trim();
    const clean = tok.split(' (')[0].trim();
    const curEx = route.exclude ?? [];
    const nextExclude = curEx.filter(
      (ex) => ex.toLowerCase() !== tok.toLowerCase() && ex.toLowerCase() !== clean.toLowerCase(),
    );
    if (nextExclude.length === curEx.length) return;
    const friendly = humanizeRuleToken(clean).display;
    void applyRouteRulesMutation(route, route.match, nextExclude, `已恢复 ${friendly}`);
  };

  const handleManualOverrideConfirm = () => {
    if (!inspectingRoute || !manualInput.trim()) return;
    const tokens = buildRouteTokens(manualInput, manualKind);
    if (tokens.length === 0) return;
    if (manualMode === 'add') {
      const seen = new Set(inspectingRoute.match.map((m) => m.toLowerCase()));
      const mergedMatch = [...inspectingRoute.match];
      for (const t of tokens) {
        if (!seen.has(t.toLowerCase())) {
          seen.add(t.toLowerCase());
          mergedMatch.push(t);
        }
      }
      const addSet = new Set(tokens.map((t) => t.toLowerCase()));
      const cleanedExcl = (inspectingRoute.exclude ?? []).filter(
        (ex) => !addSet.has(ex.toLowerCase()),
      );
      setManualInput('');
      setShowManualAdd(false);
      void applyRouteRulesMutation(inspectingRoute, mergedMatch, cleanedExcl, '已补充进本组');
    } else {
      const curEx = inspectingRoute.exclude ?? [];
      const seen = new Set(curEx.map((ex) => ex.toLowerCase()));
      const mergedExcl = [...curEx];
      for (const t of tokens) {
        if (!seen.has(t.toLowerCase())) {
          seen.add(t.toLowerCase());
          mergedExcl.push(t);
        }
      }
      setManualInput('');
      setShowManualAdd(false);
      void applyRouteRulesMutation(
        inspectingRoute,
        inspectingRoute.match,
        mergedExcl,
        '已加入本组豁免',
      );
    }
  };

  // --- Derived Inspector & Picker Subtitles ---

  const heroTitle = !connected
    ? '核心未连接'
    : takeoverTransitioning
      ? '正在切换…'
      : takeoverEnabled
        ? '已连接'
        : '未连接';

  const inspectingSummary = useMemo(
    () =>
      inspectingRoute
        ? summarizeRouteMatch(inspectingRoute.match, inspectingRoute.exclude)
        : null,
    [inspectingRoute],
  );

  const inspectorHeaderSubtitle = useMemo(() => {
    if (!inspectingRoute) return '';
    const total = inspectView?.builtinTotal ?? 0;
    if (inspectLoading && total === 0) return '';
    if (total > 0) {
      const effective = Math.max(0, total + inspectingAddedRules.length - inspectingExcludedRules.length);
      return `${effective} 条规则`;
    }
    return inspectingAddedRules.length > 0 ? `${inspectingAddedRules.length} 条规则` : '';
  }, [
    inspectingRoute,
    inspectView?.builtinTotal,
    inspectLoading,
    inspectingAddedRules.length,
    inspectingExcludedRules.length,
  ]);

  const pickerRouteSummary = useMemo(
    () => (pickerRoute ? summarizeRouteMatch(pickerRoute.match, pickerRoute.exclude) : null),
    [pickerRoute],
  );

  const showSelectionSheet = !groupEditor.open && !chainEditor.open && !inspectingRoute && picker.open;
  const showInspectorSheet = !groupEditor.open && !chainEditor.open && Boolean(inspectingRoute);

  return (
    <div className="v-page-col">
      <div className="v-split v-split--proxy">
        <div className="v-split__col">
          {/* ProxyScreen.kt:409-425 WarningsBanner (only on ProxyPage, max 3 items, no extra prefix) */}
          {connected && warnings.length > 0 && (
            <div className="v-warnings-banner" role="status">
              {warnings.slice(0, 3).map((w, idx) => (
                <div key={`${idx}-${w}`} className="v-warnings-banner__item">
                  {w}
                </div>
              ))}
            </div>
          )}

          {/* Card 1: HeroConnectionCard (1:1 ProxyScreen.kt:447-600) */}
          <div className="v-surface v-hero-card">
            <div className="v-hero-head">
              <div style={{ minWidth: 0, flex: 1 }}>
                <h1
                  className={`v-hero-title v-ellipsis ${
                    takeoverTransitioning
                      ? 'is-transitioning'
                      : connected && takeoverEnabled
                        ? 'is-connected'
                        : ''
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
                disabled={!connected || takeoverTransitioning}
                ariaLabel="代理总开关"
                onChange={(next) => onToggleTakeover?.(next)}
              />
            </div>

            <VaneInsetDivider startIndent={20} endIndent={20} />
            <button
              type="button"
              className="v-outbound-row"
              onClick={() => openPickerForGroup('proxy')}
            >
              <span className="v-outbound-row__title">主出口</span>
              <span className="v-outbound-row__right">
                {mainSummary.flagIso !== 'OTHER' && <RegionFlag region={mainSummary.flagIso} />}
                <span className="v-outbound-row__target v-ellipsis">{mainSummary.optionLabel}</span>
                {mainSummary.latencyMs > 0 && (
                  <span
                    className="v-outbound-row__lat tnum"
                    style={{ color: latencyTextColor(mainSummary.latencyMs) }}
                  >
                    {`· ${formatLatency(mainSummary.latencyMs)}`}
                  </span>
                )}
                <span className="v-outbound-row__chev">
                  <ChevronRight size={16} />
                </span>
              </span>
            </button>

            {heroCustomGroups.map((grp) => {
              const summary = resolveActiveOutboundSummary(snapshot, grp.id);
              return (
                <React.Fragment key={grp.id}>
                  <VaneInsetDivider startIndent={20} endIndent={20} />
                  <button
                    type="button"
                    className="v-outbound-row"
                    onClick={() => openPickerForGroup(grp.id)}
                  >
                    <span className="v-outbound-row__title v-ellipsis">
                      {stripLeadingFlagEmoji(grp.name || grp.id)}
                    </span>
                    <span className="v-outbound-row__right">
                      {summary.flagIso !== 'OTHER' && <RegionFlag region={summary.flagIso} />}
                      <span className="v-outbound-row__target v-ellipsis">
                        {summary.optionLabel}
                      </span>
                      {summary.latencyMs > 0 && (
                        <span
                          className="v-outbound-row__lat tnum"
                          style={{ color: latencyTextColor(summary.latencyMs) }}
                        >
                          {`· ${formatLatency(summary.latencyMs)}`}
                        </span>
                      )}
                      <span className="v-outbound-row__chev">
                        <ChevronRight size={16} />
                      </span>
                    </span>
                  </button>
                </React.Fragment>
              );
            })}

            <VaneInsetDivider startIndent={20} endIndent={20} />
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

          {/* Card 2: Real-time 5-minute Throughput Sparkline Card */}
          <TrafficSparklineCard
            initialHistory={snapshot?.traffic.history}
            initialTodayUp={snapshot?.traffic.todayUp ?? 0}
            initialTodayDown={snapshot?.traffic.todayDown ?? 0}
            initialSessionUp={snapshot?.traffic.sessionUp ?? 0}
            initialSessionDown={snapshot?.traffic.sessionDown ?? 0}
            initialActiveConns={snapshot?.traffic.activeConns ?? 0}
          />
        </div>

        <div className="v-split__col">
          {/* Card 3: RouteAssignmentsSection (1:1 ProxyScreen.kt:615-735) */}
          <section className="v-group-block" aria-label="分流指派">
            {routes.length > 0 && routes.every((r) => !r.group) ? null : (
              <SectionHeader
                title="分流指派"
                actionLabel="+ 添加"
                actionDisabled={!connected}
                onAction={openAddRouteSheet}
              />
            )}

            <div className="v-surface">
              {routes.length === 0 ? (
                <div className="v-empty" style={{ padding: '20px 16px' }}>
                  暂无自定义分流指派，轻触右上角「+ 添加」按域名、规则集或应用指派出口
                </div>
              ) : (
                routes.map((route, idx) => {
                  const summary = summarizeRouteMatch(route.match, route.exclude);
                  const isCompactPolicyView = routes.length > 0 && routes.every((r) => !r.group);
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

                  return (
                    <React.Fragment key={`${route.index}-${route.match.join(',')}`}>
                      {idx > 0 && <VaneInsetDivider startIndent={16} endIndent={16} />}
                      <div className="v-split-row">
                        <button
                          type="button"
                          className="v-split-row__main"
                          onClick={() => openRuleInspector(route)}
                        >
                          <span className="v-route-inline">
                            <span
                              className="v-route-inline__title"
                              style={route.skipped ? { color: 'var(--text-muted)' } : undefined}
                            >
                              {isCompactPolicyView
                                ? targetLower === 'block' || targetLower === 'reject'
                                  ? '拦截'
                                  : targetLower === 'direct'
                                    ? '直连'
                                    : '住宅专属'
                                : summary.primary}
                            </span>
                            {(isCompactPolicyView ? `${route.ruleCount ?? 0} 条规则` : summary.kindLabel) && (
                              <span className="v-route-inline__kind tnum">
                                {isCompactPolicyView ? `${route.ruleCount ?? 0} 条规则` : summary.kindLabel}
                              </span>
                            )}
                            {route.degraded && (
                              <span
                                className="v-route-inline__kind"
                                style={{ fontSize: '11px', color: 'var(--warning)' }}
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
                          onClick={() => (isCompactPolicyView ? openRuleInspector(route) : openPickerForRoute(route))}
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
        </div>
      </div>

      {/* Exclusive ModalBottomSheet #1: OutboundGroupEditorSheet (Screens 06 & 07 & C3) */}
      <BottomSheet
        open={groupEditor.open}
        ariaLabel={groupEditor.editingGroup ? '编辑策略组' : '新建策略组'}
        heightMode="86vh"
        fixedContent
        noPadding
        onClose={() => setGroupEditor((prev) => ({ ...prev, open: false }))}
      >
        <div className="v-sheet-bar--3col">
          <button
            type="button"
            style={{
              justifySelf: 'start',
              padding: '6px',
              borderRadius: '8px',
              fontSize: '15px',
              fontWeight: 400,
              color: 'var(--text-secondary)',
            }}
            onClick={() => setGroupEditor((prev) => ({ ...prev, open: false }))}
          >
            取消
          </button>
          <h3 className="v-sheet-bar__center-title">
            {groupEditor.editingGroup ? '编辑策略组' : '新建策略组'}
          </h3>
          <button
            type="button"
            disabled={!canSaveGroup}
            style={{
              justifySelf: 'end',
              padding: '6px',
              borderRadius: '8px',
              fontSize: '15px',
              fontWeight: 600,
              opacity: 1,
              color: canSaveGroup ? 'var(--accent)' : 'var(--text-muted)',
              cursor: canSaveGroup ? 'pointer' : 'not-allowed',
            }}
            onClick={() => void handleSaveGroupEditor()}
          >
            保存
          </button>
        </div>

        <div className="v-sheet-scroll" style={{ padding: '8px 18px 24px' }}>
          <div className="v-surface">
            <VaneTextField
              value={groupEditor.name}
              onValueChange={(v) => setGroupEditor((prev) => ({ ...prev, name: v }))}
              placeholder="策略组名称，如 AI 服务"
              height={48}
              horizontalPadding={16}
              borderless
            />
            <VaneInsetDivider startIndent={16} endIndent={16} />
            <div style={{ padding: '12px 16px' }}>
              <Segmented<GroupEditorScope>
                height={34}
                inCard
                fullWidth
                ariaLabel="节点范围模式"
                value={groupEditor.scope}
                onChange={(nextScope) =>
                  setGroupEditor((prev) => {
                    let nextTags = prev.selectedTags;
                    if (nextScope === 'pin' && prev.selectedTags.size > 1) {
                      const firstOrdered =
                        nodes.find((n) => prev.selectedTags.has(n.tag))?.tag ??
                        Array.from(prev.selectedTags)[0];
                      nextTags = new Set([firstOrdered]);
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
              <div
                className="tnum"
                style={{
                  marginTop: '8px',
                  fontSize: '12px',
                  color: editorExcludesAll ? 'var(--warning)' : 'var(--text-muted)',
                }}
              >
                {groupEditor.scope === 'pin'
                  ? '固定锁定下方所选的 1 个节点，不自动切换'
                  : editorExcludesAll
                    ? '不能排除全部节点，请至少保留 1 个可用节点'
                    : groupEditor.scope === 'exclude'
                      ? '排除下方勾选节点后，在其余节点间自动选择'
                      : '仅在下方勾选的节点之间自动选择'}
              </div>
            </div>
          </div>

          <div style={{ height: '16px', flexShrink: 0 }} aria-hidden="true" />

          <div
            style={{
              padding: '0 10px 6px 16px',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              flexShrink: 0,
            }}
          >
            <span
              className="tnum"
              style={{ fontSize: '12px', fontWeight: 500, color: 'var(--text-secondary)' }}
            >
              {groupEditor.scope === 'pin'
                ? '选择要固定的节点'
                : `选择节点 (已选 ${groupEditor.selectedTags.size} 个)`}
            </span>
            {groupEditor.selectedTags.size > 0 && (
              <button
                type="button"
                style={{
                  padding: '2px 6px',
                  borderRadius: '6px',
                  fontSize: '12px',
                  fontWeight: 500,
                  color: 'var(--accent)',
                }}
                onClick={() => setGroupEditor((prev) => ({ ...prev, selectedTags: new Set() }))}
              >
                清空
              </button>
            )}
          </div>

          {activeSourceBadges.length >= 2 && (
            <div style={{ marginBottom: '10px', flexShrink: 0 }}>
              <Segmented<string>
                height={32}
                fullWidth
                ariaLabel="按来源筛选节点"
                value={effectiveEditorSourceBadge}
                onChange={(b) => setGroupEditor((prev) => ({ ...prev, sourceBadge: b }))}
                options={[
                  { value: '__all__', label: '全部' },
                  ...activeSourceBadges.map((b) => ({ value: b, label: b })),
                ]}
              />
            </div>
          )}

          <div className="v-surface">
            {editorFilteredNodes.length === 0 ? (
              <div style={{ padding: '18px', fontSize: '13px', color: 'var(--text-secondary)' }}>
                暂无可选节点，请先在「配置」中添加并更新订阅源
              </div>
            ) : (
              editorFilteredNodes.map((node, idx) => {
                const checked = groupEditor.selectedTags.has(node.tag);
                const cleanName = stripLeadingFlagEmoji(node.name);
                const providerName = providers.find((p) => p.id === node.sourceId)?.name ?? '';
                return (
                  <React.Fragment key={node.tag}>
                    {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                    <button
                      type="button"
                      role={groupEditor.scope === 'pin' ? 'radio' : 'checkbox'}
                      aria-checked={checked}
                      className="v-row"
                      style={{ height: '48px', minHeight: '48px', padding: '0 16px', gap: 0 }}
                      onClick={() =>
                        setGroupEditor((prev) => {
                          if (prev.scope === 'pin') {
                            return { ...prev, selectedTags: new Set([node.tag]) };
                          }
                          const next = new Set(prev.selectedTags);
                          if (next.has(node.tag)) next.delete(node.tag);
                          else next.add(node.tag);
                          return { ...prev, selectedTags: next };
                        })
                      }
                    >
                      <RegionOrSemanticLead
                        codeOrId={effectiveNodeRegion(node)}
                        fallbackName={`${node.name} ${node.sourceBadge} ${providerName}`}
                      />
                      <span style={{ width: '12px', flexShrink: 0 }} aria-hidden="true" />
                      <span
                        style={{
                          flex: 1,
                          minWidth: 0,
                          display: 'flex',
                          alignItems: 'center',
                        }}
                      >
                        <span
                          className="v-ellipsis tnum"
                          style={{
                            fontSize: '15px',
                            fontWeight: checked ? 500 : 400,
                            color:
                              checked && groupEditor.scope === 'exclude'
                                ? 'var(--text-secondary)'
                                : 'var(--text-primary)',
                          }}
                        >
                          {cleanName}
                        </span>
                        {node.sourceBadge && (
                          <span
                            className="tnum"
                            style={{
                              marginLeft: '6px',
                              fontSize: '11px',
                              color: 'var(--text-muted)',
                              whiteSpace: 'nowrap',
                              flexShrink: 0,
                            }}
                          >
                            {node.sourceBadge}
                          </span>
                        )}
                      </span>
                      <span style={{ width: '10px', flexShrink: 0 }} aria-hidden="true" />
                      <span
                        className="tnum"
                        style={{
                          fontSize: '13px',
                          fontWeight: 400,
                          color: latencyTextColor(node.latencyMs),
                          whiteSpace: 'nowrap',
                          flexShrink: 0,
                        }}
                      >
                        {formatLatency(node.latencyMs)}
                      </span>
                      {checked && (
                        <>
                          <span style={{ width: '8px', flexShrink: 0 }} aria-hidden="true" />
                          {groupEditor.scope === 'exclude' ? (
                            <VaneIcons.MinusCircle size={16} color="var(--danger)" />
                          ) : (
                            <VaneIcons.Check size={16} color="var(--accent)" />
                          )}
                        </>
                      )}
                    </button>
                  </React.Fragment>
                );
              })
            )}
          </div>

          {groupEditor.editingGroup && !groupEditor.editingGroup.builtin && (
            <>
              <div style={{ height: '18px', flexShrink: 0 }} aria-hidden="true" />
              <div className="v-surface">
                <button
                  type="button"
                  className="v-sheet-danger-card-btn"
                  disabled={!connected || groupEditor.saving}
                  onClick={() => void handleDeleteGroup(groupEditor.editingGroup!)}
                >
                  删除此策略组
                </button>
              </div>
            </>
          )}
        </div>
      </BottomSheet>

      {/* Exclusive ModalBottomSheet #2: RuleInspectorSheet (Screens 08, 09, 18 & C4) */}
      <BottomSheet
        open={showInspectorSheet}
        ariaLabel={inspectingSummary ? inspectingSummary.primary : '规则明细'}
        heightMode="inspector"
        fixedContent
        noPadding
        onClose={() => setInspectingRouteIdx(null)}
      >
        {inspectingRoute && inspectingSummary && (() => {
          const displayTargetId =
            inspectingRoute.action.toLowerCase() === 'reject'
              ? 'block'
              : inspectingRoute.degraded
                ? inspectingRoute.effectiveTarget || inspectingRoute.configuredTarget
                : inspectingRoute.configuredTarget || inspectingRoute.effectiveTarget;
          const targetLabel = humanizeOutboundName(snapshot, displayTargetId);
          const targetLower = displayTargetId.toLowerCase();
          const targetColor =
            targetLower === 'block' || targetLower === 'reject'
              ? 'var(--danger)'
              : targetLower === 'direct'
                ? 'var(--text-secondary)'
                : 'var(--accent)';

          const customTotal = inspectingAddedRules.length;
          const combinedOverrides: Array<{ isAdded: boolean; token: string }> = [
            ...inspectingAddedRules.map((token) => ({ isAdded: true, token })),
          ];

          const builtinTotal = inspectView?.builtinTotal ?? 0;
          const builtinItems = (inspectView?.builtinItems ?? []).filter((item) => !item.excluded);
          const effectiveTotal = Math.max(0, builtinTotal - inspectingExcludedRules.length);
          const shownCount = builtinItems.length;
          const matchedCount = inspectView?.filteredTotal ?? shownCount;
          const isQueryBlank = inspectQuery.trim().length === 0;
          const countDesc = isQueryBlank
            ? effectiveTotal > shownCount
              ? `前 ${shownCount} / 共 ${effectiveTotal} 条`
              : `${effectiveTotal} 条`
            : matchedCount > shownCount
              ? `前 ${shownCount} / 匹配 ${matchedCount} 条`
              : `匹配 ${matchedCount} 条`;
          const sources = inspectView?.sources ?? [];
          const showSourceSub = sources.length >= 2;
          const canSubmitManual = connected && manualInput.trim().length > 0;
          const isCompactPolicyView = routes.length > 0 && routes.every((r) => !r.group);

          return (
            <>
              <div style={{ padding: '0 18px', flexShrink: 0 }}>
                <div className="v-sheet-bar">
                  <div style={{ flex: 1, minWidth: 0 }}>
            <h3 className="v-sheet-bar__title v-ellipsis">
              {targetLower === 'block' || targetLower === 'reject'
                ? '拦截'
                : targetLower === 'direct'
                  ? '直连'
                  : isCompactPolicyView
                    ? '住宅专属'
                    : inspectingSummary.primary}
            </h3>
                    {inspectorHeaderSubtitle && (
                      <div
                        className="v-ellipsis tnum"
                        style={{ marginTop: '2px', fontSize: '12px', color: 'var(--text-muted)' }}
                      >
                        {inspectorHeaderSubtitle}
                      </div>
                    )}
                  </div>

                  <button
                    type="button"
                    disabled={!connected}
                    style={{
                      height: '30px',
                      minHeight: '30px',
                      padding: '0 10px',
                      borderRadius: '8px',
                      background: 'var(--bg-groove)',
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: '4px',
                      flexShrink: 0,
                    }}
                    onClick={() => openPickerForRoute(inspectingRoute)}
                  >
                    <span
                      className="v-ellipsis tnum"
                      style={{
                        maxWidth: '132px',
                        fontSize: '13px',
                        fontWeight: 500,
                        color: targetColor,
                      }}
                    >
                      {targetLabel}
                    </span>
                    <ChevronRight size={13} />
                  </button>
                </div>

                <div style={{ height: '10px' }} aria-hidden="true" />
                <VaneSearchBar
                  query={inspectQuery}
                  onQueryChange={setInspectQuery}
                  placeholder="搜索规则，或输入域名 / IP 测试与增减"
                  height={38}
                />
                <div style={{ height: '10px' }} aria-hidden="true" />
              </div>

              <div className="v-sheet-scroll" style={{ padding: '2px 18px 24px' }}>
                {!isQueryBlank && inspectView?.probe && (
                  <>
                    <ProbeVerdictCard
                      probe={inspectView.probe}
                      canRemoveLastMatch={inspectingRoute.match.length > 1}
                      addedRules={inspectingAddedRules}
                      disabled={!connected}
                      onAddSupplement={(tok) => handleAddSupplement(inspectingRoute, tok)}
                      onExempt={(tok) => handleExemptToken(inspectingRoute, tok)}
                      onRestore={(tok) => handleRestoreExempt(inspectingRoute, tok)}
                    />
                    <div style={{ height: '14px', flexShrink: 0 }} aria-hidden="true" />
                  </>
                )}

                {(isQueryBlank || combinedOverrides.length > 0 || showManualAdd) && (
                  <>
                    {(customTotal > 0 || showManualAdd || builtinTotal === 0) && (
                      <div
                        style={{
                          padding: '0 10px 6px 16px',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'space-between',
                          flexShrink: 0,
                        }}
                      >
                        <span
                          className="tnum"
                          style={{
                            fontSize: '12px',
                            fontWeight: 500,
                            color: 'var(--text-secondary)',
                          }}
                        >
                          {customTotal > 0 ? `我添加的规则 (${customTotal})` : '自定义规则'}
                        </span>
                        <button
                          type="button"
                          className="v-sheet-sec-head__action"
                          onClick={() => setShowManualAdd((v) => !v)}
                        >
                          {showManualAdd ? '收起' : '+ 添加规则'}
                        </button>
                      </div>
                    )}

                    {showManualAdd && (
                      <>
                        <div className="v-surface">
                          <div
                            style={{
                              padding: '12px 14px',
                              display: 'flex',
                              flexDirection: 'column',
                              gap: '8px',
                            }}
                          >
                            <Segmented<'add' | 'exclude'>
                              height={32}
                              inCard
                              fullWidth
                              ariaLabel="手动增减模式"
                              value={manualMode}
                              onChange={setManualMode}
                              options={[
                                { value: 'add', label: '+ 补充进本组' },
              { value: 'exclude', label: '- 删除规则' },
                              ]}
                            />
                            <Segmented<ManualOverrideKind>
                              height={32}
                              inCard
                              fullWidth
                              ariaLabel="手动增减匹配类型"
                              value={manualKind}
                              onChange={setManualKind}
                              options={MANUAL_KIND_OPTIONS.map(({ value, label }) => ({
                                value,
                                label,
                              }))}
                            />
                          </div>
                          <VaneInsetDivider startIndent={14} endIndent={14} />
                          <VaneTextField
                            value={manualInput}
                            onValueChange={setManualInput}
                            placeholder={
                              MANUAL_KIND_OPTIONS.find((o) => o.value === manualKind)?.placeholder
                            }
                            height={44}
                            horizontalPadding={16}
                            asciiMono
                            borderless
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' && canSubmitManual) {
                                e.preventDefault();
                                handleManualOverrideConfirm();
                              }
                            }}
                          />
                          <VaneInsetDivider startIndent={14} endIndent={14} />
                          <button
                            type="button"
                            disabled={!canSubmitManual}
                            style={{
                              width: '100%',
                              height: '44px',
                              minHeight: '44px',
                              display: 'flex',
                              alignItems: 'center',
                              justifyContent: 'center',
                              fontSize: '14px',
                              fontWeight: 600,
                              opacity: 1,
                              color: canSubmitManual ? 'var(--accent)' : 'var(--text-muted)',
                              cursor: canSubmitManual ? 'pointer' : 'not-allowed',
                            }}
                            onClick={handleManualOverrideConfirm}
                          >
              {manualMode === 'add' ? '添加' : '删除'}
                          </button>
                        </div>
                        <div style={{ height: '10px', flexShrink: 0 }} aria-hidden="true" />
                      </>
                    )}

                    {combinedOverrides.length > 0 ? (
                      <>
                        <div className="v-surface">
                          {combinedOverrides.map(({ isAdded, token }, idx) => {
                            const parsed = humanizeRuleToken(token);
                            const canMutate = !isAdded || inspectingRoute.match.length > 1;
                            return (
                              <React.Fragment key={`${isAdded ? 'add' : 'ex'}-${token}`}>
                                {idx > 0 && <VaneInsetDivider startIndent={16} endIndent={16} />}
                                <div
                                  style={{
                                    height: '48px',
                                    minHeight: '48px',
                                    padding: '0 12px 0 16px',
                                    display: 'flex',
                                    alignItems: 'center',
                                  }}
                                >
                                  <span
                                    className={`v-override-badge ${
                                      isAdded
                                        ? 'v-override-badge--add'
                                        : 'v-override-badge--exclude'
                                    }`}
                                  >
              {isAdded ? '我添加的' : '已删除'}
                                  </span>
                                  <span style={{ width: '10px', flexShrink: 0 }} aria-hidden="true" />
                                  <span
                                    style={{
                                      flex: 1,
                                      minWidth: 0,
                                      display: 'flex',
                                      alignItems: 'center',
                                    }}
                                  >
                                    <span
                                      className="v-ellipsis tnum"
                                      style={{ fontSize: '14px', color: 'var(--text-primary)' }}
                                    >
                                      {parsed.display}
                                    </span>
                                    <span
                                      className="tnum"
                                      style={{
                                        marginLeft: '6px',
                                        fontSize: '11px',
                                        color: 'var(--text-muted)',
                                        whiteSpace: 'nowrap',
                                        flexShrink: 0,
                                      }}
                                    >
                                      {parsed.kindLabel}
                                    </span>
                                  </span>
                                  {canMutate && (
                                    <>
                                      <span
                                        style={{ width: '8px', flexShrink: 0 }}
                                        aria-hidden="true"
                                      />
                                      <InspectorCompactActionChip
            text={isAdded ? '删除' : '重新添加'}
                                        tint={isAdded ? 'var(--danger)' : 'var(--accent)'}
                                        enabled={connected}
                                        onClick={() =>
                                          isAdded
                                            ? handleRemoveSupplement(inspectingRoute, token)
                                            : handleRestoreExempt(inspectingRoute, token)
                                        }
                                      />
                                    </>
                                  )}
                                </div>
                              </React.Fragment>
                            );
                          })}
                        </div>
                        <div style={{ height: '14px', flexShrink: 0 }} aria-hidden="true" />
                      </>
                    ) : null}
                  </>
                )}

                {builtinTotal > 0 && inspectView && (
                  <>
                    <div
                      style={{
                        padding: '0 10px 6px 16px',
                        flexShrink: 0,
                        display: 'flex',
                        alignItems: 'flex-start',
                        justifyContent: 'space-between',
                        gap: '10px',
                      }}
                    >
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div
                          className="tnum"
                          style={{
                            fontSize: '12px',
                            fontWeight: 500,
                            color: 'var(--text-secondary)',
                          }}
                        >
                          {isQueryBlank
                ? `规则明细 (${countDesc})`
                : `匹配的规则 (${countDesc})`}
                        </div>
                        {showSourceSub && isQueryBlank && (
                          <div
                            className="tnum"
                            style={{
                              marginTop: '2px',
                              fontSize: '11px',
                              color: 'var(--text-muted)',
                              display: '-webkit-box',
                              WebkitLineClamp: 2,
                              WebkitBoxOrient: 'vertical',
                              overflow: 'hidden',
                            }}
                          >
                            {sources.map((s) => `${s.name} ${s.count}`).join(' · ')}
                          </div>
                        )}
                      </div>
                      {isQueryBlank && customTotal === 0 && !showManualAdd && (
                        <button
                          type="button"
                          className="v-sheet-sec-head__action"
                          style={{ flexShrink: 0 }}
                          onClick={() => setShowManualAdd(true)}
                        >
                          + 添加规则
                        </button>
                      )}
                    </div>

                    <div className="v-surface">
                      {builtinItems.length === 0 ? (
                        <div
                          style={{
                            padding: '14px 16px',
                            fontSize: '13px',
                            color: 'var(--text-muted)',
                          }}
                        >
            没有包含该词的规则
                        </div>
                      ) : (
                        builtinItems.map((item, idx) => {
                          const parsed = humanizeRuleToken(item.token);
                          const directlyExcluded = inspectingExcludedRules.some(
                            (ex) => ex.toLowerCase() === item.token.toLowerCase(),
                          );
                          return (
                            <React.Fragment key={`${item.source}-${item.token}`}>
                              {idx > 0 && <VaneInsetDivider startIndent={16} endIndent={16} />}
                              <div
                                style={{
                                  minHeight: showSourceSub ? '50px' : '46px',
                                  padding: '7px 12px 7px 16px',
                                  display: 'flex',
                                  alignItems: 'center',
                                  gap: '8px',
                                }}
                              >
                                <div
                                  style={{
                                    flex: 1,
                                    minWidth: 0,
                                    display: 'flex',
                                    flexDirection: 'column',
                                    gap: '1px',
                                  }}
                                >
                                  <div style={{ display: 'flex', alignItems: 'center', minWidth: 0 }}>
                                    <span
                                      className="v-ellipsis tnum"
                                      style={{
                                        fontSize: '14px',
                                        color: item.excluded
                                          ? 'var(--text-muted)'
                                          : 'var(--text-primary)',
                                      }}
                                    >
                                      {parsed.display}
                                    </span>
                                    <span
                                      className="tnum"
                                      style={{
                                        marginLeft: '6px',
                                        fontSize: '11px',
                                        color: 'var(--text-muted)',
                                        whiteSpace: 'nowrap',
                                        flexShrink: 0,
                                      }}
                                    >
                                      {parsed.kindLabel}
                                    </span>
                                  </div>
                                  {showSourceSub && item.source && (
                                    <div
                                      className="v-ellipsis tnum"
                                      style={{ fontSize: '11px', color: 'var(--text-muted)' }}
                                    >
                                      {item.source}
                                    </div>
                                  )}
                                </div>

                                {item.excluded ? (
                                  <InspectorCompactActionChip
            text={directlyExcluded ? '重新添加' : '已删除'}
                                    tint={
                                      directlyExcluded ? 'var(--accent)' : 'var(--text-muted)'
                                    }
                                    enabled={connected && directlyExcluded}
                                    onClick={() => handleRestoreExempt(inspectingRoute, item.token)}
                                  />
                                ) : (
                                  <InspectorCompactActionChip
            text="删除"
                                    tint="var(--text-secondary)"
                                    enabled={connected}
                                    onClick={() => handleExemptToken(inspectingRoute, item.token)}
                                  />
                                )}
                              </div>
                            </React.Fragment>
                          );
                        })
                      )}
                    </div>
                  </>
                )}

                {isQueryBlank && (
                  <>
                    <div style={{ height: '18px', flexShrink: 0 }} aria-hidden="true" />
                    <div className="v-surface">
                      <button
                        type="button"
                        className="v-sheet-danger-card-btn"
                        disabled={!connected}
                        onClick={() => void handleRemoveRoute(inspectingRoute.index)}
                      >
                        删除此分流规则
                      </button>
                    </div>
                  </>
                )}
              </div>
            </>
          );
        })()}
      </BottomSheet>

      {/* Exclusive ModalBottomSheet #3: OutboundSelectionSheet (Screens 03 & 11 & C2) */}
      <BottomSheet
        open={showSelectionSheet}
        ariaLabel={pickerSheetTitle}
        fixedContent
        noPadding
        onClose={() => setPicker({ open: false })}
      >
        <div style={{ padding: '0 18px', flexShrink: 0 }}>
          <div className="v-sheet-bar">
            <h3 className="v-sheet-bar__title v-ellipsis" style={{ flex: 1, minWidth: 0 }}>
              {pickerSheetTitle}
            </h3>

            <div style={{ display: 'inline-flex', alignItems: 'center', gap: '4px', flexShrink: 0 }}>
              {picker.open && picker.kind === 'route' && pickerRoute && (
                <button
                  type="button"
                  className="v-sheet-bar__action v-sheet-bar__action--danger"
                  disabled={!connected}
                  onClick={() => void handleRemoveRoute(pickerRoute.index)}
                >
                  删除此规则
                </button>
              )}

              <button
                type="button"
                className="v-sheet-bar__action"
                style={{ minHeight: '38px' }}
                disabled={!connected || probingLatency}
                onClick={() =>
                  void handleProbeLatency(
                    picker.open && picker.kind === 'group' ? pickerSelectorGroup?.id : '',
                  )
                }
              >
                <VaneIcons.Bolt
                  size={14}
                  color={probingLatency ? 'var(--text-muted)' : 'var(--accent)'}
                />
                <span>{probingLatency ? '测速中…' : '测延迟'}</span>
              </button>
            </div>
          </div>

          {picker.open && picker.kind === 'route' && pickerRoute && pickerRouteSummary && (
            <button
              type="button"
              style={{
                marginTop: '2px',
                padding: '2px 0',
                borderRadius: '6px',
                display: 'inline-flex',
                alignItems: 'center',
                gap: '6px',
                maxWidth: '100%',
              }}
              onClick={() => openRuleInspector(pickerRoute)}
            >
              <span
                className="v-ellipsis tnum"
                style={{ fontSize: '12px', color: 'var(--text-secondary)' }}
              >
                {pickerRouteSummary.primary}
              </span>
              <span
                className="tnum"
                style={{
                  fontSize: '12px',
                  fontWeight: 500,
                  color: 'var(--accent)',
                  whiteSpace: 'nowrap',
                  flexShrink: 0,
                }}
              >
                规则明细与增减 ›
              </span>
            </button>
          )}

          <div style={{ height: '10px' }} aria-hidden="true" />
          <VaneSearchBar
            query={pickerSearch}
            onQueryChange={setPickerSearch}
            placeholder="搜索节点名称或地区"
            height={38}
          />

          {activeSourceBadges.length >= 2 && (
            <>
              <div style={{ height: '10px' }} aria-hidden="true" />
              <Segmented<string>
                height={32}
                fullWidth
                ariaLabel="按来源筛选节点"
                value={effectivePickerSourceBadge}
                onChange={setPickerSourceBadge}
                options={[
                  { value: '__all__', label: '全部' },
                  ...activeSourceBadges.map((b) => ({ value: b, label: b })),
                ]}
              />
            </>
          )}

          <div style={{ height: '10px' }} aria-hidden="true" />
        </div>

        <div className="v-sheet-scroll" style={{ padding: '2px 18px 20px' }}>
          {!pickerSearch.trim() && (
            <>
              {pickerPrimaryFlowOptions.length > 0 && (
                <>
                  <div style={{ padding: '0 16px 6px', flexShrink: 0 }}>
                    <span
                      className="tnum"
                      style={{
                        fontSize: '12px',
                        fontWeight: 500,
                        color: 'var(--text-secondary)',
                      }}
                    >
                      {picker.open && picker.kind === 'route' ? '基础流向' : '选点方式'}
                    </span>
                  </div>
                  <div className="v-surface">
                    {pickerPrimaryFlowOptions.map((item, idx) => {
                      const curLower = pickerCurrentSelectedId.toLowerCase();
                      const selected =
                        item.id === 'pin'
                          ? Boolean(pickerPinnedSingleNode)
                          : item.id === 'block'
                            ? curLower === 'block' || curLower === 'reject'
                            : curLower === item.id.toLowerCase();
                      return (
                        <React.Fragment key={item.id}>
                          {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                          <StrategySheetRow
                            targetId={item.id}
                            label={item.label}
                            subtitle={item.subtitle}
                            selected={selected}
                            leadCodeOrId={item.leadCodeOrId}
                            leadFallbackName={item.leadFallbackName}
                            disabled={!connected}
                            onClick={() => {
                              if (item.id === 'pin') {
                                const pinnedEl = pickerPinnedSingleNode
                                  ? nodeRowRefs.current.get(pickerPinnedSingleNode.tag)
                                  : null;
                                (pinnedEl ?? nodesHeaderRef.current)?.scrollIntoView({
                                  behavior: 'smooth',
                                  block: 'start',
                                });
                                return;
                              }
                              if (!picker.open) return;
                              if (picker.kind === 'route' && pickerRoute) {
                                void handleRouteTargetChange(pickerRoute, item.id);
                              } else if (picker.kind === 'group') {
                                void handleSelectTarget(
                                  pickerSelectorGroup?.id ?? picker.groupId,
                                  item.id,
                                );
                              }
                            }}
                          />
                        </React.Fragment>
                      );
                    })}
                  </div>
                  <div style={{ height: '14px', flexShrink: 0 }} aria-hidden="true" />
                </>
              )}

              <div
                style={{
                  padding: '0 10px 6px 16px',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  flexShrink: 0,
                }}
              >
                <span
                  className="tnum"
                  style={{ fontSize: '12px', fontWeight: 500, color: 'var(--text-secondary)' }}
                >
                  策略组
                </span>
                <div style={{ display: 'inline-flex', alignItems: 'center', gap: '2px' }}>
                  {picker.open && picker.kind === 'group' && (
                    <button
                      type="button"
                      disabled={!connected}
                      style={{
                        minHeight: '34px',
                        padding: '4px 8px',
                        borderRadius: '8px',
                        fontSize: '13px',
                        fontWeight: 500,
                        color: 'var(--accent)',
                      }}
                      onClick={openCreateChainSheet}
                    >
                      + 链式代理
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={!connected}
                    style={{
                      minHeight: '34px',
                      padding: '4px 8px',
                      borderRadius: '8px',
                      fontSize: '13px',
                      fontWeight: 500,
                      color: 'var(--accent)',
                    }}
                    onClick={openCreateGroupSheet}
                  >
                    + 新建策略组
                  </button>
                </div>
              </div>

              <div className="v-surface">
                {pickerCustomGroupOptions.length === 0 ? (
                  <div
                    style={{
                      padding: '14px 16px',
                      fontSize: '13px',
                      color: 'var(--text-muted)',
                    }}
                  >
                    暂未创建自定义策略组，点右上角新建
                  </div>
                ) : (
                  pickerCustomGroupOptions.map((item, idx) => {
                    const selected =
                      pickerCurrentSelectedId.toLowerCase() === item.id.toLowerCase();
                    const editable = item.editableGroup;
                    return (
                      <React.Fragment key={item.id}>
                        {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                        <StrategySheetRow
                          targetId={item.id}
                          label={item.label}
                          subtitle={item.subtitle}
                          selected={selected}
                          leadCodeOrId={item.leadCodeOrId}
                          leadFallbackName={item.leadFallbackName}
                          disabled={!connected}
                          onEdit={editable ? () => openEditGroupSheet(editable) : undefined}
                          onClick={() => {
                            if (editable && (editable.members?.length ?? 0) === 0) {
                              openEditGroupSheet(editable);
                              return;
                            }
                            if (!picker.open) return;
                            if (picker.kind === 'route' && pickerRoute) {
                              void handleRouteTargetChange(pickerRoute, item.id);
                            } else if (picker.kind === 'group') {
                              void handleSelectTarget(
                                pickerSelectorGroup?.id ?? picker.groupId,
                                item.id,
                              );
                            }
                          }}
                        />
                      </React.Fragment>
                    );
                  })
                )}
              </div>
              <div style={{ height: '14px', flexShrink: 0 }} aria-hidden="true" />
            </>
          )}

          <div
            ref={nodesHeaderRef}
            style={{
              padding: '0 16px 6px',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              flexShrink: 0,
            }}
          >
            <span
              className="tnum"
              style={{ fontSize: '12px', fontWeight: 500, color: 'var(--text-secondary)' }}
            >
              {`固定单节点 (${filteredPickerNodes.length})`}
            </span>
            <span className="tnum" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
              长按查出口 IP
            </span>
          </div>

          <div className="v-surface" role="listbox" aria-label="固定单节点列表">
            {filteredPickerNodes.length === 0 ? (
              <div style={{ padding: '18px', fontSize: '13px', color: 'var(--text-secondary)' }}>
                {providers.length > 0
                  ? '未找到匹配节点，请调整搜索词或源筛选'
                  : '尚未配置节点源，请前往「配置」添加订阅'}
              </div>
            ) : (
              filteredPickerNodes.map((node, idx) => {
                const selected =
                  pickerCurrentSelectedId.toLowerCase() === node.tag.toLowerCase();
                const providerName = providers.find((p) => p.id === node.sourceId)?.name ?? '';
                return (
                  <React.Fragment key={node.tag}>
                    {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                    <PureNodeSheetRow
                      node={node}
                      providerHint={providerName}
                      selected={selected}
                      probingExit={probingExitTag === node.tag}
                      disabled={!connected}
                      rowRef={(el) => {
                        if (el) nodeRowRefs.current.set(node.tag, el);
                        else nodeRowRefs.current.delete(node.tag);
                      }}
                      onProbeExit={() => void handleProbeExit(node)}
                      onSelect={() => {
                        if (!picker.open) return;
                        if (picker.kind === 'route' && pickerRoute) {
                          void handleRouteTargetChange(pickerRoute, node.tag);
                        } else if (picker.kind === 'group') {
                          void handleSelectTarget(
                            pickerSelectorGroup?.id ?? picker.groupId,
                            node.tag,
                          );
                        }
                      }}
                    />
                  </React.Fragment>
                );
              })
            )}
          </div>
        </div>
      </BottomSheet>

      {/* Visual chain builder: ordered entry → middle → exit selection. */}
      <ChainBuilderSheet
        open={chainEditor.open}
        connected={connected}
        nodes={nodes}
        chainTags={chainEditor.tags}
        name={chainEditor.name}
        editing={Boolean(chainEditor.editingGroup)}
        saving={chainEditor.saving}
        probingExitTag={probingExitTag}
        onNameChange={(next) => setChainEditor((prev) => ({ ...prev, name: next }))}
        onChainChange={(next) => setChainEditor((prev) => ({ ...prev, tags: next }))}
        onSave={() => void handleSaveChainEditor()}
        onDelete={() => void handleDeleteChainGroup()}
        onClose={() => {
          if (!chainEditor.saving) setChainEditor((prev) => ({ ...prev, open: false }));
        }}
        onProbeExit={(node) => void handleProbeExit(node)}
      />

      {/* ModalBottomSheet #4: AddRouteBottomSheet (Screen 04) */}
      <BottomSheet
        open={addRouteOpen}
        ariaLabel="添加分流指派"
        onClose={() => setAddRouteOpen(false)}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
          <h3 className="v-sheet-bar__title">添加分流指派</h3>

          <Segmented<RouteKind>
            height={34}
            fullWidth
            ariaLabel="匹配类型"
            value={routeKind}
            onChange={setRouteKind}
            options={ROUTE_KIND_OPTIONS.map(({ value, label }) => ({ value, label }))}
          />

          <form onSubmit={(e) => void handleQuickAddRoute(e)}>
            <VaneTextField
              id="v-add-route-input"
              label="匹配目标"
              value={quickInput}
              onValueChange={setQuickInput}
              placeholder={ROUTE_KIND_OPTIONS.find((o) => o.value === routeKind)?.placeholder}
              asciiMono
            />
          </form>

          <div>
            <div
              className="tnum"
              style={{
                padding: '0 0 6px 16px',
                fontSize: '12px',
                fontWeight: 500,
                color: 'var(--text-secondary)',
              }}
            >
              基础流向
            </div>
            <div className="v-surface">
              {[
                { id: 'proxy', label: '主出口' },
                { id: 'direct', label: '直连' },
                { id: 'block', label: '拦截' },
              ].map((opt, idx) => (
                <React.Fragment key={opt.id}>
                  {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                  <StrategySheetRow
                    targetId={opt.id}
                    label={opt.label}
                    selected={quickTarget.toLowerCase() === opt.id}
                    onClick={() => setQuickTarget(opt.id)}
                  />
                </React.Fragment>
              ))}
            </div>
          </div>

          {routeCustomGroups.length > 0 && (
            <div>
              <div
                className="tnum"
                style={{
                  padding: '0 0 6px 16px',
                  fontSize: '12px',
                  fontWeight: 500,
                  color: 'var(--text-secondary)',
                }}
              >
                策略组
              </div>
              <div className="v-surface">
                {routeCustomGroups.map((grp, idx) => (
                  <React.Fragment key={grp.id}>
                    {idx > 0 && <VaneInsetDivider startIndent={46} endIndent={16} />}
                    <StrategySheetRow
                      targetId={grp.id}
                      label={stripLeadingFlagEmoji(grp.name || grp.id)}
                      subtitle={formatStrategyGroupSubtitle(grp, snapshot)}
                      selected={quickTarget.toLowerCase() === grp.id.toLowerCase()}
                      onClick={() => setQuickTarget(grp.id)}
                    />
                  </React.Fragment>
                ))}
              </div>
            </div>
          )}

          <div className="v-btn-row">
            <VaneButton
              variant="secondary"
              text="取消"
              onClick={() => setAddRouteOpen(false)}
            />
            <VaneButton
              variant="primary"
              text="添加规则"
              disabled={!connected || !quickInput.trim()}
              onClick={() => void handleQuickAddRoute()}
            />
          </div>
        </div>
      </BottomSheet>
    </div>
  );
};
