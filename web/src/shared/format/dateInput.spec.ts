import { describe, expect, it } from 'vitest'
import { datePattern, formatDateInput, parseDateInput, placeholderFor } from './dateInput'

const tokensId = { day: 'hh', month: 'bb', year: 'tttt', hour: 'jj', minute: 'mm' }
const tokensEn = { day: 'dd', month: 'mm', year: 'yyyy', hour: 'hh', minute: 'mm' }

describe('date input pattern', () => {
  it('derives field order and separators from the locale (not the browser)', () => {
    expect(datePattern('id-ID')).toEqual({ order: ['day', 'month', 'year'], dateSep: '/', timeSep: '.' })
    expect(datePattern('en-GB')).toEqual({ order: ['day', 'month', 'year'], dateSep: '/', timeSep: ':' })
    expect(datePattern('en-US').order).toEqual(['month', 'day', 'year'])
  })
  it('builds localized placeholders', () => {
    expect(placeholderFor('datetime-local', 'id-ID', tokensId)).toBe('hh/bb/tttt jj.mm')
    expect(placeholderFor('date', 'en-GB', tokensEn)).toBe('dd/mm/yyyy')
    expect(placeholderFor('time', 'en-GB', tokensEn)).toBe('hh:mm')
  })
})

describe('formatDateInput', () => {
  it('renders wire values in the app locale with a 24-hour clock', () => {
    expect(formatDateInput('2026-11-26T08:05', 'datetime-local', 'id-ID')).toBe('26/11/2026 08.05')
    expect(formatDateInput('2026-11-26T20:05', 'datetime-local', 'en-GB')).toBe('26/11/2026 20:05')
    expect(formatDateInput('2026-03-04', 'date', 'en-GB')).toBe('04/03/2026')
    expect(formatDateInput('07:30', 'time', 'id-ID')).toBe('07.30')
    expect(formatDateInput('', 'date', 'en-GB')).toBe('')
    expect(formatDateInput(null, 'date', 'en-GB')).toBe('')
  })
})

describe('parseDateInput', () => {
  it('parses localized text back to the native wire format', () => {
    expect(parseDateInput('26/11/2026 08.05', 'datetime-local', 'id-ID')).toBe('2026-11-26T08:05')
    expect(parseDateInput('4/3/2026', 'date', 'en-GB')).toBe('2026-03-04')
    expect(parseDateInput('7.30', 'time', 'id-ID')).toBe('07:30')
    expect(parseDateInput('26/11/2026', 'datetime-local', 'en-GB')).toBe('2026-11-26T00:00')
  })
  it('accepts typed ISO values', () => {
    expect(parseDateInput('2026-11-26T08:00', 'datetime-local', 'id-ID')).toBe('2026-11-26T08:00')
    expect(parseDateInput('2026-11-26 08:00', 'datetime-local', 'en-GB')).toBe('2026-11-26T08:00')
    expect(parseDateInput('2026-11-26', 'date', 'id-ID')).toBe('2026-11-26')
  })
  it('round-trips every kind in both locales', () => {
    for (const loc of ['id-ID', 'en-GB']) {
      for (const [v, k] of [
        ['2024-02-29T23:59', 'datetime-local'],
        ['1999-12-31', 'date'],
        ['00:00', 'time'],
      ] as const) {
        expect(parseDateInput(formatDateInput(v, k, loc), k, loc)).toBe(v)
      }
    }
  })
  it('rejects invalid text and treats empty as cleared', () => {
    expect(parseDateInput('', 'date', 'en-GB')).toBe('')
    expect(parseDateInput('   ', 'datetime-local', 'en-GB')).toBe('')
    expect(parseDateInput('31/02/2026', 'date', 'en-GB')).toBeNull()
    expect(parseDateInput('2023-02-29', 'date', 'en-GB')).toBeNull()
    expect(parseDateInput('26/11/26', 'date', 'en-GB')).toBeNull()
    expect(parseDateInput('26/11/2026 24.00', 'datetime-local', 'id-ID')).toBeNull()
    expect(parseDateInput('25:00', 'time', 'en-GB')).toBeNull()
    expect(parseDateInput('tomorrow', 'date', 'en-GB')).toBeNull()
    expect(parseDateInput('2026-11-26T08:00', 'date', 'en-GB')).toBeNull()
  })
})
