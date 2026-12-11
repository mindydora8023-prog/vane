import { beforeEach, describe, expect, it } from 'vitest'
import type { Event, RouteView, Snapshot, Tick } from '../api/types'
import {
  applyEvent,
  SPEED_RING,
  useSnapshotStore,
  useTickStore,
  useUIStore,
} from './stores'

function makeRoute(id: string, currentNode = 'HK-01', currentDelay = 42): RouteView {
  return {
    id,
    name: id.toUpperCase(),
    action: 'proxy',
    policy: 'fixed',
    outbound: currentNode,
    ruleCount: 1,
    nodes: [],
    currentNode,
    currentDelay,
    failedNodes: 0,
    locked: false,
    lockEffective: false,
    lockWarning: '',
    services: [],
    rules: [],
    ruleSets: [],
    builtin: true,
    rejectDrop: false,
    targetUrl: 'http://www.gstatic.com/generate_204',
    selectionMode: 'all',
    selectedNodes: [],
    poolNodes: [],
    includeFilter: '',
    excludeFilter: '',
    filterRegex: false,
    providerFilter: [],
    matchedNodes: 0,
    expectedStatus: '204',
    refusedStatus: '',
  }
}

function makeSnapshot(overrides: Partial<Snapshot> = {}): Snapshot {
  return {
    instanceId: 'core-run-1',
    revision: 1,
    version: '0.5.0',
    health: 'ok',
    alerts: [],
    capabilities: {
      platform: 'windows',
      systemProxy: true,
      windowsService: true,
      uwpLoopback: true,
      mcp: true,
      appSplitTunnel: false,
      vpnConsent: false,
    },
    takeover: {
      enabled: true,
      method: 'system-proxy',
      engineRunning: true,
      engineError: '',
      mixedPort: 17890,
      proxyBackend: 'wininet',
      noSystemProxy: false,
    },
    mode: 'rule',
    entries: [],
    providers: [],
    routes: [makeRoute('ai', 'JP-01', 55), makeRoute('default', 'HK-01', 28)],
    serviceCatalog: [],
    counters: { upToday: 100, downToday: 200, upRun: 10, downRun: 20, activeConns: 3 },
    speed: [{ ts: 1000, downBps: 500, upBps: 100 }],
    sync: {
      configured: false,
      status: 'not-configured',
      lastSyncAt: 0,
      remoteHash: '',
      baseHash: '',
      lastMessage: '',
      canUndo: false,
    },
    devnet: {
      enabled: false,
      tailscaleRunning: false,
      tailscaleSuffix: '',
      peerCount: 0,
      lanBypassCount: 0,
      ruleCount: 0,
      bypass: [],
      rules: [],
    },
    uwpLoopback: { supported: true, total: 0, exempted: 0 },
    service: { installed: false, running: false, pipeReady: false, version: '' },
    mcpApprovals: [],
    tailnet: {
      supported: false,
      enabled: false,
      hostname: '',
      suffix: '',
      credentialStored: false,
      active: false,
      error: '',
    },
    lockEffective: false,
    lockWarning: '',
    importedRouting: '',
    generatedAt: 1000,
    ruleAssets: {
      totalCount: 0,
      overrideCount: 0,
      updating: false,
      lastCheckedAt: 0,
      lastUpdatedAt: 0,
      lastError: '',
    },
    bandwidthProbe: {
      running: false,
      groupId: '',
      current: '',
      completed: 0,
      total: 0,
    },
    ...overrides,
  }
}

function makeTick(ts: number, downBps: number): Tick {
  return {
    ts,
    counters: { upToday: 100, downToday: 200 + downBps, upRun: 10, downRun: downBps, activeConns: 5 },
    sample: { ts, downBps, upBps: 50 },
    routeNodes: { ai: { node: 'JP-02', delay: 61, failedNodes: 0 } },
  }
}

