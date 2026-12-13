import type { DeclarativeConfig, GroupView, NodeStatusView, ProviderView, SnapshotView } from '../types';

const ALLOWED_MATCH_KINDS = new Set(['domain', 'suffix', 'keyword', 'cidr', 'ruleset', 'app']);

export const VALID_ISO_REGION_CODES = new Set<string>([
  'AD', 'AE', 'AF', 'AG', 'AI', 'AL', 'AM', 'AO', 'AQ', 'AR',
  'AS', 'AT', 'AU', 'AW', 'AX', 'AZ', 'BA', 'BB', 'BD', 'BE',
  'BF', 'BG', 'BH', 'BI', 'BJ', 'BL', 'BM', 'BN', 'BO', 'BQ',
  'BR', 'BS', 'BT', 'BV', 'BW', 'BY', 'BZ', 'CA', 'CC', 'CD',
  'CF', 'CG', 'CH', 'CI', 'CK', 'CL', 'CM', 'CN', 'CO', 'CR',
  'CU', 'CV', 'CW', 'CX', 'CY', 'CZ', 'DE', 'DJ', 'DK', 'DM',
  'DO', 'DZ', 'EC', 'EE', 'EG', 'EH', 'ER', 'ES', 'ET', 'EU',
  'FI', 'FJ', 'FK', 'FM', 'FO', 'FR', 'GA', 'GB', 'GD', 'GE',
  'GF', 'GG', 'GH', 'GI', 'GL', 'GM', 'GN', 'GP', 'GQ', 'GR',
  'GS', 'GT', 'GU', 'GW', 'GY', 'HK', 'HM', 'HN', 'HR', 'HT',
  'HU', 'ID', 'IE', 'IL', 'IM', 'IN', 'IO', 'IQ', 'IR', 'IS',
  'IT', 'JE', 'JM', 'JO', 'JP', 'KE', 'KG', 'KH', 'KI', 'KM',
  'KN', 'KP', 'KR', 'KW', 'KY', 'KZ', 'LA', 'LB', 'LC', 'LI',
  'LK', 'LR', 'LS', 'LT', 'LU', 'LV', 'LY', 'MA', 'MC', 'MD',
  'ME', 'MF', 'MG', 'MH', 'MK', 'ML', 'MM', 'MN', 'MO', 'MP',
  'MQ', 'MR', 'MS', 'MT', 'MU', 'MV', 'MW', 'MX', 'MY', 'MZ',
  'NA', 'NC', 'NE', 'NF', 'NG', 'NI', 'NL', 'NO', 'NP', 'NR',
  'NU', 'NZ', 'OM', 'PA', 'PE', 'PF', 'PG', 'PH', 'PK', 'PL',
  'PM', 'PN', 'PR', 'PS', 'PT', 'PW', 'PY', 'QA', 'RE', 'RO',
  'RS', 'RU', 'RW', 'SA', 'SB', 'SC', 'SD', 'SE', 'SG', 'SH',
  'SI', 'SJ', 'SK', 'SL', 'SM', 'SN', 'SO', 'SR', 'SS', 'ST',
  'SV', 'SX', 'SY', 'SZ', 'TC', 'TD', 'TF', 'TG', 'TH', 'TJ',
  'TK', 'TL', 'TM', 'TN', 'TO', 'TR', 'TT', 'TV', 'TW', 'TZ',
  'UA', 'UG', 'UM', 'UN', 'US', 'UY', 'UZ', 'VA', 'VC', 'VE',
  'VG', 'VI', 'VN', 'VU', 'WF', 'WS', 'XK', 'YE', 'YT', 'ZA',
  'ZM', 'ZW',
]);

