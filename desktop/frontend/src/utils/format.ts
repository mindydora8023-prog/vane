import type { DeclarativeConfig, NodeStatusView, ProviderView } from '../types';

const ALLOWED_MATCH_KINDS = new Set(['domain', 'suffix', 'keyword', 'cidr', 'ruleset', 'app']);

const RULESET_LABELS: Record<string, string> = {
  ads: '广告拦截规则集',
  ai: 'AI 服务规则集',
  cn: '中国大陆规则集',
  telegram: 'Telegram 规则集',
  youtube: 'YouTube 规则集',
  google: 'Google 规则集',
  github: 'GitHub 规则集',
  apple: 'Apple 规则集',
  microsoft: 'Microsoft 规则集',
  netflix: 'Netflix 规则集',
  steam: 'Steam 规则集',
  'steam-cn': 'Steam 下载节点规则集',
};

/**
 * Formats bytes/sec into a fixed-precision tabular readout with mandatory space before unit.
 * Never outputs raw floating-point tails (e.g. 3.5000000000000004).
 */
export function formatRate(bps: number): string {
  const safe = Number.isFinite(bps) && bps > 0 ? bps : 0;
  if (safe < 1024) {
    return `${Math.round(safe)} B/s`;
  }
  const kb = safe / 1024;
  if (kb < 1000) {
    return `${kb.toFixed(kb >= 100 ? 0 : 1)} KB/s`;
  }
  const mb = kb / 1024;
  if (mb < 1000) {
    return `${mb.toFixed(mb >= 100 ? 0 : 1)} MB/s`;
  }
  const gb = mb / 1024;
  return `${gb.toFixed(2)} GB/s`;
}

/**
 * Formats byte totals into human-readable units with explicit fixed decimals.
 */
export function formatBytes(bytes: number): string {
  const safe = Number.isFinite(bytes) && bytes > 0 ? bytes : 0;
  if (safe === 0) {
    return '0 B';
  }
  if (safe < 1024) {
    return `${Math.round(safe)} B`;
  }
  const kb = safe / 1024;
  if (kb < 1024) {
    return `${kb.toFixed(kb >= 100 ? 0 : 1)} KB`;
  }
  const mb = kb / 1024;
  if (mb < 1024) {
    return `${mb.toFixed(mb >= 100 ? 0 : 1)} MB`;
  }
  const gb = mb / 1024;
  if (gb < 1024) {
    return `${gb.toFixed(1)} GB`;
  }
  const tb = gb / 1024;
  return `${tb.toFixed(2)} TB`;
}

/**
 * Computes clamped [0, 100] usage percentage and fixed 1-decimal label without float tails.
 */
export function formatUsagePercent(used: number, total: number): { ratio: number; label: string } {
  if (!Number.isFinite(total) || total <= 0) {
    return { ratio: 0, label: '0.0%' };
  }
  const safeUsed = Number.isFinite(used) && used > 0 ? used : 0;
  const pct = Math.min(100, Math.max(0, (safeUsed / total) * 100));
  return {
    ratio: Number(pct.toFixed(2)),
    label: `${pct.toFixed(1)}%`,
  };
}

/**
 * Formats subscription Unix expiry seconds into crisp day count ("剩余 24 天" / "已到期" / "长期有效").
 */
export function formatExpiryDays(expireUnix: number, nowMs: number = Date.now()): string {
  if (!Number.isFinite(expireUnix) || expireUnix <= 0) {
    return '长期有效';
  }
  const diffMs = expireUnix * 1000 - nowMs;
  if (diffMs <= 0) {
    return '已到期';
  }
  const days = Math.ceil(diffMs / 86_400_000);
  return `剩余 ${days} 天`;
}

/**
 * Formats latency in milliseconds with mandatory unit space ("38 ms" or "—").
 */
export function formatLatency(ms?: number): string {
  if (!ms || !Number.isFinite(ms) || ms <= 0) {
    return '—';
  }
  return `${Math.round(ms)} ms`;
}

export function latencyTone(ms?: number): 'good' | 'warn' | 'slow' | 'idle' {
  if (!ms || ms <= 0) return 'idle';
  if (ms < 130) return 'good';
  if (ms <= 280) return 'warn';
  return 'slow';
}

/**
 * Scrubs any URL down to strictly "scheme://host[:nonDefaultPort]" so raw query tokens
 * or subscription paths never appear in DOM text.
 */
export function redactUrlToOrigin(raw?: string, preRedacted?: string): string {
  if (preRedacted && preRedacted.trim() !== '') {
    return preRedacted.trim();
  }
  const trimmed = (raw ?? '').trim();
  if (!trimmed) {
    return '';
  }
  try {
    const parsed = new URL(trimmed);
    const scheme = parsed.protocol.replace(/:$/, '').toLowerCase();
    const isDefaultPort =
      (scheme === 'http' && parsed.port === '80') ||
      (scheme === 'https' && parsed.port === '443') ||
      (scheme === 'webdav' && parsed.port === '80') ||
      (scheme === 'webdavs' && parsed.port === '443');
    const hostPort = parsed.port && !isDefaultPort ? `${parsed.hostname}:${parsed.port}` : parsed.hostname;
    if (!hostPort) return '<redacted>';
    return `${scheme}://${hostPort}`;
  } catch {
    return '<redacted>';
  }
}

/**
 * Infers canonical Vane 2.0 "<kind>:<value>" match tokens from user quick-add input
 * such as "claude.ai", ".anthropic.com", "Weixin.exe", "10.0.0.0/8", or "domain:x.com".
 */
