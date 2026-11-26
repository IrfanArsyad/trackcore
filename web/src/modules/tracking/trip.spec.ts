import { describe, expect, it } from 'vitest'
import type { Trip } from '@/shared/api/types'
import { currentTrip } from './trip'

const trip = (start: string, end: string, extra: Partial<Trip> = {}): Trip => ({
  id: start,
  deviceId: 'd',
  startTime: start,
  endTime: end,
  startLat: 0,
  startLon: 0,
  endLat: 0,
  endLon: 0,
  distance: 1000,
  averageSpeed: 5,
  maxSpeed: 12,
  duration: 600,
  spentFuel: 0,
  startOdometer: 0,
  endOdometer: 0,
  engineHours: 0,
  startAddress: 'A',
  endAddress: 'B',
  ...extra,
})
const now = Date.parse('2026-01-01T12:00:00Z')

describe('currentTrip', () => {
  it('uses the latest recent trip while moving', () => {
    const s = currentTrip([trip('2026-01-01T08:00:00Z', '2026-01-01T09:00:00Z'), trip('2026-01-01T11:30:00Z', '2026-01-01T11:55:00Z', { distance: 4000 })], 'moving', now)
    expect(s).toMatchObject({ kind: 'ongoing', start: '2026-01-01T11:30:00Z', distance: 4000, startAddress: 'A' })
  })
  it('starts from the last trip end when no recent trip exists', () => {
    const s = currentTrip([trip('2026-01-01T08:00:00Z', '2026-01-01T09:00:00Z')], 'moving', now)
    expect(s).toMatchObject({ kind: 'ongoing', start: '2026-01-01T09:00:00Z', distance: null, startAddress: 'B' })
  })
  it('reports unknown start while moving without trips', () => {
    expect(currentTrip([], 'moving', now)).toMatchObject({ kind: 'ongoing', start: null })
  })
  it('reports parked since last trip end', () => {
    const s = currentTrip([trip('2026-01-01T10:00:00Z', '2026-01-01T10:30:00Z'), trip('2026-01-01T08:00:00Z', '2026-01-01T09:00:00Z')], 'stationary', now)
    expect(s).toMatchObject({ kind: 'parked', since: '2026-01-01T10:30:00Z' })
  })
  it('reports none without trips when not moving', () => {
    expect(currentTrip([], 'idle', now)).toEqual({ kind: 'none' })
  })
})
