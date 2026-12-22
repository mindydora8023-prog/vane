import type {
  BootstrapState,
  BuiltinRuleItem,
  ConnectionsView,
  DaemonStatePayload,
  EffectiveTheme,
  ExitInfo,
  OutboundGroupInput,
  ProviderInput,
  ProviderView,
  RouteInspectView,
  RouteProbeVerdict,
  RouteRulesPage,
  RuleRow,
  RuleTablePage,
  RoutingMode,
  SnapshotView,
  SyncConfigInput,
  SyncOutcome,
  TakeoverMethod,
  ThemePref,
  TickView,
  UWPStatus,
  WindowsServiceStatus,
  YAMLCheckResult,
} from './types';
import { inferMatchTokens, redactUrlToOrigin } from './utils/format';

export type { DaemonStatePayload };

interface WailsDesktopAPI {
  GetBootstrapState(): Promise<BootstrapState>;
  ReconnectDaemon(): Promise<BootstrapState>;
  SetTakeover(enabled: boolean, method: string): Promise<SnapshotView>;
  SetMode(mode: string): Promise<SnapshotView>;
  SelectOutbound(groupID: string, targetID: string): Promise<SnapshotView>;
  UpsertOutboundGroup(input: OutboundGroupInput): Promise<SnapshotView>;
  RemoveOutboundGroup(id: string): Promise<SnapshotView>;
  ProbeLatency(target: string): Promise<Record<string, number>>;
  ProbeExit(nodeID: string): Promise<ExitInfo>;
  SetRouteTarget(index: number, to: string): Promise<SnapshotView>;
  UpsertRoute(match: string[], to: string): Promise<SnapshotView>;
  InspectRoute(index: number, query: string, limit: number): Promise<RouteInspectView>;
  UpdateRouteRules(index: number, match: string[], exclude: string[]): Promise<SnapshotView>;
  AddRouteRule(index: number, token: string): Promise<SnapshotView>;
  RemoveRouteRule(index: number, token: string): Promise<SnapshotView>;
  RouteRules(index: number, query: string, offset: number, limit: number): Promise<RouteRulesPage>;
  RuleTable(query: string, target: string, offset: number, limit: number): Promise<RuleTablePage>;
  AddRule(value: string, to: string): Promise<SnapshotView>;
  RemoveRule(index: number, value: string): Promise<SnapshotView>;
  SetRuleTarget(index: number, to: string): Promise<SnapshotView>;
  MoveRule(index: number, delta: number): Promise<SnapshotView>;
  RemoveRoute(index: number): Promise<SnapshotView>;
  GetConnections(): Promise<ConnectionsView>;
  CloseConnection(id: string): Promise<boolean>;
  CloseAllConnections(): Promise<number>;
  SetProviderEnabled(id: string, enabled: boolean): Promise<SnapshotView>;
  UpsertProvider(input: ProviderInput): Promise<SnapshotView>;
  RemoveProvider(id: string): Promise<SnapshotView>;
  RefreshProviders(ids: string[]): Promise<ProviderView[]>;
  CopyProviderURL(providerID: string): Promise<void>;
  CopyTerminalProxyCommand(shell: string): Promise<string>;
  ConfigureSync(input: SyncConfigInput): Promise<SnapshotView>;
  TestSyncConnection(): Promise<void>;
  RunSync(action: string, force: boolean): Promise<SyncOutcome>;
  SetLocalPortAndLan(mixedPort: number, allowLan: boolean): Promise<SnapshotView>;
  SetMCPAllowWrite(allow: boolean): Promise<SnapshotView>;
  SetTheme(theme: string): Promise<string>;
  SetAutoStart(enabled: boolean): Promise<boolean>;
  FlushDNSCache(): Promise<SnapshotView>;
  GetUWPStatus(): Promise<UWPStatus>;
  ExemptAllUWP(): Promise<number>;
  GetWindowsServiceStatus(): Promise<WindowsServiceStatus>;
  CopyServiceInstallCommand(): Promise<string>;
  GetRawYAML(): Promise<string>;
  ValidateYAML(raw: string): Promise<YAMLCheckResult>;
  SaveRawYAML(raw: string): Promise<SnapshotView>;
  WindowMinimise(): Promise<void>;
  WindowToggleMaximise(): Promise<void>;
  WindowIsMaximised(): Promise<boolean>;
  WindowClose(): Promise<void>;
}

interface WailsRuntime {
  EventsOn(eventName: string, callback: (...data: unknown[]) => void): () => void;
  WindowIsMaximised?(): Promise<boolean>;
}

declare global {
  interface Window {
    go?: {
      main?: {
        DesktopApp?: WailsDesktopAPI;
      };
    };
    runtime?: WailsRuntime;
  }
}

export function hasWailsRuntime(): boolean {
  return Boolean(window.go?.main?.DesktopApp);
}

function getWailsApp(): WailsDesktopAPI | undefined {
  return window.go?.main?.DesktopApp;
}

// --- Isolated 1Hz Tick Pub/Sub (zero full-tree React re-renders) ---

type TickListener = (tick: TickView) => void;
const tickListeners = new Set<TickListener>();
let latestTick: TickView = {
  running: false,
  timestamp: Math.floor(Date.now() / 1000),
  upBps: 0,
  downBps: 0,
  sessionUp: 0,
  sessionDown: 0,
  todayUp: 0,
  todayDown: 0,
  activeConns: 0,
};
let tickBusInitialized = false;

function emitLocalTick(tick: TickView): void {
  latestTick = tick;
  for (const fn of tickListeners) {
    fn(tick);
  }
}

export function getLatestTick(): TickView {
  return latestTick;
}

export function subscribeTick(listener: TickListener): () => void {
  if (!tickBusInitialized) {
    tickBusInitialized = true;
    if (window.runtime?.EventsOn) {
      window.runtime.EventsOn('vane:tick', (payload) => {
        if (payload && typeof payload === 'object') {
          emitLocalTick(payload as TickView);
        }
      });
    }
  }
  tickListeners.add(listener);
  return () => {
    tickListeners.delete(listener);
  };
}

export function onBackendEvent<T>(eventName: string, handler: (payload: T) => void): () => void {
  if (window.runtime?.EventsOn) {
    return window.runtime.EventsOn(eventName, (data) => {
      handler(data as T);
    });
  }
  return () => {};
}

// --- Standalone Headless CDP Preview Fixture (ONLY active when !hasWailsRuntime()) ---