export const RULESET_LABELS: Record<string, string> = {
  ads: '广告拦截',
  'category-ads-all': '广告拦截',
  'geosite-category-ads-all': '广告拦截',
  ai: 'AI 服务',
  'category-ai-!cn': 'AI 服务',
  'geosite-category-ai-!cn': 'AI 服务',
  openai: 'OpenAI',
  'geosite-openai': 'OpenAI',
  anthropic: 'Anthropic',
  claude: 'Claude',
  'geosite-anthropic': 'Anthropic',
  gemini: 'Google Gemini',
  'google-gemini': 'Google Gemini',
  'geosite-google-gemini': 'Google Gemini',
  google: 'Google 服务',
  'geosite-google': 'Google 服务',
  youtube: 'YouTube',
  'geosite-youtube': 'YouTube',
  telegram: 'Telegram',
  'geosite-telegram': 'Telegram',
  'geoip-telegram': 'Telegram',
  github: 'GitHub',
  'geosite-github': 'GitHub',
  apple: 'Apple 服务',
  'geosite-apple': 'Apple 服务',
  microsoft: 'Microsoft 服务',
  'geosite-microsoft': 'Microsoft 服务',
  netflix: 'Netflix',
  'geosite-netflix': 'Netflix',
  disney: 'Disney+',
  'geosite-disney': 'Disney+',
  spotify: 'Spotify',
  'geosite-spotify': 'Spotify',
  steam: 'Steam',
  'geosite-steam': 'Steam',
  'steam-cn': 'Steam 下载节点',
  cn: '中国大陆',
  'geosite-cn': '中国大陆',
  'geoip-cn': '中国大陆',
  private: '局域网',
  lan: '局域网',
  'geosite-private': '局域网',
  'geoip-private': '局域网',
};

