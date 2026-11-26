import { describe, expect, it } from 'vitest'
import { normalizeAssignments, parseIdentifiers } from './history'
import en from './locales'

describe('driver history', () => {
  it('normalises alternative field names, computes durations and sorts newest first', () => {
    const rows = normalizeAssignments(
      [
        { deviceId: 'd1', startTime: '2026-01-01T08:00:00Z', endTime: '2026-01-01T10:00:00Z' },
        { deviceId: 'd2', from: '2026-01-02T08:00:00Z', to: null },
        { deviceId: 'd3' },
      ],
      '2026-01-02T09:00:00Z',
    )
    expect(rows).toHaveLength(2)
    expect(rows[0]).toMatchObject({ deviceId: 'd2', to: null, duration: 3600 })
    expect(rows[1]).toMatchObject({ deviceId: 'd1', duration: 7200 })
  })

  it('parses alias identifiers without duplicates', () => {
    expect(parseIdentifiers('0012345, abc;ABC  xyz')).toEqual(['0012345', 'abc', 'xyz'])
    expect(parseIdentifiers(['a', ' a ', 'b'])).toEqual(['a', 'b'])
    expect(parseIdentifiers(null)).toEqual([])
  })

  it('normalises the real history shape', () => {
    const rows = normalizeAssignments([{ id: 7, deviceId: 'd1', driverId: 'x', driverUniqueId: 'R1', from: '2026-01-01T08:00:00Z', to: '2026-01-01T09:00:00Z', fromPositionId: 1, toPositionId: 2 }])
    expect(rows[0]).toMatchObject({ id: '7', deviceId: 'd1', duration: 3600 })
  })

  it('has locales for both languages', () => {
    expect(Object.keys(en.en).sort()).toEqual(Object.keys(en.id).sort())
  })
})
