import { describe, expect, it } from 'vitest'
import { csvField, toCsv } from './csv'
import { isOpen, normalizeSummary } from './columns'

describe('csv export', () => {
  it('escapes quotes, commas and newlines', () => {
    expect(csvField('a,b')).toBe('"a,b"')
    expect(csvField('say "hi"')).toBe('"say ""hi"""')
    expect(csvField('line\nbreak')).toBe('"line\nbreak"')
    expect(csvField(null)).toBe('')
  })

  it('neutralises spreadsheet formulas', () => {
    expect(csvField('=SUM(A1)')).toBe("'=SUM(A1)")
    expect(csvField('-5')).toBe("'-5")
  })

  it('uses column labels and formatters', () => {
    const csv = toCsv(
      [
        { id: 1, name: 'Truck, A', distance: 1500 },
        { id: 2, name: 'Van', distance: 20 },
      ],
      [
        { key: 'name', label: 'Name' },
        { key: 'distance', label: 'Distance', format: (r) => `${r.distance / 1000} km` },
      ],
    )
    expect(csv.startsWith('﻿Name,Distance\r\n')).toBe(true)
    expect(csv).toContain('"Truck, A",1.5 km')
    expect(csv).toContain('Van,0.02 km')
  })
})

describe('normalizeSummary', () => {
  it('accepts the single-device {items:[row]} payload', () => {
    const row = { deviceId: 'd1', distance: 10, drivingDuration: 5, stopDuration: 3, idleDuration: 0, trips: 1, stops: 1 }
    expect(normalizeSummary({ items: [row] })).toEqual(row)
  })
  it('sums per-device rows and derives average speed from driving time', () => {
    const s = normalizeSummary({ items: [
      { distance: 1000, drivingDuration: 100, stopDuration: 10, maxSpeed: 20, trips: 2 },
      { distance: 3000, drivingDuration: 100, stopDuration: 5, maxSpeed: 30, trips: 1 },
    ] })
    expect(s?.distance).toBe(4000)
    expect(s?.drivingDuration).toBe(200)
    expect(s?.stopDuration).toBe(15)
    expect(s?.averageSpeed).toBe(20)
    expect(s?.maxSpeed).toBe(30)
    expect(s?.trips).toBe(3)
  })
  it('detects the ongoing segment', () => {
    expect(isOpen({ open: true })).toBe(true)
    expect(isOpen({})).toBe(false)
  })
  it('returns null for empty payloads', () => {
    expect(normalizeSummary([])).toBeNull()
    expect(normalizeSummary(null)).toBeNull()
  })
})