export function inferMatchTokens(rawInput: string): string[] {
  const parts = rawInput
    .split(/[\s,;]+/)
    .map((s) => s.trim())
    .filter(Boolean);

  if (parts.length === 0) {
    throw new Error('请输入域名、进程名或匹配规则');
  }

  return parts.map((item) => {
    const colonIdx = item.indexOf(':');
    if (colonIdx > 0) {
      const candidateKind = item.slice(0, colonIdx).toLowerCase();
      const candidateVal = item.slice(colonIdx + 1).trim();
      if (ALLOWED_MATCH_KINDS.has(candidateKind)) {
        if (!candidateVal) {
          throw new Error(`匹配值不能为空：${item}`);
        }
        return `${candidateKind}:${candidateVal}`;
      }
    }

    // Windows executable process name
    if (/\.exe$/i.test(item)) {
      return `app:${item}`;
    }

    // IPv4 or CIDR
    if (/^\d{1,3}(\.\d{1,3}){3}(\/\d{1,2})?$/.test(item)) {
      return item.includes('/') ? `cidr:${item}` : `cidr:${item}/32`;
    }

    // Leading +. or *. or . => suffix:<domain>
    if (item.startsWith('+.') || item.startsWith('*.')) {
      const domain = item.slice(2).trim();
      if (!domain) throw new Error(`无效域名后缀：${item}`);
      return `suffix:${domain}`;
    }
    if (item.startsWith('.')) {
      const domain = item.slice(1).trim();
      if (!domain) throw new Error(`无效域名后缀：${item}`);
      return `suffix:${domain}`;
    }

    // Domain name containing dot
    if (/^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$/.test(item)) {
      return `domain:${item.toLowerCase()}`;
    }

    return `keyword:${item}`;
  });
}

/**
 * Summarizes a route's match token array into a concise primary label + kind tag.
 */
export function summarizeRouteMatch(match: string[]): { kindLabel: string; primary: string; extraCount: number; isAscii: boolean } {
  if (!match || match.length === 0) {
    return { kindLabel: '规则', primary: '—', extraCount: 0, isAscii: false };
  }
  const first = match[0];
  const idx = first.indexOf(':');
  const kind = idx > 0 ? first.slice(0, idx).toLowerCase() : '';
  const val = idx > 0 ? first.slice(idx + 1) : first;

  let kindLabel = '域名';
  let display = val;
  switch (kind) {
    case 'domain':
      kindLabel = '域名';
      break;
    case 'suffix':
      kindLabel = '后缀';
      display = `.${val}`;
      break;
    case 'keyword':
      kindLabel = '关键字';
      break;
    case 'cidr':
      kindLabel = '网段';
      break;
    case 'app':
      kindLabel = '应用';
      break;
    case 'ruleset':
      kindLabel = '规则集';
      display = RULESET_LABELS[val.toLowerCase()] ?? val;
      break;
    default:
      kindLabel = '匹配';
  }
  const isAscii = /^[\x20-\x7E]+$/.test(display);
  return {
    kindLabel,
    primary: display,
    extraCount: Math.max(0, match.length - 1),
    isAscii,
  };
}

export interface ActiveSourceItem {
  id: string;
  badge: string;
  count: number;
}

/**
 * Computes enabled node sources (enabled subscription providers + enabled inline self-hosted pool).
 * When activeSources.length >= 2, the Proxy page toolbar automatically displays source filter pills.
 */
export function computeActiveSources(
  providers: ProviderView[],
  config: DeclarativeConfig | undefined,
  nodes: NodeStatusView[],
): ActiveSourceItem[] {
  const countBySource = new Map<string, number>();
  const badgeBySource = new Map<string, string>();
  for (const n of nodes) {
    countBySource.set(n.sourceId, (countBySource.get(n.sourceId) ?? 0) + 1);
    if (n.sourceBadge && !badgeBySource.has(n.sourceId)) {
      badgeBySource.set(n.sourceId, n.sourceBadge);
    }
  }

  const out: ActiveSourceItem[] = [];
  const seen = new Set<string>();

  for (const p of providers) {
    if (!p.enabled) continue;
    seen.add(p.id);
    out.push({
      id: p.id,
      badge: (p.badge || p.name || p.id).trim(),
      count: countBySource.get(p.id) ?? p.nodeCount ?? 0,
    });
  }

  const enabledInlineCfg = (config?.nodes ?? []).filter((n) => n.enabled !== false);
  const inlineCount = countBySource.get('inline') ?? enabledInlineCfg.length;
  if ((enabledInlineCfg.length > 0 || inlineCount > 0) && !seen.has('inline')) {
    seen.add('inline');
    const customBadge = enabledInlineCfg.find((n) => n.badge?.trim())?.badge?.trim();
    out.push({
      id: 'inline',
      badge: badgeBySource.get('inline') ?? customBadge ?? '自建',
      count: inlineCount,
    });
  }

  return out;
}

export function formatTimestamp(unixSec?: number): string {
  if (!unixSec || unixSec <= 0) return '尚未同步';
  const d = new Date(unixSec * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function formatDurationSince(isoStart: string, isoEnd?: string): string {
  const start = Date.parse(isoStart);
  const end = isoEnd ? Date.parse(isoEnd) : Date.now();
  if (Number.isNaN(start) || Number.isNaN(end)) return '0 s';
  const sec = Math.max(0, Math.floor((end - start) / 1000));
  if (sec < 60) return `${sec} s`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min} m ${sec % 60} s`;
  const hr = Math.floor(min / 60);
  return `${hr} h ${min % 60} m`;
}

export function isPureAscii(text: string): boolean {
  return /^[\x20-\x7E]*$/.test(text);
}
