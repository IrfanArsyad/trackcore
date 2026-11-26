/**
 * Date/time helpers. The API stores and returns UTC ISO-8601; display is in
 * the user's preferred IANA timezone and locale (SRS: UTC storage, localized
 * display).
 */

export function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

export function isValidTimeZone(tz: string | undefined | null): tz is string {
  if (!tz) return false
  try {
    new Intl.DateTimeFormat('en', { timeZone: tz })
    return true
  } catch {
    return false
  }
}

export function supportedTimeZones(): string[] {
  const intl = Intl as unknown as { supportedValuesOf?: (k: string) => string[] }
  try {
    const list = intl.supportedValuesOf?.('timeZone')
    if (list?.length) return list.includes('UTC') ? list : ['UTC', ...list]
  } catch {
    /* fall through */
  }
  return ['UTC', 'Asia/Jakarta', 'Asia/Makassar', 'Asia/Jayapura', 'Europe/London', 'America/New_York']
}

function toDate(v: string | number | Date | null | undefined): Date | null {
  if (v === null || v === undefined || v === '') return null
  const d = v instanceof Date ? v : new Date(v)
  return Number.isNaN(d.getTime()) ? null : d
}

export function formatDateTime(
  v: string | number | Date | null | undefined,
  locale: string,
  timeZone: string,
  opts: Intl.DateTimeFormatOptions = { dateStyle: 'medium', timeStyle: 'medium' },
): string {
  const d = toDate(v)
  if (!d) return '–'
  return new Intl.DateTimeFormat(locale, { ...opts, timeZone: isValidTimeZone(timeZone) ? timeZone : 'UTC' }).format(d)
}

export function formatDate(v: string | number | Date | null | undefined, locale: string, timeZone: string): string {
  return formatDateTime(v, locale, timeZone, { dateStyle: 'medium' })
}

export function formatTime(v: string | number | Date | null | undefined, locale: string, timeZone: string): string {
  return formatDateTime(v, locale, timeZone, { hour: '2-digit', minute: '2-digit' })
}

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 365 * 24 * 3600],
  ['month', 30 * 24 * 3600],
  ['week', 7 * 24 * 3600],
  ['day', 24 * 3600],
  ['hour', 3600],
  ['minute', 60],
  ['second', 1],
]

/** "10 seconds ago" / "10 detik yang lalu". */
export function formatRelative(v: string | number | Date | null | undefined, locale: string, now: number = Date.now()): string {
  const d = toDate(v)
  if (!d) return '–'
  const diff = Math.round((d.getTime() - now) / 1000)
  const abs = Math.abs(diff)
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'auto', style: 'short' })
  if (abs < 5) return rtf.format(0, 'second')
  for (const [unit, secs] of UNITS) {
    if (abs >= secs || unit === 'second') return rtf.format(Math.trunc(diff / secs), unit)
  }
  return rtf.format(diff, 'second')
}

/** Seconds → "2 h 05 min" style, localized unit names via Intl when available. */
export function formatDuration(seconds: number | null | undefined, locale: string): string {
  if (seconds === null || seconds === undefined || Number.isNaN(seconds)) return '–'
  const s = Math.max(0, Math.round(seconds))
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  const unit = (value: number, u: 'day' | 'hour' | 'minute' | 'second') =>
    new Intl.NumberFormat(locale, { style: 'unit', unit: u, unitDisplay: 'short' }).format(value)
  const parts: string[] = []
  if (d) parts.push(unit(d, 'day'))
  if (h) parts.push(unit(h, 'hour'))
  if (m && !d) parts.push(unit(m, 'minute'))
  if (!d && !h && (sec || !m)) parts.push(unit(sec, 'second'))
  return parts.join(' ')
}

/** Offset (ms) of `timeZone` from UTC at instant `date`. */
export function timeZoneOffsetMs(date: Date, timeZone: string): number {
  const dtf = new Intl.DateTimeFormat('en-US', {
    timeZone,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
  const p: Record<string, number> = {}
  for (const part of dtf.formatToParts(date)) if (part.type !== 'literal') p[part.type] = Number(part.value)
  const asUtc = Date.UTC(p.year, p.month - 1, p.day, p.hour === 24 ? 0 : p.hour, p.minute, p.second)
  return asUtc - Math.floor(date.getTime() / 1000) * 1000
}

/**
 * Converts the value of an `<input type="datetime-local">` interpreted in
 * `timeZone` to a UTC ISO string.
 */
export function localInputToIso(value: string, timeZone: string): string {
  if (!value) return ''
  const [datePart, timePart = '00:00'] = value.split('T')
  const [y, mo, d] = datePart.split('-').map(Number)
  const [h, mi, s = 0] = timePart.split(':').map(Number)
  const guess = Date.UTC(y, mo - 1, d, h, mi, s)
  let ts = guess - timeZoneOffsetMs(new Date(guess), timeZone)
  // second pass handles DST transitions between guess and result
  ts = guess - timeZoneOffsetMs(new Date(ts), timeZone)
  return new Date(ts).toISOString()
}

/** Formats a UTC instant for an `<input type="datetime-local">` in `timeZone`. */
export function isoToLocalInput(iso: string | Date | null | undefined, timeZone: string): string {
  const d = toDate(iso ?? null)
  if (!d) return ''
  const shifted = new Date(d.getTime() + timeZoneOffsetMs(d, timeZone))
  return shifted.toISOString().slice(0, 16)
}

export type RangePreset = 'today' | 'yesterday' | 'last24h' | 'thisWeek' | 'last7d' | 'thisMonth' | 'custom'

/** Start of the day containing `at` in `timeZone`, as UTC Date. */
export function startOfDay(at: Date, timeZone: string): Date {
  const local = isoToLocalInput(at, timeZone).slice(0, 10)
  return new Date(localInputToIso(`${local}T00:00`, timeZone))
}

export function presetRange(preset: RangePreset, timeZone: string, now: Date = new Date()): { from: string; to: string } {
  const day = 86400000
  const sod = startOfDay(now, timeZone)
  switch (preset) {
    case 'today':
      return { from: sod.toISOString(), to: now.toISOString() }
    case 'yesterday':
      return { from: startOfDay(new Date(sod.getTime() - day / 2), timeZone).toISOString(), to: sod.toISOString() }
    case 'last24h':
      return { from: new Date(now.getTime() - day).toISOString(), to: now.toISOString() }
    case 'thisWeek': {
      const local = new Date(isoToLocalInput(now, timeZone) + ':00Z')
      const dow = (local.getUTCDay() + 6) % 7 // Monday = 0
      return { from: startOfDay(new Date(sod.getTime() - dow * day + day / 2), timeZone).toISOString(), to: now.toISOString() }
    }
    case 'last7d':
      return { from: new Date(now.getTime() - 7 * day).toISOString(), to: now.toISOString() }
    case 'thisMonth': {
      const local = isoToLocalInput(now, timeZone).slice(0, 7)
      return { from: localInputToIso(`${local}-01T00:00`, timeZone), to: now.toISOString() }
    }
    default:
      return { from: new Date(now.getTime() - day).toISOString(), to: now.toISOString() }
  }
}