describe('desktop Zustand stores', () => {
  beforeEach(() => {
    useSnapshotStore.setState({ snapshot: null, connected: false, error: null, connection: null })
    useTickStore.getState().reset()
    useUIStore.setState({
      tab: 'proxy',
      settingsCategory: 'proxy',
      routeDrawerId: null,
      selectedRouteId: null,
      toast: null,
      toastQueue: [],
    })
  })

  it('drops stale or duplicate snapshot revisions for the same instanceId', () => {
    const { applySnapshot } = useSnapshotStore.getState()
    applySnapshot(makeSnapshot({ instanceId: 'run-a', revision: 10, mode: 'rule' }))
    applySnapshot(makeSnapshot({ instanceId: 'run-a', revision: 9, mode: 'global' }))
    applySnapshot(makeSnapshot({ instanceId: 'run-a', revision: 10, mode: 'direct' }))

    expect(useSnapshotStore.getState().snapshot?.revision).toBe(10)
    expect(useSnapshotStore.getState().snapshot?.mode).toBe('rule')

    applySnapshot(makeSnapshot({ instanceId: 'run-a', revision: 11, mode: 'global' }))
    expect(useSnapshotStore.getState().snapshot?.revision).toBe(11)
    expect(useSnapshotStore.getState().snapshot?.mode).toBe('global')
  })

  it('accepts a lower revision when core instanceId changes and resets ticks', () => {
    applyEvent({ type: 'snapshot', snapshot: makeSnapshot({ instanceId: 'run-a', revision: 25 }) })
    applyEvent({ type: 'tick', tick: makeTick(2000, 999) })
    expect(useTickStore.getState().speedRing.length).toBe(2)

    const restartEvent: Event = {
      type: 'snapshot',
      snapshot: makeSnapshot({
        instanceId: 'run-b',
        revision: 1,
        speed: [{ ts: 3000, downBps: 10, upBps: 5 }],
      }),
    }
    applyEvent(restartEvent)

    expect(useSnapshotStore.getState().snapshot?.instanceId).toBe('run-b')
    expect(useSnapshotStore.getState().snapshot?.revision).toBe(1)
    expect(useTickStore.getState().speedRing).toEqual([{ ts: 3000, downBps: 10, upBps: 5 }])
  })

  it('patchRoute updates only the targeted route optimistically', () => {
    useSnapshotStore.getState().applySnapshot(makeSnapshot())
    useSnapshotStore.getState().patchRoute('ai', { locked: true, currentNode: 'US-01' })

    const routes = useSnapshotStore.getState().snapshot?.routes ?? []
    expect(routes.find((r) => r.id === 'ai')?.locked).toBe(true)
    expect(routes.find((r) => r.id === 'ai')?.currentNode).toBe('US-01')
    expect(routes.find((r) => r.id === 'default')?.locked).toBe(false)
  })

  it('caps speedRing at SPEED_RING samples and never overwrites live ticks on seed', () => {
    for (let i = 1; i <= SPEED_RING + 10; i++) {
      useTickStore.getState().applyTick(makeTick(i * 1000, i))
    }
    const state = useTickStore.getState()
    expect(state.speedRing.length).toBe(SPEED_RING)
    expect(state.speedRing[0]?.downBps).toBe(11)
    expect(state.speedRing[SPEED_RING - 1]?.downBps).toBe(SPEED_RING + 10)

    // Subsequent snapshot seeding must not overwrite already-live tick state.
    useTickStore.getState().seedFromSnapshot(makeSnapshot())
    expect(useTickStore.getState().speedRing[SPEED_RING - 1]?.downBps).toBe(SPEED_RING + 10)
  })

  it('deduplicates active toast, queues distinct ones FIFO, and preempts on action toasts', () => {
    const ui = useUIStore.getState()
    ui.showToast('ok', '已保存')
    ui.showToast('ok', '已保存') // duplicate ignored
    ui.showToast('ok', '测速完成')
    ui.showToast('error', '节点超时')

    expect(useUIStore.getState().toast?.text).toBe('已保存')
    expect(useUIStore.getState().toastQueue.map((t) => t.text)).toEqual(['测速完成', '节点超时'])

    ui.clearToast()
    expect(useUIStore.getState().toast?.text).toBe('测速完成')

    // Action toasts (e.g., Undo) surface immediately.
    ui.showToast('ok', '已删除规则', { label: '撤销', onClick: () => {} })
    expect(useUIStore.getState().toast?.text).toBe('已删除规则')
    expect(useUIStore.getState().toast?.action?.label).toBe('撤销')
  })

  it('routes openRouteDrawer directly to inline rules tab and supports optimistic patches', () => {
    useUIStore.getState().openRouteDrawer('ai')
    expect(useUIStore.getState().tab).toBe('proxy')
    expect(useUIStore.getState().focusRouteId).toBe('ai')
    expect(useUIStore.getState().proxyDetailTab).toBe('rules')
    expect(useUIStore.getState().routeDrawerId).toBeNull()

    useSnapshotStore.getState().applySnapshot(makeSnapshot())
    useSnapshotStore.getState().patchSnapshot((s) => ({ ...s, mode: 'global' }))
    expect(useSnapshotStore.getState().snapshot?.mode).toBe('global')

    useTickStore.getState().patchTickRoute('ai', { node: 'US-01', delay: 88 })
    expect(useTickStore.getState().routeNodes.ai?.node).toBe('US-01')
    expect(useTickStore.getState().routeNodes.ai?.delay).toBe(88)

    useUIStore.getState().openSettingsCategory('mcp')
    expect(useUIStore.getState().tab).toBe('settings')
    expect(useUIStore.getState().settingsCategory).toBe('mcp')
  })
})