const PREVIEW_YAML = `# Vane 2.0 声明式路由与节点池配置（跨设备端到端加密同步）
# 手写注释在通过 GUI 调整分流与订阅开关后将 100% 保留

providers:
  - id: main
    name: 主力 IEPL 专线
    badge: 主力
    url: https://sub-main.vane-edge.net/api/v1/subscribe?token=demo
    enabled: true
    update: 24h
  - id: backup
    name: 大流量备用池
    badge: 备用
    url: https://sub-backup.vane-cloud.org/clash?key=demo
    enabled: true
    update: 72h

nodes:
  - id: self-us-lax
    name: 美西自建纯净落地
    badge: 自建
    uri: vless://00000000-0000-0000-0000-000000000000@198.51.100.24:443?security=reality#US-Self

outbounds:
  - id: ai-clean
    name: AI 美区优选
    type: select
    mode: include
    nodes:
      - self-us-lax
      - main:🇺🇸 圣何塞 CN2 01
  - id: hk-fast
    name: 香港低延迟
    type: auto
    mode: include
    nodes:
      - main:🇭🇰 香港 IEPL 01
      - main:🇭🇰 香港 IEPL 02

routes:
  - match: ruleset:ads
    to: block
  - match: ruleset:ai
    to: proxy
  - match: ruleset:steam-cn
    to: direct
`;

const PREVIEW_BUILTIN_RULESETS: Record<string, Array<{ token: string; source: string }>> = {
  ai: [
    { token: 'suffix:claude.ai', source: 'Anthropic' },
    { token: 'suffix:anthropic.com', source: 'Anthropic' },
    { token: 'cidr:160.79.104.0/23', source: '补充域名与网段' },
    { token: 'suffix:chatgpt.com', source: 'OpenAI' },
    { token: 'suffix:openai.com', source: 'OpenAI' },
    { token: 'suffix:gemini.google.com', source: 'Google Gemini' },
    { token: 'domain:copilot.microsoft.com', source: '全球 AI 聚合' },
    { token: 'suffix:perplexity.ai', source: '全球 AI 聚合' },
  ],
  ads: [
    { token: 'suffix:doubleclick.net', source: '广告与追踪库' },
    { token: 'suffix:googlesyndication.com', source: '广告与追踪库' },
    { token: 'suffix:adservice.google.com', source: '广告与追踪库' },
    { token: 'suffix:pangle.io', source: '国内联盟与 PCDN' },
  ],
  'steam-cn': [
    { token: 'suffix:steamcontent.com', source: 'Steam 下载与 CDN' },
    { token: 'suffix:dl.steam.clngaa.com', source: 'Steam 下载与 CDN' },
    { token: 'suffix:st.dl.eccdnx.com', source: 'Steam 下载与 CDN' },
  ],
  github: [
    { token: 'suffix:github.com', source: 'GitHub' },
    { token: 'suffix:githubusercontent.com', source: 'GitHub' },
    { token: 'suffix:githubassets.com', source: 'GitHub' },
  ],
};

function slugifyPreviewId(raw: string, existing: Set<string>, prefix = 'grp'): string {
  const slug = raw
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 20);
  const reserved = new Set(['direct', 'block', 'reject', 'proxy', 'auto', 'inline', 'dns-out']);
  let base = slug && !reserved.has(slug) ? slug : `${prefix}-${slug || 'custom'}`;
  if (!existing.has(base)) return base;
  let seq = 2;
  while (existing.has(`${base}-${seq}`)) {
    seq += 1;
  }
  return `${base}-${seq}`;
}

