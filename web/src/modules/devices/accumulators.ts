import type { DistanceUnit } from '@/shared/api/types'
import { convertDistance, distanceToSI } from '@/shared/format/units'

/**
 * Odometer / engine-hours reset (positions module):
 * `PUT /positions/accumulators/{deviceId} {totalDistance, hours}` with
 * distance in metres and engine hours in MILLISECONDS (upstream
 * DeviceAccumulators convention, also used by the `hours` position
 * attribute). The dialog edits distance in the user's unit and hours in hours.
 */
export const ACCUMULATORS_PATH = (deviceId: string) => `/positions/accumulators/${deviceId}`

const MS_PER_HOUR = 3_600_000

export interface AccumulatorInput {
  distance: number
  hours: number
}

export function toAccumulatorPayload(v: AccumulatorInput, unit: DistanceUnit): { totalDistance: number; hours: number } {
  return {
    totalDistance: Math.round(distanceToSI(v.distance, unit) * 1000) / 1000,
    hours: Math.round(v.hours * MS_PER_HOUR),
  }
}

/** Prefill from the live position: `totalDistance` (m) and `attributes.hours` (ms). */
export function fromPosition(totalDistanceM: number | undefined, hoursMs: unknown, unit: DistanceUnit): AccumulatorInput {
  const d = typeof totalDistanceM === 'number' && Number.isFinite(totalDistanceM) ? convertDistance(totalDistanceM, unit) : 0
  const h = typeof hoursMs === 'number' && Number.isFinite(hoursMs) ? hoursMs / MS_PER_HOUR : 0
  return { distance: Math.round(d * 100) / 100, hours: Math.round(h * 100) / 100 }
}
