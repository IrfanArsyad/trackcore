import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { Device, Position } from '@/shared/api/types'
import { trackedAddress, trackedConnection, trackedMarker, trackedMotion, type TrackedDevice } from './tracked'
import { buildRow, sensorsOf } from './fleet'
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
    const row = buildRow(dev({ connection: 'offline', motion: 'moving' }), pos())
    expect(row.motion).toBe('moving')
    expect(row.connection).toBe('offline')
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
    s.applySnapshot([dev({ connection: 'online', motion: 'moving' }), dev({ id: 'd2', connection: 'offline', motion: 'stopped' })], [pos(), pos({ id: 2, deviceId: 'd2', speed: 0 })])
    expect(s.counts).toMatchObject({ moving: 1, stationary: 1, online: 1, offline: 1 })
  })
})
