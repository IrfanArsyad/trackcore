/**
 * Geofence visit rows from `GET /geofences/visits` (geofences module `Visit`):
 * `{id, deviceId, geofenceId, geofenceName, enterTime, exitTime|null,
 * enterPositionId, exitPositionId|null, duration (s)|null, open}`.
 * Open visits have no exit and no duration; the elapsed time is computed.
 */
export interface Visit {
  key: string
  deviceId: string
  geofenceId?: string
  enter: string | null
  exit: string | null
  duration: number | null
  open: boolean
}

const str = (v: unknown) => (typeof v === 'string' && v ? v : null)

export function normalizeVisit(r: Record<string, unknown>, i = 0, now: number = Date.now()): Visit {
  const enter = str(r.enterTime)
  const exit = str(r.exitTime)
  const open = r.open === true || (!exit && !!enter)
  let duration = typeof r.duration === 'number' ? r.duration : null
  if (duration === null && enter) {
    const end = exit ? Date.parse(exit) : now
    const start = Date.parse(enter)
    if (Number.isFinite(start) && Number.isFinite(end)) duration = Math.max(0, Math.round((end - start) / 1000))
  }
  return {
    key: String(r.id ?? `${String(r.deviceId)}-${enter}-${i}`),
    deviceId: String(r.deviceId ?? ''),
    geofenceId: typeof r.geofenceId === 'string' ? r.geofenceId : undefined,
    enter,
    exit,
    duration,
    open,
  }
}
