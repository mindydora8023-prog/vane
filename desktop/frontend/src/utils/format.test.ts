import { describe, expect, it } from 'vitest';
import type { ConnectionRecord, SnapshotView } from '../types';
import {
  adaptiveRulePageSize,
  computeActiveSources,
  describeExpiry,
  displayConnectionHost,
  effectiveNodeRegion,
  formatBytes,
  formatExpiryDays,
  formatIpCidrToken,
  formatLatency,
  formatProviderSubtitle,
  formatRate,
  formatRelativeTimeCn,
  formatStrategyGroupSubtitle,
  formatUsagePercent,
  formatWebDavSyncStatus,
  formatConnectionChain,
  humanizeOutboundName,
  inferMatchTokens,
  isPinnedSingleNodeGroup,
  redactUrlToOrigin,
  resolveConnectionLeafOutbound,
  resolveRegionIsoCode,
  stripLeadingFlagEmoji,
  summarizeRouteMatch,
} from './format';

describe('Vane 2.0 formatting, redaction, ISO-3166 region resolution, and route token inference', () => {
  it('never emits raw floating-point tails in percentages, rates, or byte totals', () => {
    const usage = formatUsagePercent(35, 1000);
    expect(usage.label).toBe('3.5%');
    expect(usage.label).not.toContain('0000');

    expect(formatRate(0)).toBe('0 B/s');
    expect(formatRate(1536)).toBe('1.5 KB/s');
    expect(formatRate(12_582_912)).toBe('12 MB/s');
    expect(formatBytes(53_687_091_200)).toBe('50 GB');
    expect(formatBytes(3287)).toBe('3.21 KB');
    expect(formatBytes(78_597_365_350)).toBe('73.2 GB');
    expect(formatBytes(137_438_953_472)).toBe('128 GB');
    expect(formatBytes(138_727_418_675)).toBe('129.2 GB');
    expect(formatLatency(42.4)).toBe('42 ms');
    expect(formatLatency(0)).toBe('—');
  });

  it('redacts subscription and WebDAV URLs strictly to scheme://host[:port]', () => {
    expect(
      redactUrlToOrigin('https://sub1.example.com/api/v1/client/subscribe?token=secret123&flag=clash'),
    ).toBe('https://sub1.example.com');
    expect(
      redactUrlToOrigin('https://dav.example.com:8443/remote.php/dav/files/alice/vane.enc'),
    ).toBe('https://dav.example.com:8443');
    expect(redactUrlToOrigin('https://sub.example.com:443/sub?token=abc')).toBe(
      'https://sub.example.com',
    );
    expect(redactUrlToOrigin('not-a-valid-url-with-secret')).toBe('<redacted>');
  });

  it('strips leading Unicode Regional Indicator flag emojis cleanly for Windows 11 rendering', () => {
    expect(stripLeadingFlagEmoji('🇭🇰 香港 IEPL 01')).toBe('香港 IEPL 01');
    expect(stripLeadingFlagEmoji('🇺🇸🇯🇵 美日中转 02')).toBe('美日中转 02');
    expect(stripLeadingFlagEmoji('🇳🇱 阿姆斯特丹 BGP')).toBe('阿姆斯特丹 BGP');
    expect(stripLeadingFlagEmoji('东京 BGP 01')).toBe('东京 BGP 01');
    expect(stripLeadingFlagEmoji('🇭🇰')).toBe('🇭🇰');
  });

  it('resolves all ISO-3166 region codes, promotes probed exit.country, and guards AI group ID', () => {
    expect(resolveRegionIsoCode('NL')).toBe('NL');
    expect(resolveRegionIsoCode('uk')).toBe('GB');
    expect(resolveRegionIsoCode('tw-auto')).toBe('TW');
    expect(resolveRegionIsoCode('ai', 'AI 服务优选')).toBe('OTHER');
    expect(resolveRegionIsoCode('ai', '安圭拉节点')).toBe('AI');
    expect(resolveRegionIsoCode('OTHER', '🇳🇱 阿姆斯特丹 01')).toBe('NL');
    expect(resolveRegionIsoCode('OTHER', 'Plus Status Mode 01')).toBe('OTHER');
    expect(resolveRegionIsoCode('OTHER', 'GCP-TPE-01')).toBe('TW');

    expect(
      effectiveNodeRegion({
        name: 'GCP-Reality-01',
        region: 'OTHER',
        exit: { nodeTag: 'gcp-1', ip: '35.201.12.1', country: 'TW', checkedAt: 100 },
      }),
    ).toBe('TW');
  });

  it('infers canonical route match tokens including IPv4 /32, IPv6 /128 CIDRs, and suffix bareDomainMode', () => {
    expect(inferMatchTokens('claude.ai')).toEqual(['domain:claude.ai']);
    expect(inferMatchTokens('cursor.com', { bareDomainMode: 'suffix' })).toEqual([
      'suffix:cursor.com',
    ]);
    expect(inferMatchTokens('domain:cursor.com', { bareDomainMode: 'suffix' })).toEqual([
      'domain:cursor.com',
    ]);
    expect(inferMatchTokens('.anthropic.com')).toEqual(['suffix:anthropic.com']);
    expect(inferMatchTokens('+.openai.com')).toEqual(['suffix:openai.com']);
    expect(inferMatchTokens('Weixin.exe')).toEqual(['app:Weixin.exe']);
    expect(inferMatchTokens('100.64.0.0/10')).toEqual(['cidr:100.64.0.0/10']);
    expect(inferMatchTokens('1.1.1.1')).toEqual(['cidr:1.1.1.1/32']);
    expect(inferMatchTokens('2404:6800:4005:80a::200e')).toEqual([
      'cidr:2404:6800:4005:80a::200e/128',
    ]);
    expect(inferMatchTokens('fd7a:115c:a1e0::/48')).toEqual(['cidr:fd7a:115c:a1e0::/48']);
    expect(formatIpCidrToken('[2001:db8::1]:443')).toBe('cidr:2001:db8::1/128');
    expect(inferMatchTokens('domain:api.github.com app:Code.exe')).toEqual([
      'domain:api.github.com',
      'app:Code.exe',
    ]);
  });

  it('summarizes ruleset-anchored routes with +added and 豁免 counts across all 18 rulesets', () => {
    const s = summarizeRouteMatch(['domain:claude.ai', 'suffix:anthropic.com']);
    expect(s.kindLabel).toBe('域名 +1');
    expect(s.primary).toBe('claude.ai');
    expect(s.extraCount).toBe(1);
    expect(s.isAscii).toBe(true);

    const aiOverride = summarizeRouteMatch(
      ['ruleset:ai', 'suffix:cursor.com'],
      ['domain:copilot.microsoft.com'],
    );
    expect(aiOverride.primary).toBe('AI 服务');
    expect(aiOverride.kindLabel).toBe('规则集 · +1 / 豁免 1');
    expect(aiOverride.extraCount).toBe(0);

    expect(summarizeRouteMatch(['suffix:steamcontent.com', 'suffix:steamserver.net']).primary).toBe(
      'Steam 下载节点',
    );

    const openai = summarizeRouteMatch(['ruleset:openai']);
    expect(openai.primary).toBe('OpenAI');
    expect(openai.kindLabel).toBe('规则集');
  });

  it('humanizes outbound names and formats Chinese relative time with mandatory spaces', () => {
    expect(humanizeOutboundName(undefined, 'proxy')).toBe('主出口');
    expect(humanizeOutboundName(undefined, 'auto')).toBe('自动选择');
    expect(humanizeOutboundName(undefined, 'direct')).toBe('直连');
    expect(humanizeOutboundName(undefined, 'block')).toBe('拦截');
    expect(humanizeOutboundName(undefined, 'main:🇭🇰 香港 IEPL 01')).toBe('香港 IEPL 01');

    const now = 1_765_000_000_000;
    expect(formatRelativeTimeCn(new Date(now - 5_000).toISOString(), now)).toBe('刚刚');
    expect(formatRelativeTimeCn(new Date(now - 1800_000).toISOString(), now)).toBe('30 分钟前');
    expect(formatRelativeTimeCn(new Date(now - 21_600_000).toISOString(), now)).toBe('6 小时前');

    expect(
      isPinnedSingleNodeGroup({
        id: 'pin-us',
        name: '固定美西',
        type: 'selector',
        mode: 'include',
        configuredNodes: ['self-us-lax'],
        members: ['self-us-lax'],
      }),
    ).toBe(true);

    expect(
      formatStrategyGroupSubtitle({
        id: 'ai-grp',
        name: 'AI优选',
        type: 'urltest',
        mode: 'include',
        configuredNodes: ['a', 'b', 'c'],
        members: ['a', 'b', 'c'],
      }),
    ).toBe('3 个节点 · 自动选择');

    expect(
      formatStrategyGroupSubtitle({
        id: 'ex-grp',
        name: '非港节点',
        type: 'urltest',
        mode: 'exclude',
        configuredNodes: ['hk-1', 'hk-2'],
        members: ['us-1', 'jp-1', 'sg-1'],
      }),
    ).toBe('已排除 2 个节点');
  });

  it('computes active sources and triggers >= 2 source filter capsules accurately', () => {
    const single = computeActiveSources(
      [
        {
          id: 'main',
          name: '主力专线',
          badge: '主力',
          url: 'https://a.example.com',
          enabled: true,
          nodeCount: 8,
          usage: { upload: 0, download: 0, total: 0, expire: 0 },
        },
        {
          id: 'backup',
          name: '备用',
          badge: '备用',
          url: 'https://b.example.com',
          enabled: false,
          nodeCount: 4,
          usage: { upload: 0, download: 0, total: 0, expire: 0 },
        },
      ],
      { nodes: [] },
      [],
    );
    expect(single).toHaveLength(1);

    const multiWithInline = computeActiveSources(
      [
        {
          id: 'main',
          name: '主力专线',
          badge: '主力',
          url: 'https://a.example.com',
          enabled: true,
          nodeCount: 8,
          usage: { upload: 0, download: 0, total: 0, expire: 0 },
        },
      ],
      { nodes: [{ id: 'self-us', name: '美西自建', uri: 'vless://x', enabled: true }] },
      [],
    );
    expect(multiWithInline.map((s) => s.badge)).toEqual(['主力', '自建']);

    expect(formatExpiryDays(0)).toBe('');
    expect(formatExpiryDays(1000, 2_000_000)).toBe('已过期');
    expect(describeExpiry(1000 + 3600, 1000_000)).toEqual({ text: '今日到期', tone: 'warning' });
    expect(describeExpiry(1000 + 6.5 * 86_400, 1000_000)).toEqual({
      text: '剩余 6 天',
      tone: 'warning',
    });
    expect(describeExpiry(1000 + 30 * 86_400, 1000_000)).toEqual({ text: '剩余 30 天', tone: 'muted' });
  });

  it('resolves connection outbound to the real landing leaf node, never a strategy group', () => {
    const snap = {
      groups: [
        { id: 'proxy', name: '主出口', type: 'selector', selected: 'auto', members: ['auto', 'ai'] },
        { id: 'auto', name: '自动选择', type: 'urltest', selected: '', members: ['main:HK-01'] },
        { id: 'ai', name: 'AI服务', type: 'urltest', selected: 'main:US-07', members: ['main:US-07'] },
      ],
      nodes: [
        { tag: 'main:HK-01', id: 'HK-01', name: '🇭🇰 香港 01', sourceId: 'main', sourceBadge: '', protocol: 'vless', region: 'HK' },
        { tag: 'main:US-07', id: 'US-07', name: '🇺🇸 美国-家宽 07', sourceId: 'main', sourceBadge: '', protocol: 'vless', region: 'US' },
      ],
    } as unknown as SnapshotView;
    expect(resolveConnectionLeafOutbound(snap, { outbound: 'auto', chains: [] }).label).toBe('香港 01');
    expect(resolveConnectionLeafOutbound(snap, { outbound: 'ai', chains: [] }).label).toBe('美国-家宽 07');
    expect(resolveConnectionLeafOutbound(snap, { outbound: 'proxy', chains: [] }).label).toBe('香港 01');
    expect(resolveConnectionLeafOutbound(snap, { outbound: '', chains: ['proxy', 'direct'] })).toEqual({
      label: '直连',
      tone: 'direct',
    });
    expect(resolveConnectionLeafOutbound(snap, { outbound: 'block', chains: [] }).tone).toBe('block');
    expect(
      displayConnectionHost({ domain: '', ip: '1.2.3.4', port: 8443, destination: '1.2.3.4:8443' } as ConnectionRecord),
    ).toBe('1.2.3.4:8443');
    expect(formatConnectionChain(snap, { outbound: 'us-07', chains: ['proxy', 'ai'] })).toBe(
      '主出口 → AI服务 → 美国-家宽 07',
    );
    expect(formatWebDavSyncStatus(undefined, false, false)).toBe('未配置');
    expect(
      formatProviderSubtitle({
        id: 'p1',
        name: '主力',
        badge: '主力',
        url: 'https://sub.example.com/path?token=123',
        enabled: false,
        nodeCount: 12,
        usage: { upload: 0, download: 0, total: 0, expire: 0 },
      }),
    ).toBe('sub.example.com · 已停用');
  });

  it('uses one viewport pagination rule for desktop and Android WebView hosts', () => {
    expect(adaptiveRulePageSize(912, 1290)).toBe(12);
    expect(adaptiveRulePageSize(880, 620)).toBe(4);
    // Inner portrait: desktop at Windows 150% and phone WebView agree on 5.
    expect(adaptiveRulePageSize(608, 860)).toBe(5);
    // Inner landscape and outer folded both use the tight 4-row touch layout.
    expect(adaptiveRulePageSize(860, 608)).toBe(4);
    expect(adaptiveRulePageSize(425, 623)).toBe(4);
    expect(adaptiveRulePageSize(320, 480)).toBe(4);
    expect(adaptiveRulePageSize(1200, 300)).toBe(4);
    expect(adaptiveRulePageSize(1440, 1000)).toBe(12);
  });
});