const FALLBACK_NAME_REGIONS: Array<[string, string]> = [
  ['印度尼西亚', 'ID'], ['印尼', 'ID'], ['雅加达', 'ID'], ['INDONESIA', 'ID'],
  ['马来西亚', 'MY'], ['吉隆坡', 'MY'], ['MALAYSIA', 'MY'],
  ['澳大利亚', 'AU'], ['澳洲', 'AU'], ['悉尼', 'AU'], ['墨尔本', 'AU'], ['AUSTRALIA', 'AU'],
  ['马尔代夫', 'MV'], ['MALDIVES', 'MV'],
  ['巴基斯坦', 'PK'], ['PAKISTAN', 'PK'],
  ['新加坡', 'SG'], ['狮城', 'SG'], ['SINGAPORE', 'SG'],
  ['新西兰', 'NZ'], ['奥克兰', 'NZ'], ['NEW ZEALAND', 'NZ'],
  ['菲律宾', 'PH'], ['马尼拉', 'PH'], ['PHILIPPINES', 'PH'],
  ['加拿大', 'CA'], ['多伦多', 'CA'], ['温哥华', 'CA'], ['CANADA', 'CA'],
  ['墨西哥', 'MX'], ['MEXICO', 'MX'],
  ['阿根廷', 'AR'], ['ARGENTINA', 'AR'],
  ['意大利', 'IT'], ['米兰', 'IT'], ['罗马', 'IT'], ['ITALY', 'IT'],
  ['西班牙', 'ES'], ['马德里', 'ES'], ['SPAIN', 'ES'],
  ['葡萄牙', 'PT'], ['PORTUGAL', 'PT'],
  ['土耳其', 'TR'], ['伊斯坦布尔', 'TR'], ['TURKEY', 'TR'], ['TURKIYE', 'TR'],
  ['俄罗斯', 'RU'], ['莫斯科', 'RU'], ['RUSSIA', 'RU'],
  ['乌克兰', 'UA'], ['UKRAINE', 'UA'],
  ['阿联酋', 'AE'], ['迪拜', 'AE'], ['DUBAI', 'AE'],
  ['柬埔寨', 'KH'], ['哈萨克', 'KZ'], ['孟加拉', 'BD'], ['尼泊尔', 'NP'],
  ['台湾', 'TW'], ['台灣', 'TW'], ['台北', 'TW'], ['高雄', 'TW'], ['TAIWAN', 'TW'], ['TAIPEI', 'TW'],
  ['香港', 'HK'], ['深港', 'HK'], ['沪港', 'HK'], ['广港', 'HK'], ['HONG KONG', 'HK'],
  ['澳门', 'MO'], ['澳門', 'MO'], ['MACAU', 'MO'], ['MACAO', 'MO'],
  ['日本', 'JP'], ['东京', 'JP'], ['大阪', 'JP'], ['名古屋', 'JP'], ['JAPAN', 'JP'], ['TOKYO', 'JP'], ['OSAKA', 'JP'],
  ['美国', 'US'], ['美國', 'US'], ['美西', 'US'], ['美东', 'US'], ['洛杉矶', 'US'], ['圣何塞', 'US'], ['西雅图', 'US'], ['纽约', 'US'], ['硅谷', 'US'], ['UNITED STATES', 'US'],
  ['关岛', 'GU'], ['GUAM', 'GU'],
  ['韩国', 'KR'], ['韓國', 'KR'], ['首尔', 'KR'], ['KOREA', 'KR'], ['SEOUL', 'KR'],
  ['德国', 'DE'], ['法兰克福', 'DE'], ['GERMANY', 'DE'], ['FRANKFURT', 'DE'],
  ['英国', 'GB'], ['伦敦', 'GB'], ['UNITED KINGDOM', 'GB'], ['LONDON', 'GB'],
  ['法国', 'FR'], ['巴黎', 'FR'], ['FRANCE', 'FR'], ['PARIS', 'FR'],
  ['荷兰', 'NL'], ['阿姆斯特丹', 'NL'], ['NETHERLANDS', 'NL'], ['AMSTERDAM', 'NL'],
  ['泰国', 'TH'], ['曼谷', 'TH'], ['THAILAND', 'TH'], ['BANGKOK', 'TH'],
  ['越南', 'VN'], ['胡志明', 'VN'], ['河内', 'VN'], ['VIETNAM', 'VN'],
  ['印度', 'IN'], ['孟买', 'IN'], ['INDIA', 'IN'], ['MUMBAI', 'IN'],
  ['巴西', 'BR'], ['圣保罗', 'BR'], ['BRAZIL', 'BR'],
  ['智利', 'CL'], ['CHILE', 'CL'],
  ['瑞士', 'CH'], ['苏黎世', 'CH'], ['SWITZERLAND', 'CH'],
  ['瑞典', 'SE'], ['SWEDEN', 'SE'],
  ['挪威', 'NO'], ['NORWAY', 'NO'],
  ['芬兰', 'FI'], ['FINLAND', 'FI'],
  ['丹麦', 'DK'], ['DENMARK', 'DK'],
  ['波兰', 'PL'], ['POLAND', 'PL'],
  ['奥地利', 'AT'], ['AUSTRIA', 'AT'],
  ['比利时', 'BE'], ['BELGIUM', 'BE'],
  ['爱尔兰', 'IE'], ['IRELAND', 'IE'],
  ['冰岛', 'IS'], ['ICELAND', 'IS'],
  ['捷克', 'CZ'], ['匈牙利', 'HU'], ['罗马尼亚', 'RO'], ['希腊', 'GR'],
  ['以色列', 'IL'], ['沙特', 'SA'], ['卡塔尔', 'QA'], ['南非', 'ZA'], ['埃及', 'EG'], ['尼日利亚', 'NG'],
  ['中国', 'CN'], ['欧洲', 'EU'],
];

