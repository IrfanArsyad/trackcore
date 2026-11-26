import type { HistoryRoute, RoutePoint, RouteSegment } from '@/shared/api/types'
import { haversine, interpolateAngle } from '@/shared/map/geo'

/**
 * Pure playback engine for history routes (TC-28-008). Times are epoch ms.
 * At 1× the route advances BASE_SPEED route-seconds per wall-clock second
 * (1 minute per second), so 32× plays a full day in ~45 s.
 */
export const RATES = [1, 2, 4, 8, 16, 32] as const
export type Rate = (typeof RATES)[number]
export const BASE_SPEED = 60

export interface Track {
  points: RoutePoint[]
  times: number[]
  start: number
  end: number
}

export interface Sample {
  index: number
  t: number
  lat: number
  lon: number
  course: number
  speed: number
}

export function buildTrack(points: RoutePoint[] | null | undefined): Track | null {
  const valid = (points ?? [])
    .filter((p) => Number.isFinite(p.lat) && Number.isFinite(p.lon) && !Number.isNaN(Date.parse(p.t)))
    .map((p) => ({ p, t: Date.parse(p.t) }))
    .sort((a, b) => a.t - b.t)
  if (!valid.length) return null
  return { points: valid.map((v) => v.p), times: valid.map((v) => v.t), start: valid[0].t, end: valid[valid.length - 1].t }
}

export function clampTime(track: Track, t: number): number {
  return Math.min(track.end, Math.max(track.start, t))
}

/** Largest index whose time is <= t (binary search). */
export function indexAt(track: Track, t: number): number {
  const ts = track.times
  if (t <= ts[0]) return 0
  if (t >= ts[ts.length - 1]) return ts.length - 1
  let lo = 0
  let hi = ts.length - 1
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1
    if (ts[mid] <= t) lo = mid
    else hi = mid - 1
  }
  return lo
}

/** Position at time t, linearly interpolated between neighbouring points. */
export function sampleAt(track: Track, t: number): Sample {
  const tc = clampTime(track, t)
  const i = indexAt(track, tc)
  const a = track.points[i]
  const b = track.points[Math.min(i + 1, track.points.length - 1)]
  const ta = track.times[i]
  const tb = track.times[Math.min(i + 1, track.times.length - 1)]
  const f = tb > ta ? (tc - ta) / (tb - ta) : 0
  return {
    index: i,
    t: tc,
    lat: a.lat + (b.lat - a.lat) * f,
    lon: a.lon + (b.lon - a.lon) * f,
    course: interpolateAngle(a.course ?? 0, b.course ?? 0, f),
    speed: (a.speed ?? 0) + ((b.speed ?? 0) - (a.speed ?? 0)) * f,
  }
}

/** Advances the playhead by a wall-clock delta; stops at the end. */
export function advance(track: Track, t: number, dtMs: number, rate: number): { t: number; ended: boolean } {
  const next = t + Math.max(0, dtMs) * rate * BASE_SPEED
  if (next >= track.end) return { t: track.end, ended: true }
  return { t: clampTime(track, next), ended: false }
}

/** Time of the next (dir=1) or previous (dir=-1) recorded point. */
export function stepTime(track: Track, t: number, dir: 1 | -1): number {
  const ts = track.times
  if (dir > 0) {
    for (const x of ts) if (x > t) return x
    return track.end
  }
  for (let i = ts.length - 1; i >= 0; i--) if (ts[i] < t) return ts[i]
  return track.start
}

// ------------------------------------------------------------ speed bands

const NAMED_BANDS: Record<string, number> = { slow: 1, low: 1, normal: 2, medium: 3, moderate: 3, fast: 4, high: 4, veryfast: 5, very_fast: 5, overspeed: 5, speeding: 5 }

