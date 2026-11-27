import type { ConnectionStatus, Device, Position } from '@/shared/api/types'
import { alarmOf, connectionOf, isStale, motionOf, STALE_AFTER_MS, type MarkerState, type Motion } from '@/shared/status/status'

/**
 * Live read model of `GET /tracking/snapshot` and WS deltas
 * (internal/modules/tracking/service.go `TrackedDevice`): DeviceInfo plus
 * server-computed `connection` and `motion` and the latest fix.
 */
export interface TrackedDevice extends Device {
  connection?: string
  /** moving | idle | stopped | unknown (server classification; unknown while stale). */
  motion?: string
  /** Server: the latest position is historical (offline, or older than `tracking.offlineTimeout`). */
  stale?: boolean
  favorite?: boolean
  positionId?: number
  fixTime?: string
  latitude?: number
  longitude?: number
  speed?: number
  course?: number
  valid?: boolean
  address?: string | null
  sensors?: Record<string, unknown>
}

/** Server-aligned "now" and the staleness limit (from the live snapshot). */
export interface LiveClock {
  now: number
  staleAfterMs: number
}

/**
 * Whether the device's latest position is historical: the server says so,
 * the device is offline, or the fix has aged past `staleAfterMs` since
 * (staleness also advances between deltas, so it is re-evaluated against the
 * clock rather than trusted from the last frame only).
 */
export function trackedStale(d: Device | undefined, p: Pick<Position, 'fixTime'> | undefined, clock?: LiveClock): boolean {
  const td = d as TrackedDevice | undefined
  const fix = p?.fixTime ?? td?.fixTime
  if (!fix) return false
  if (td?.stale === true && (!p?.fixTime || p.fixTime === td.fixTime)) return true
  return isStale(trackedConnection(d), fix, clock?.now ?? Date.now(), clock?.staleAfterMs ?? STALE_AFTER_MS)
}

/**
 * Motion for a device: the server classification wins (it uses the
 * configured `events.motionSpeedThreshold` and is refreshed with every
 * position delta); without it, derive from the latest position. A stale
 * position has no current motion (null).
 */
export function trackedMotion(d: Device | undefined, p: Pick<Position, 'speed' | 'attributes'> | undefined, stale = false): Motion | null {
  if (stale) return null
  const m = (d as TrackedDevice | undefined)?.motion
  switch (m) {
    case 'moving':
    case 'idle':
      return m
    case 'stopped':
      return 'stationary'
    case 'unknown':
      return p ? motionOf(p) : null
    default:
      return motionOf(p)
  }
}

export function trackedConnection(d: Device | undefined): ConnectionStatus {
  const c = (d as TrackedDevice | undefined)?.connection
  if (c === 'online' || c === 'offline' || c === 'unknown') return c
  return connectionOf(d)
}

export function trackedMarker(d: Device | undefined, p: Pick<Position, 'speed' | 'attributes'> | undefined, stale = false): MarkerState {
  if (alarmOf(p)) return 'alarm'
  if (trackedConnection(d) === 'offline') return 'offline'
  if (stale) return 'stationary'
  return trackedMotion(d, p) ?? 'stationary'
}

export function trackedAddress(d: Device | undefined, p: Position | undefined): string {
  return p?.address || (d as TrackedDevice | undefined)?.address || ''
}
