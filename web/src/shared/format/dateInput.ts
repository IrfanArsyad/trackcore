/**
 * Locale-aware text representation for date/time form fields.
 *
 * Native `<input type="date|time|datetime-local">` render in the browser's
 * locale (e.g. US mm/dd/yyyy with AM/PM) regardless of the app language.
 * `DateTimeInput.vue` therefore shows a text field in the app locale's field
 * order and separators (24-hour clock) while its model keeps the native wire
 * formats, so callers and `time.ts` helpers are unchanged:
 *
 *   date            YYYY-MM-DD
 *   time            HH:mm
 *   datetime-local  YYYY-MM-DDTHH:mm
 *
 * Typed ISO values (`2026-11-26T08:00`, `2026-11-26 08:00`) are accepted too.
 */
export type DateInputKind = 'date' | 'time' | 'datetime-local'

export type DatePart = 'day' | 'month' | 'year'

export interface DatePattern {
  order: DatePart[]
  dateSep: string
  timeSep: string
}

const cache = new Map<string, DatePattern>()

/** Field order and separators of `locale` (from Intl.DateTimeFormat#formatToParts). */
export function datePattern(locale: string): DatePattern {
  const hit = cache.get(locale)
  if (hit) return hit
  const order: DatePart[] = []
  let dateSep = '/'
  let timeSep = ':'
  try {
    const parts = new Intl.DateTimeFormat(locale, {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      hourCycle: 'h23',
      timeZone: 'UTC',
    }).formatToParts(new Date(Date.UTC(2006, 10, 22, 13, 45)))
    let prev: string | null = null
    for (const p of parts) {
      if (p.type === 'day' || p.type === 'month' || p.type === 'year') order.push(p.type)
      if (p.type === 'literal' && prev && ['day', 'month'].includes(prev) && order.length < 3 && p.value.trim()) dateSep = p.value.trim()
      if (p.type === 'literal' && prev === 'hour' && p.value.trim()) timeSep = p.value.trim()
      prev = p.type
    }
  } catch {
    /* unsupported locale: fall back below */
  }
  const pattern: DatePattern = order.length === 3 ? { order, dateSep, timeSep } : { order: ['day', 'month', 'year'], dateSep: '/', timeSep: ':' }
  cache.set(locale, pattern)
  return pattern
}

/** Localized field placeholders, e.g. `{ day: 'hh', month: 'bb', year: 'tttt', hour: 'jj', minute: 'mm' }`. */
export interface PlaceholderTokens {
  day: string
  month: string
  year: string
  hour: string
  minute: string
}

export function placeholderFor(kind: DateInputKind, locale: string, tokens: PlaceholderTokens): string {
  const p = datePattern(locale)
  const date = p.order.map((k) => tokens[k]).join(p.dateSep)
  const time = `${tokens.hour}${p.timeSep}${tokens.minute}`
  return kind === 'date' ? date : kind === 'time' ? time : `${date} ${time}`
}

const pad = (n: number, w = 2) => String(n).padStart(w, '0')

interface Fields {
  year?: number
  month?: number
  day?: number
  hour?: number
  minute?: number
}

const WIRE = {
  date: /^(\d{4})-(\d{2})-(\d{2})$/,
  time: /^(\d{2}):(\d{2})(?::\d{2}(?:\.\d+)?)?$/,
  'datetime-local': /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::\d{2}(?:\.\d+)?)?$/,
} as const

function wireFields(value: string, kind: DateInputKind): Fields | null {
  const m = WIRE[kind].exec(value)
  if (!m) return null
  if (kind === 'time') return { hour: Number(m[1]), minute: Number(m[2]) }
  const f: Fields = { year: Number(m[1]), month: Number(m[2]), day: Number(m[3]) }
  if (kind === 'datetime-local') Object.assign(f, { hour: Number(m[4]), minute: Number(m[5]) })
  return f
}

