/**
 * The stores, split by update frequency.
 *
 * This split is the render budget. A snapshot arrives when something is changed by
 * the user, so it is cheap to re-render everything that reads it. A tick arrives
 * every second, forever, and the number of components that must repaint for it is
 * the difference between an idle app at 0.2% CPU and one that never lets the GPU
 * sleep.
 *
 * So:
 *
 *   useSnapshotStore  routes, rules, providers, alerts, takeover, entries
 *   useTickStore      counters, the 60-point throughput ring, per-route live nodes
 *   useUIStore        tab, theme, visibility, transient messages
 *
 * A component subscribes to the smallest store it needs. The route matrix reads the
 * snapshot for names and rules and the tick store for the delay of the node in use;
 * the provider strip reads neither and cannot be made to repaint by a tick.
 */

import { create } from 'zustand'
import type { Event, ExitProbeResult, RouteView, Snapshot, Tick, TickRoute } from '../api/types'
import type { CoreConnection } from '../api/client'

/** The ring buffer holds exactly one minute at one sample a second. */
export const SPEED_RING = 60

interface SnapshotState {
  snapshot: Snapshot | null
  connected: boolean
  error: string | null
  connection: CoreConnection | null

  setConnection: (connection: CoreConnection) => void
  setConnected: (connected: boolean) => void
  setError: (error: string | null) => void
  /**
   * applySnapshot stores a snapshot unless a newer one is already there.
   *
   * The revision check matters because two paths deliver snapshots, the socket and
   * a refetch after a mutation, and they can arrive out of order.
   */
  applySnapshot: (snapshot: Snapshot) => void
  /** patchRoute applies a local edit so the UI responds before the next snapshot. */
  patchRoute: (id: string, patch: Partial<RouteView>) => void
  /** patchSnapshot applies an optimistic whole-snapshot edit (e.g. mode, takeover, reorder). */
  patchSnapshot: (updater: (snapshot: Snapshot) => Snapshot) => void
}

export const useSnapshotStore = create<SnapshotState>((set) => ({
  snapshot: null,
  connected: false,
  error: null,
  connection: null,

  setConnection: (connection) => set({ connection }),
  setConnected: (connected) => set({ connected }),
  setError: (error) => set({ error }),

  applySnapshot: (snapshot) =>
    set((state) => {
      if (!state.snapshot) return { snapshot }

      // A different instanceId means a different core run: revision and every counter
      // in the snapshot belong to a process that is gone, so the snapshot is accepted
      // whole rather than compared against the old watermark.
      //
      // This is the check the revision comparison cannot make. A restarted core begins
      // again at revision 0, and comparing revisions alone would discard every
      // snapshot from the new core forever, leaving the UI showing a proxy that no
      // longer exists. The timestamp test that used to stand in for this worked, but
      // it was a guess about clock ordering; an identity is a fact.
      if (snapshot.instanceId !== state.snapshot.instanceId) return { snapshot }

      if (snapshot.revision <= state.snapshot.revision) {
        // Same run, older or duplicate revision. Dropping it is what keeps the UI from
        // stepping backwards.
        return {}
      }
      return { snapshot }
    }),

  patchRoute: (id, patch) =>
    set((state) => {
      if (!state.snapshot) return {}
      return {
        snapshot: {
          ...state.snapshot,
          routes: state.snapshot.routes.map((route) =>
            route.id === id ? { ...route, ...patch } : route,
          ),
        },
      }
    }),

  patchSnapshot: (updater) =>
    set((state) => {
      if (!state.snapshot) return {}
      return { snapshot: updater(state.snapshot) }
    }),
}))

interface TickState {
  counters: Snapshot['counters'] | null
  /** Fixed-length ring, oldest first. */
  speedRing: Snapshot['speed']
  routeNodes: Record<string, TickRoute>
  lastTickAt: number
  applyTick: (tick: Tick) => void
  /**
   * seedFromSnapshot fills an empty tick store from a snapshot.
   *
   * The socket's first frame is a snapshot, and a second of ticks is a second of
   * blank counters before the first tick lands. Seeding means the overview is
   * already correct at first paint, and it is why the ring is never empty on a
   * restart of the stream. It only ever fills - a live tick is never overwritten.
   */
  seedFromSnapshot: (snapshot: Snapshot) => void
  /** Optimistically updates one route's live node/delay before the next 1Hz tick lands. */
  patchTickRoute: (id: string, patch: Partial<TickRoute>) => void
  reset: () => void
}

