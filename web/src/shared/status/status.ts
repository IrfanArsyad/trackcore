import type { ConnectionStatus, Device, Position } from '@/shared/api/types'

/**
 * Connection (online/offline/unknown, from the device) and motion
 * (moving/idle/stationary, from the latest position) are separate concepts
 * (TC-07-008). Both are always rendered with text + icon, never colour alone.
 */
export type Motion = 'moving' | 'idle' | 'stationary'
export type MarkerState = Motion | 'alarm' | 'offline'

/** Below this speed (m/s ≈ 1.8 km/h) a vehicle is not considered moving. */
export const MOVING_SPEED_MS = 0.5

export function connectionOf(d: Pick<Device, 'status'> | null | undefined): ConnectionStatus {
  const s = d?.status
  return s === 'online' || s === 'offline' ? s : 'unknown'
}

export function motionOf(p: Pick<Position, 'speed' | 'attributes'> | null | undefined): Motion | null {
  if (!p) return null
  const a = p.attributes ?? {}
  if (a.motion === true || (p.speed ?? 0) >= MOVING_SPEED_MS) return 'moving'
  if (a.ignition === true) return 'idle'
  return 'stationary'
}

export function alarmOf(p: Pick<Position, 'attributes'> | null | undefined): string | null {
  const v = p?.attributes?.alarm
  if (!v) return null
  return typeof v === 'string' ? v : 'general'
}

export function markerStateOf(d: Pick<Device, 'status'> | null | undefined, p: Pick<Position, 'speed' | 'attributes'> | null | undefined): MarkerState {
  if (alarmOf(p)) return 'alarm'
  if (connectionOf(d) === 'offline') return 'offline'
  return motionOf(p) ?? 'stationary'
}

export const MOTION_ORDER: Record<Motion, number> = { moving: 0, idle: 1, stationary: 2 }
