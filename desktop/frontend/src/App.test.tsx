import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { backend } from './bridge';
import { RegionOrSemanticLead } from './components/Primitives';
import { ConfigPage } from './pages/ConfigPage';
import {
  appendChainNode,
  moveChainNode,
  nextChainGroupId,
  ProbeVerdictCard,
  ProxyPage,
  removeChainNode,
} from './pages/ProxyPage';
import { formatStrategyGroupSubtitle, latencyTone } from './utils/format';

describe('Vane 2.0 Windows 11 shell & ConfigPage contracts', () => {
  const origWindow = globalThis.window;
  const origDocument = globalThis.document;
  let consoleErrSpy: ReturnType<typeof vi.spyOn> | undefined;

  beforeEach(() => {
    (globalThis as unknown as { window: unknown }).window = {
      location: { search: '' },
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      requestAnimationFrame: vi.fn(() => 1),
      cancelAnimationFrame: vi.fn(),
      setTimeout: globalThis.setTimeout.bind(globalThis),
      clearTimeout: globalThis.clearTimeout.bind(globalThis),
    };
    (globalThis as unknown as { document: unknown }).document = {
      documentElement: {
        dataset: { theme: 'light' },
        setAttribute: vi.fn(),
      },
    };
    const origError = console.error;
    consoleErrSpy = vi.spyOn(console, 'error').mockImplementation((msg, ...rest) => {
      if (typeof msg === 'string' && msg.includes('useLayoutEffect does nothing on the server')) {
        return;
      }
      origError(msg, ...rest);
    });
  });

  afterEach(() => {
    consoleErrSpy?.mockRestore();
    (globalThis as unknown as { window: unknown }).window = origWindow;
    (globalThis as unknown as { document: unknown }).document = origDocument;
  });

  it('renders Windows 11 right-aligned caption controls in order and removes all macOS traffic lights', () => {
    const html = renderToStaticMarkup(<App />);

    expect(html).not.toContain('v-traffic-lights');
    expect(html).not.toContain('v-tl-btn');
    expect(html).toContain('v-winbar');
    expect(html).toContain('v-win-controls');

    const minIdx = html.indexOf('title="最小化"');
    const maxIdx = html.indexOf('title="最大化"');
    const closeIdx = html.indexOf('title="隐藏至系统托盘"');
    expect(minIdx).toBeGreaterThan(-1);
    expect(maxIdx).toBeGreaterThan(minIdx);
    expect(closeIdx).toBeGreaterThan(maxIdx);
  });

  it('synchronizes windowIsMaximised via Wails runtime and preview fallback', async () => {
    expect(await backend.windowIsMaximised()).toBe(false);
    await backend.windowToggleMaximise();
    expect(await backend.windowIsMaximised()).toBe(true);
    await backend.windowToggleMaximise();
    expect(await backend.windowIsMaximised()).toBe(false);

    (window as unknown as { runtime: unknown }).runtime = {
      EventsOn: () => () => {},
      WindowIsMaximised: async () => true,
    };
    expect(await backend.windowIsMaximised()).toBe(true);
  });

  it('removes Vane v1 migration wizard and bindings and reports official 2.0.0 version', async () => {
    expect('migrateV1' in backend).toBe(false);

    const boot = await backend.getBootstrapState();
    expect(boot.version).toBe('2.0.0');
    expect(boot.snapshot?.version).toBe('2.0.0');

    const html = renderToStaticMarkup(
      <ConfigPage
        snapshot={boot.snapshot}
        connected={true}
        themePref="system"
        autoStart={true}
        uwp={boot.uwp}
        serviceStatus={boot.service}
        onSnapshot={() => {}}
        onThemeChange={() => {}}
        onAutoStartChange={() => {}}
        onUwpChange={() => {}}
        onServiceStatusChange={() => {}}
        onOpenYaml={() => {}}
        onToast={() => {}}
      />,
    );

    expect(html).not.toContain('从 Vane v1 导入配置');
    expect(html).not.toContain('迁移向导');
    expect(html).toContain('Vane 2.0.0');
    expect(html).not.toContain('alpha');
  });

  it('matches Android 1:1 ProbeVerdictCard (C4), ProxyPage states, RegionOrSemanticLead, and latencyTone thresholds', async () => {
    expect(latencyTone(0)).toBe('idle');
    expect(latencyTone(185)).toBe('good');
    expect(latencyTone(210)).toBe('warn');
    expect(latencyTone(450)).toBe('slow');

    const matchedHtml = renderToStaticMarkup(
      <ProbeVerdictCard
        probe={{ status: 'matched', matchedToken: 'suffix:claude.ai (Anthropic)', suggestedToken: 'domain:claude.ai' }}
        canRemoveLastMatch={true}
        addedRules={[]}
        onAddSupplement={() => {}}
        onExempt={() => {}}
        onRestore={() => {}}
      />,
    );
    expect(matchedHtml).toContain('已包含在本规则内');
    expect(matchedHtml).toContain('命中 claude.ai (后缀 · Anthropic)');
    expect(matchedHtml).toContain('>豁免<');

    const excludedHtml = renderToStaticMarkup(
      <ProbeVerdictCard
        probe={{ status: 'excluded', matchedToken: 'domain:copilot.microsoft.com' }}
        canRemoveLastMatch={true}
        addedRules={[]}
        onAddSupplement={() => {}}
        onExempt={() => {}}
        onRestore={() => {}}
      />,
    );
    expect(excludedHtml).toContain('已从本规则豁免');
    expect(excludedHtml).toContain('豁免项 copilot.microsoft.com (域名)');
    expect(excludedHtml).toContain('>恢复<');

    const unmatchedHtml = renderToStaticMarkup(
      <ProbeVerdictCard
        probe={{ status: 'unmatched', suggestedToken: 'suffix:cursor.com' }}
        canRemoveLastMatch={true}
        addedRules={[]}
        onAddSupplement={() => {}}
        onExempt={() => {}}
        onRestore={() => {}}
      />,
    );
    expect(unmatchedHtml).toContain('未包含在本规则内');
    expect(unmatchedHtml).toContain('可按 cursor.com (后缀) 补充进本组');
    expect(unmatchedHtml).toContain('>+ 补充<');

    const boot = await backend.getBootstrapState();
    const snap = structuredClone(boot.snapshot!);
    snap.warnings = ['节点源刷新超时，已沿用本地缓存'];
    if (snap.routes[0]) snap.routes[0].skipped = true;

    const proxyHtml = renderToStaticMarkup(
      <ProxyPage
        snapshot={snap}
        connected={true}
        takeoverTransitioning={true}
        onSnapshot={() => {}}
        onOpenYaml={() => {}}
        onToast={() => {}}
      />,
    );
    expect(proxyHtml).toContain('正在切换…');
    expect(proxyHtml).toContain('节点源刷新超时，已沿用本地缓存');
    expect(proxyHtml).not.toContain('容错提示');

    const leadHtml = renderToStaticMarkup(<RegionOrSemanticLead codeOrId="pin" />);
    expect(leadHtml).toContain('M12 16.5V21');
  });

  it('builds ordered visual chains and persists them as selectable chain groups', async () => {
    expect(appendChainNode([], 'entry')).toEqual(['entry']);
    expect(appendChainNode(['entry'], 'entry')).toEqual(['entry']);
    expect(appendChainNode(['entry', 'mid'], 'exit')).toEqual(['entry', 'mid', 'exit']);
    expect(moveChainNode(['entry', 'mid', 'exit'], 2, 0)).toEqual(['exit', 'entry', 'mid']);
    expect(moveChainNode(['entry', 'mid', 'exit'], 0, 2)).toEqual(['mid', 'exit', 'entry']);
    expect(moveChainNode(['entry', 'mid'], 0, 0)).toEqual(['entry', 'mid']);
    expect(moveChainNode(['entry', 'mid'], -1, 5)).toEqual(['entry', 'mid']);
    expect(removeChainNode(['entry', 'mid', 'exit'], 'mid')).toEqual(['entry', 'exit']);
    expect(nextChainGroupId(['proxy', 'auto', 'chain-1', 'chain-3'])).toBe('chain-2');

    const boot = await backend.getBootstrapState();
    const nodes = boot.snapshot!.nodes;
    expect(nodes.length).toBeGreaterThanOrEqual(3);
    const tags = [nodes[0].tag, nodes[1].tag, nodes[2].tag];
    const id = 'chain-ui-test';
    const saved = await backend.upsertOutboundGroup({
      id,
      name: 'VPS to ISP',
      type: 'chain',
      nodes: tags,
    });
    const group = saved.groups.find((g) => g.id === id);
    if (!group) throw new Error('saved visual chain group missing');
    expect(group?.type).toBe('chain');
    expect(group?.members).toEqual(tags);
    expect(group?.selected).toBe(tags[2]);
    expect(group?.node).toBe(tags[2]);
    expect(group?.via).toBe(tags[1]);
    expect(formatStrategyGroupSubtitle(group, saved)).toContain('链式代理 ·');
    expect(formatStrategyGroupSubtitle(group, saved)).toContain('→');

    const activated = await backend.selectOutbound('proxy', id);
    expect(activated.local.mainOutbound).toBe(id);
    const proxy = activated.groups.find((g) => g.id === 'proxy');
    expect(proxy?.selected).toBe(id);

    await expect(
      backend.upsertOutboundGroup({ id: 'bad-chain', name: 'bad', type: 'chain', nodes: [tags[0]] }),
    ).rejects.toThrow('at least two');
    await backend.removeOutboundGroup(id);
  });
});