function createPreviewState(): {
  boot: BootstrapState;
  conns: ConnectionsView;
  yaml: string;
} {
  const params = new URLSearchParams(window.location.search);
  const queryTheme = params.get('theme');
  const queryOff = params.get('off') === '1';
  const effectiveTheme: EffectiveTheme = queryTheme === 'dark' ? 'dark' : 'light';
  const themePref: ThemePref =
    queryTheme === 'dark' ? 'dark' : queryTheme === 'light' ? 'light' : 'system';
  const nowSec = Math.floor(Date.now() / 1000);

  const allNodes = [
    {
      tag: 'main:🇭🇰 香港 IEPL 01',
      id: 'main:🇭🇰 香港 IEPL 01',
      name: '🇭🇰 香港 IEPL 01',
      sourceId: 'main',
      sourceBadge: '主力',
      protocol: 'vless',
      region: 'HK',
      latencyMs: 28,
    },
    {
      tag: 'main:🇭🇰 香港 IEPL 02',
      id: 'main:🇭🇰 香港 IEPL 02',
      name: '🇭🇰 香港 IEPL 02',
      sourceId: 'main',
      sourceBadge: '主力',
      protocol: 'hysteria2',
      region: 'HK',
      latencyMs: 34,
    },
    {
      tag: 'main:🇯🇵 东京 BGP 01',
      id: 'main:🇯🇵 东京 BGP 01',
      name: '🇯🇵 东京 BGP 01',
      sourceId: 'main',
      sourceBadge: '主力',
      protocol: 'vless',
      region: 'JP',
      latencyMs: 56,
    },
    {
      tag: 'main:🇺🇸 圣何塞 CN2 01',
      id: 'main:🇺🇸 圣何塞 CN2 01',
      name: '🇺🇸 圣何塞 CN2 01',
      sourceId: 'main',
      sourceBadge: '主力',
      protocol: 'trojan',
      region: 'US',
      latencyMs: 138,
    },
    {
      tag: 'backup:🇳🇱 阿姆斯特丹 BGP 01',
      id: 'backup:🇳🇱 阿姆斯特丹 BGP 01',
      name: '🇳🇱 阿姆斯特丹 BGP 01',
      sourceId: 'backup',
      sourceBadge: '备用',
      protocol: 'vmess',
      region: 'NL',
      latencyMs: 174,
    },
    {
      tag: 'backup:🇸🇬 新加坡直连 01',
      id: 'backup:🇸🇬 新加坡直连 01',
      name: '🇸🇬 新加坡直连 01',
      sourceId: 'backup',
      sourceBadge: '备用',
      protocol: 'shadowsocks',
      region: 'SG',
      latencyMs: 68,
    },
    {
      tag: 'self-us-lax',
      id: 'self-us-lax',
      name: '美西自建纯净落地',
      sourceId: 'inline',
      sourceBadge: '自建',
      protocol: 'vless',
      region: 'OTHER',
      latencyMs: 146,
      exit: {
        nodeTag: 'self-us-lax',
        ip: '198.51.100.24',
        country: 'US',
        colo: 'LAX',
        checkedAt: nowSec - 60,
      },
    },
  ];

  const allTags = allNodes.map((n) => n.tag);

  const snap: SnapshotView = {
    version: '2.0.0',
    platform: 'windows',
    dev: true,
    noSystemProxy: true,
    running: true,
    mainOutbound: 'proxy',
    tunEnabled: false,
    fakeIpEnabled: false,
    tailscaleMode: 'windows-host',
    local: {
      mixedPort: 17891,
      allowLan: false,
      takeoverEnabled: !queryOff,
      takeoverMethod: 'system-proxy',
      mode: 'rule',
      mainOutbound: 'auto',
      selected: {
        proxy: 'auto',
        'ai-clean': 'self-us-lax',
      },
      mcpAllowWrite: false,
      theme: themePref,
      webdav: {
        url: 'https://dav.jianguoyun.com/dav/vane',
        username: 'studio@example.com',
        autoSync: true,
      },
    },
    config: {
      nodes: [{ id: 'self-us-lax', name: '美西自建纯净落地', badge: '自建', enabled: true }],
      outbounds: [
        {
          id: 'ai-clean',
          name: 'AI 美区优选',
          type: 'select',
          mode: 'include',
          nodes: ['self-us-lax', 'main:🇺🇸 圣何塞 CN2 01'],
        },
        {
          id: 'hk-fast',
          name: '香港低延迟',
          type: 'auto',
          mode: 'include',
          nodes: ['main:🇭🇰 香港 IEPL 01', 'main:🇭🇰 香港 IEPL 02'],
        },
      ],
    },
    providers: [
      {
        id: 'main',
        name: '主力 IEPL 专线',
        badge: '主力',
        url: 'https://sub-main.vane-edge.net/api/v1/subscribe?token=redacted',
        redactedUrl: 'https://sub-main.vane-edge.net',
        enabled: true,
        update: '24h',
        nodeCount: 4,
        updatedAt: new Date(Date.now() - 1800_000).toISOString(),
        usage: {
          upload: 8_589_934_592,
          download: 37_580_963_840,
          total: 214_748_364_800,
          expire: nowSec + 24 * 86400,
        },
      },
      {
        id: 'backup',
        name: '大流量备用池',
        badge: '备用',
        url: 'https://sub-backup.vane-cloud.org/clash?token=redacted',
        redactedUrl: 'https://sub-backup.vane-cloud.org',
        enabled: true,
        update: '72h',
        nodeCount: 2,
        updatedAt: new Date(Date.now() - 7200_000).toISOString(),
        usage: {
          upload: 4_294_967_296,
          download: 81_604_378_624,
          total: 536_870_912_000,
          expire: nowSec + 86 * 86400,
        },
      },
    ],
    groups: [
      {
        id: 'proxy',
        name: '主出口',
        type: 'selector',
        builtin: true,
        selected: 'auto',
        members: ['auto', 'ai-clean', 'hk-fast', ...allTags],
      },
      {
        id: 'auto',
        name: '自动选择',
        type: 'urltest',
        builtin: true,
        selected: 'main:🇭🇰 香港 IEPL 01',
        members: allTags,
      },
      {
        id: 'hk-fast',
        name: '香港低延迟',
        type: 'urltest',
        mode: 'include',
        configuredNodes: ['main:🇭🇰 香港 IEPL 01', 'main:🇭🇰 香港 IEPL 02'],
        selected: 'main:🇭🇰 香港 IEPL 01',
        members: ['main:🇭🇰 香港 IEPL 01', 'main:🇭🇰 香港 IEPL 02'],
      },
      {
        id: 'ai-clean',
        name: 'AI 美区优选',
        type: 'selector',
        mode: 'include',
        configuredNodes: ['self-us-lax', 'main:🇺🇸 圣何塞 CN2 01'],
        selected: 'self-us-lax',
        members: ['self-us-lax', 'main:🇺🇸 圣何塞 CN2 01'],
      },
    ],
    nodes: allNodes,
    routes: [
      {
        index: 0,
        match: ['ruleset:ads'],
        configuredTarget: 'block',
        effectiveTarget: 'block',
        action: 'reject',
      },
      {
        index: 1,
        match: ['ruleset:ai'],
        configuredTarget: 'proxy',
        effectiveTarget: 'proxy',
        action: 'route',
      },
      {
        index: 2,
        match: ['ruleset:steam-cn'],
        configuredTarget: 'direct',
        effectiveTarget: 'direct',
        action: 'route',
      },
    ],
    traffic: {
      upBps: 24_576,
      downBps: 864_256,
      sessionUp: 48_234_496,
      sessionDown: 612_368_384,
      todayDate: '2026-12-13',
      todayUp: 96_468_992,
      todayDown: 1_482_686_464,
      history: [],
      activeConns: 4,
    },
    sysProxy: { supported: true, noSystemProxy: true, state: 'unused', enabled: false },
    hostNet: {
      tailscaleActive: true,
      tailscaleInterface: 'Tailscale',
      tailscaleIPv4: '100.122.10.8',
      magicDnsSuffix: 'tail000000.ts.net',
      tunExcludePrefixes: ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', '100.64.0.0/10', 'fd7a:115c:a1e0::/48'],
    },
    sync: {
      configured: true,
      hasSecrets: true,
      baseUrl: 'https://dav.jianguoyun.com',
      remotePath: 'vane/vane.yaml.enc',
      username: 'studio@example.com',
      deviceName: 'Win11-Workstation',
      lastSyncAt: nowSec - 900,
      lastRemoteDevice: 'Xiaomi-18-Fold',
      localSha256: '9c8b7a6f5e4d3c2b',
    },
  };

  emitLocalTick({
    running: true,
    timestamp: nowSec,
    upBps: 24_576,
    downBps: 864_256,
    sessionUp: 48_234_496,
    sessionDown: 612_368_384,
    todayUp: 96_468_992,
    todayDown: 1_482_686_464,
    activeConns: 4,
  });

  const conns: ConnectionsView = {
    active: [
      {
        id: 'c-104',
        network: 'tcp',
        protocol: 'tls',
        inbound: 'mixed/in',
        source: '127.0.0.1:54312',
        destination: 'claude.ai:443',
        domain: 'claude.ai',
        ip: '160.79.104.10',
        port: 443,
        app: 'chrome.exe',
        rule: 'ruleset:ai',
        chains: ['ai-clean', 'self-us-lax'],
        outbound: 'self-us-lax',
        upload: 184_320,
        download: 4_812_800,
        startedAt: new Date(Date.now() - 82_000).toISOString(),
        active: true,
      },
      {
        id: 'c-103',
        network: 'tcp',
        protocol: 'tls',
        inbound: 'mixed/in',
        source: '127.0.0.1:54298',
        destination: 'api.github.com:443',
        domain: 'api.github.com',
        ip: '140.82.114.6',
        port: 443,
        app: 'Code.exe',
        rule: 'ruleset:github',
        chains: ['proxy', 'hk-fast', 'main:🇭🇰 香港 IEPL 01'],
        outbound: 'main:🇭🇰 香港 IEPL 01',
        upload: 92_160,
        download: 2_314_240,
        startedAt: new Date(Date.now() - 215_000).toISOString(),
        active: true,
      },
      {
        id: 'c-102',
        network: 'udp',
        protocol: 'quic',
        inbound: 'mixed/in',
        source: '127.0.0.1:60114',
        destination: 'rr2---sn-i3b7kn7d.googlevideo.com:443',
        domain: 'rr2---sn-i3b7kn7d.googlevideo.com',
        ip: '2404:6800:4005:80a::200e',
        port: 443,
        app: 'chrome.exe',
        rule: 'geosite:youtube',
        chains: ['proxy', 'hk-fast', 'main:🇭🇰 香港 IEPL 01'],
        outbound: 'main:🇭🇰 香港 IEPL 01',
        upload: 412_672,
        download: 38_912_000,
        startedAt: new Date(Date.now() - 340_000).toISOString(),
        active: true,
      },
      {
        id: 'c-101',
        network: 'tcp',
        protocol: 'tls',
        inbound: 'mixed/in',
        source: '127.0.0.1:54110',
        destination: 'szshort.weixin.qq.com:443',
        domain: 'szshort.weixin.qq.com',
        ip: '183.3.235.11',
        port: 443,
        app: 'Weixin.exe',
        rule: 'app:Weixin.exe',
        chains: ['direct'],
        outbound: 'direct',
        upload: 34_816,
        download: 128_000,
        startedAt: new Date(Date.now() - 620_000).toISOString(),
        active: true,
      },
    ],
    closed: [
      {
        id: 'c-99',
        network: 'tcp',
        protocol: 'http',
        inbound: 'mixed/in',
        source: '127.0.0.1:53901',
        destination: 'registry.npmjs.org:443',
        domain: 'registry.npmjs.org',
        port: 443,
        app: 'node.exe',
        rule: 'final',
        chains: ['proxy', 'hk-fast', 'main:🇭🇰 香港 IEPL 01'],
        outbound: 'main:🇭🇰 香港 IEPL 01',
        upload: 24_576,
        download: 1_572_864,
        startedAt: new Date(Date.now() - 900_000).toISOString(),
        closedAt: new Date(Date.now() - 880_000).toISOString(),
        active: false,
      },
    ],
  };

  const service: WindowsServiceStatus = {
    serviceName: 'VaneServiceV2',
    installed: false,
    running: false,
    legacyV1Running: true,
    installCommand: 'vaned.exe install --data-dir "%LOCALAPPDATA%\\Vane" --user-sid S-1-5-21-1001',
  };

  return {
    boot: {
      version: '2.0.0',
      dev: true,
      pipeName: '\\\\.\\pipe\\vane-dev',
      connected: true,
      themePref,
      effectiveTheme,
      autoStart: true,
      snapshot: snap,
      uwp: { supported: true, total: 28, exempted: 24 },
      service,
    },
    conns,
    yaml: PREVIEW_YAML,
  };
}