/** Normalises a backend speedBand (1..5 or a name) to 1..5. */
export function bandIndex(band: number | string | null | undefined): number {
  if (typeof band === 'number' && Number.isFinite(band)) return Math.min(5, Math.max(1, Math.round(band)))
  if (typeof band === 'string') {
    const n = Number(band)
    if (Number.isFinite(n) && band.trim() !== '') return bandIndex(n)
    return NAMED_BANDS[band.toLowerCase().replace(/[\s-]/g, '')] ?? 3
  }
  return 3
}

/** Fallback band thresholds (km/h) when the server sends no segments. */
export function bandForSpeed(ms: number): number {
  const kmh = ms * 3.6
  if (kmh < 20) return 1
  if (kmh < 40) return 2
  if (kmh < 60) return 3
  if (kmh < 90) return 4
  return 5
}

/**
 * Maps a 0-based server band index (`segments[].band`, one of `bands.length`
 * bands — 4 with the default 20/60/90 km/h thresholds) onto the five
 * `--tc-speed-1..5` colour slots, spreading evenly from slowest to fastest.
 */
export function colorSlot(index: number, count: number): number {
  if (!Number.isFinite(index) || count <= 1) return 1
  return Math.min(5, Math.max(1, Math.round((Math.min(index, count - 1) * 4) / (count - 1)) + 1))
}

export function segmentSlot(s: RouteSegment & { band?: number }, bandCount: number): number {
  if (typeof s.band === 'number' && bandCount > 0) return colorSlot(s.band, bandCount)
  return bandIndex(s.speedBand)
}

export function routeSegments(
  route: Pick<HistoryRoute, 'points' | 'segments'> & { bands?: unknown[] },
): { coords: [number, number][]; band: number }[] {
  const pts = route.points ?? []
  if (pts.length < 2) return []
  const bandCount = route.bands?.length ?? 0
  const segs: (RouteSegment & { band?: number })[] = route.segments?.length
    ? route.segments
    : pts.slice(1).map((p, i) => ({ fromIndex: i, toIndex: i + 1, speedBand: bandForSpeed(((pts[i].speed ?? 0) + (p.speed ?? 0)) / 2) }))
  return segs
    .map((s) => {
      const from = Math.max(0, Math.min(pts.length - 1, s.fromIndex))
      const to = Math.max(0, Math.min(pts.length - 1, s.toIndex))
      return { coords: pts.slice(from, to + 1).map((p) => [p.lon, p.lat] as [number, number]), band: segmentSlot(s, bandCount) }
    })
    .filter((s) => s.coords.length >= 2)
}

// ------------------------------------------------------------ stats

export interface RouteStats {
  distance: number | null
  duration: number | null
  maxSpeed: number | null
  averageSpeed: number | null
  stops: number | null
}

function num(v: unknown): number | null {
  const n = typeof v === 'number' ? v : typeof v === 'string' && v.trim() !== '' ? Number(v) : NaN
  return Number.isFinite(n) ? n : null
}

/** Server stats when present, otherwise computed from the points. */
export function routeStats(route: Pick<HistoryRoute, 'points' | 'stats' | 'stops'>): RouteStats {
  const s = route.stats ?? {}
  const pts = route.points ?? []
  let distance = num(s.distance)
  let duration = num(s.duration)
  let maxSpeed = num(s.maxSpeed)
  let averageSpeed = num(s.averageSpeed ?? s.avgSpeed)
  if (pts.length >= 2) {
    if (distance === null) {
      distance = 0
      for (let i = 1; i < pts.length; i++) distance += haversine([pts[i - 1].lon, pts[i - 1].lat], [pts[i].lon, pts[i].lat])
    }
    if (duration === null) duration = (Date.parse(pts[pts.length - 1].t) - Date.parse(pts[0].t)) / 1000
    if (maxSpeed === null) maxSpeed = Math.max(...pts.map((p) => p.speed ?? 0))
    if (averageSpeed === null && duration && duration > 0) averageSpeed = distance / duration
  }
  const stops = num(s.stops) ?? (route.stops ? route.stops.length : null)
  return { distance, duration, maxSpeed, averageSpeed, stops }
}
