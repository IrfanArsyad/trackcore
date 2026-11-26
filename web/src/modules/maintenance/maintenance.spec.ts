import { describe, expect, it } from 'vitest'
import { fromApi, kindOf, toApi, unitKey } from './units'
import { normalizeStatus, stateOf } from './status'

describe('maintenance unit conversion', () => {
  it('detects kinds', () => {
    expect(kindOf('totalDistance')).toBe('totalDistance')
    expect(kindOf('hours')).toBe('hours')
    expect(kindOf('date')).toBe('date')
    expect(kindOf('fuelUsed')).toBe('custom')
    expect(kindOf(undefined)).toBe('custom')
  })

  it('converts distance in user units to metres and back', () => {
    expect(toApi('totalDistance', 'period', 10000, 'km')).toBe(10_000_000)
    expect(toApi('totalDistance', 'start', 1, 'mi')).toBeCloseTo(1609.344, 2)
    expect(fromApi('totalDistance', 'period', 10_000_000, 'km')).toBe(10000)
    expect(fromApi('totalDistance', 'start', 1609.344, 'mi')).toBeCloseTo(1, 5)
  })

  it('converts engine hours to milliseconds (upstream `hours` attribute)', () => {
    expect(toApi('hours', 'period', 250, 'km')).toBe(900_000_000)
    expect(fromApi('hours', 'start', 36_000_000, 'km')).toBe(10)
  })

  it('converts dates to epoch seconds and day periods to seconds', () => {
    expect(toApi('date', 'start', '2026-03-01T00:00:00.000Z', 'km')).toBe(Date.parse('2026-03-01T00:00:00Z') / 1000)
    expect(fromApi('date', 'start', Date.parse('2026-03-01T00:00:00Z') / 1000, 'km')).toBe('2026-03-01T00:00:00.000Z')
    expect(toApi('date', 'period', 30, 'km')).toBe(2592000)
    expect(fromApi('date', 'period', 2592000, 'km')).toBe(30)
  })

  it('keeps custom attribute values raw and rejects invalid input', () => {
    expect(toApi('custom', 'start', 12.5, 'km')).toBe(12.5)
    expect(toApi('custom', 'start', 'abc', 'km')).toBe(0)
    expect(toApi('date', 'start', 'not a date', 'km')).toBe(0)
    expect(fromApi('custom', 'start', null, 'km')).toBeNull()
  })

  it('reports unit keys', () => {
    expect(unitKey('date', 'start')).toBe('date')
    expect(unitKey('date', 'period')).toBe('days')
    expect(unitKey('custom', 'period')).toBe('raw')
  })
})

describe('maintenance status', () => {
  it('honours the server overdue flag', () => {
    expect(stateOf({ overdue: true, remaining: 500 }, 1000)).toBe('overdue')
    expect(stateOf({ dueSoon: true, remaining: 500 }, 1000)).toBe('due')
  })
  it('derives due-soon from remaining vs period and unknown without data', () => {
    expect(stateOf({ remaining: 0, currentValue: 1 }, 1000)).toBe('overdue')
    expect(stateOf({ remaining: 50, currentValue: 1 }, 1000)).toBe('due')
    expect(stateOf({ remaining: 500, currentValue: 1 }, 1000)).toBe('ok')
    expect(stateOf({ remaining: null, currentValue: null }, 1000)).toBe('unknown')
  })
  it('normalises the real status payload', () => {
    const rows = normalizeStatus(
      {
        deviceId: 'd1',
        items: [
          { maintenanceId: 'm1', name: 'Oil', type: 'totalDistance', start: 0, period: 1000, currentValue: 9950, lastDue: 9000, nextDue: 10000, remaining: 50, overdue: false, lastCompletion: { completedAt: '2026-11-26T21:14:51+07:00' } },
          { maintenanceId: 'm2', name: 'Hours', type: 'hours', start: 0, period: 36000000, currentValue: null, lastDue: null, nextDue: 0, remaining: null, overdue: false, lastCompletion: null },
        ],
      },
      [],
    )
    expect(rows[0]).toMatchObject({ name: 'Oil', current: 9950, next: 10000, remaining: 50, state: 'due', lastCompletedAt: '2026-11-26T21:14:51+07:00' })
    expect(rows[1]).toMatchObject({ current: null, next: null, state: 'unknown' })
    expect(normalizeStatus('garbage')).toEqual([])
  })
})
