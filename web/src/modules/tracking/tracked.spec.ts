import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { Device, Position } from '@/shared/api/types'
import { trackedAddress, trackedConnection, trackedMarker, trackedMotion, trackedStale, type TrackedDevice } from './tracked'
import { buildRow, driverInfoOf, driverNameIndex, sensorsOf } from './fleet'
import { currentTrip, type LiveTrip } from './trip'
import { useTracking } from './store'

const dev = (over: Partial<TrackedDevice> = {}): TrackedDevice => ({
  id: 'd1',
  uniqueId: '990000000000011',
  name: 'Truck BSD 01',
  disabled: false,
  status: 'offline',
  attributes: {},
  connection: 'offline',
  motion: 'stopped',
  ...over,
})
const pos = (over: Partial<Position> = {}): Position => ({
  id: 1,
  deviceId: 'd1',
  serverTime: '2026-11-26T14:09:53Z',
  deviceTime: '2026-11-26T14:08:44Z',
  fixTime: '2026-11-26T14:08:44Z',
  valid: true,
  latitude: -6.3,
  longitude: 106.7,
  altitude: 0,
  speed: 13.6,
  course: 148,
  accuracy: 0,
  attributes: { hours: 48720000, ignition: true, motion: true, sat: 9 },
  ...over,
})

describe('TrackedDevice (real snapshot shape)', () => {
  it('uses the server motion classification, mapping stopped → stationary', () => {
    expect(trackedMotion(dev({ motion: 'moving' }), pos({ speed: 0 }))).toBe('moving')
    expect(trackedMotion(dev({ motion: 'idle' }), pos())).toBe('idle')
    expect(trackedMotion(dev({ motion: 'stopped' }), pos())).toBe('stationary')
    expect(trackedMotion(dev({ motion: 'unknown' }), undefined)).toBeNull()
    expect(trackedMotion({ ...dev(), motion: undefined }, pos({ speed: 10 }))).toBe('moving')
  })
  it('uses `connection` and keeps offline separate from motion', () => {
    expect(trackedConnection(dev({ connection: 'online', status: 'offline' }))).toBe('online')
    expect(trackedConnection({ ...dev(), connection: undefined, status: 'online' } as Device)).toBe('online')
    expect(trackedMarker(dev({ connection: 'offline', motion: 'moving' }), pos())).toBe('offline')
    expect(trackedMarker(dev({ connection: 'online', motion: 'moving' }), pos({ attributes: { alarm: 'sos' } }))).toBe('alarm')
    // offline: the last fix is history — not "moving", speed kept as last known only
    const row = buildRow(dev({ connection: 'offline', motion: 'moving' }), pos())
    expect(row.motion).toBeNull()
    expect(row.stale).toBe(true)
    expect(row.speed).toBe(0)
    expect(row.position?.speed).toBe(13.6)
    expect(row.connection).toBe('offline')
  })
  it('marks outdated fixes stale against the (server-aligned) clock', () => {
    const at = Date.parse('2026-11-26T14:08:44Z')
    const online = dev({ connection: 'online', status: 'online', motion: 'moving' })
    const clock = (minutes: number) => ({ now: at + minutes * 60_000, staleAfterMs: 10 * 60_000 })
    expect(trackedStale(online, pos(), clock(2))).toBe(false)
    expect(trackedStale(online, pos(), clock(10))).toBe(false)
    expect(trackedStale(online, pos(), clock(11))).toBe(true)
    expect(trackedStale(online, undefined, clock(60))).toBe(false)
    // server flag (same fix) wins; a newer position than the flagged one is re-evaluated
    expect(trackedStale(dev({ connection: 'online', status: 'online', stale: true, fixTime: pos().fixTime }), pos(), clock(1))).toBe(true)
    expect(trackedStale(dev({ connection: 'online', status: 'online', stale: true, fixTime: '2026-11-26T13:00:00Z' }), pos(), clock(1))).toBe(false)
    const row = buildRow(online, pos(), clock(180))
    expect(row).toMatchObject({ motion: null, stale: true, marker: 'stationary' })
    expect(trackedMotion(online, pos(), true)).toBeNull()
    expect(trackedMarker(online, pos(), true)).toBe('stationary')
    expect(buildRow(online, pos(), clock(1))).toMatchObject({ motion: 'moving', stale: false })
  })
  it('shows the registered driver name for the card code, code as secondary', () => {
    const names = driverNameIndex([
      { name: 'Budi Santoso', uniqueId: 'RFID-001', identifiers: ['IB-77'] },
      { name: '', uniqueId: 'RFID-X' },
    ])
    const d = dev()
    expect(driverInfoOf(d, pos({ attributes: { driverUniqueId: 'RFID-001' } }), names)).toEqual({ name: 'Budi Santoso', code: 'RFID-001' })
    expect(driverInfoOf(d, pos({ attributes: { driverUniqueId: 'IB-77' } }), names)).toEqual({ name: 'Budi Santoso', code: 'IB-77' })
    // unregistered code: shown as is
    expect(driverInfoOf(d, pos({ attributes: { driverUniqueId: 'RFID-404' } }), names)).toEqual({ name: 'RFID-404', code: '' })
    expect(driverInfoOf(d, pos({ attributes: { driverName: 'Sari', driverUniqueId: 'RFID-002' } }), names)).toEqual({ name: 'Sari', code: 'RFID-002' })
    expect(driverInfoOf({ ...d, contact: 'Pak Joko' }, pos({ attributes: {} }), names)).toEqual({ name: 'Pak Joko', code: '' })
    expect(driverInfoOf(d, pos({ attributes: {} }), names)).toBeNull()
    const row = buildRow(d, pos({ attributes: { driverUniqueId: 'RFID-001' } }), undefined, names)
    expect(row.driver).toEqual({ name: 'Budi Santoso', code: 'RFID-001' })
    expect(row.haystack).toContain('budi santoso')
    expect(row.haystack).toContain('rfid-001')
  })
  it('falls back to the tracked device address', () => {
    expect(trackedAddress(dev({ address: 'Jl. Raya' }), pos({ address: null }))).toBe('Jl. Raya')
    expect(trackedAddress(dev(), pos({ address: 'Jl. A' }))).toBe('Jl. A')
  })
  it('reads engine hours as milliseconds (upstream convention)', () => {
    const hours = sensorsOf(pos()).find((s) => s.key === 'hours')
    expect(hours?.value).toBe(48720) // seconds → 13.5 h
  })
})

