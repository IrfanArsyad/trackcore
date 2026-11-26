import type { ConnectionStatus, Device, Position } from '@/shared/api/types'
import { alarmOf, connectionOf, motionOf, type MarkerState, type Motion } from '@/shared/status/status'

/**
 * Live read model of `GET /tracking/snapshot` and WS deltas
 * (internal/modules/tracking/service.go `TrackedDevice`): DeviceInfo plus
 * server-computed `connection` and `motion` and the latest fix.
 */
export interface TrackedDevice extends Device {
  connection?: string
  /** moving | idle | stopped | unknown (server classification). */
  motion?: string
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

/**
 * Motion for a device: the server classification wins (it uses the
 * configured `events.motionSpeedThreshold` and is refreshed with every
 * position delta); without it, derive from the latest position.
 */
export function trackedMotion(d: Device | undefined, p: Pick<Position, 'speed' | 'attributes'> | undefined): Motion | null {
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

export function trackedMarker(d: Device | undefined, p: Pick<Position, 'speed' | 'attributes'> | undefined): MarkerState {
  if (alarmOf(p)) return 'alarm'
  if (trackedConnection(d) === 'offline') return 'offline'
  return trackedMotion(d, p) ?? 'stationary'
}

export function trackedAddress(d: Device | undefined, p: Position | undefined): string {
  return p?.address || (d as TrackedDevice | undefined)?.address || ''
}
