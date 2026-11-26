import { describe, expect, it, vi } from 'vitest'
import { fetchRoute, mergePages, type ServerRoute } from './route'
import { colorSlot, routeSegments, segmentSlot } from './playback'

const bands = [
  { index: 0, label: '0-20', minKmh: 0, maxKmh: 20, minMps: 0, maxMps: 5.555 },
  { index: 1, label: '20-60', minKmh: 20, maxKmh: 60, minMps: 5.555, maxMps: 16.666 },
  { index: 2, label: '60-90', minKmh: 60, maxKmh: 90, minMps: 16.666, maxMps: 25 },
  { index: 3, label: '90+', minKmh: 90, minMps: 25 },
]
const pt = (id: number, min: number) => ({ id, t: new Date(Date.UTC(2026, 10, 25, 14, min)).toISOString(), lat: -6.3 + id / 1000, lon: 106.6 + id / 1000, speed: 5, course: 90 })

describe('speed band colours (real `band` index + `bands`)', () => {
  it('spreads 0-based band indices over the five colour slots', () => {
    expect([0, 1, 2, 3].map((i) => colorSlot(i, 4))).toEqual([1, 2, 4, 5])
    expect(colorSlot(0, 1)).toBe(1)
    expect(colorSlot(9, 4)).toBe(5)
  })
  it('prefers the numeric band over the label', () => {
    expect(segmentSlot({ fromIndex: 0, toIndex: 1, speedBand: '20-60', band: 1 }, 4)).toBe(2)
    expect(segmentSlot({ fromIndex: 0, toIndex: 1, speedBand: 4 }, 0)).toBe(4)
  })
  it('colours route segments with the server bands', () => {
    const segs = routeSegments({
      points: [pt(1, 0), pt(2, 1), pt(3, 2)],
      segments: [
        { fromIndex: 0, toIndex: 1, speedBand: '0-20', band: 0 } as never,
        { fromIndex: 1, toIndex: 2, speedBand: '90+', band: 3 } as never,
      ],
      bands,
    })
    expect(segs.map((s) => s.band)).toEqual([1, 5])
  })
})

describe('route pages', () => {
  const page1: Partial<ServerRoute> = {
    points: [pt(1, 0), pt(2, 1), pt(3, 2)],
    segments: [{ fromIndex: 0, toIndex: 2, speedBand: '0-20', band: 0 }],
    bands,
    stops: [{ startTime: pt(2, 1).t, endTime: pt(3, 2).t, duration: 60, latitude: 1, longitude: 2, positionId: 2, pointIndex: 1, source: 'trips' }],
    events: [{ id: 'e1', deviceId: 'd', type: 'ignitionOff', eventTime: pt(2, 1).t, attributes: {}, pointIndex: 1 }],
    stats: { distance: 100, duration: 120 },
    nextCursor: 'c2',
  }
  const page2: Partial<ServerRoute> = {
    points: [pt(4, 3), pt(5, 4)],
    segments: [{ fromIndex: 0, toIndex: 1, speedBand: '20-60', band: 1 }],
    bands,
    // the same stop seen from the next page (its point is not on this page)
    stops: [{ startTime: pt(2, 1).t, endTime: pt(3, 2).t, duration: 60, latitude: 1, longitude: 2, positionId: 2, pointIndex: -1, source: 'trips' }],
    events: [{ id: 'e2', deviceId: 'd', type: 'ignitionOn', eventTime: pt(4, 3).t, attributes: {}, pointIndex: 0 }],
    stats: { distance: 50, duration: 60 },
  }

  it('returns a single page unchanged (with server stats)', () => {
    const r = mergePages([{ ...page1, nextCursor: undefined }])
    expect(r.points).toHaveLength(3)
    expect(r.stats.distance).toBe(100)
    expect(r.partial).toBe(false)
  })

  it('offsets indices, bridges pages, dedupes stops and drops page stats', () => {
    const r = mergePages([page1, page2])
    expect(r.points.map((p) => p.id)).toEqual([1, 2, 3, 4, 5])
    expect(r.segments).toEqual([
      { fromIndex: 0, toIndex: 2, speedBand: '0-20', band: 0 },
      { fromIndex: 2, toIndex: 3, speedBand: '20-60', band: 1 },
      { fromIndex: 3, toIndex: 4, speedBand: '20-60', band: 1 },
    ])
    expect(r.stops).toHaveLength(1)
    expect(r.events.map((e) => e.pointIndex)).toEqual([1, 3])
    expect(r.stats).toEqual({})
    expect(r.bands).toHaveLength(4)
  })

  it('follows nextCursor until exhausted', async () => {
    const get = vi.fn(async (cursor?: string) => (cursor === 'c2' ? page2 : page1))
    const r = await fetchRoute(get)
    expect(get.mock.calls.map((c) => c[0])).toEqual([undefined, 'c2'])
    expect(r.points).toHaveLength(5)
    expect(r.partial).toBe(false)
  })
})
