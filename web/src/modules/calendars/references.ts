import { api } from '@/shared/api/client'
import type { Device, Geofence, NotificationRule } from '@/shared/api/types'
import { useLookups } from '@/shared/session/lookups'
import type { ReportSchedule } from '@/modules/reports/types'

/**
 * Objects that store a calendar id. Deleting the calendar clears their
 * reference (server event calendar.deleted), so they keep working without a
 * schedule restriction ("always active"), as upstream Traccar does
 * (`ON DELETE SET NULL` for devices, geofences, notifications). Upstream
 * deletes scheduled reports with their calendar (`ON DELETE CASCADE`);
 * TrackCore keeps them and only drops the calendar filter.
 */
export interface CalendarReferences {
  devices: string[]
  geofences: string[]
  notifications: string[]
  schedules: string[]
}

export type ReferenceKind = keyof CalendarReferences
export const REFERENCE_KINDS: ReferenceKind[] = ['devices', 'geofences', 'notifications', 'schedules']

type Labeler = (n: NotificationRule) => string

/**
 * Collects the objects visible to the current user that reference
 * `calendarId`. Lists the user cannot read (missing capability, module
 * disabled) are skipped rather than failing the whole check.
 */
export async function findCalendarReferences(calendarId: string, notificationLabel: Labeler): Promise<CalendarReferences> {
  const lookups = useLookups()
  const [devices, geofences, notifications, schedules] = await Promise.allSettled([
    lookups.ensure<Device>('devices', true),
    lookups.ensure<Geofence>('geofences', true),
    lookups.ensure<NotificationRule>('notifications', true),
    api.listAll<ReportSchedule>('/reports/schedules', {}, 20),
  ])
  const ok = <T>(r: PromiseSettledResult<T[]>): T[] => (r.status === 'fulfilled' ? r.value : [])
  const uses = (x: { calendarId?: string | null }) => x.calendarId === calendarId
  return {
    devices: ok(devices).filter(uses).map((d) => d.name),
    geofences: ok(geofences).filter(uses).map((g) => g.name),
    notifications: ok(notifications).filter(uses).map(notificationLabel),
    schedules: ok(schedules).filter(uses).map((s) => s.name),
  }
}

export function referenceCount(r: CalendarReferences): number {
  return REFERENCE_KINDS.reduce((n, k) => n + r[k].length, 0)
}

/** "a, b, c +2" — at most `max` names per kind. */
export function joinNames(names: string[], more: (n: number) => string, max = 5): string {
  const shown = names.slice(0, max).join(', ')
  return names.length > max ? `${shown} ${more(names.length - max)}` : shown
}
