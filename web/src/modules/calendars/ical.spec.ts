import { describe, expect, it } from 'vitest'
import { buildWeeklySchedule, byteLength, countEvents, escapeText, foldLine, MAX_ICS_BYTES, unfold, validateICalendar } from './ical'

describe('buildWeeklySchedule', () => {
  const base = { name: 'Working hours', days: ['FR', 'MO'] as const, start: '08:00', end: '17:30', timeZone: 'Asia/Jakarta', startDate: '2026-01-05', uid: 'u1@trackcore', now: new Date('2026-01-01T00:00:00Z') }

  it('builds a weekly VEVENT with RRULE in weekday order and TZID', () => {
    const ics = buildWeeklySchedule({ ...base, days: [...base.days] })
    expect(ics).toContain('DTSTART;TZID=Asia/Jakarta:20260105T080000')
    expect(ics).toContain('DTEND;TZID=Asia/Jakarta:20260105T173000')
    expect(ics).toContain('RRULE:FREQ=WEEKLY;BYDAY=MO,FR')
    expect(ics).toContain('DTSTAMP:20260101T000000Z')
    expect(ics.split('\r\n')[0]).toBe('BEGIN:VCALENDAR')
    expect(validateICalendar(ics)).toBeNull()
  })

  it('rolls the end into the next day for overnight shifts', () => {
    const ics = buildWeeklySchedule({ ...base, days: ['SA'], start: '22:00', end: '06:00' })
    expect(ics).toContain('DTEND;TZID=Asia/Jakarta:20260106T060000')
  })

  it('rejects invalid input', () => {
    expect(() => buildWeeklySchedule({ ...base, days: [] })).toThrow()
    expect(() => buildWeeklySchedule({ ...base, days: ['MO'], start: '25:00' })).toThrow()
    expect(() => buildWeeklySchedule({ ...base, days: ['MO'], startDate: '05/01/2026' })).toThrow()
  })

  it('escapes summary text', () => {
    expect(escapeText('a,b;c\\d\ne')).toBe('a\\,b\\;c\\\\d\\ne')
  })
})

describe('validateICalendar', () => {
  const ok = 'BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nDTSTART:20260101T000000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n'
  it('accepts a valid calendar', () => expect(validateICalendar(ok)).toBeNull())
  it('detects empty text', () => expect(validateICalendar('  ')).toBe('empty'))
  it('requires a VCALENDAR wrapper', () => expect(validateICalendar('BEGIN:VEVENT\nEND:VEVENT')).toBe('noCalendar'))
  it('requires at least one event', () => expect(validateICalendar('BEGIN:VCALENDAR\nEND:VCALENDAR')).toBe('noEvent'))
  it('detects unbalanced components', () => expect(validateICalendar('BEGIN:VCALENDAR\nBEGIN:VEVENT\nDTSTART:1\nEND:VTODO\nEND:VCALENDAR')).toBe('unbalanced'))
  it('requires DTSTART in each event', () => expect(validateICalendar('BEGIN:VCALENDAR\nBEGIN:VEVENT\nEND:VEVENT\nEND:VCALENDAR')).toBe('noStart'))
  it('unfolds continuation lines', () => {
    const folded = foldLine('SUMMARY:' + 'x'.repeat(100))
    expect(folded).toContain('\r\n ')
    expect(unfold(folded)).toEqual(['SUMMARY:' + 'x'.repeat(100)])
    expect(countEvents(ok)).toBe(1)
  })
})

describe('size limit', () => {
  it('matches the server limit (256 KiB, UTF-8 bytes)', () => {
    expect(MAX_ICS_BYTES).toBe(262144)
    expect(byteLength('é')).toBe(2)
    const event = 'BEGIN:VEVENT\r\nDTSTART:20260101T080000Z\r\nDTEND:20260101T090000Z\r\nEND:VEVENT\r\n'
    const wrap = (body: string) => `BEGIN:VCALENDAR\r\n${body}END:VCALENDAR`
    expect(validateICalendar(wrap(event))).toBeNull()
    const pad = `X-PAD:${'é'.repeat(Math.ceil(MAX_ICS_BYTES / 2))}\r\n`
    expect(validateICalendar(wrap(event + pad))).toBe('tooLarge')
  })
})
