import type { Trip } from '@/shared/api/types'
import type { Motion } from '@/shared/status/status'

/** Current-trip derivation for the vehicle detail card (TC-28-006). */
export type TripState =
  | { kind: 'ongoing'; start: string | null; startAddress: string | null; distance: number | null; maxSpeed: number | null }
  | { kind: 'parked'; since: string; trip: Trip }
  /** The latest position is historical: no trip is shown as ongoing (`since` = last fix). */
  | { kind: 'stale'; since: string | null; trip: Trip | null }
  | { kind: 'none' }

/** A trip that ended less than this long ago is still considered "current" while moving (segmentation lag). */
export const ONGOING_GAP_MS = 15 * 60 * 1000

/** `GET /trips` marks the still-running trip with `open: true` (trips module). */
export type LiveTrip = Trip & { open?: boolean }

export function currentTrip(trips: LiveTrip[], motion: Motion | null, now: number = Date.now(), stale = false, lastFix?: string | null): TripState {
  const sorted = [...trips].sort((a, b) => Date.parse(a.startTime) - Date.parse(b.startTime))
  const last = sorted[sorted.length - 1]
  // an offline device or an outdated fix: even an `open` trip is not "on the move" any more
  if (stale) return { kind: 'stale', since: lastFix ?? last?.endTime ?? null, trip: last ?? null }
  if (last?.open) {
    return { kind: 'ongoing', start: last.startTime, startAddress: last.startAddress ?? null, distance: last.distance, maxSpeed: last.maxSpeed }
  }
  if (motion === 'moving') {
    if (last && now - Date.parse(last.endTime) <= ONGOING_GAP_MS) {
      return { kind: 'ongoing', start: last.startTime, startAddress: last.startAddress ?? null, distance: last.distance, maxSpeed: last.maxSpeed }
    }
    return { kind: 'ongoing', start: last?.endTime ?? null, startAddress: last?.endAddress ?? null, distance: null, maxSpeed: null }
  }
  if (last) return { kind: 'parked', since: last.endTime, trip: last }
  return { kind: 'none' }
}
