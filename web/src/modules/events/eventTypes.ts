import type { Event } from '@/shared/api/types'
import type { BadgeTone } from '@/shared/ui/tones'

/** Event types (internal/core/contracts EventTypes, incl. TrackCore extensions). */
export const EVENT_TYPES = [
  'commandResult',
  'deviceOnline',
  'deviceUnknown',
  'deviceOffline',
  'deviceInactive',
  'queuedCommandSent',
  'deviceMoving',
  'deviceStopped',
  'deviceOverspeed',
  'deviceFuelDrop',
  'deviceFuelIncrease',
  'geofenceEnter',
  'geofenceExit',
  'geofenceDwell',
  'geofenceCrossed',
  'proximityEnter',
  'proximityExit',
  'unaccompaniedMotion',
  'alarm',
  'ignitionOn',
  'ignitionOff',
  'maintenance',
  'textMessage',
  'driverChanged',
  'media',
  'custom',
] as const

export type EventSeverity = 'alarm' | 'warning' | 'info'

export function eventSeverity(type: string): EventSeverity {
  if (type === 'alarm') return 'alarm'
  if (['deviceOverspeed', 'deviceFuelDrop', 'deviceOffline', 'deviceInactive', 'maintenance', 'geofenceExit', 'unaccompaniedMotion'].includes(type)) return 'warning'
  return 'info'
}

const POSITIVE = new Set(['deviceMoving', 'deviceOnline', 'ignitionOn', 'deviceFuelIncrease'])
const PLACE_OR_COMMAND = /^(geofence|proximity)|^(commandResult|queuedCommandSent)$/

/**
 * Badge tone for an event type: severity first (alarm red, warning amber),
 * then a quiet category hue so the Activity list can be scanned by kind —
 * teal for "started/online", blue for places and commands, neutral otherwise.
 */
export function eventTone(type: string): BadgeTone {
  const sev = eventSeverity(type)
  if (sev === 'alarm') return 'danger'
  if (sev === 'warning') return 'warning'
  if (POSITIVE.has(type)) return 'success'
  if (PLACE_OR_COMMAND.test(type)) return 'info'
  return 'neutral'
}

export interface DescribeDeps {
  t: (k: string, n?: Record<string, unknown>) => string
  te: (k: string) => boolean
  speed: (ms: number) => string
  geofenceName: (id: string) => string
  maintenanceName: (id: string) => string
}

/** Label from the shared `eventTypes.*` catalog, then this module's extension types. */
export function eventTypeLabel(type: string, d: Pick<DescribeDeps, 't' | 'te'>): string {
  if (d.te(`eventTypes.${type}`)) return d.t(`eventTypes.${type}`)
  if (d.te(`events.types.${type}`)) return d.t(`events.types.${type}`)
  return type
}

/** One-line human description of an event's details. */
export function describeEvent(e: Pick<Event, 'type' | 'geofenceId' | 'maintenanceId' | 'attributes'>, d: DescribeDeps): string {
  const a = e.attributes ?? {}
  const parts: string[] = []
  if (e.type === 'alarm' && a.alarm) {
    const k = String(a.alarm)
    parts.push(d.te(`alarms.${k}`) ? d.t(`alarms.${k}`) : k)
  }
  if (e.geofenceId) parts.push(d.geofenceName(e.geofenceId) || d.t('events.unknownGeofence'))
  if (e.maintenanceId) parts.push(d.maintenanceName(e.maintenanceId) || d.t('events.unknownMaintenance'))
  if (typeof a.speed === 'number') parts.push(`${d.t('common.speed')}: ${d.speed(a.speed)}`)
  if (typeof a.speedLimit === 'number') parts.push(`${d.t('events.limit')}: ${d.speed(a.speedLimit)}`)
  if (typeof a.result === 'string' && a.result) parts.push(a.result)
  if (typeof a.message === 'string' && a.message) parts.push(a.message)
  if (typeof a.driverUniqueId === 'string' && a.driverUniqueId) parts.push(`${d.t('events.driver')}: ${a.driverUniqueId}`)
  if (typeof a.distance === 'number' && (e.type === 'proximityEnter' || e.type === 'proximityExit')) parts.push(`${d.t('common.distance')}: ${Math.round(a.distance)} m`)
  if (a.reason === 'noData') parts.push(d.t('events.noData'))
  return parts.join(' · ')
}

/** Whether a live event matches the current list filters. */
export function matchesFilter(e: Pick<Event, 'deviceId' | 'type' | 'eventTime'>, f: { deviceId?: string | null; type?: string | null; from?: string; to?: string }, now = Date.now()): boolean {
  if (f.deviceId && e.deviceId !== f.deviceId) return false
  if (f.type && e.type !== f.type) return false
  const t = Date.parse(e.eventTime)
  if (f.from && !Number.isNaN(t) && t < Date.parse(f.from)) return false
  // live events arrive "now"; accept when the range ends in the recent past or future
  if (f.to && !Number.isNaN(t) && t > Date.parse(f.to) && Date.parse(f.to) < now - 5 * 60_000) return false
  return true
}

/** History window around an event (±15 min). */
export function historyWindow(eventTime: string, minutes = 15): { from: string; to: string } {
  const t = Date.parse(eventTime)
  return { from: new Date(t - minutes * 60_000).toISOString(), to: new Date(t + minutes * 60_000).toISOString() }
}
