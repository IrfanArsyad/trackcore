/** Up to 20 RFID / iButton aliases per driver (drivers module). */
export const MAX_IDENTIFIERS = 20

/** Parses a comma / whitespace separated alias list (deduplicated, case-insensitive). */
export function parseIdentifiers(v: unknown): string[] {
  const raw = Array.isArray(v) ? v.map(String) : String(v ?? '').split(/[,;\s]+/)
  const seen = new Set<string>()
  const out: string[] = []
  for (const s of raw.map((x) => x.trim()).filter(Boolean)) {
    if (seen.has(s.toLowerCase())) continue
    seen.add(s.toLowerCase())
    out.push(s)
  }
  return out
}

/** Driver ↔ device association from `/drivers/{id}/history` (`{id, deviceId, driverId, driverUniqueId, from, to}`). */
export interface Assignment {
  id: string
  deviceId: string
  deviceName?: string
  from: string
  to: string | null
  duration: number
}

export function normalizeAssignments(raw: Record<string, unknown>[], rangeEnd?: string): Assignment[] {
  return raw
    .map((r, i) => {
      const from = String(r.from ?? r.startTime ?? r.assignedAt ?? r.time ?? '')
      const toRaw = r.to ?? r.endTime ?? r.unassignedAt ?? null
      const to = toRaw ? String(toRaw) : null
      const end = Date.parse(to ?? rangeEnd ?? new Date().toISOString())
      const start = Date.parse(from)
      const duration = typeof r.duration === 'number' ? r.duration : Number.isNaN(start) || Number.isNaN(end) ? 0 : Math.max(0, Math.round((end - start) / 1000))
      return {
        id: String(r.id ?? `${r.deviceId ?? ''}-${from}-${i}`),
        deviceId: String(r.deviceId ?? ''),
        deviceName: typeof r.deviceName === 'string' ? r.deviceName : undefined,
        from,
        to,
        duration,
      }
    })
    .filter((a) => a.from)
    .sort((a, b) => Date.parse(b.from) - Date.parse(a.from))
}
