import { defineStore } from 'pinia'
import { computed, markRaw, ref, shallowRef, triggerRef } from 'vue'
import { api, itemsOf } from '@/shared/api/client'
import type { CommandUpdate, Device, Event, Position, TrackingSnapshot, WebNotification } from '@/shared/api/types'
import { TrackingSocket, type DeltaMessage, type SnapshotMessage, type SocketStatus, type TrackingSocketOptions } from '@/shared/ws/trackingSocket'
import { rafBatcher } from '@/shared/composables/dom'
import { useLookups } from '@/shared/session/lookups'
import { alarmOf, STALE_AFTER_MS } from '@/shared/status/status'
import type { Driver } from '@/shared/api/types'
import { trackedConnection, trackedMotion, trackedStale, type LiveClock } from './tracked'
import { driverNameIndex } from './fleet'

/**
 * Live fleet state (TC-07 / TC-28-014).
 *
 * - Initial state from `GET /tracking/snapshot`, then `WS /ws/v1/tracking`
 *   (snapshot + sequenced deltas, resync on gaps, reconnect with backoff).
 * - Deltas are buffered and applied once per animation frame; consumers
 *   depend on `version` so 10k-device fleets re-render at most once per frame.
 * - Late positions never rewind live state (fixTime comparison).
 */
export type EventListener = (e: Event) => void
/** `trips.updated` payload (contracts.TripsUpdated). */
export interface TripsUpdate {
  deviceId: string
  from: string
  to: string
  version: number
}
export type CommandListener = (c: CommandUpdate) => void

export function isNewer(next: Position, prev: Position | undefined): boolean {
  if (!prev) return true
  const a = Date.parse(next.fixTime)
  const b = Date.parse(prev.fixTime)
  if (Number.isNaN(a) || Number.isNaN(b)) return true
  if (a !== b) return a > b
  return next.id >= prev.id
}