const FALLBACK_ASCII_WORD_REGIONS: Record<string, string> = {
  HK: 'HK', HKG: 'HK', HONGKONG: 'HK',
  MO: 'MO', MAC: 'MO',
  TW: 'TW', TWN: 'TW', TPE: 'TW',
  JP: 'JP', JPN: 'JP', TYO: 'JP', NRT: 'JP', KIX: 'JP', OSA: 'JP',
  KR: 'KR', KOR: 'KR', ICN: 'KR', SEL: 'KR',
  SG: 'SG', SGP: 'SG', SIN: 'SG',
  US: 'US', USA: 'US', LAX: 'US', SJC: 'US', SEA: 'US', NYC: 'US', ORD: 'US', DFW: 'US',
  GU: 'GU', GUM: 'GU',
  CA: 'CA', CAN: 'CA', YYZ: 'CA', YVR: 'CA',
  MX: 'MX', MEX: 'MX',
  DE: 'DE', DEU: 'DE', FRA: 'DE',
  GB: 'GB', GBR: 'GB', UK: 'GB', LON: 'GB', LHR: 'GB',
  FR: 'FR', CDG: 'FR',
  NL: 'NL', NLD: 'NL', AMS: 'NL',
  AU: 'AU', AUS: 'AU', SYD: 'AU', MEL: 'AU',
  NZ: 'NZ', NZL: 'NZ', AKL: 'NZ',
  TH: 'TH', THA: 'TH', BKK: 'TH',
  MYS: 'MY', KUL: 'MY',
  VN: 'VN', VNM: 'VN', SGN: 'VN', HAN: 'VN',
  IDN: 'ID', CGK: 'ID',
  PH: 'PH', PHL: 'PH', MNL: 'PH',
  IND: 'IN', BOM: 'IN',
  PK: 'PK', PAK: 'PK',
  MV: 'MV', MDV: 'MV',
  ITA: 'IT',
  ES: 'ES', ESP: 'ES',
  PT: 'PT', PRT: 'PT',
  CH: 'CH', CHE: 'CH', ZRH: 'CH',
  SE: 'SE', SWE: 'SE',
  NOR: 'NO',
  FI: 'FI', FIN: 'FI',
  DK: 'DK', DNK: 'DK',
  PL: 'PL', POL: 'PL',
  CZ: 'CZ', CZE: 'CZ',
  HU: 'HU', HUN: 'HU',
  RO: 'RO', ROU: 'RO',
  UA: 'UA', UKR: 'UA',
  RU: 'RU', RUS: 'RU',
  TR: 'TR', TUR: 'TR', IST: 'TR',
  AE: 'AE', UAE: 'AE', DXB: 'AE',
  IL: 'IL', ISR: 'IL',
  ZA: 'ZA', ZAF: 'ZA',
  BR: 'BR', BRA: 'BR', GRU: 'BR',
  AR: 'AR', ARG: 'AR', EZE: 'AR',
  CL: 'CL', CHL: 'CL',
  CO: 'CO', COL: 'CO',
  EU: 'EU',
};

/**
 * Strips leading Unicode Regional Indicator flag emojis (e.g. "🇭🇰 香港 IEPL 01" -> "香港 IEPL 01")
 * so Windows 11 DirectWrite never renders ugly miniature two-letter fallback glyphs beside <RegionFlag />.
 */
export function stripLeadingFlagEmoji(raw?: string): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return '';
  const codePoints = Array.from(trimmed);
  let idx = 0;
  let sawRegionalIndicator = false;
  while (idx < codePoints.length) {
    const cp = codePoints[idx].codePointAt(0) ?? 0;
    if (cp >= 0x1f1e6 && cp <= 0x1f1ff) {
      sawRegionalIndicator = true;
      idx += 1;
    } else if (sawRegionalIndicator && (cp === 0xfe0f || /\s/.test(codePoints[idx]))) {
      idx += 1;
    } else {
      break;
    }
  }
  if (!sawRegionalIndicator || idx <= 0) return trimmed;
  const stripped = codePoints.slice(idx).join('').trimStart();
  return stripped || trimmed;
}

/**
 * Extracts the first valid 2-letter ISO-3166 alpha-2 code from a Unicode Regional Indicator emoji pair.
 */
export function extractFlagEmojiIsoCode(text?: string): string {
  if (!text) return '';
  let prev = 0;
  for (const ch of Array.from(text)) {
    const cp = ch.codePointAt(0) ?? 0;
    if (cp >= 0x1f1e6 && cp <= 0x1f1ff) {
      if (prev >= 0x1f1e6 && prev <= 0x1f1ff) {
        let code =
          String.fromCharCode(65 + (prev - 0x1f1e6)) + String.fromCharCode(65 + (cp - 0x1f1e6));
        if (code === 'UK') code = 'GB';
        if (VALID_ISO_REGION_CODES.has(code)) {
          return code;
        }
        prev = 0;
        continue;
      }
      prev = cp;
      continue;
    }
    if (cp === 0xfe0f) continue;
    prev = 0;
  }
  return '';
}

/**
 * Resolves a region code, group ID, or node name into a canonical 2-letter ISO-3166 alpha-2 code (or "OTHER").
 * Includes the "AI" strategy-group ID guard so "AI 服务" never mis-resolves to Anguilla (AI).
 */
