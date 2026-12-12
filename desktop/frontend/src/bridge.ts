import type {
  BootstrapState,
  ConnectionsView,
  DaemonStatePayload,
  EffectiveTheme,
  ExitInfo,
  MigrateV1Result,
  ProviderInput,
  ProviderView,
  RoutingMode,
  SnapshotView,
  SyncConfigInput,
  SyncOutcome,
  TakeoverMethod,
  ThemePref,
  TickView,
  UWPStatus,
  YAMLCheckResult,
} from './types';
import { redactUrlToOrigin } from './utils/format';

interface WailsDesktopAPI {
  GetBootstrapState(): Promise<BootstrapState>;
  ReconnectDaemon(): Promise<BootstrapState>;
  SetTakeover(enabled: boolean, method: string): Promise<SnapshotView>;
  SetMode(mode: string): Promise<SnapshotView>;
  SelectOutbound(groupID: string, targetID: string): Promise<SnapshotView>;
  ProbeLatency(target: string): Promise<Record<string, number>>;
  ProbeExit(nodeID: string): Promise<ExitInfo>;
  SetRouteTarget(index: number, to: string): Promise<SnapshotView>;
  UpsertRoute(match: string[], to: string): Promise<SnapshotView>;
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
  MigrateV1(fromDir: string, apply: boolean): Promise<MigrateV1Result>;
  GetRawYAML(): Promise<string>;
  ValidateYAML(raw: string): Promise<YAMLCheckResult>;
  SaveRawYAML(raw: string): Promise<SnapshotView>;
}

