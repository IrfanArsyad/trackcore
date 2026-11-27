import { describe, expect, it } from 'vitest'
import type { Device, Position } from '@/shared/api/types'
import { buildRows, filterRows, sensorsOf, sortRows } from './fleet'

const dev = (id: string, name: string, status = 'online', extra: Partial<Device> = {}): Device => ({
  id,
  name,
  uniqueId: `uid-${id}`,
  status,
  disabled: false,
  attributes: {},
  ...extra,
})
const pos = (deviceId: string, speed: number, attrs: Record<string, unknown> = {}, fix = '2026-01-01T10:00:00Z'): Position => ({
  id: 1,
  deviceId,
  serverTime: fix,
  deviceTime: fix,
  fixTime: fix,
  valid: true,
  latitude: 0,
  longitude: 0,
  altitude: 0,
  speed,
  course: 0,
  accuracy: 0,
  attributes: attrs,
  address: id2addr[deviceId],
})
const id2addr: Record<string, string> = { a: 'Jl. Sudirman', b: 'Jl. Thamrin' }

const devices = [
  dev('a', 'Truck 10', 'online', { model: 'Fuso' }),
  dev('b', 'Truck 2', 'online', { contact: 'Budi' }),
  dev('c', 'Van', 'offline'),
  dev('d', 'Bike', 'unknown'),
]
const positions = new Map<string, Position>([
  ['a', pos('a', 15, {}, '2026-01-01T10:05:00Z')],
  ['b', pos('b', 0, { ignition: true })],
  ['c', pos('c', 0, { alarm: 'sos' }, '2026-01-01T09:00:00Z')],
])
// clock aligned with the fixture fixes (otherwise every 2026-01-01 fix is stale)
const clock = { now: Date.parse('2026-01-01T10:06:00Z'), staleAfterMs: 10 * 60_000 }
const rows = buildRows(devices, positions, clock)

describe('buildRows', () => {
  it('derives motion, connection, alarm and marker state separately', () => {
    const [a, b, c, d] = rows
    expect(a.motion).toBe('moving')
    expect(b.motion).toBe('idle')
    expect(c.connection).toBe('offline')
    expect(c.alarm).toBe('sos')
    expect(c.marker).toBe('alarm')
    expect(d.motion).toBeNull()
    expect(d.connection).toBe('unknown')
  })
})

describe('filterRows', () => {
  it('searches name, model, contact and address (multi-term AND)', () => {
    expect(filterRows(rows, 'fuso', 'all', new Set()).map((r) => r.id)).toEqual(['a'])
    expect(filterRows(rows, 'budi', 'all', new Set()).map((r) => r.id)).toEqual(['b'])
    expect(filterRows(rows, 'jl thamrin', 'all', new Set()).map((r) => r.id)).toEqual(['b'])
    expect(filterRows(rows, 'truck', 'moving', new Set()).map((r) => r.id)).toEqual(['a'])
  })
  it('filters by status, connection, alarm and favorites', () => {
    expect(filterRows(rows, '', 'idle', new Set()).map((r) => r.id)).toEqual(['b'])
    expect(filterRows(rows, '', 'offline', new Set()).map((r) => r.id)).toEqual(['c'])
    expect(filterRows(rows, '', 'alarm', new Set()).map((r) => r.id)).toEqual(['c'])
    expect(filterRows(rows, '', 'favorites', new Set(['d'])).map((r) => r.id)).toEqual(['d'])
    expect(filterRows(rows, '', 'all', new Set())).toBe(rows)
  })
})

describe('sortRows', () => {
  it('sorts names naturally', () => {
    expect(sortRows(rows, 'name').map((r) => r.device.name)).toEqual(['Bike', 'Truck 2', 'Truck 10', 'Van'])
  })
  it('sorts by speed and recency descending', () => {
    expect(sortRows(rows, 'speed')[0].id).toBe('a')
    expect(sortRows(rows, 'lastUpdate')[0].id).toBe('a')
  })
  it('sorts by status with alarms first', () => {
    expect(sortRows(rows, 'status').map((r) => r.id)).toEqual(['c', 'a', 'b', 'd'])
  })
  it('can put favorites first', () => {
    expect(sortRows(rows, 'name', new Set(['c']))[0].id).toBe('c')
  })
  it('does not mutate input', () => {
    const copy = [...rows]
    sortRows(rows, 'speed')
    expect(rows).toEqual(copy)
  })
})

describe('sensorsOf', () => {
  it('extracts typed sensors and odometer', () => {
    const p = pos('a', 10, { ignition: true, batteryLevel: 80, power: '12.4', sat: 9, hours: 7200000, bogus: 'x', fuel: 'NaN' })
    p.totalDistance = 5000
    const s = Object.fromEntries(sensorsOf(p).map((x) => [x.key, x.value]))
    expect(s).toMatchObject({ speed: 10, ignition: true, batteryLevel: 80, power: 12.4, sat: 9, hours: 7200, odometer: 5000 })
    expect(s.fuel).toBeUndefined()
    expect(s.bogus).toBeUndefined()
  })
  it('returns nothing without a position', () => expect(sensorsOf(undefined)).toEqual([]))
})
