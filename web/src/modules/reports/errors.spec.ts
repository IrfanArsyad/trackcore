import { describe, expect, it } from 'vitest'
import { ApiError } from '@/shared/api/client'
import { errorMessage } from '@/shared/composables/errors'
import { setLocale } from '@/shared/i18n'
import { goDurationHours, storedErrorText } from './errors'

describe('report error messages', () => {
  it('localises the sync row limit with the limit and the background-job hint', () => {
    setLocale('en')
    const e = new ApiError(413, 'report_too_large', 'report exceeds the row limit', 'rid', { limit: 5000, hint: 'use POST /api/v1/reports/jobs for large reports' })
    expect(errorMessage(e)).toBe('The report has more than 5,000 rows. Narrow the period or the selection, or use “Run in background”.')
    setLocale('id')
    expect(errorMessage(e)).toContain('5.000 baris')
    setLocale('en')
  })

  it('localises the scan limit without the background hint', () => {
    const e = new ApiError(413, 'report_too_large', 'report exceeds the row limit', undefined, { limit: 100000, hint: 'narrow the range or device selection' })
    expect(errorMessage(e)).toBe('The report exceeds the limit of 100,000 rows. Narrow the period or the selection.')
  })

  it('localises the maximum range from the Go duration', () => {
    expect(goDurationHours('744h0m0s')).toBe(744)
    expect(goDurationHours('90m')).toBe(1.5)
    expect(goDurationHours('nope')).toBeNull()
    const e = new ApiError(422, 'validation_failed', 'validation failed', undefined, [{ field: 'to', message: 'range exceeds maximum of 744h0m0s' }])
    expect(errorMessage(e)).toBe('The time range is too long (maximum 31 days).')
  })

  it('localises stored job and schedule errors', () => {
    expect(storedErrorText('report exceeds the row limit (limit 100000 rows)')).toContain('100,000 rows')
    expect(storedErrorText('report exceeds the row limit')).toBe('The report exceeds the row limit. Narrow the period or the selection.')
    expect(storedErrorText('mailer not configured')).toBe('E-mail is not configured on the server.')
    expect(storedErrorText('report attachment exceeds 20 MiB; use background jobs')).toContain('20 MiB')
    expect(storedErrorText('mail delivery failed: 550 no such user')).toBe('The e-mail could not be delivered.')
    expect(storedErrorText('something new')).toBe('something new')
    expect(storedErrorText(null)).toBe('')
  })
})