export function resolveRegionIsoCode(codeOrId?: string, fallbackName = ''): string {
  let norm = (codeOrId ?? '').trim().toUpperCase().replace(/-AUTO$/, '');
  if (norm === 'UK') norm = 'GB';
  if (norm.length === 2 && VALID_ISO_REGION_CODES.has(norm)) {
    const isAiStrategyGroup =
      norm === 'AI' && !fallbackName.includes('安圭拉') && !/anguilla/i.test(fallbackName);
    if (!isAiStrategyGroup) {
      return norm;
    }
  }

  if (fallbackName.trim()) {
    const fromEmoji = extractFlagEmojiIsoCode(fallbackName);
    if (fromEmoji) return fromEmoji;

    const upper = fallbackName.toUpperCase();
    let bestPos = Number.MAX_SAFE_INTEGER;
    let bestLen = 0;
    let bestCode = '';
    for (const [kw, iso] of FALLBACK_NAME_REGIONS) {
      const pos = upper.indexOf(kw);
      if (pos >= 0 && (pos < bestPos || (pos === bestPos && kw.length > bestLen))) {
        bestPos = pos;
        bestLen = kw.length;
        bestCode = iso;
      }
    }
    if (bestCode) return bestCode;

    const tokens = upper.match(/[A-Z]+/g) ?? [];
    for (const tok of tokens) {
      const iso = FALLBACK_ASCII_WORD_REGIONS[tok];
      if (iso) return iso;
    }
  }

  return 'OTHER';
}

/**
 * Computes effective ISO region code for a node, promoting live-probed exit.country when region is OTHER/blank.
 */
export function effectiveNodeRegion(
  node?: Pick<NodeStatusView, 'region' | 'name' | 'exit'> | null,
): string {
  if (!node) return 'OTHER';
  const rawRegion = (node.region ?? '').trim().toUpperCase();
  const exitCountry = (node.exit?.country ?? '').trim().toUpperCase();
  if ((!rawRegion || rawRegion === 'OTHER') && exitCountry) {
    const promoted = resolveRegionIsoCode(exitCountry);
    if (promoted !== 'OTHER') return promoted;
  }
  const direct = resolveRegionIsoCode(rawRegion, node.name);
  if (direct !== 'OTHER') return direct;
  if (exitCountry) {
    return resolveRegionIsoCode(exitCountry);
  }
  return 'OTHER';
}

/**
 * Humanizes an outbound target ID ("proxy", "auto", "direct", "block", group ID, or "source:nodeName")
 * into a clean display name without raw internal provider prefixes or leading flag emojis.
 */
export function humanizeOutboundName(
  snapshot: SnapshotView | undefined,
  targetId?: string,
): string {
  const t = (targetId ?? '').trim();
  if (!t) return '直连';
  const lower = t.toLowerCase();
  if (lower === 'direct') return '直连';
  if (lower === 'block' || lower === 'reject') return '拦截';
  if (lower === 'auto') return '自动选择';
  if (lower === 'proxy') return '主出口';

  const grp = snapshot?.groups.find((g) => g.id.toLowerCase() === lower);
  if (grp) {
    return grp.id.toLowerCase() === 'auto' ? '自动选择' : stripLeadingFlagEmoji(grp.name || grp.id);
  }
  const cfgGrp = snapshot?.config?.outbounds?.find((g) => g.id.toLowerCase() === lower);
  if (cfgGrp) {
    return stripLeadingFlagEmoji(cfgGrp.name || cfgGrp.id);
  }
  const node = snapshot?.nodes.find(
    (n) => n.tag.toLowerCase() === lower || n.id.toLowerCase() === lower,
  );
  if (node) {
    return stripLeadingFlagEmoji(node.name);
  }

  const colonIdx = t.indexOf(':');
  const strippedPrefix = colonIdx >= 0 ? t.slice(colonIdx + 1) : t;
  return stripLeadingFlagEmoji(strippedPrefix);
}

