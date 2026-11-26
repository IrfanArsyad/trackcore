import { describe, expect, it } from 'vitest'
import type { RoutePoint } from '@/shared/api/types'
import { advance, BASE_SPEED, bandForSpeed, bandIndex, buildTrack, clampTime, indexAt, routeSegments, routeStats, sampleAt, stepTime } from './playback'

const T0 = Date.parse('2026-01-01T00:00:00Z')
const pt = (i: number, lat: number, lon: number, speed = 10, course = 0, dt = 60): RoutePoint => ({
  id: i,
  t: new Date(T0 + i * dt * 1000).toISOString(),
  lat,
  lon,
  speed,
  course,
})
const points = [pt(0, 0, 0, 0, 350), pt(1, 0, 0.01, 10, 10), pt(2, 0, 0.02, 20, 90), pt(3, 0.01, 0.02, 0, 180)]
const track = buildTrack(points)!

describe('buildTrack', () => {
  it('sorts by time and drops invalid points', () => {
    const tr = buildTrack([pt(2, 1, 1), { ...pt(5, 0, 0), lat: NaN }, pt(1, 0, 0), { ...pt(3, 0, 0), t: 'bad' }])!
    expect(tr.points.map((p) => p.id)).toEqual([1, 2])
    expect(tr.start).toBe(T0 + 60000)
    expect(tr.end).toBe(T0 + 120000)
  })
  it('returns null for empty input', () => {
    expect(buildTrack([])).toBeNull()
    expect(buildTrack(undefined)).toBeNull()
  })
})

describe('time lookup', () => {
  it('clamps to the track range', () => {
    expect(clampTime(track, 0)).toBe(track.start)
    expect(clampTime(track, Number.MAX_SAFE_INTEGER)).toBe(track.end)
  })
  it('finds the segment index', () => {
    expect(indexAt(track, T0 - 1)).toBe(0)
    expect(indexAt(track, T0 + 60000)).toBe(1)
    expect(indexAt(track, T0 + 90000)).toBe(1)
    expect(indexAt(track, T0 + 999999)).toBe(3)
  })
})

describe('sampleAt', () => {
  it('interpolates position and speed', () => {
    const s = sampleAt(track, T0 + 90000)
    expect(s.index).toBe(1)
    expect(s.lon).toBeCloseTo(0.015)
    expect(s.speed).toBeCloseTo(15)
  })
  it('interpolates course across north', () => {
    const s = sampleAt(track, T0 + 30000)
    expect(s.course === 0 || Math.abs(s.course - 360) < 1e-9 || s.course < 1e-9).toBe(true)
  })
  it('returns the exact last point at the end', () => {
    const s = sampleAt(track, track.end + 5000)
    expect(s.lat).toBe(0.01)
    expect(s.t).toBe(track.end)
  })
})

describe('advance', () => {
  it('moves by wall time × rate × base speed', () => {
    const r = advance(track, track.start, 100, 2)
    expect(r.t).toBe(track.start + 100 * 2 * BASE_SPEED)
    expect(r.ended).toBe(false)
  })
  it('stops at the end', () => {
    expect(advance(track, track.end - 10, 1000, 32)).toEqual({ t: track.end, ended: true })
  })
  it('ignores negative deltas', () => {
    expect(advance(track, track.start + 5, -100, 1).t).toBe(track.start + 5)
  })
})

describe('stepTime', () => {
  it('jumps to next / previous point', () => {
    expect(stepTime(track, T0 + 30000, 1)).toBe(T0 + 60000)
    expect(stepTime(track, T0 + 60000, 1)).toBe(T0 + 120000)
    expect(stepTime(track, T0 + 60000, -1)).toBe(T0)
    expect(stepTime(track, T0, -1)).toBe(track.start)
    expect(stepTime(track, track.end, 1)).toBe(track.end)
  })
})

describe('speed bands', () => {
  it('normalises numeric and named bands', () => {
    expect(bandIndex(0)).toBe(1)
    expect(bandIndex(9)).toBe(5)
    expect(bandIndex('2')).toBe(2)
    expect(bandIndex('fast')).toBe(4)
    expect(bandIndex('very fast')).toBe(5)
    expect(bandIndex('unknown')).toBe(3)
    expect(bandIndex(null)).toBe(3)
  })
  it('derives bands from speed', () => {
    expect(bandForSpeed(0)).toBe(1)
    expect(bandForSpeed(30 / 3.6)).toBe(2)
    expect(bandForSpeed(100 / 3.6)).toBe(5)
  })
  it('uses server segments', () => {
    const segs = routeSegments({ points, segments: [{ fromIndex: 0, toIndex: 2, speedBand: 4 }, { fromIndex: 2, toIndex: 3, speedBand: 'slow' }] })
    expect(segs).toHaveLength(2)
    expect(segs[0].coords).toHaveLength(3)
    expect(segs[0].band).toBe(4)
    expect(segs[1].band).toBe(1)
  })
  it('derives segments when absent and drops degenerate ones', () => {
    expect(routeSegments({ points, segments: [] })).toHaveLength(3)
    expect(routeSegments({ points, segments: [{ fromIndex: 2, toIndex: 2, speedBand: 1 }] })).toHaveLength(0)
    expect(routeSegments({ points: [points[0]], segments: [] })).toHaveLength(0)
  })
})

describe('routeStats', () => {
  it('prefers server stats', () => {
    expect(routeStats({ points, stats: { distance: 5, duration: 6, maxSpeed: 7, averageSpeed: 8, stops: 2 }, stops: [] })).toEqual({
      distance: 5,
      duration: 6,
      maxSpeed: 7,
      averageSpeed: 8,
      stops: 2,
    })
  })
  it('computes from points when missing', () => {
    const s = routeStats({ points, stats: {}, stops: [] })
    expect(s.distance).toBeGreaterThan(2000)
    expect(s.duration).toBe(180)
    expect(s.maxSpeed).toBe(20)
    expect(s.stops).toBe(0)
    expect(s.averageSpeed).toBeCloseTo(s.distance! / 180)
  })
})