export const useTickStore = create<TickState>((set) => ({
  counters: null,
  speedRing: [],
  routeNodes: {},
  lastTickAt: 0,

  applyTick: (tick) =>
    set((state) => {
      // Copy the ring and drop the oldest, rather than growing an array forever. A
      // 60-element slice per second is nothing; an unbounded array is a leak.
      const next = state.speedRing.length >= SPEED_RING
        ? [...state.speedRing.slice(state.speedRing.length - SPEED_RING + 1), tick.sample]
        : [...state.speedRing, tick.sample]
      return {
        counters: tick.counters,
        speedRing: next,
        routeNodes: tick.routeNodes,
        lastTickAt: tick.ts,
      }
    }),

  seedFromSnapshot: (snapshot) =>
    set((state) => {
      if (state.counters !== null && state.speedRing.length > 0) return {}
      const routeNodes: Record<string, TickRoute> = {}
      for (const route of snapshot.routes) {
        routeNodes[route.id] = {
          node: route.currentNode,
          delay: route.currentDelay,
          failedNodes: route.failedNodes,
        }
      }
      return {
        counters: state.counters ?? snapshot.counters,
        speedRing: state.speedRing.length > 0 ? state.speedRing : snapshot.speed.slice(-SPEED_RING),
        routeNodes: Object.keys(state.routeNodes).length > 0 ? state.routeNodes : routeNodes,
        lastTickAt: state.lastTickAt || snapshot.generatedAt,
      }
    }),

  patchTickRoute: (id, patch) =>
    set((state) => {
      const prev = state.routeNodes[id] ?? { node: '', delay: 0, failedNodes: 0 }
      return {
        routeNodes: {
          ...state.routeNodes,
          [id]: { ...prev, ...patch },
        },
      }
    }),

  reset: () => set({ counters: null, speedRing: [], routeNodes: {}, lastTickAt: 0 }),
}))

export type Tab = 'proxy' | 'providers' | 'inspect' | 'settings'
export type SettingsCategory = 'proxy' | 'general' | 'network' | 'sync' | 'mcp'
export type ProxySortMode = 'default' | 'delay' | 'bandwidth'
export type ProxyDetailTab = 'nodes' | 'rules' | 'pool' | 'apps'

export interface ToastAction {
  label: string
  onClick: () => void | Promise<void>
}

export interface ToastState {
  kind: 'ok' | 'error'
  text: string
  action?: ToastAction
}

interface UIState {
  tab: Tab
  /** Active category on SettingsPage, addressable from Dashboard and CommandPalette. */
  settingsCategory: SettingsCategory
  /** "system" follows the OS and is resolved into `theme`. */
  themePreference: 'system' | 'light' | 'dark'
  theme: 'light' | 'dark'
  /** False while the window is hidden in the tray. */
  visible: boolean
  /** Optional route group id to focus when navigating to Proxies. */
  focusRouteId: string | null
  /** Persisted expanded/collapsed state of collapsible route group accordions on Proxies page. */
  expandedProxyGroups: Record<string, boolean>
  /** Persisted Proxies page search/filter/sort controls across tab switches. */
  proxyFilter: string
  proxyRegionFilter: string
  proxySortMode: ProxySortMode
  proxyHideFailed: boolean
  proxyOnlyNonCn: boolean
  /** Active inline sub-tab inside the Proxy Master-Detail right pane. */
  proxyDetailTab: ProxyDetailTab
  /** Optional route group id to pre-select when focusing route rules. */
  selectedRouteId: string | null
  /** Legacy drawer slot kept for backwards compatibility; null when rules edit inline. */
  routeDrawerId: string | null
  /** Whether the global Raycast-style command palette (Ctrl+K) is open. */
  commandOpen: boolean
  /** Session cache of measured Cloudflare exit probes keyed by node name. */
  exitProbes: Record<string, ExitProbeResult>
  /** A one-line message, shown and cleared by the shell (with FIFO queue). */
  toast: ToastState | null
  toastQueue: ToastState[]

  setTab: (tab: Tab) => void
  setSettingsCategory: (category: SettingsCategory) => void
  openSettingsCategory: (category: SettingsCategory) => void
  setThemePreference: (preference: 'system' | 'light' | 'dark') => void
  setTheme: (theme: 'light' | 'dark') => void
  setVisible: (visible: boolean) => void
  setFocusRouteId: (id: string | null) => void
  setProxyGroupExpanded: (id: string, open: boolean) => void
  setAllProxyGroupsExpanded: (ids: string[], open: boolean) => void
  setProxyFilter: (value: string) => void
  setProxyRegionFilter: (value: string) => void
  setProxySortMode: (mode: ProxySortMode) => void
  setProxyHideFailed: (value: boolean) => void
  setProxyOnlyNonCn: (value: boolean) => void
  setProxyDetailTab: (tab: ProxyDetailTab) => void
  setSelectedRouteId: (id: string | null) => void
  openRouteDrawer: (id: string | null) => void
  setCommandOpen: (open: boolean) => void
  recordExitProbe: (result: ExitProbeResult) => void
  recordExitProbes: (results: ExitProbeResult[]) => void
  showToast: (kind: 'ok' | 'error', text: string, action?: ToastAction) => void
  clearToast: () => void
}

