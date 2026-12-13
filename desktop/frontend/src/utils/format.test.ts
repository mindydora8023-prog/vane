import { describe, expect, it } from 'vitest';
import {
  computeActiveSources,
  effectiveNodeRegion,
  formatBytes,
  formatExpiryDays,
  formatIpCidrToken,
  formatLatency,
  formatRate,
  formatRelativeTimeCn,
  formatUsagePercent,
  humanizeOutboundName,
  inferMatchTokens,
  isPinnedSingleNodeGroup,
  redactUrlToOrigin,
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
    expect(formatRate(12_582_912)).toBe('12.0 MB/s');
    expect(formatBytes(53_687_091_200)).toBe('50.0 GB');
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
    expect(s.kindLabel).toBe('域名');
    expect(s.primary).toBe('claude.ai');
    expect(s.extraCount).toBe(1);
    expect(s.isAscii).toBe(true);

    const aiOverride = summarizeRouteMatch(
      ['ruleset:ai', 'suffix:cursor.com'],
      ['domain:copilot.microsoft.com'],
    );
    expect(aiOverride.primary).toBe('AI 服务');
    expect(aiOverride.kindLabel).toBe('规则集 · +1 · 豁免 1');
    expect(aiOverride.extraCount).toBe(0);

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

    expect(formatExpiryDays(0)).toBe('长期有效');
    expect(formatExpiryDays(1000, 2_000_000)).toBe('已到期');
  });
});
