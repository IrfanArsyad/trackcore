/**
 * Combined report (`GET /reports/combined`, upstream CombinedReportProvider):
 * one item per device with the route polyline (`[lon, lat]` pairs), the
 * events of the period (positioned events only, no `deviceMoving`) and the
 * positions those events refer to.
 */
export interface CombinedEvent {
  id?: string
  type: string
  eventTime: string
  positionId?: number | null
  geofenceId?: string | null
  maintenanceId?: string | null
  attributes?: Record<string, unknown>
}

export interface CombinedPosition {
  id: number
  latitude: number
  longitude: number
  speed?: number
  address?: string | null
}

export interface CombinedItem {
  deviceId: string
  deviceName?: string
  route: [number, number][]
  events: CombinedEvent[]
  positions: CombinedPosition[]
}

export function combinedItems(raw: unknown): CombinedItem[] {
  const list = Array.isArray(raw) ? raw : raw && typeof raw === 'object' && Array.isArray((raw as { items?: unknown }).items) ? (raw as { items: unknown[] }).items : []
  const out: CombinedItem[] = []
  for (const r of list) {
    if (!r || typeof r !== 'object') continue
    const o = r as Partial<CombinedItem>
    if (typeof o.deviceId !== 'string') continue
    out.push({
      deviceId: o.deviceId,
      deviceName: o.deviceName,
      route: Array.isArray(o.route) ? o.route.filter((p) => Array.isArray(p) && Number.isFinite(p[0]) && Number.isFinite(p[1])) : [],
      events: Array.isArray(o.events) ? o.events : [],
      positions: Array.isArray(o.positions) ? o.positions : [],
    })
  }
  return out
}

/** A located event marker (event + the position it refers to). */
export interface EventMarker {
  key: string
  deviceId: string
  deviceIndex: number
  type: string
  eventTime: string
  lon: number
  lat: number
}

/** Event markers of every device; events whose position is not in the item are skipped. */
export function eventMarkers(items: CombinedItem[]): EventMarker[] {
  const out: EventMarker[] = []
  items.forEach((it, deviceIndex) => {
    const byId = new Map(it.positions.map((p) => [p.id, p]))
    it.events.forEach((e, i) => {
      const p = e.positionId !== null && e.positionId !== undefined ? byId.get(e.positionId) : undefined
      if (!p || !Number.isFinite(p.latitude) || !Number.isFinite(p.longitude)) return
      out.push({ key: markerKey(it.deviceId, e, i), deviceId: it.deviceId, deviceIndex, type: e.type, eventTime: e.eventTime, lon: p.longitude, lat: p.latitude })
    })
  })
  return out
}

/** Stable marker key shared by the map and the event table rows. */
export function markerKey(deviceId: string, e: Pick<CombinedEvent, 'id' | 'eventTime' | 'type'>, i: number): string {
  return e.id ? String(e.id) : `${deviceId}|${e.eventTime}|${e.type}|${i}`
}

/** Bounding box `[minLon, minLat, maxLon, maxLat]` of all routes and markers, or null. */
export function combinedBounds(items: CombinedItem[]): [number, number, number, number] | null {
  let b: [number, number, number, number] | null = null
  const add = (lon: number, lat: number) => {
    if (!b) b = [lon, lat, lon, lat]
    else b = [Math.min(b[0], lon), Math.min(b[1], lat), Math.max(b[2], lon), Math.max(b[3], lat)]
  }
  for (const it of items) {
    for (const [lon, lat] of it.route) add(lon, lat)
    for (const p of it.positions) if (Number.isFinite(p.longitude) && Number.isFinite(p.latitude)) add(p.longitude, p.latitude)
  }
  return b
}
