import type { DistanceUnit } from '@/shared/api/types'
import { convertDistance, distanceToSI } from '@/shared/format/units'

/**
 * Maintenance thresholds are stored in SI (API conventions):
 *  - totalDistance: metres           (UI: user distance unit)
 *  - hours:         milliseconds (position attribute `hours`, upstream) (UI: hours)
 *  - date:          start = Unix epoch seconds, period = seconds (UI: date / days)
 *  - other position attribute keys: raw numbers
 */
export type MaintenanceKind = 'totalDistance' | 'hours' | 'date' | 'custom'
export const STANDARD_TYPES = ['totalDistance', 'hours', 'date'] as const

export function kindOf(type: string | null | undefined): MaintenanceKind {
  return type === 'totalDistance' || type === 'hours' || type === 'date' ? type : 'custom'
}

const HOUR_MS = 3_600_000
const DAY = 86400

function round(v: number, d = 6): number {
  const p = 10 ** d
  return Math.round(v * p) / p
}

/** Engine hours (h) → API milliseconds. */
export function hoursToApi(h: number): number {
  return Math.round(h * HOUR_MS)
}

/** UI value → API value. */
export function toApi(kind: MaintenanceKind, field: 'start' | 'period', value: unknown, unit: DistanceUnit): number {
  if (kind === 'date' && field === 'start') {
    const ts = Date.parse(String(value ?? ''))
    return Number.isNaN(ts) ? 0 : Math.round(ts / 1000)
  }
  const n = typeof value === 'number' ? value : Number(value)
  if (!Number.isFinite(n)) return 0
  switch (kind) {
    case 'totalDistance':
      return round(distanceToSI(n, unit), 3)
    case 'hours':
      return Math.round(n * HOUR_MS)
    case 'date':
      return Math.round(n * DAY)
    default:
      return n
  }
}

/** API value → UI value (number, or ISO string for a date start). */
export function fromApi(kind: MaintenanceKind, field: 'start' | 'period', value: number | null | undefined, unit: DistanceUnit): number | string | null {
  if (value === null || value === undefined || !Number.isFinite(value)) return null
  if (kind === 'date' && field === 'start') return value ? new Date(value * 1000).toISOString() : null
  switch (kind) {
    case 'totalDistance':
      return round(convertDistance(value, unit), 3)
    case 'hours':
      return round(value / HOUR_MS, 2)
    case 'date':
      return round(value / DAY, 2)
    default:
      return value
  }
}

/** Unit label shown next to start/period inputs. */
export function unitKey(kind: MaintenanceKind, field: 'start' | 'period'): string {
  if (kind === 'totalDistance') return 'distance'
  if (kind === 'hours') return 'hours'
  if (kind === 'date') return field === 'start' ? 'date' : 'days'
  return 'raw'
}