let previewStore: ReturnType<typeof createPreviewState> | null = null;
let previewMaximised = false;
function ensurePreview() {
  if (!previewStore) {
    previewStore = createPreviewState();
  }
  return previewStore;
}

// --- Preview Route Probe Matchers ---

function previewNormalizeProbeQuery(raw: string): string {
  let q = raw.trim();
  if (/^[a-z]+:\/\//i.test(q)) {
    try {
      const u = new URL(q);
      if (u.hostname) q = u.hostname;
    } catch {
      // keep raw
    }
  }
  q = q.replace(/^[a-z_]+:/i, '').trim();
  if (q.includes('/') && !/^[0-9a-f:.]+\/\d+$/i.test(q)) {
    q = q.split('/')[0];
  }
  if (/^[^[\]]+:\d+$/.test(q) && (q.match(/:/g)?.length ?? 0) === 1) {
    q = q.split(':')[0];
  }
  return q.replace(/^\.+|\.+$/g, '').toLowerCase();
}

function previewIpv4ToUint(ip: string): number | null {
  const parts = ip.split('.');
  if (parts.length !== 4) return null;
  let acc = 0;
  for (const p of parts) {
    if (!/^\d+$/.test(p)) return null;
    const n = Number(p);
    if (n < 0 || n > 255) return null;
    acc = ((acc << 8) | n) >>> 0;
  }
  return acc;
}

function previewTokenMatchesQuery(ruleToken: string, rawQuery: string): boolean {
  const qNorm = previewNormalizeProbeQuery(rawQuery);
  if (!qNorm) return false;

  const t = ruleToken.trim();
  const sep = t.indexOf(':');
  const kind = sep > 0 ? t.slice(0, sep).toLowerCase() : 'domain';
  const rawVal = (sep > 0 ? t.slice(sep + 1) : t).trim().toLowerCase();
  const val = rawVal.replace(/^\.+|\.+$/g, '');
  if (!val) return false;

  switch (kind) {
    case 'suffix':
    case 'domain_suffix':
      return qNorm === val || qNorm.endsWith(`.${val}`);
    case 'domain':
    case 'full':
      return qNorm === val;
    case 'keyword':
    case 'domain_keyword':
      return qNorm.includes(val);
    case 'app':
    case 'process':
    case 'process_name':
    case 'package':
    case 'package_name':
      return qNorm === rawVal || qNorm.replace(/\.exe$/, '') === rawVal.replace(/\.exe$/, '');
    case 'cidr':
    case 'ip':
    case 'ip_cidr': {
      const qIpStr = qNorm.split('/')[0];
      if (rawVal === qNorm || rawVal === `${qIpStr}/32` || rawVal === `${qIpStr}/128`) {
        return true;
      }
      const [netStr, bitsStr] = rawVal.split('/');
      const bits = Number(bitsStr);
      const qUint = previewIpv4ToUint(qIpStr);
      const netUint = previewIpv4ToUint(netStr);
      if (qUint !== null && netUint !== null && Number.isInteger(bits) && bits >= 0 && bits <= 32) {
        const mask = bits === 0 ? 0 : (~0 << (32 - bits)) >>> 0;
        return (qUint & mask) >>> 0 === (netUint & mask) >>> 0;
      }
      return false;
    }
    default:
      return qNorm === val;
  }
}

// --- Unified API surface ---

let previewRuleRows: RuleRow[] | null = null;