interface WailsRuntime {
  EventsOn(eventName: string, callback: (...data: unknown[]) => void): () => void;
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
    providers: [main]
    regions: [US, JP]

routes:
  - match: ruleset:ads
    to: block
  - match: [domain:claude.ai, suffix:anthropic.com]
    to: ai-clean
  - match: ruleset:ai
    to: us-auto
  - match: [app:Weixin.exe, app:com.tencent.mm]
    to: direct
`;

function createPreviewState(): {
  boot: BootstrapState;
  conns: ConnectionsView;
  yaml: string;
} {
  const params = new URLSearchParams(window.location.search);
  const queryTheme = params.get('theme');
  const effectiveTheme: EffectiveTheme = queryTheme === 'dark' ? 'dark' : 'light';
  const themePref: ThemePref = queryTheme === 'dark' ? 'dark' : queryTheme === 'light' ? 'light' : 'system';
  const nowSec = Math.floor(Date.now() / 1000);

  const snap: SnapshotView = {
    version: '2.0.0-alpha.1',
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
      takeoverEnabled: true,
      takeoverMethod: 'system-proxy',
      mode: 'rule',
      mainOutbound: 'auto',
      selected: {
        proxy: 'hk-auto',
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
      outbounds: [{ id: 'ai-clean', name: 'AI 美区优选', type: 'select' }],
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
        selected: 'hk-auto',
        members: ['auto', 'hk-auto', 'jp-auto', 'us-auto', 'sg-auto', 'ai-clean', 'main:香港 IEPL 01', 'main:东京 BGP 01', 'self-us-lax'],
      },
      { id: 'auto', name: '自动优选', type: 'urltest', builtin: true, selected: 'main:香港 IEPL 01', members: ['main:香港 IEPL 01', 'main:香港 IEPL 02'] },
      { id: 'hk-auto', name: '香港自动', type: 'urltest', builtin: true, selected: 'main:香港 IEPL 01', members: ['main:香港 IEPL 01', 'main:香港 IEPL 02'] },
      { id: 'jp-auto', name: '日本自动', type: 'urltest', builtin: true, selected: 'main:东京 BGP 01', members: ['main:东京 BGP 01', 'backup:大阪 IIJ 01'] },
      { id: 'us-auto', name: '美国自动', type: 'urltest', builtin: true, selected: 'self-us-lax', members: ['main:圣何塞 CN2 01', 'self-us-lax'] },
      { id: 'sg-auto', name: '狮城自动', type: 'urltest', builtin: true, selected: 'backup:新加坡直连 01', members: ['backup:新加坡直连 01'] },
      { id: 'ai-clean', name: 'AI 美区优选', type: 'selector', selected: 'self-us-lax', members: ['self-us-lax', 'main:圣何塞 CN2 01', 'main:东京 BGP 01'] },
    ],
    nodes: [
      { tag: 'main:香港 IEPL 01', id: 'main:香港 IEPL 01', name: '香港 IEPL 01', sourceId: 'main', sourceBadge: '主力', protocol: 'vless', region: 'HK', latencyMs: 28 },
      { tag: 'main:香港 IEPL 02', id: 'main:香港 IEPL 02', name: '香港 IEPL 02', sourceId: 'main', sourceBadge: '主力', protocol: 'hysteria2', region: 'HK', latencyMs: 34 },
      { tag: 'main:东京 BGP 01', id: 'main:东京 BGP 01', name: '东京 BGP 01', sourceId: 'main', sourceBadge: '主力', protocol: 'vless', region: 'JP', latencyMs: 56 },
      { tag: 'main:圣何塞 CN2 01', id: 'main:圣何塞 CN2 01', name: '圣何塞 CN2 01', sourceId: 'main', sourceBadge: '主力', protocol: 'trojan', region: 'US', latencyMs: 138 },
      { tag: 'backup:大阪 IIJ 01', id: 'backup:大阪 IIJ 01', name: '大阪 IIJ 01', sourceId: 'backup', sourceBadge: '备用', protocol: 'vmess', region: 'JP', latencyMs: 74 },
      { tag: 'backup:新加坡直连 01', id: 'backup:新加坡直连 01', name: '新加坡直连 01', sourceId: 'backup', sourceBadge: '备用', protocol: 'shadowsocks', region: 'SG', latencyMs: 68 },
      {
        tag: 'self-us-lax',
        id: 'self-us-lax',
        name: '美西自建纯净落地',
        sourceId: 'inline',
        sourceBadge: '自建',
        protocol: 'vless',
        region: 'US',
        latencyMs: 146,
        exit: { nodeTag: 'self-us-lax', ip: '198.51.100.24', country: 'US', colo: 'LAX', checkedAt: nowSec - 60 },
      },
    ],
    routes: [
      { index: 0, match: ['ruleset:ads'], configuredTarget: 'block', effectiveTarget: 'block', action: 'reject' },
      { index: 1, match: ['domain:claude.ai', 'suffix:anthropic.com'], configuredTarget: 'ai-clean', effectiveTarget: 'ai-clean', action: 'route' },
      { index: 2, match: ['ruleset:ai'], configuredTarget: 'us-auto', effectiveTarget: 'us-auto', action: 'route' },
      { index: 3, match: ['app:Weixin.exe', 'app:com.tencent.mm'], configuredTarget: 'direct', effectiveTarget: 'direct', action: 'route' },
    ],
    traffic: {
      upBps: 24_576,
      downBps: 864_256,
      sessionUp: 48_234_496,
      sessionDown: 612_368_384,
      todayDate: '2026-12-12',
      todayUp: 96_468_992,
      todayDown: 1_482_686_464,
      history: [],
      activeConns: 4,
    },
    sysProxy: { supported: true, noSystemProxy: true, state: 'unused', enabled: false },
    hostNet: { tailscaleActive: true, tailscaleInterface: 'Tailscale', magicDnsSuffix: 'tailnet.ts.net' },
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
        rule: 'domain:claude.ai => ai-clean',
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
        rule: 'geosite:github => proxy',
        chains: ['proxy', 'hk-auto', 'main:香港 IEPL 01'],
        outbound: 'main:香港 IEPL 01',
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
        ip: '142.250.199.14',
        port: 443,
        app: 'chrome.exe',
        rule: 'geosite:youtube => proxy',
        chains: ['proxy', 'hk-auto', 'main:香港 IEPL 01'],
        outbound: 'main:香港 IEPL 01',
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
        rule: 'app:Weixin.exe => direct',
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
        rule: 'final => proxy',
        chains: ['proxy', 'hk-auto', 'main:香港 IEPL 01'],
        outbound: 'main:香港 IEPL 01',
        upload: 24_576,
        download: 1_572_864,
        startedAt: new Date(Date.now() - 900_000).toISOString(),
        closedAt: new Date(Date.now() - 880_000).toISOString(),
        active: false,
      },
    ],
  };

  return {
    boot: {
      version: '2.0.0-alpha.1',
      dev: true,
      pipeName: '\\\\.\\pipe\\vane-dev',
      connected: true,
      themePref,
      effectiveTheme,
      autoStart: true,
      snapshot: snap,
      uwp: { supported: true, total: 28, exempted: 24 },
    },
    conns,
    yaml: PREVIEW_YAML,
  };
}

let previewStore: ReturnType<typeof createPreviewState> | null = null;
function ensurePreview() {
  if (!previewStore) {
    previewStore = createPreviewState();
  }
  return previewStore;
}

// --- Unified API surface ---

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
    const grp = snap.groups.find((g) => g.id === groupID);
    if (grp) grp.selected = targetID;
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
    const info: ExitInfo = {
      nodeTag: nodeID,
      ip: '104.28.210.45',
      country: node?.region || 'US',
      colo: node?.region === 'HK' ? 'HKG' : node?.region === 'JP' ? 'NRT' : 'LAX',
      checkedAt: Math.floor(Date.now() / 1000),
    };
    if (node) node.exit = info;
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
    const existing = list.find((x) => x.id === input.id);
    if (existing) {
      existing.name = input.name || input.id;
      existing.badge = input.badge || existing.badge;
      existing.url = input.url;
      existing.redactedUrl = redactUrlToOrigin(input.url);
      existing.enabled = input.enabled;
      existing.update = input.update;
    } else {
      list.push({
        id: input.id,
        name: input.name || input.id,
        badge: input.badge || input.name.slice(0, 4) || input.id,
        url: input.url,
        redactedUrl: redactUrlToOrigin(input.url),
        enabled: input.enabled,
        update: input.update,
        nodeCount: 0,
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
    return structuredClone(ensurePreview().boot.snapshot!.providers);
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
      hasSecrets: true,
      baseUrl: redactUrlToOrigin(input.baseUrl),
      remotePath: input.remotePath,
      username: input.username,
      deviceName: input.deviceName,
    };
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

  async migrateV1(fromDir: string, apply: boolean): Promise<MigrateV1Result> {
    const app = getWailsApp();
    if (app) return app.MigrateV1(fromDir, apply);
    return {
      report: {
        providersMigrated: 2,
        inlineNodesAdded: 1,
        routesMigrated: 6,
      },
      yaml: PREVIEW_YAML,
    };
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
};

export type { DaemonStatePayload };