function validDate(y: number, mo: number, d: number): boolean {
  if (y < 1000 || y > 9999 || mo < 1 || mo > 12 || d < 1) return false
  const dt = new Date(Date.UTC(y, mo - 1, d))
  return dt.getUTCFullYear() === y && dt.getUTCMonth() === mo - 1 && dt.getUTCDate() === d
}

const validTime = (h: number, mi: number) => h >= 0 && h <= 23 && mi >= 0 && mi <= 59

function toWire(f: Fields, kind: DateInputKind): string | null {
  if (kind !== 'time') {
    if (f.year === undefined || f.month === undefined || f.day === undefined || !validDate(f.year, f.month, f.day)) return null
  }
  if (kind !== 'date') {
    if (f.hour === undefined || f.minute === undefined || !validTime(f.hour, f.minute)) return null
  }
  const date = `${pad(f.year ?? 0, 4)}-${pad(f.month ?? 0)}-${pad(f.day ?? 0)}`
  const time = `${pad(f.hour ?? 0)}:${pad(f.minute ?? 0)}`
  return kind === 'date' ? date : kind === 'time' ? time : `${date}T${time}`
}

/** Wire value → display text in the app locale ('' for empty; unparsable values are shown unchanged). */
export function formatDateInput(value: string | null | undefined, kind: DateInputKind, locale: string): string {
  if (!value) return ''
  const f = wireFields(value, kind)
  if (!f) return value
  const p = datePattern(locale)
  const date = () => p.order.map((k) => (k === 'year' ? pad(f.year ?? 0, 4) : pad((k === 'day' ? f.day : f.month) ?? 0))).join(p.dateSep)
  const time = () => `${pad(f.hour ?? 0)}${p.timeSep}${pad(f.minute ?? 0)}`
  return kind === 'date' ? date() : kind === 'time' ? time() : `${date()} ${time()}`
}

const ISO_TYPED = /^(\d{4})-(\d{1,2})-(\d{1,2})(?:[T\s]+(\d{1,2})[:.](\d{2})(?::\d{2}(?:\.\d+)?)?)?$/

/**
 * Display text → wire value. Returns '' for empty input and `null` when the
 * text is not a valid value. Accepts the locale's field order with any
 * non-digit separators, and ISO `YYYY-MM-DD[ T]HH:mm`. A date without a time
 * in a datetime field means 00:00.
 */
export function parseDateInput(text: string, kind: DateInputKind, locale: string): string | null {
  const s = text.trim()
  if (!s) return ''
  const iso = ISO_TYPED.exec(s)
  if (iso && kind !== 'time') {
    if (kind === 'date' && iso[4] !== undefined) return null
    const f: Fields = { year: Number(iso[1]), month: Number(iso[2]), day: Number(iso[3]) }
    if (kind === 'datetime-local') Object.assign(f, { hour: Number(iso[4] ?? 0), minute: Number(iso[5] ?? 0) })
    return toWire(f, kind)
  }
  if (!/^[\d\s/.:,\-–]+$/.test(s)) return null
  const nums = s.match(/\d+/g) ?? []
  if (kind === 'time') {
    if (nums.length !== 2 || nums[0].length > 2 || nums[1].length !== 2) return null
    return toWire({ hour: Number(nums[0]), minute: Number(nums[1]) }, kind)
  }
  if (nums.length !== 3 && !(kind === 'datetime-local' && nums.length === 5)) return null
  const p = datePattern(locale)
  const f: Fields = {}
  for (let i = 0; i < 3; i++) {
    const part = p.order[i]
    const n = nums[i]
    if (part === 'year' ? n.length !== 4 : n.length > 2) return null
    f[part] = Number(n)
  }
  if (kind === 'datetime-local') {
    if (nums.length === 5 && (nums[3].length > 2 || nums[4].length !== 2)) return null
    f.hour = nums.length === 5 ? Number(nums[3]) : 0
    f.minute = nums.length === 5 ? Number(nums[4]) : 0
  }
  return toWire(f, kind)
}
