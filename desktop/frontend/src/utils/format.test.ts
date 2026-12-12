import { describe, expect, it } from 'vitest';
import {
  computeActiveSources,
  formatBytes,
  formatExpiryDays,
  formatLatency,
  formatRate,
  formatUsagePercent,
  inferMatchTokens,
  redactUrlToOrigin,
  summarizeRouteMatch,
} from './format';

describe('Vane 2.0 formatting, redaction, and route token inference', () => {
  it('never emits raw floating-point tails in percentages, rates, or byte totals', () => {
    // Classic IEEE-754 trap: 0.035 * 100 === 3.5000000000000004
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
    expect(redactUrlToOrigin('https://sub1.example.com/api/v1/client/subscribe?token=secret123&flag=clash')).toBe(
      'https://sub1.example.com',
    );
    expect(redactUrlToOrigin('https://dav.example.com:8443/remote.php/dav/files/alice/vane.enc')).toBe(
      'https://dav.example.com:8443',
    );
    expect(redactUrlToOrigin('https://sub.example.com:443/sub?token=abc')).toBe('https://sub.example.com');
    expect(redactUrlToOrigin('not-a-valid-url-with-secret')).toBe('<redacted>');
  });

  it('infers canonical Vane 2.0 route match tokens from quick-add input', () => {
    expect(inferMatchTokens('claude.ai')).toEqual(['domain:claude.ai']);
    expect(inferMatchTokens('.anthropic.com')).toEqual(['suffix:anthropic.com']);
    expect(inferMatchTokens('+.openai.com')).toEqual(['suffix:openai.com']);
    expect(inferMatchTokens('Weixin.exe')).toEqual(['app:Weixin.exe']);
    expect(inferMatchTokens('100.64.0.0/10')).toEqual(['cidr:100.64.0.0/10']);
    expect(inferMatchTokens('1.1.1.1')).toEqual(['cidr:1.1.1.1/32']);
    expect(inferMatchTokens('domain:api.github.com app:Code.exe')).toEqual([
      'domain:api.github.com',
      'app:Code.exe',
    ]);
  });

  it('summarizes route match tokens cleanly', () => {
    const s = summarizeRouteMatch(['domain:claude.ai', 'suffix:anthropic.com']);
    expect(s.kindLabel).toBe('域名');
    expect(s.primary).toBe('claude.ai');
    expect(s.extraCount).toBe(1);
    expect(s.isAscii).toBe(true);

    const ads = summarizeRouteMatch(['ruleset:ads']);
    expect(ads.kindLabel).toBe('规则集');
    expect(ads.isAscii).toBe(false);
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