function previewRows(snapshot: SnapshotView): RuleRow[] {
  if (!previewRuleRows) {
    previewRuleRows = [];
    for (const route of snapshot.routes ?? []) {
      for (const value of route.match ?? []) {
        previewRuleRows.push({ index: previewRuleRows.length, value, to: route.configuredTarget });
      }
    }
  }
  return previewRuleRows;
}

function syncPreviewSummary(snapshot: SnapshotView, rows: RuleRow[]) {
  const counts = new Map<string, number>();
  for (const row of rows) {
    if (!row.disabled) counts.set(row.to, (counts.get(row.to) ?? 0) + 1);
  }
  snapshot.ruleTable = {
    total: rows.length,
    enabled: rows.filter((r) => !r.disabled).length,
    targets: Array.from(counts.entries()).map(([target, count]) => ({ target, count })),
  };
}

export const backend = {
  async getBootstrapState(): Promise<BootstrapState> {
    const app = getWailsApp();
    if (app) return app.GetBootstrapState();
    return structuredClone(ensurePreview().boot);
  },

  async reconnectDaemon(): Promise<BootstrapState> {
    const app = getWailsApp();
    if (app) return app.ReconnectDaemon();
    return structuredClone(ensurePreview().boot);
  },

  async setTakeover(enabled: boolean, method: TakeoverMethod | ''): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SetTakeover(enabled, method);
    const p = ensurePreview();
    p.boot.snapshot!.local.takeoverEnabled = enabled;
    if (method) p.boot.snapshot!.local.takeoverMethod = method;
    p.boot.snapshot!.tunEnabled = enabled && p.boot.snapshot!.local.takeoverMethod === 'tun';
    return structuredClone(p.boot.snapshot!);
  },

  async setMode(mode: RoutingMode): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SetMode(mode);
    const p = ensurePreview();
    p.boot.snapshot!.local.mode = mode;
    return structuredClone(p.boot.snapshot!);
  },

  async selectOutbound(groupID: string, targetID: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SelectOutbound(groupID, targetID);
    const p = ensurePreview();
    const snap = p.boot.snapshot!;
    snap.local.selected = { ...(snap.local.selected ?? {}), [groupID]: targetID };
    if (groupID.toLowerCase() === 'proxy') {
      snap.local.mainOutbound = targetID;
    }
    const grp = snap.groups.find((g) => g.id === groupID);
    if (grp) grp.selected = targetID;
    return structuredClone(snap);
  },

  async upsertOutboundGroup(input: OutboundGroupInput): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.UpsertOutboundGroup(input);
    const p = ensurePreview();
    const snap = p.boot.snapshot!;
    const existingIds = new Set<string>([
      ...snap.groups.map((g) => g.id.toLowerCase()),
      ...snap.providers.map((x) => x.id.toLowerCase()),
      ...snap.nodes.map((n) => n.id.toLowerCase()),
    ]);
    const id = input.id.trim() || slugifyPreviewId(input.name || 'group', existingIds, 'grp');
    const cleanName = (input.name || id).trim();
    const mode = input.mode === 'exclude' ? 'exclude' : 'include';
    const cfgNodes = input.nodes ?? [];
    if ((input.type ?? '').toLowerCase() === 'chain') {
      const ordered = cfgNodes
        .map((ref) => snap.nodes.find((n) => n.tag === ref || n.id === ref))
        .filter((n): n is NonNullable<typeof n> => Boolean(n));
      if (ordered.length < 2 || ordered.length !== cfgNodes.length) {
        throw new Error('chain requires at least two distinct active nodes');
      }
      const memberTags = ordered.map((n) => n.tag);
      const nextChain = {
        id,
        name: cleanName,
        type: 'chain',
        builtin: false,
        configuredNodes: cfgNodes,
        members: memberTags,
        selected: memberTags[memberTags.length - 1],
        node: memberTags[memberTags.length - 1],
        via: memberTags[memberTags.length - 2],
      };
      const chainIdx = snap.groups.findIndex((g) => g.id === id);
      if (chainIdx >= 0) {
        snap.groups[chainIdx] = { ...snap.groups[chainIdx], ...nextChain };
      } else {
        snap.groups.push(nextChain);
        const proxyGrp = snap.groups.find((g) => g.id === 'proxy');
        if (proxyGrp && proxyGrp.members && !proxyGrp.members.includes(id)) {
          proxyGrp.members.splice(1, 0, id);
        }
      }
      const list = snap.config.outbounds ?? [];
      const chainCfgIdx = list.findIndex((o) => o.id === id);
      const nextChainCfg = { id, name: cleanName, type: 'chain', nodes: cfgNodes };
      if (chainCfgIdx >= 0) list[chainCfgIdx] = nextChainCfg;
      else list.push(nextChainCfg);
      snap.config.outbounds = list;
      return structuredClone(snap);
    }
    const cfgSet = new Set(cfgNodes);
    const members =
      mode === 'exclude'
        ? snap.nodes.filter((n) => !cfgSet.has(n.tag) && !cfgSet.has(n.id)).map((n) => n.tag)
        : snap.nodes.filter((n) => cfgSet.has(n.tag) || cfgSet.has(n.id)).map((n) => n.tag);
    const groupType = input.type === 'select' || input.type === 'selector' ? 'selector' : 'urltest';

    const nextGrp = {
      id,
      name: cleanName,
      type: groupType,
      builtin: false,
      mode,
      configuredNodes: cfgNodes,
      members,
      selected: members[0] || '',
    };
    const idx = snap.groups.findIndex((g) => g.id === id);
    if (idx >= 0) {
      snap.groups[idx] = { ...snap.groups[idx], ...nextGrp };
    } else {
      snap.groups.push(nextGrp);
      const proxyGrp = snap.groups.find((g) => g.id === 'proxy');
      if (proxyGrp && proxyGrp.members && !proxyGrp.members.includes(id)) {
        proxyGrp.members.splice(1, 0, id);
      }
    }
    const outbounds = snap.config.outbounds ?? [];
    const cfgIdx = outbounds.findIndex((o) => o.id === id);
    const nextCfg = {
      id,
      name: cleanName,
      type: groupType === 'selector' ? 'select' : 'auto',
      mode,
      nodes: cfgNodes,
    };
    if (cfgIdx >= 0) {
      outbounds[cfgIdx] = nextCfg;
    } else {
      outbounds.push(nextCfg);
    }
    snap.config.outbounds = outbounds;
    return structuredClone(snap);
  },

  async removeOutboundGroup(id: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.RemoveOutboundGroup(id);
    const p = ensurePreview();
    const snap = p.boot.snapshot!;
    snap.groups = snap.groups.filter((g) => g.id !== id || g.builtin);
    snap.config.outbounds = (snap.config.outbounds ?? []).filter((o) => o.id !== id);
    for (const r of snap.routes) {
      if (r.configuredTarget === id || r.effectiveTarget === id) {
        r.effectiveTarget = 'proxy';
        r.degraded = true;
      }
    }
    return structuredClone(snap);
  },

  async probeLatency(target: string): Promise<Record<string, number>> {
    const app = getWailsApp();
    if (app) return app.ProbeLatency(target);
    const p = ensurePreview();
    const out: Record<string, number> = {};
    for (const n of p.boot.snapshot!.nodes) {
      out[n.tag] = n.latencyMs ?? 45;
    }
    return out;
  },

  async probeExit(nodeID: string): Promise<ExitInfo> {
    const app = getWailsApp();
    if (app) return app.ProbeExit(nodeID);
    const p = ensurePreview();
    const node = p.boot.snapshot!.nodes.find((n) => n.tag === nodeID);
    const country = node?.region && node.region !== 'OTHER' ? node.region : 'US';
    const info: ExitInfo = {
      nodeTag: nodeID,
      ip: '104.28.210.45',
      country,
      colo: country === 'HK' ? 'HKG' : country === 'JP' ? 'NRT' : 'LAX',
      checkedAt: Math.floor(Date.now() / 1000),
    };
    if (node) {
      node.exit = info;
      if (!node.region || node.region === 'OTHER') {
        node.region = country;
      }
    }
    return info;
  },

  async setRouteTarget(index: number, to: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SetRouteTarget(index, to);
    const p = ensurePreview();
    const r = p.boot.snapshot!.routes[index];
    if (r) {
      r.configuredTarget = to;
      r.effectiveTarget = to;
      r.degraded = false;
      r.action = to === 'block' ? 'reject' : 'route';
    }
    return structuredClone(p.boot.snapshot!);
  },

  async upsertRoute(match: string[], to: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.UpsertRoute(match, to);
    const p = ensurePreview();
    const routes = p.boot.snapshot!.routes;
    routes.push({
      index: routes.length,
      match,
      configuredTarget: to,
      effectiveTarget: to,
      action: to === 'block' ? 'reject' : 'route',
    });
    return structuredClone(p.boot.snapshot!);
  },

  async inspectRoute(index: number, query: string, limit = 120): Promise<RouteInspectView> {
    const app = getWailsApp();
    if (app) return app.InspectRoute(index, query, limit);
    const p = ensurePreview();
    const route = p.boot.snapshot!.routes[index];
    if (!route) {
      throw new Error(`未找到分流规则 #${index}`);
    }
    const baseRulesets: string[] = [];
    const addedRules: string[] = [];
    const excludedRules = [...(route.exclude ?? [])];
    const allBuiltin: BuiltinRuleItem[] = [];
    const sourceMap = new Map<string, number>();

    for (const tok of route.match ?? []) {
      const lower = tok.toLowerCase();
      if (lower.startsWith('ruleset:')) {
        baseRulesets.push(lower);
        const key = lower.slice('ruleset:'.length);
        for (const item of PREVIEW_BUILTIN_RULESETS[key] ?? []) {
          sourceMap.set(item.source, (sourceMap.get(item.source) ?? 0) + 1);
          allBuiltin.push({
            token: item.token,
            source: item.source,
            excluded: excludedRules.some(
              (ex) =>
                ex.toLowerCase() === item.token.toLowerCase() ||
                previewTokenMatchesQuery(ex, item.token),
            ),
          });
        }
      } else {
        addedRules.push(tok);
      }
    }

    const q = query.trim();
    const qLower = previewNormalizeProbeQuery(q);
    const filtered = allBuiltin.filter(
      (item) =>
        !qLower ||
        previewTokenMatchesQuery(item.token, q) ||
        item.token.toLowerCase().includes(qLower),
    );

    let probe: RouteProbeVerdict | undefined;
    if (q) {
      let suggested = '';
      try {
        suggested = inferMatchTokens(q, { bareDomainMode: 'suffix' })[0] ?? '';
      } catch {
        suggested = `keyword:${q}`;
      }
      const exHit = excludedRules.find((ex) => previewTokenMatchesQuery(ex, q));
      const addHit = addedRules.find((ad) => previewTokenMatchesQuery(ad, q));
      const builtinHit = allBuiltin.find((item) => previewTokenMatchesQuery(item.token, q));
      if (exHit) {
        probe = { status: 'excluded', matchedToken: exHit, suggestedToken: suggested };
      } else if (builtinHit?.excluded) {
        probe = { status: 'excluded', matchedToken: builtinHit.token, suggestedToken: suggested };
      } else if (addHit) {
        probe = { status: 'matched', matchedToken: addHit, suggestedToken: suggested };
      } else if (builtinHit) {
        probe = {
          status: 'matched',
          matchedToken: `${builtinHit.token} (${builtinHit.source})`,
          suggestedToken: suggested,
        };
      } else {
        probe = { status: 'unmatched', suggestedToken: suggested };
      }
    }

    return {
      index,
      match: [...(route.match ?? [])],
      baseRulesets,
      addedRules,
      excludedRules,
      builtinTotal: allBuiltin.length,
      filteredTotal: filtered.length,
      sources: Array.from(sourceMap.entries()).map(([name, count]) => ({ name, count })),
      query: q,
      probe,
      builtinItems: filtered.slice(0, limit),
    };
  },

  async updateRouteRules(index: number, match: string[], exclude: string[]): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.UpdateRouteRules(index, match, exclude);
    const p = ensurePreview();
    const r = p.boot.snapshot!.routes[index];
    if (r) {
      r.match = [...match];
      r.exclude = exclude.length > 0 ? [...exclude] : undefined;
    }
    return structuredClone(p.boot.snapshot!);
  },

  async addRouteRule(index: number, token: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.AddRouteRule(index, token);
    const p = ensurePreview();
    const r = p.boot.snapshot!.routes[index];
    if (!r) throw new Error(`未找到分流规则 #${index}`);
    const match = [...(r.match ?? [])];
    if (!match.some((m) => m.toLowerCase() === token.toLowerCase())) {
      match.push(token);
    }
    r.match = match;
    r.ruleCount = match.length - (r.exclude?.length ?? 0);
    return structuredClone(p.boot.snapshot!);
  },

  async removeRouteRule(index: number, token: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.RemoveRouteRule(index, token);
    const p = ensurePreview();
    const r = p.boot.snapshot!.routes[index];
    if (!r) throw new Error(`未找到分流规则 #${index}`);
    const current = r.match ?? [];
    const next = current.filter((m) => m.toLowerCase() !== token.toLowerCase());
    if (next.length === current.length) throw new Error(`规则不存在：${token}`);
    if (next.length === 0) throw new Error('至少需要保留 1 条规则');
    r.match = next;
    r.ruleCount = next.length - (r.exclude?.length ?? 0);
    return structuredClone(p.boot.snapshot!);
  },

  async routeRules(index: number, query: string, offset: number, limit: number): Promise<RouteRulesPage> {
    const app = getWailsApp();
    if (app) return app.RouteRules(index, query, offset, limit);
    const p = ensurePreview();
    const r = p.boot.snapshot!.routes[index];
    if (!r) throw new Error(`未找到分流规则 #${index}`);
    const all = r.match ?? [];
    const needle = query.trim().toLowerCase();
    const matched = needle ? all.filter((tok) => tok.toLowerCase().includes(needle)) : all;
    const rules = matched.slice(offset, offset + limit);
    return {
      index,
      target: r.configuredTarget,
      total: all.length,
      matched: matched.length,
      offset,
      limit,
      query: query.trim() || undefined,
      rules,
      truncated: offset + rules.length < matched.length,
    };
  },

  async ruleTable(query: string, target: string, offset: number, limit: number): Promise<RuleTablePage> {
    const app = getWailsApp();
    if (app) return app.RuleTable(query, target, offset, limit);
    const snap = ensurePreview().boot.snapshot!;
    const all = previewRows(snap);
    const q = query.trim().toLowerCase();
    const t = target.trim().toLowerCase();
    const matched = all.filter((r) => (!q || r.value.toLowerCase().includes(q)) && (!t || r.to.toLowerCase() === t));
    const rules = matched.slice(offset, offset + limit);
    return {
      total: all.length,
      matched: matched.length,
      offset,
      limit,
      query: query.trim() || undefined,
      target: target.trim() || undefined,
      rules,
      truncated: offset + rules.length < matched.length,
    };
  },

  async addRule(value: string, to: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.AddRule(value, to);
    const snap = structuredClone(ensurePreview().boot.snapshot!);
    const rows = previewRows(snap);
    if (!rows.some((r) => r.value.toLowerCase() === value.toLowerCase())) {
      rows.push({ index: rows.length, value, to });
    }
    syncPreviewSummary(snap, rows);
    return snap;
  },

  async removeRule(index: number, value: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.RemoveRule(index, value);
    const snap = structuredClone(ensurePreview().boot.snapshot!);
    const rows = previewRows(snap);
    if (rows[index]?.value !== value) throw new Error(`规则行 #${index} 已变化`);
    rows.splice(index, 1);
    rows.forEach((r, i) => { r.index = i; });
    syncPreviewSummary(snap, rows);
    return snap;
  },

  async setRuleTarget(index: number, to: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SetRuleTarget(index, to);
    const snap = structuredClone(ensurePreview().boot.snapshot!);
    const rows = previewRows(snap);
    if (!rows[index]) throw new Error(`规则行 #${index} 不存在`);
    rows[index].to = to;
    syncPreviewSummary(snap, rows);
    return snap;
  },

  async moveRule(index: number, delta: number): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.MoveRule(index, delta);
    const snap = structuredClone(ensurePreview().boot.snapshot!);
    const rows = previewRows(snap);
    const target = index + delta;
    if (!rows[index] || !rows[target]) throw new Error('无法移动');
    [rows[index], rows[target]] = [rows[target], rows[index]];
    rows.forEach((r, i) => { r.index = i; });
    syncPreviewSummary(snap, rows);
    return snap;
  },

  async removeRoute(index: number): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.RemoveRoute(index);
    const p = ensurePreview();
    p.boot.snapshot!.routes = p.boot.snapshot!.routes
      .filter((_, idx) => idx !== index)
      .map((r, idx) => ({ ...r, index: idx }));
    return structuredClone(p.boot.snapshot!);
  },

  async getConnections(): Promise<ConnectionsView> {
    const app = getWailsApp();
    if (app) return app.GetConnections();
    return structuredClone(ensurePreview().conns);
  },

  async closeConnection(id: string): Promise<boolean> {
    const app = getWailsApp();
    if (app) return app.CloseConnection(id);
    const p = ensurePreview();
    const found = p.conns.active.find((c) => c.id === id);
    if (!found) return false;
    p.conns.active = p.conns.active.filter((c) => c.id !== id);
    p.conns.closed.unshift({ ...found, active: false, closedAt: new Date().toISOString() });
    return true;
  },

  async closeAllConnections(): Promise<number> {
    const app = getWailsApp();
    if (app) return app.CloseAllConnections();
    const p = ensurePreview();
    const count = p.conns.active.length;
    const now = new Date().toISOString();
    p.conns.closed = [
      ...p.conns.active.map((c) => ({ ...c, active: false, closedAt: now })),
      ...p.conns.closed,
    ];
    p.conns.active = [];
    return count;
  },

  async setProviderEnabled(id: string, enabled: boolean): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SetProviderEnabled(id, enabled);
    const p = ensurePreview();
    const item = p.boot.snapshot!.providers.find((x) => x.id === id);
    if (item) item.enabled = enabled;
    return structuredClone(p.boot.snapshot!);
  },

  async upsertProvider(input: ProviderInput): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.UpsertProvider(input);
    const p = ensurePreview();
    const list = p.boot.snapshot!.providers;
    const existingIds = new Set(list.map((x) => x.id.toLowerCase()));
    const origin = redactUrlToOrigin(input.url);
    const host = origin.replace(/^[a-z]+:\/\//i, '').split(':')[0] || 'sub';
    const resolvedId =
      input.id.trim() || slugifyPreviewId(input.name || host.split('.')[0] || 'sub', existingIds, 'sub');
    const resolvedName = input.name.trim() || host || resolvedId;
    const resolvedBadge = input.badge.trim() || resolvedName.slice(0, 4) || resolvedId;
    const existing = list.find((x) => x.id === resolvedId);
    if (existing) {
      existing.name = resolvedName;
      existing.badge = resolvedBadge;
      existing.url = input.url;
      existing.redactedUrl = origin;
      existing.enabled = input.enabled;
      existing.update = input.update;
      existing.updatedAt = new Date().toISOString();
    } else {
      list.push({
        id: resolvedId,
        name: resolvedName,
        badge: resolvedBadge,
        url: input.url,
        redactedUrl: origin,
        enabled: input.enabled,
        update: input.update,
        nodeCount: 0,
        updatedAt: new Date().toISOString(),
        usage: { upload: 0, download: 0, total: 0, expire: 0 },
      });
    }
    return structuredClone(p.boot.snapshot!);
  },

  async removeProvider(id: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.RemoveProvider(id);
    const p = ensurePreview();
    p.boot.snapshot!.providers = p.boot.snapshot!.providers.filter((x) => x.id !== id);
    return structuredClone(p.boot.snapshot!);
  },

  async refreshProviders(ids: string[]): Promise<ProviderView[]> {
    const app = getWailsApp();
    if (app) return app.RefreshProviders(ids);
    const p = ensurePreview();
    const nowIso = new Date().toISOString();
    for (const item of p.boot.snapshot!.providers) {
      if (ids.length === 0 || ids.includes(item.id)) {
        item.updatedAt = nowIso;
      }
    }
    return structuredClone(p.boot.snapshot!.providers);
  },

  async copyProviderURL(providerID: string, fallbackUrl?: string): Promise<void> {
    const app = getWailsApp();
    if (app) {
      await app.CopyProviderURL(providerID);
      return;
    }
    if (fallbackUrl && navigator.clipboard) {
      await navigator.clipboard.writeText(fallbackUrl);
    }
  },

  async copyTerminalProxyCommand(shell: string): Promise<string> {
    const app = getWailsApp();
    if (app) return app.CopyTerminalProxyCommand(shell);
    return `$env:HTTP_PROXY="http://127.0.0.1:17891"`;
  },

  async configureSync(input: SyncConfigInput): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.ConfigureSync(input);
    const p = ensurePreview();
    p.boot.snapshot!.sync = {
      ...p.boot.snapshot!.sync,
      configured: true,
      hasSecrets: p.boot.snapshot!.sync.hasSecrets || Boolean(input.passphrase),
      baseUrl: redactUrlToOrigin(input.baseUrl),
      remotePath: input.remotePath,
      username: input.username,
      deviceName: input.deviceName,
    };
    p.boot.snapshot!.local.webdav.url = input.baseUrl;
    p.boot.snapshot!.local.webdav.username = input.username;
    p.boot.snapshot!.local.webdav.autoSync = input.autoSync;
    return structuredClone(p.boot.snapshot!);
  },

  async testSyncConnection(): Promise<void> {
    const app = getWailsApp();
    if (app) await app.TestSyncConnection();
  },

  async runSync(action: 'sync' | 'push' | 'pull', force = false): Promise<SyncOutcome> {
    const app = getWailsApp();
    if (app) return app.RunSync(action, force);
    return {
      result: {
        action: action === 'pull' ? 'pulled' : 'pushed',
        backupWritten: action === 'pull' && force,
      },
    };
  },

  async setLocalPortAndLan(mixedPort: number, allowLan: boolean): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SetLocalPortAndLan(mixedPort, allowLan);
    const p = ensurePreview();
    p.boot.snapshot!.local.mixedPort = mixedPort;
    p.boot.snapshot!.local.allowLan = allowLan;
    return structuredClone(p.boot.snapshot!);
  },

  async setMCPAllowWrite(allow: boolean): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SetMCPAllowWrite(allow);
    const p = ensurePreview();
    p.boot.snapshot!.local.mcpAllowWrite = allow;
    return structuredClone(p.boot.snapshot!);
  },

  async setTheme(theme: ThemePref): Promise<EffectiveTheme> {
    const app = getWailsApp();
    if (app) {
      const eff = await app.SetTheme(theme);
      return eff === 'dark' ? 'dark' : 'light';
    }
    const p = ensurePreview();
    p.boot.themePref = theme;
    const eff: EffectiveTheme =
      theme === 'dark'
        ? 'dark'
        : theme === 'light'
          ? 'light'
          : window.matchMedia?.('(prefers-color-scheme: dark)').matches
            ? 'dark'
            : 'light';
    p.boot.effectiveTheme = eff;
    p.boot.snapshot!.local.theme = theme;
    return eff;
  },

  async setAutoStart(enabled: boolean): Promise<boolean> {
    const app = getWailsApp();
    if (app) return app.SetAutoStart(enabled);
    ensurePreview().boot.autoStart = enabled;
    return enabled;
  },

  async flushDNSCache(): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.FlushDNSCache();
    return structuredClone(ensurePreview().boot.snapshot!);
  },

  async getUWPStatus(): Promise<UWPStatus> {
    const app = getWailsApp();
    if (app) return app.GetUWPStatus();
    return structuredClone(ensurePreview().boot.uwp);
  },

  async exemptAllUWP(): Promise<number> {
    const app = getWailsApp();
    if (app) return app.ExemptAllUWP();
    const p = ensurePreview();
    const added = Math.max(0, p.boot.uwp.total - p.boot.uwp.exempted);
    p.boot.uwp.exempted = p.boot.uwp.total;
    return added;
  },

  async getWindowsServiceStatus(): Promise<WindowsServiceStatus> {
    const app = getWailsApp();
    if (app) return app.GetWindowsServiceStatus();
    return structuredClone(ensurePreview().boot.service!);
  },

  async copyServiceInstallCommand(): Promise<string> {
    const app = getWailsApp();
    if (app) return app.CopyServiceInstallCommand();
    const cmd = ensurePreview().boot.service!.installCommand;
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(cmd);
    }
    return cmd;
  },

  async getRawYAML(): Promise<string> {
    const app = getWailsApp();
    if (app) return app.GetRawYAML();
    return ensurePreview().yaml;
  },

  async validateYAML(raw: string): Promise<YAMLCheckResult> {
    const app = getWailsApp();
    if (app) return app.ValidateYAML(raw);
    if (!raw.trim()) return { valid: false, error: 'vane.yaml 内容不能为空' };
    return { valid: true };
  },

  async saveRawYAML(raw: string): Promise<SnapshotView> {
    const app = getWailsApp();
    if (app) return app.SaveRawYAML(raw);
    const p = ensurePreview();
    p.yaml = raw;
    return structuredClone(p.boot.snapshot!);
  },

  async windowMinimise(): Promise<void> {
    const app = getWailsApp();
    if (app?.WindowMinimise) {
      await app.WindowMinimise();
    }
  },

  async windowToggleMaximise(): Promise<void> {
    const app = getWailsApp();
    if (app?.WindowToggleMaximise) {
      await app.WindowToggleMaximise();
      return;
    }
    previewMaximised = !previewMaximised;
  },

  async windowIsMaximised(): Promise<boolean> {
    if (window.runtime?.WindowIsMaximised) {
      return Boolean(await window.runtime.WindowIsMaximised());
    }
    const app = getWailsApp();
    if (app?.WindowIsMaximised) {
      return Boolean(await app.WindowIsMaximised());
    }
    return previewMaximised;
  },

  async windowClose(): Promise<void> {
    const app = getWailsApp();
    if (app?.WindowClose) {
      await app.WindowClose();
    }
  },
};
