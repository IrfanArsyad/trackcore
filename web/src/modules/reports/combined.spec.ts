import { describe, expect, it } from 'vitest'
import { combinedBounds, combinedItems, eventMarkers } from './combined'
import { normalizeRows } from './reportDefs'

// GET /reports/combined envelope (internal/modules/reports/engine.go CombinedItem)
const raw = {
  kind: 'combined',
  items: [
    {
      deviceId: 'd1',
      deviceName: 'Bus',
      route: [
        [106.8, -6.2],
        [106.9, -6.3],
      ],
      events: [
        { id: 'e1', type: 'ignitionOn', eventTime: '2026-01-05T01:00:00Z', positionId: 11 },
        { id: 'e2', type: 'alarm', eventTime: '2026-01-05T02:00:00Z', positionId: 99 },
      ],
      positions: [{ id: 11, latitude: -6.25, longitude: 106.85, speed: 0, address: 'Depot' }],
    },
    { deviceId: 'd2', deviceName: 'Van', route: [[107, -6]], events: [], positions: [] },
    { bogus: true },
  ],
}

describe('combined report', () => {
  it('parses per-device items with routes, events and positions', () => {
    const items = combinedItems(raw)
    expect(items.map((i) => i.deviceId)).toEqual(['d1', 'd2'])
    expect(items[0].route).toHaveLength(2)
  })

  it('places events at their positions and skips unknown positions', () => {
    const m = eventMarkers(combinedItems(raw))
    expect(m).toEqual([{ key: 'e1', deviceId: 'd1', deviceIndex: 0, type: 'ignitionOn', eventTime: '2026-01-05T01:00:00Z', lon: 106.85, lat: -6.25 }])
  })

  it('bounds every route and event position', () => {
    expect(combinedBounds(combinedItems(raw))).toEqual([106.8, -6.3, 107, -6])
    expect(combinedBounds([])).toBeNull()
  })

  it('flattens events with the marker key and the event position for the table', () => {
    const rows = normalizeRows(raw, 'combined')
    expect(rows).toHaveLength(2)
    expect(rows[0]).toMatchObject({ deviceId: 'd1', deviceName: 'Bus', type: 'ignitionOn', markerKey: 'e1', address: 'Depot', latitude: -6.25 })
    expect(rows[1].markerKey).toBe('e2')
    expect(rows[1].address).toBeUndefined()
  })
})
