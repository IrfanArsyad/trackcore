import { afterEach, describe, expect, it } from 'vitest'
import { ApiError } from '@/shared/api/client'
import { i18n } from '@/shared/i18n'
import { errorDetail, errorMessage, localizeFieldMessage, registerErrorRules } from './errors'

function setLocale(l: 'en' | 'id') {
  i18n.global.locale.value = l
}

describe('API error localisation', () => {
  afterEach(() => setLocale('en'))

  it('maps specific codes to localised texts in every locale', () => {
    setLocale('id')
    expect(errorMessage(new ApiError(403, 'totp_setup_required', 'two-factor authentication must be enabled before continuing'))).toBe(
      'Siapkan autentikasi dua faktor untuk melanjutkan.',
    )
    expect(errorMessage(new ApiError(403, 'csrf_failed', 'missing or invalid CSRF token'))).toContain('Token sesi kedaluwarsa')
    expect(errorMessage(new ApiError(401, 'invalid_credentials', 'invalid email or password'))).toBe('Email atau kata sandi salah.')
    setLocale('en')
    expect(errorMessage(new ApiError(429, 'rate_limited', 'too many requests'))).toBe('Too many requests. Wait a moment and try again.')
  })

  it('uses quota details for a precise message', () => {
    setLocale('id')
    expect(errorMessage(new ApiError(403, 'quota_exceeded', 'quota exceeded', 'r', { userLimit: 0 }))).toBe('Batas jumlah pengguna Anda (0) telah tercapai.')
    expect(errorMessage(new ApiError(403, 'quota_exceeded', 'quota exceeded', 'r', { deviceLimit: 5 }))).toContain('(5)')
    expect(errorMessage(new ApiError(403, 'quota_exceeded', 'quota exceeded'))).toBe('Kuota akun Anda telah tercapai.')
  })

  it('maps known server messages of generic codes (identity, admin)', () => {
    setLocale('id')
    expect(errorMessage(new ApiError(409, 'conflict', 'setup has already been completed'))).toBe('Penyiapan sudah selesai. Silakan masuk.')
    expect(errorMessage(new ApiError(403, 'forbidden', 'only administrators may set quotas'))).toContain('Hanya administrator')
    expect(errorMessage(new ApiError(409, 'conflict', 'module reports is required and cannot be disabled'))).toBe('Modul reports wajib dan tidak dapat dinonaktifkan.')
    expect(errorDetail(new ApiError(409, 'conflict', 'setup has already been completed'))).toBeUndefined()
    setLocale('en')
    expect(errorMessage(new ApiError(409, 'conflict', 'a user with this email already exists'))).toBe('A user with this email address already exists.')
  })

  it('falls back to the generic localised text and keeps the server message as detail', () => {
    const e = new ApiError(409, 'conflict', 'an item with this reference is being processed')
    setLocale('id')
    expect(errorMessage(e)).toBe('Bertentangan dengan item yang sudah ada.')
    expect(errorDetail(e)).toBe('an item with this reference is being processed')
    setLocale('en')
    expect(errorMessage(e)).toBe('an item with this reference is being processed')
    expect(errorDetail(e)).toBeUndefined()
    // sentinel message → localised generic text without detail
    setLocale('id')
    expect(errorMessage(new ApiError(403, 'forbidden', 'permission denied'))).toBe('Anda tidak memiliki izin untuk melakukan ini.')
    expect(errorDetail(new ApiError(403, 'forbidden', 'permission denied'))).toBeUndefined()
    expect(errorMessage(new ApiError(404, 'not_found', 'user not found'))).toBe('Item yang diminta tidak ditemukan.')
  })

  it('uses the server message for unknown codes and plain errors', () => {
    setLocale('id')
    expect(errorMessage(new ApiError(418, 'teapot', 'short and stout'))).toBe('short and stout')
    expect(errorMessage(new ApiError(418, 'teapot', ''))).toBe('Kesalahan tak terduga.')
    expect(errorMessage(new Error('boom'))).toBe('boom')
    expect(errorMessage(null)).toBe('Kesalahan tak terduga.')
  })

  it('localises validation field messages outside English', () => {
    const e = new ApiError(422, 'validation_failed', 'validation failed', 'r', [
      { field: 'password', message: 'must be at least 10 characters' },
      { field: 'email', message: 'must be a valid email address' },
      { field: 'code', message: 'invalid one-time code' },
      { field: 'x', message: 'some brand new rule' },
    ])
    setLocale('id')
    expect(e.fieldErrors).toEqual({
      password: 'Minimal 10 karakter.',
      email: 'Masukkan alamat email yang valid.',
      code: 'Kodenya tidak benar.',
      x: 'some brand new rule',
    })
    expect(e.rawFieldErrors.password).toBe('must be at least 10 characters')
    setLocale('en')
    expect(e.fieldErrors.code).toBe('invalid one-time code')
    expect(localizeFieldMessage('required')).toBe('required')
  })

  it('accepts rules registered by modules', () => {
    setLocale('id')
    const remove = registerErrorRules({ messages: [{ code: 'conflict', match: /^widget (\w+) busy$/, key: 'errors.conflict' }] })
    expect(errorDetail(new ApiError(409, 'conflict', 'widget w1 busy'))).toBeUndefined()
    remove()
    expect(errorDetail(new ApiError(409, 'conflict', 'widget w1 busy'))).toBe('widget w1 busy')
  })
})
