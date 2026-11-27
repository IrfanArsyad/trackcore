/**
 * Minimal iCalendar (RFC 5545) helpers for calendar editing: a recurring
 * weekly schedule builder and a structural validator. The server remains
 * the authority for evaluation (`POST /calendars/{id}/check`).
 */

export const WEEKDAYS = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'] as const
export type Weekday = (typeof WEEKDAYS)[number]

export interface ScheduleOptions {
  name: string
  days: Weekday[]
  /** "HH:MM" local time. */
  start: string
  end: string
  timeZone: string
  /** "YYYY-MM-DD" first day of the schedule. */
  startDate: string
  uid?: string
  now?: Date
}

export function escapeText(v: string): string {
  return v.replace(/\\/g, '\\\\').replace(/;/g, '\\;').replace(/,/g, '\\,').replace(/\r?\n/g, '\\n')
}

/** Folds content lines longer than 75 octets (approximated by characters). */
export function foldLine(line: string): string {
  if (line.length <= 75) return line
  const parts = [line.slice(0, 75)]
  for (let i = 75; i < line.length; i += 74) parts.push(' ' + line.slice(i, i + 74))
  return parts.join('\r\n')
}

function pad(n: number): string {
  return String(n).padStart(2, '0')
}

function utcStamp(d: Date): string {
  return `${d.getUTCFullYear()}${pad(d.getUTCMonth() + 1)}${pad(d.getUTCDate())}T${pad(d.getUTCHours())}${pad(d.getUTCMinutes())}${pad(d.getUTCSeconds())}Z`
}

function localStamp(date: string, time: string): string {
  return `${date.replace(/-/g, '')}T${time.replace(':', '')}00`
}

function addDays(date: string, n: number): string {
  const d = new Date(`${date}T00:00:00Z`)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

export function isTime(v: string): boolean {
  return /^([01]\d|2[0-3]):[0-5]\d$/.test(v)
}

export function buildWeeklySchedule(o: ScheduleOptions): string {
  if (!o.days.length) throw new Error('at least one weekday is required')
  if (!isTime(o.start) || !isTime(o.end)) throw new Error('invalid time')
  if (!/^\d{4}-\d{2}-\d{2}$/.test(o.startDate)) throw new Error('invalid start date')
  const overnight = o.end <= o.start
  const endDate = overnight ? addDays(o.startDate, 1) : o.startDate
  const days = WEEKDAYS.filter((d) => o.days.includes(d))
  const uid = o.uid ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}@trackcore`
  const lines = [
    'BEGIN:VCALENDAR',
    'VERSION:2.0',
    'PRODID:-//TrackCore//Calendar//EN',
    'CALSCALE:GREGORIAN',
    'BEGIN:VEVENT',
    `UID:${uid}`,
    `DTSTAMP:${utcStamp(o.now ?? new Date())}`,
    `DTSTART;TZID=${o.timeZone}:${localStamp(o.startDate, o.start)}`,
    `DTEND;TZID=${o.timeZone}:${localStamp(endDate, o.end)}`,
    `RRULE:FREQ=WEEKLY;BYDAY=${days.join(',')}`,
    `SUMMARY:${escapeText(o.name || 'Schedule')}`,
    'END:VEVENT',
    'END:VCALENDAR',
  ]
  return lines.map(foldLine).join('\r\n') + '\r\n'
}

/** Unfolds continuation lines and splits into content lines. */
export function unfold(text: string): string[] {
  return text
    .replace(/\r\n/g, '\n')
    .replace(/\n[ \t]/g, '')
    .split('\n')
    .map((l) => l.trimEnd())
    .filter((l) => l.length > 0)
}

export type ICalError = 'empty' | 'tooLarge' | 'noCalendar' | 'unbalanced' | 'noEvent' | 'noStart'

/**
 * Maximum iCalendar data size in UTF-8 bytes. Mirrors the server's
 * authoritative `calendars.MaxDataBytes` (internal/modules/calendars/ical.go);
 * a Go guard test (`TestWebCalendarLimitMatchesServer`) keeps them equal.
 */
export const MAX_ICS_BYTES = 256 * 1024

/** UTF-8 byte length (what the server measures). */
export function byteLength(text: string): number {
  return new TextEncoder().encode(text).length
}

/** Structural validation; returns null when the text looks like a usable calendar. */
export function validateICalendar(text: string | null | undefined): ICalError | null {
  if (!text || !text.trim()) return 'empty'
  if (byteLength(text) > MAX_ICS_BYTES) return 'tooLarge'
  const lines = unfold(text).map((l) => l.toUpperCase())
  if (lines[0] !== 'BEGIN:VCALENDAR' || lines[lines.length - 1] !== 'END:VCALENDAR') return 'noCalendar'
  const stack: string[] = []
  let events = 0
  let inEvent = false
  let eventHasStart = false
  for (const l of lines) {
    if (l.startsWith('BEGIN:')) {
      const c = l.slice(6)
      stack.push(c)
      if (c === 'VEVENT') {
        inEvent = true
        eventHasStart = false
      }
    } else if (l.startsWith('END:')) {
      const c = l.slice(4)
      if (stack.pop() !== c) return 'unbalanced'
      if (c === 'VEVENT') {
        if (!eventHasStart) return 'noStart'
        inEvent = false
        events++
      }
    } else if (inEvent && /^DTSTART[;:]/.test(l)) {
      eventHasStart = true
    }
  }
  if (stack.length) return 'unbalanced'
  if (!events) return 'noEvent'
  return null
}

export function countEvents(text: string): number {
  return unfold(text).filter((l) => l.toUpperCase() === 'BEGIN:VEVENT').length
}