export const useUIStore = create<UIState>((set) => ({
  tab: 'proxy',
  settingsCategory: 'proxy',
  themePreference: 'system',
  theme: 'dark',
  visible: true,
  focusRouteId: null,
  expandedProxyGroups: {},
  proxyFilter: '',
  proxyRegionFilter: 'all',
  proxySortMode: 'default',
  proxyHideFailed: false,
  proxyOnlyNonCn: false,
  proxyDetailTab: 'nodes',
  selectedRouteId: null,
  routeDrawerId: null,
  commandOpen: false,
  exitProbes: {},
  toast: null,
  toastQueue: [],

  setTab: (tab) => set({ tab, routeDrawerId: null }),
  setSettingsCategory: (settingsCategory) => set({ settingsCategory }),
  openSettingsCategory: (settingsCategory) => set({ tab: 'settings', settingsCategory, routeDrawerId: null }),
  setThemePreference: (themePreference) => set({ themePreference }),
  setTheme: (theme) => set({ theme }),
  setVisible: (visible) => set({ visible }),
  setFocusRouteId: (focusRouteId) => set({ focusRouteId }),
  setProxyGroupExpanded: (id, open) =>
    set((state) => ({
      expandedProxyGroups: { ...state.expandedProxyGroups, [id]: open },
    })),
  setAllProxyGroupsExpanded: (ids, open) =>
    set((state) => {
      const next = { ...state.expandedProxyGroups }
      for (const id of ids) next[id] = open
      return { expandedProxyGroups: next }
    }),
  setProxyFilter: (proxyFilter) => set({ proxyFilter }),
  setProxyRegionFilter: (proxyRegionFilter) => set({ proxyRegionFilter }),
  setProxySortMode: (proxySortMode) => set({ proxySortMode }),
  setProxyHideFailed: (proxyHideFailed) => set({ proxyHideFailed }),
  setProxyOnlyNonCn: (proxyOnlyNonCn) => set({ proxyOnlyNonCn }),
  setProxyDetailTab: (proxyDetailTab) => set({ proxyDetailTab }),
  setSelectedRouteId: (selectedRouteId) => set({ selectedRouteId }),
  openRouteDrawer: (id) =>
    set((state) => {
      if (!id) return { routeDrawerId: null, proxyDetailTab: 'nodes' }
      const targetId = id !== '__all__' ? id : state.selectedRouteId
      return {
        tab: 'proxy',
        focusRouteId: targetId,
        selectedRouteId: targetId,
        proxyDetailTab: 'rules',
        routeDrawerId: null,
      }
    }),
  setCommandOpen: (commandOpen) => set({ commandOpen }),
  recordExitProbe: (result) =>
    set((state) => ({
      exitProbes: { ...state.exitProbes, [result.node]: result },
    })),
  recordExitProbes: (results) =>
    set((state) => {
      if (results.length === 0) return {}
      const next = { ...state.exitProbes }
      for (const item of results) {
        if (item.node) next[item.node] = item
      }
      return { exitProbes: next }
    }),
  showToast: (kind, text, action) =>
    set((state) => {
      const next: ToastState = { kind, text, action }
      // Avoid stacking identical messages; immediately display actions (like Undo).
      if (!state.toast || action) {
        return { toast: next }
      }
      if (state.toast.text === text && state.toast.kind === kind) {
        return {}
      }
      return { toastQueue: [...state.toastQueue.slice(-3), next] }
    }),
  clearToast: () =>
    set((state) => {
      if (state.toastQueue.length > 0) {
        const [head, ...rest] = state.toastQueue
        return { toast: head, toastQueue: rest }
      }
      return { toast: null }
    }),
}))

/** applyEvent routes one socket frame to the store that owns it. */
export function applyEvent(event: Event): void {
  if (event.type === 'notice' && event.notice) {
    useUIStore.getState().showToast(event.notice.kind === 'warn' ? 'error' : 'ok', event.notice.text)
    return
  }
  if (event.type === 'snapshot' && event.snapshot) {
    const previous = useSnapshotStore.getState().snapshot
    useSnapshotStore.getState().applySnapshot(event.snapshot)
    // A new core run invalidates the ring and the per-route nodes: they described the
    // process that has gone. Clearing them first is what keeps the overview from
    // showing the old core's throughput beside the new core's routes.
    if (previous && previous.instanceId !== event.snapshot.instanceId) {
      useTickStore.getState().reset()
    }
    useTickStore.getState().seedFromSnapshot(event.snapshot)
    return
  }
  if (event.type === 'tick' && event.tick) {
    useTickStore.getState().applyTick(event.tick)
  }
}