describe('current trip from GET /trips', () => {
  const trip = (over: Partial<LiveTrip> = {}): LiveTrip =>
    ({ id: 't', deviceId: 'd1', startTime: '2026-11-26T13:58:44Z', endTime: '2026-11-26T14:08:44Z', distance: 8223, maxSpeed: 15.3, ...over }) as LiveTrip
  it('treats the trip flagged `open` as ongoing even when the device is not moving', () => {
    const s = currentTrip([trip({ open: true })], 'stationary', Date.parse('2026-11-26T15:00:00Z'))
    expect(s).toMatchObject({ kind: 'ongoing', start: '2026-11-26T13:58:44Z', distance: 8223 })
  })
  it('shows parked since the last closed trip', () => {
    expect(currentTrip([trip()], 'stationary', Date.parse('2026-11-26T15:00:00Z')).kind).toBe('parked')
  })
  it('never shows an ongoing trip for a stale position, even when the trip is still open', () => {
    const s = currentTrip([trip({ open: true })], null, Date.parse('2026-11-26T18:00:00Z'), true, '2026-11-26T14:08:44Z')
    expect(s).toMatchObject({ kind: 'stale', since: '2026-11-26T14:08:44Z' })
    expect(currentTrip([], null, Date.now(), true)).toEqual({ kind: 'stale', since: null, trip: null })
  })
})

describe('tracking store deltas (real WS shape)', () => {
  beforeEach(() => setActivePinia(createPinia()))
  it('removes devices listed in `removedDevices` and notifies trips listeners', () => {
    const s = useTracking()
    s._setScheduler((cb) => cb())
    s.applySnapshot([dev(), dev({ id: 'd2', name: 'Van' })], [pos(), pos({ id: 2, deviceId: 'd2' })])
    const onTrips = vi.fn()
    s.onTrips(onTrips)
    s.applyDelta({ type: 'delta', seq: 2, removedDevices: ['d2'], trips: [{ deviceId: 'd1', from: 'a', to: 'b', version: 3 }] } as never)
    expect(s.devices.has('d2')).toBe(false)
    expect(s.positions.has('d2')).toBe(false)
    expect(onTrips).toHaveBeenCalledWith({ deviceId: 'd1', from: 'a', to: 'b', version: 3 })
  })
  it('counts motion and connection from the tracked device', () => {
    const s = useTracking()
    s.applySnapshot(
      [dev({ connection: 'online', motion: 'moving' }), dev({ id: 'd2', connection: 'offline', motion: 'stopped' })],
      [pos(), pos({ id: 2, deviceId: 'd2', speed: 0 })],
      '2026-11-26T14:09:53Z',
    )
    // the offline device is counted once, as offline — not also in a motion bucket
    expect(s.counts).toMatchObject({ moving: 1, stationary: 0, online: 1, offline: 1, stale: 0 })
  })
})
