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
import type { Event, RouteView, Snapshot, Tick, TickRoute } from '../api/types'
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
      // Two reasons a snapshot can be stale: it was delivered out of order (lower
      // revision, lower timestamp) or it is a duplicate. Both are dropped.
      //
      // The timestamp is the second condition because revision alone is not enough:
      // a restarted core begins again at revision 0, and a `revision <= current` test
      // would then discard every snapshot from the new core forever, leaving the UI
      // showing a proxy that no longer exists. A newer timestamp is unambiguous
      // evidence that this snapshot is from a later moment, whatever its revision.
      const newerRevision = snapshot.revision > state.snapshot.revision
      const newerMoment = snapshot.generatedAt > state.snapshot.generatedAt
      if (!newerRevision && !newerMoment) return {}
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

  reset: () => set({ counters: null, speedRing: [], routeNodes: {}, lastTickAt: 0 }),
}))

export type Tab = 'overview' | 'activity' | 'providers' | 'routes' | 'settings'

interface UIState {
  tab: Tab
  /** "system" follows the OS and is resolved into `theme`. */
  themePreference: 'system' | 'light' | 'dark'
  theme: 'light' | 'dark'
  /** False while the window is hidden in the tray. */
  visible: boolean
  /** A one-line message, shown and cleared by the shell. */
  toast: { kind: 'ok' | 'error'; text: string } | null

  setTab: (tab: Tab) => void
  setThemePreference: (preference: 'system' | 'light' | 'dark') => void
  setTheme: (theme: 'light' | 'dark') => void
  setVisible: (visible: boolean) => void
  showToast: (kind: 'ok' | 'error', text: string) => void
  clearToast: () => void
}

export const useUIStore = create<UIState>((set) => ({
  tab: 'overview',
  themePreference: 'system',
  theme: 'dark',
  visible: true,
  toast: null,

  setTab: (tab) => set({ tab }),
  setThemePreference: (themePreference) => set({ themePreference }),
  setTheme: (theme) => set({ theme }),
  setVisible: (visible) => set({ visible }),
  showToast: (kind, text) => set({ toast: { kind, text } }),
  clearToast: () => set({ toast: null }),
}))

/** applyEvent routes one socket frame to the store that owns it. */
export function applyEvent(event: Event): void {
  if (event.type === 'snapshot' && event.snapshot) {
    useSnapshotStore.getState().applySnapshot(event.snapshot)
    useTickStore.getState().seedFromSnapshot(event.snapshot)
    return
  }
  if (event.type === 'tick' && event.tick) {
    useTickStore.getState().applyTick(event.tick)
  }
}