export const useTracking = defineStore('tracking', () => {
  const devices = shallowRef(markRaw(new Map<string, Device>()))
  const positions = shallowRef(markRaw(new Map<string, Position>()))
  const version = ref(0)
  const status = ref<SocketStatus>('idle')
  const loaded = ref(false)
  const loading = ref(false)
  const error = ref<unknown>(null)
  const favorites = ref<Set<string>>(new Set())
  const recentEvents = shallowRef<Event[]>([])
  const notifications = shallowRef<WebNotification[]>([])
  const serverTime = ref<string | null>(null)
  const unauthorized = ref(false)
  // staleness clock: positions age between deltas, so motion is re-evaluated
  // every CLOCK_MS against server-aligned time (snapshot serverTime)
  const CLOCK_MS = 30_000
  const staleAfterMs = ref(STALE_AFTER_MS)
  const skewMs = ref(0)
  const tick = ref(Date.now())
  let clockTimer: ReturnType<typeof setInterval> | null = null
  const clock = computed<LiveClock>(() => ({ now: tick.value + skewMs.value, staleAfterMs: staleAfterMs.value }))
  const lookups = useLookups()
  /** Driver card code → driver name (fleet list and detail card show names, not codes). */
  const driverNames = computed(() => driverNameIndex(lookups.list<Driver>('drivers')))

  let socket: TrackingSocket | null = null
  const eventListeners = new Set<EventListener>()
  const commandListeners = new Set<CommandListener>()
  const notificationListeners = new Set<(n: WebNotification) => void>()
  const tripsListeners = new Set<(t: TripsUpdate) => void>()

  // pending delta buffers (applied on the next animation frame)
  const pendingPositions = new Map<string, Position>()
  const pendingDevices = new Map<string, Device>()
  const pendingRemovals = new Set<string>()

  function bump() {
    version.value++
    triggerRef(devices)
    triggerRef(positions)
  }

  function applyClock(at?: string, staleAfter?: number) {
    const server = at ? Date.parse(at) : NaN
    tick.value = Date.now()
    // only correct a real skew (client clock off), never sub-second noise
    skewMs.value = Number.isFinite(server) && Math.abs(server - tick.value) > 5000 ? server - tick.value : 0
    if (typeof staleAfter === 'number' && staleAfter > 0) staleAfterMs.value = staleAfter * 1000
  }

  function applySnapshot(devs: Device[], poss: Position[], at?: string, staleAfter?: number) {
    const d = new Map<string, Device>()
    for (const x of devs) d.set(x.id, x)
    const p = new Map<string, Position>()
    for (const x of poss) if (d.has(x.deviceId) && isNewer(x, p.get(x.deviceId))) p.set(x.deviceId, x)
    devices.value = markRaw(d)
    positions.value = markRaw(p)
    pendingPositions.clear()
    pendingDevices.clear()
    pendingRemovals.clear()
    serverTime.value = at ?? null
    applyClock(at, staleAfter)
    loaded.value = true
    error.value = null
    useLookups().seed('devices', devs)
    bump()
  }

  function flush() {
    if (!pendingPositions.size && !pendingDevices.size && !pendingRemovals.size) return
    const d = devices.value
    const p = positions.value
    let deviceChanged = false
    for (const [id, dev] of pendingDevices) {
      d.set(id, dev)
      deviceChanged = true
    }
    for (const id of pendingRemovals) {
      d.delete(id)
      p.delete(id)
      deviceChanged = true
    }
    for (const [id, pos] of pendingPositions) {
      if (!d.has(id)) continue
      if (isNewer(pos, p.get(id))) p.set(id, pos)
    }
    pendingPositions.clear()
    pendingDevices.clear()
    pendingRemovals.clear()
    if (deviceChanged) useLookups().seed('devices', [...d.values()])
    bump()
  }

  let schedule = rafBatcher(flush)

  function applyDelta(msg: DeltaMessage) {
    for (const pos of msg.positions ?? []) {
      const cur = pendingPositions.get(pos.deviceId)
      if (!cur || isNewer(pos, cur)) pendingPositions.set(pos.deviceId, pos)
    }
    for (const dev of msg.devices ?? []) {
      pendingDevices.set(dev.id, dev)
      pendingRemovals.delete(dev.id)
    }
    // backend field is `removedDevices`; `removedDeviceIds` kept for older clients/mocks
    const removed = (msg as DeltaMessage & { removedDevices?: string[] }).removedDevices ?? msg.removedDeviceIds ?? []
    for (const id of removed) {
      pendingRemovals.add(id)
      pendingDevices.delete(id)
    }
    if (msg.events?.length) {
      recentEvents.value = [...msg.events, ...recentEvents.value].slice(0, 200)
      for (const e of msg.events) eventListeners.forEach((l) => l(e))
    }
    for (const c of msg.commands ?? []) commandListeners.forEach((l) => l(c))
    for (const tu of (msg as DeltaMessage & { trips?: TripsUpdate[] }).trips ?? []) tripsListeners.forEach((l) => l(tu))
    if (msg.notifications?.length) {
      notifications.value = [...msg.notifications, ...notifications.value].slice(0, 50)
      for (const n of msg.notifications) notificationListeners.forEach((l) => l(n))
    }
    schedule()
  }

  async function loadSnapshot() {
    loading.value = true
    try {
      const snap = await api.get<TrackingSnapshot>('/tracking/snapshot')
      applySnapshot(snap.devices ?? [], snap.positions ?? [], snap.serverTime, snap.staleAfter)
    } catch (e) {
      error.value = e
    } finally {
      loading.value = false
    }
  }

  async function loadFavorites() {
    try {
      const res = await api.get<{ deviceIds: string[] }>('/tracking/favorites')
      favorites.value = new Set(res?.deviceIds ?? [])
    } catch {
      /* favorites are optional */
    }
  }

  async function toggleFavorite(id: string) {
    const next = new Set(favorites.value)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    const prev = favorites.value
    favorites.value = next
    try {
      await api.put('/tracking/favorites', { deviceIds: [...next] })
    } catch (e) {
      favorites.value = prev
      throw e
    }
  }

  function start(opts: Partial<TrackingSocketOptions> = {}) {
    if (socket) return
    unauthorized.value = false
    void loadFavorites()
    if (!loaded.value) void loadSnapshot()
    socket = new TrackingSocket({
      onSnapshot: (m: SnapshotMessage) => applySnapshot(m.devices, m.positions, m.serverTime, m.staleAfter),
      onDelta: applyDelta,
      onStatus: (s) => (status.value = s),
      onUnauthorized: () => (unauthorized.value = true),
      ...opts,
    })
    socket.start()
    if (typeof window !== 'undefined') window.addEventListener('online', onOnline)
    if (!clockTimer) clockTimer = setInterval(() => (tick.value = Date.now()), CLOCK_MS)
    // driver names for the fleet list; accounts without driver access keep the card codes
    lookups.ensure('drivers').catch(() => undefined)
  }

  function onOnline() {
    socket?.reconnectNow()
  }

  function stop() {
    socket?.stop()
    socket = null
    if (clockTimer) clearInterval(clockTimer)
    clockTimer = null
    if (typeof window !== 'undefined') window.removeEventListener('online', onOnline)
  }

  function reset() {
    stop()
    devices.value = markRaw(new Map())
    positions.value = markRaw(new Map())
    loaded.value = false
    favorites.value = new Set()
    recentEvents.value = []
    notifications.value = []
    version.value++
  }

  function resync() {
    if (socket) socket.resync()
    else void loadSnapshot()
  }

  function onEvent(l: EventListener) {
    eventListeners.add(l)
    return () => eventListeners.delete(l)
  }
  function onCommand(l: CommandListener) {
    commandListeners.add(l)
    return () => commandListeners.delete(l)
  }
  function onTrips(l: (t: TripsUpdate) => void) {
    tripsListeners.add(l)
    return () => tripsListeners.delete(l)
  }
  function onNotification(l: (n: WebNotification) => void) {
    notificationListeners.add(l)
    return () => notificationListeners.delete(l)
  }

  /** Overrides the frame scheduler (tests). */
  function _setScheduler(fn: (cb: () => void) => void) {
    schedule = () => fn(flush)
  }

  const deviceList = computed(() => {
    void version.value
    return [...devices.value.values()]
  })

  /**
   * Legend/summary counts. Motion counts only include current positions:
   * offline devices are counted as `offline`, other devices with an outdated
   * fix as `stale` — never as moving/idle/stationary.
   */
  const counts = computed(() => {
    void version.value
    const now = clock.value
    const c = { moving: 0, idle: 0, stationary: 0, offline: 0, online: 0, unknown: 0, alarm: 0, stale: 0, noPosition: 0, total: devices.value.size }
    for (const d of devices.value.values()) {
      const pos = positions.value.get(d.id)
      const conn = trackedConnection(d)
      c[conn]++
      if (alarmOf(pos)) c.alarm++
      const stale = trackedStale(d, pos, now)
      const m = trackedMotion(d, pos, stale)
      if (m) c[m]++
      else if (stale) {
        if (conn !== 'offline') c.stale++
      } else c.noPosition++
    }
    return c
  })

  function device(id: string | null | undefined): Device | undefined {
    void version.value
    return id ? devices.value.get(id) : undefined
  }
  function position(id: string | null | undefined): Position | undefined {
    void version.value
    return id ? positions.value.get(id) : undefined
  }

  return {
    devices,
    positions,
    version,
    status,
    loaded,
    loading,
    error,
    favorites,
    recentEvents,
    notifications,
    serverTime,
    unauthorized,
    clock,
    staleAfterMs,
    driverNames,
    deviceList,
    counts,
    device,
    position,
    applySnapshot,
    applyDelta,
    flush,
    loadSnapshot,
    loadFavorites,
    toggleFavorite,
    start,
    stop,
    reset,
    resync,
    onEvent,
    onCommand,
    onNotification,
    onTrips,
    _setScheduler,
  }
})

/** Lists all devices without the live socket (pages that only need names). */
export async function fetchDevices(): Promise<Device[]> {
  return itemsOf(await api.get<{ items: Device[] }>('/devices', { limit: 5000 }))
}