/**
 * Formats bytes/sec into a fixed-precision tabular readout with mandatory space before unit.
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
 * Formats an ISO timestamp or Unix epoch seconds into Chinese relative time with mandatory digit-unit space
 * ("刚刚", "18 秒前", "5 分钟前", "6 小时前", "3 天前").
 */
export function formatRelativeTimeCn(
  isoOrEpoch?: string | number | null,
  nowMs: number = Date.now(),
): string {
  if (isoOrEpoch === undefined || isoOrEpoch === null || isoOrEpoch === '') {
    return '';
  }
  let targetMs = NaN;
  if (typeof isoOrEpoch === 'number') {
    if (isoOrEpoch <= 0) return '';
    targetMs = isoOrEpoch > 1e12 ? isoOrEpoch : isoOrEpoch * 1000;
  } else {
    const parsed = Date.parse(isoOrEpoch);
    if (!Number.isNaN(parsed) && parsed > 0) {
      targetMs = parsed;
    }
  }
  if (!Number.isFinite(targetMs) || targetMs <= 0) return '';
  // Guard against Go zero-time "0001-01-01T00:00:00Z"
  if (targetMs < 946_684_800_000) return '';

  const diffSec = Math.max(0, Math.floor((nowMs - targetMs) / 1000));
  if (diffSec < 10) return '刚刚';
  if (diffSec < 60) return `${diffSec} 秒前`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`;
  return `${Math.floor(diffSec / 86400)} 天前`;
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

function isValidIPv4(s: string): boolean {
  const parts = s.split('.');
  if (parts.length !== 4) return false;
  return parts.every((p) => /^\d{1,3}$/.test(p) && Number(p) >= 0 && Number(p) <= 255);
}

function isValidIPv6(s: string): boolean {
  if (!s.includes(':')) return false;
  if (!/^[0-9a-fA-F:.]+$/.test(s)) return false;
  const doubleColons = s.split('::');
  if (doubleColons.length > 2) return false;
  const groups = s.split(':').filter((g) => g.length > 0);
  if (doubleColons.length === 1 && groups.length !== 8) return false;
  if (doubleColons.length === 2 && groups.length > 7) return false;
  return groups.every((g) => /^[0-9a-fA-F]{1,4}$/.test(g) || isValidIPv4(g));
}

export function formatIpCidrToken(ipOrCidr: string): string | null {
  let clean = ipOrCidr.trim();
  if (!clean) return null;
  // Strip brackets from [2001:db8::1] or [2001:db8::1]:443
  if (clean.startsWith('[')) {
    const closeIdx = clean.indexOf(']');
    if (closeIdx > 1) {
      clean = clean.slice(1, closeIdx);
    }
  }
  const slashIdx = clean.indexOf('/');
  if (slashIdx > 0) {
    const addr = clean.slice(0, slashIdx);
    const prefixStr = clean.slice(slashIdx + 1);
    if (!/^\d{1,3}$/.test(prefixStr)) return null;
    const prefix = Number(prefixStr);
    if (isValidIPv4(addr) && prefix >= 0 && prefix <= 32) {
      return `cidr:${addr}/${prefix}`;
    }
    if (isValidIPv6(addr) && prefix >= 0 && prefix <= 128) {
      return `cidr:${addr.toLowerCase()}/${prefix}`;
    }
    return null;
  }
  if (isValidIPv4(clean)) {
    return `cidr:${clean}/32`;
  }
  if (isValidIPv6(clean)) {
    return `cidr:${clean.toLowerCase()}/128`;
  }
  return null;
}

/**
 * Infers canonical Vane 2.0 "<kind>:<value>" match tokens from user quick-add input
 * supporting IPv4 (/32), IPv6 (/128), CIDRs, .exe apps, domain suffixes, domains, and explicit tokens.
 */
export function inferMatchTokens(
  rawInput: string,
  options?: { bareDomainMode?: 'domain' | 'suffix' },
): string[] {
  const parts = rawInput
    .split(/[\s,，;；]+/)
    .map((s) => s.trim())
    .filter(Boolean);

  if (parts.length === 0) {
    throw new Error('请输入域名、IP、网段或进程名');
  }

  const bareMode = options?.bareDomainMode ?? 'domain';

  return parts.map((rawItem) => {
    let item = rawItem;

    // Explicit <kind>:<value> check first (careful not to confuse IPv6 2001:db8::1 with kind:value!)
    const colonIdx = item.indexOf(':');
    if (colonIdx > 0) {
      const candidateKind = item.slice(0, colonIdx).toLowerCase();
      const candidateVal = item.slice(colonIdx + 1).trim();
      if (ALLOWED_MATCH_KINDS.has(candidateKind)) {
        if (!candidateVal) {
          throw new Error(`匹配值不能为空：${item}`);
        }
        if (candidateKind === 'cidr') {
          const normalizedCidr = formatIpCidrToken(candidateVal);
          return normalizedCidr ?? `cidr:${candidateVal}`;
        }
        return `${candidateKind}:${candidateVal}`;
      }
    }

    // Strip URL scheme/path if user pasted https://claude.ai/new
    if (/^[a-z]+:\/\//i.test(item)) {
      try {
        const parsed = new URL(item);
        if (parsed.hostname) {
          item = parsed.hostname;
        }
      } catch {
        // Keep raw item
      }
    }

    // IPv4 / IPv6 address or CIDR
    const cidrTok = formatIpCidrToken(item);
    if (cidrTok) {
      return cidrTok;
    }

    // Windows executable process name
    if (/\.exe$/i.test(item)) {
      return `app:${item}`;
    }

    // Leading +. or *. or . => suffix:<domain>
    if (item.startsWith('+.') || item.startsWith('*.')) {
      const domain = item.slice(2).trim().replace(/^\.+|\.+$/g, '');
      if (!domain) throw new Error(`无效域名后缀：${rawItem}`);
      return `suffix:${domain.toLowerCase()}`;
    }
    if (item.startsWith('.')) {
      const domain = item.slice(1).trim().replace(/^\.+|\.+$/g, '');
      if (!domain) throw new Error(`无效域名后缀：${rawItem}`);
      return `suffix:${domain.toLowerCase()}`;
    }

    // Domain name containing dot
    if (/^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$/.test(item)) {
      return `${bareMode}:${item.toLowerCase()}`;
    }

    return `keyword:${item}`;
  });
}

export function humanizeRuleToken(rawToken: string): {
  kind: string;
  kindLabel: string;
  display: string;
  isAscii: boolean;
} {
  const t = (rawToken ?? '').trim();
  const idx = t.indexOf(':');
  const kind = idx > 0 ? t.slice(0, idx).toLowerCase() : '';
  const val = idx > 0 ? t.slice(idx + 1).trim() : t;

  let kindLabel = '匹配';
  let display = val || t;
  switch (kind) {
    case 'domain':
    case 'full':
      kindLabel = '域名';
      break;
    case 'suffix':
    case 'domain_suffix':
      kindLabel = '后缀';
      display = val.startsWith('.') ? val : `.${val}`;
      break;
    case 'keyword':
    case 'domain_keyword':
      kindLabel = '关键词';
      break;
    case 'cidr':
    case 'ip':
    case 'ip_cidr':
      kindLabel = '网段';
      break;
    case 'app':
    case 'process':
    case 'process_name':
    case 'package':
    case 'package_name':
      kindLabel = '应用';
      break;
    case 'ruleset':
    case 'geosite':
    case 'geoip':
      kindLabel = '规则集';
      display = RULESET_LABELS[val.toLowerCase()] ?? val;
      break;
    default:
      kindLabel = kind || '规则';
  }
  return {
    kind,
    kindLabel,
    display,
    isAscii: /^[\x20-\x7E]+$/.test(display),
  };
}

/**
 * Summarizes a route's match & exclude token arrays into a concise primary label + kind subtitle,
 * anchoring on built-in rulesets (e.g. "AI 服务" + "规则集 · +1 · 豁免 1") when present.
 */
export function summarizeRouteMatch(
  match: string[],
  exclude?: string[],
): {
  kindLabel: string;
  primary: string;
  extraCount: number;
  excludeCount: number;
  isAscii: boolean;
} {
  const cleaned = (match ?? []).map((s) => s.trim()).filter(Boolean);
  const exclCount = (exclude ?? []).map((s) => s.trim()).filter(Boolean).length;
  if (cleaned.length === 0) {
    return { kindLabel: '规则', primary: '—', extraCount: 0, excludeCount: exclCount, isAscii: false };
  }

  const parsed = cleaned.map((tok) => humanizeRuleToken(tok));
  const rulesetItems = parsed.filter(
    (p) => p.kind === 'ruleset' || p.kind === 'geosite' || p.kind === 'geoip',
  );

  if (rulesetItems.length > 0) {
    const uniqueNames = Array.from(new Set(rulesetItems.map((r) => r.display)));
    const primary =
      uniqueNames.length === 1
        ? uniqueNames[0]
        : uniqueNames.length === 2
          ? `${uniqueNames[0]} & ${uniqueNames[1]}`
          : `${uniqueNames[0]} · ${uniqueNames[1]} 等`;
    const baseKind = rulesetItems.length > 1 ? `${rulesetItems.length} 个规则集` : '规则集';
    const addedCount = cleaned.length - rulesetItems.length;
    const parts = [baseKind];
    if (addedCount > 0) parts.push(`+${addedCount}`);
    if (exclCount > 0) parts.push(`豁免 ${exclCount}`);
    return {
      kindLabel: parts.join(' · '),
      primary,
      extraCount: 0,
      excludeCount: exclCount,
      isAscii: /^[\x20-\x7E]+$/.test(primary),
    };
  }

  const first = parsed[0];
  const extraCount = Math.max(0, parsed.length - 1);
  const kindParts = [first.kindLabel];
  if (exclCount > 0) kindParts.push(`豁免 ${exclCount}`);
  return {
    kindLabel: kindParts.join(' · '),
    primary: first.display,
    extraCount,
    excludeCount: exclCount,
    isAscii: first.isAscii,
  };
}

/**
 * Pure-checklist Strategy Group helpers (matching Android UiHumanizers).
 */
export function isPinnedSingleNodeGroup(group?: GroupView): boolean {
  if (!group || group.builtin) return false;
  const idLower = group.id.toLowerCase();
  if (idLower === 'proxy' || idLower === 'auto') return false;
  if (group.type !== 'selector' && group.type !== 'select') return false;
  if ((group.mode ?? '').toLowerCase() === 'exclude') return false;
  const cfg = group.configuredNodes ?? [];
  const mem = group.members ?? [];
  return (cfg.length === 1 && mem.length <= 1) || (cfg.length === 0 && mem.length === 1);
}

export function resolveMatchedNodeTags(
  nodes: NodeStatusView[],
  configuredRefs?: string[],
): Set<string> {
  const out = new Set<string>();
  if (!configuredRefs || configuredRefs.length === 0 || nodes.length === 0) return out;
  const tokenSet = new Set(configuredRefs.map((s) => s.trim()).filter(Boolean));
  for (const n of nodes) {
    const cleanName = stripLeadingFlagEmoji(n.name);
    if (
      tokenSet.has(n.tag) ||
      tokenSet.has(n.id) ||
      tokenSet.has(n.name.trim()) ||
      tokenSet.has(cleanName)
    ) {
      out.add(n.tag);
    }
  }
  return out;
}

export function formatStrategyGroupSubtitle(
  group: GroupView,
  snapshot?: SnapshotView,
): string {
  if (isPinnedSingleNodeGroup(group)) {
    const pinRef = group.members?.[0] || group.configuredNodes?.[0] || '';
    const targetName = pinRef ? humanizeOutboundName(snapshot, pinRef) : '';
    return targetName ? `固定单节点 · ${targetName}` : '固定单节点';
  }
  const strategyLabel = group.type === 'selector' || group.type === 'select' ? '手动选择' : '自动测速';
  if ((group.mode ?? '').toLowerCase() === 'exclude') {
    const excludedCount = group.configuredNodes?.length ?? 0;
    return `排除 ${excludedCount} 个节点 · ${strategyLabel}`;
  }
  const count = group.members?.length ?? group.configuredNodes?.length ?? 0;
  return `${count} 个节点 · ${strategyLabel}`;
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
