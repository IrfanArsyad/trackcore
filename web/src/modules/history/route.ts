import type { Event, HistoryRoute, RoutePoint, RouteSegment } from '@/shared/api/types'

/**
 * Real `GET /history/route` contract (internal/modules/history/route.go):
 * `{deviceId, from, to, points, segments:[{fromIndex,toIndex,speedBand:"20-60",band:1}],
 *   bands:[{index,label,minKmh,maxKmh?,minMps,maxMps?}], stops, events, stats,
 *   timeline:{start,end,duration}, simplified, tolerance?, nextCursor?}`.
 * `band` is the 0-based index into `bands` (default thresholds 20/60/90 km/h →
 * 4 bands); `speedBand` is the band label. Stops/events carry `pointIndex`
 * (−1 when the point is on another page).
 */
export interface SpeedBandDef {
  index: number
  label: string
  minKmh: number
  maxKmh?: number
  minMps: number
  maxMps?: number
}

export interface RouteStop {
  startTime: string
  endTime: string
  duration: number
  latitude: number
  longitude: number
  positionId?: number
  pointIndex?: number
  source?: string
  address?: string | null
  idle?: boolean
}

export type RouteEvent = Event & { pointIndex?: number; latitude?: number; longitude?: number }

export interface ServerSegment extends RouteSegment {
  band?: number
}

export interface ServerRoute {
  points: RoutePoint[]
  segments: ServerSegment[]
  bands: SpeedBandDef[]
  stops: RouteStop[]
  events: RouteEvent[]
  stats: HistoryRoute['stats']
  timeline?: { start: string; end: string; duration: number }
  simplified?: boolean
  partial?: boolean
  nextCursor?: string
}

type Page = Partial<ServerRoute> & { nextCursor?: string }

/** Maximum pages followed for one range (keyset pagination). */
export const MAX_PAGES = 50

export function emptyRoute(): ServerRoute {
  return { points: [], segments: [], bands: [], stops: [], events: [], stats: {} }
}

/**
 * Merges consecutive route pages: point indices of later pages are offset,
 * stops/events are de-duplicated, and server stats are dropped when more
 * than one page was merged (they describe a single page only).
 */
export function mergePages(pages: Page[]): ServerRoute {
  const out = emptyRoute()
  const stopKeys = new Set<string>()
  const eventKeys = new Set<string>()
  for (const page of pages) {
    const offset = out.points.length
    const pts = page.points ?? []
    // a page may repeat the boundary point of the previous one
    const dup = offset > 0 && pts.length && pts[0].id === out.points[offset - 1].id ? 1 : 0
    const base = offset - dup
    out.points.push(...pts.slice(dup))
    if (offset > 0 && pts.length > dup) {
      // bridge segment between pages so the route stays continuous
      out.segments.push({ fromIndex: offset - 1, toIndex: offset, speedBand: page.segments?.[0]?.speedBand ?? '', band: page.segments?.[0]?.band })
    }
    for (const s of page.segments ?? []) out.segments.push({ ...s, fromIndex: s.fromIndex + base, toIndex: s.toIndex + base })
    if (!out.bands.length && page.bands?.length) out.bands = page.bands
    for (const s of page.stops ?? []) {
      const k = `${s.positionId ?? ''}|${s.startTime}`
      if (stopKeys.has(k)) continue
      stopKeys.add(k)
      out.stops.push({ ...s, pointIndex: s.pointIndex !== undefined && s.pointIndex >= 0 ? s.pointIndex + base : undefined })
    }
    for (const e of page.events ?? []) {
      const k = e.id ?? `${e.type}|${e.eventTime}`
      if (eventKeys.has(k)) continue
      eventKeys.add(k)
      out.events.push({ ...e, pointIndex: e.pointIndex !== undefined && e.pointIndex >= 0 ? e.pointIndex + base : undefined })
    }
    out.simplified = out.simplified || !!page.simplified
    out.nextCursor = page.nextCursor || undefined
  }
  out.stats = pages.length === 1 ? (pages[0].stats ?? {}) : {}
  out.partial = !!out.nextCursor
  return out
}

/** Fetches every page of a route (bounded by MAX_PAGES). */
export async function fetchRoute(get: (cursor?: string) => Promise<Page | null | undefined>): Promise<ServerRoute> {
  const pages: Page[] = []
  let cursor: string | undefined
  for (let i = 0; i < MAX_PAGES; i++) {
    const page = (await get(cursor)) ?? {}
    pages.push(page)
    cursor = page.nextCursor || undefined
    if (!cursor) break
  }
  return mergePages(pages)
}
