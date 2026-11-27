import { afterEach, describe, expect, it } from 'vitest'
import type { ImportRow } from '@/shared/api/types'
import { setLocale } from '@/shared/i18n'
import { importRowMessage } from './importReport'

const row = (r: Partial<ImportRow>): ImportRow => ({ row: 2, uniqueId: 'x', status: 'error', ...r })

describe('import row messages', () => {
  afterEach(() => setLocale('en'))

  it('localises field errors per CSV column and keeps the column name', () => {
    const r = row({
      code: 'validation_failed',
      message: 'groupId: several groups have this name, use the group id',
      fields: [{ field: 'groupId', message: 'several groups have this name, use the group id' }],
    })
    setLocale('en')
    expect(importRowMessage(r)).toBe('groupId: several groups have this name, use the group id')
    setLocale('id')
    expect(importRowMessage(r)).toBe('groupId: beberapa grup memiliki nama ini, gunakan ID grup')
    const multi = row({ code: 'validation_failed', fields: [{ field: 'name', message: 'required' }, { field: 'disabled', message: 'must be true or false' }] })
    expect(importRowMessage(multi)).not.toMatch(/required|must be/)
    expect(importRowMessage(multi)).toContain('disabled: harus true atau false')
  })

  it('localises coded errors (duplicate identifier, malformed row, device quota)', () => {
    setLocale('id')
    expect(importRowMessage(row({ code: 'conflict', message: 'a device with this identifier is already registered' }))).toBe('Perangkat dengan pengenal ini sudah terdaftar.')
    expect(importRowMessage(row({ code: 'bad_request', message: 'malformed CSV row' }))).toContain('Baris CSV rusak')
    expect(importRowMessage(row({ code: 'quota_exceeded', message: 'quota exceeded', details: { deviceLimit: 5 } }))).toContain('5')
    expect(importRowMessage(row({ code: 'quota_exceeded', message: 'quota exceeded', details: { deviceLimit: 5 } }))).not.toContain('quota exceeded')
  })

  it('falls back to the server text for rows from older servers and passes non-error rows through', () => {
    setLocale('id')
    expect(importRowMessage(row({ message: 'something odd' }))).toBe('something odd')
    expect(importRowMessage(row({ status: 'created', message: undefined }))).toBe('')
  })
})
