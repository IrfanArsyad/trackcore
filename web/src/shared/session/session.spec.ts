import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { ApiError, api, getCsrfToken } from '@/shared/api/client'
import { DEFAULT_PASSWORD_MIN_LENGTH, isTotpRequired, normalizeSession, passwordMinLength, useSession } from './session'
import { resolveTheme, usePreferences } from './preferences'
import { useLookups } from './lookups'

describe('normalizeSession', () => {
  it('accepts {principal, csrfToken} and flat principal payloads', () => {
    expect(normalizeSession({ principal: { userId: 'u', role: 'admin', serverAdmin: true }, csrfToken: 'c' })).toMatchObject({
      csrfToken: 'c',
      principal: { userId: 'u', role: 'admin', serverAdmin: true, readonly: false, deviceLimit: -1 },
    })
    expect(normalizeSession({ id: 'u2', email: 'e', role: 'viewer', csrfToken: 'x' })?.principal.userId).toBe('u2')
    expect(normalizeSession({ csrfToken: 'x' })).toBeNull()
    expect(normalizeSession(null)).toBeNull()
  })

  it('detects TOTP challenges', () => {
    expect(isTotpRequired(new ApiError(401, 'totp_required', 'x'))).toBe(true)
    expect(isTotpRequired(new ApiError(401, 'unauthenticated', 'x'))).toBe(false)
    expect(isTotpRequired(new ApiError(400, 'bad_request', 'x', 'r', [{ field: 'totp', message: 'required' }]))).toBe(true)
    expect(isTotpRequired(new Error('x'))).toBe(false)
  })
})

describe('session store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('logs in, stores the CSRF token and loads account preferences', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ principal: { userId: 'u', role: 'operator' }, csrfToken: 'csrf-1' })
    vi.spyOn(api, 'get').mockResolvedValue({ email: 'e', name: 'n', preferences: { speedUnit: 'mph', language: 'id' } })
    const s = useSession()
    expect(await s.login('e@x', 'pw')).toBe('ok')
    expect(post).toHaveBeenCalledWith('/session', { email: 'e@x', password: 'pw' }, { skipAuthRedirect: true })
    expect(s.isAuthenticated).toBe(true)
    expect(getCsrfToken()).toBe('csrf-1')
    expect(s.can('commands')).toBe(true)
    expect(s.can('admin')).toBe(false)
    expect(usePreferences().speedUnit).toBe('mph')
  })

  it('returns "totp" when a second factor is required', async () => {
    vi.spyOn(api, 'post').mockRejectedValue(new ApiError(401, 'totp_required', 'code required'))
    expect(await useSession().login('e', 'p')).toBe('totp')
  })

  it('treats 401 on restore as anonymous and clears the token', async () => {
    vi.spyOn(api, 'get').mockRejectedValue(new ApiError(401, 'unauthenticated', 'x'))
    const s = useSession()
    expect(await s.restore()).toBe(false)
    expect(s.status).toBe('anonymous')
    expect(getCsrfToken()).toBeNull()
  })

  it('marks an expired session', () => {
    const s = useSession()
    s.setSession({ principal: normalizeSession({ userId: 'u' })!.principal, csrfToken: 'c' })
    s.markExpired()
    expect(s.expired).toBe(true)
    expect(s.isAuthenticated).toBe(false)
  })

  it('persists preferences through PUT /account when signed in', async () => {
    const put = vi.spyOn(api, 'put').mockResolvedValue({ email: 'e', name: 'n', preferences: { theme: 'dark' } })
    const s = useSession()
    s.setSession({ principal: normalizeSession({ userId: 'u', name: 'N' })!.principal, csrfToken: 'c' })
    await s.updatePreferences({ theme: 'dark' })
    expect(put).toHaveBeenCalledWith('/account', { name: 'N', phone: '', preferences: { theme: 'dark' } })
    expect(usePreferences().theme).toBe('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
  })
})

describe('preferences', () => {
  it('resolves the theme from preference or system', () => {
    expect(resolveTheme('dark', false)).toBe('dark')
    expect(resolveTheme('system', true)).toBe('dark')
    expect(resolveTheme(undefined, false)).toBe('light')
  })
  it('falls back to defaults and a valid timezone', () => {
    setActivePinia(createPinia())
    localStorage.clear()
    const p = usePreferences()
    p.apply({ timezone: 'Not/AZone' })
    expect(p.timeZone).not.toBe('Not/AZone')
    expect(p.speedUnit).toBe('kmh')
    expect(p.distanceUnit).toBe('km')
  })
})

describe('lookups', () => {
  beforeEach(() => setActivePinia(createPinia()))
  it('caches lists, resolves names and invalidates', async () => {
    const listAll = vi.spyOn(api, 'listAll').mockResolvedValue([{ id: 'g1', name: 'Fleet' }])
    const l = useLookups()
    await l.ensure('groups')
    await l.ensure('groups')
    expect(listAll).toHaveBeenCalledTimes(1)
    expect(l.name('groups', 'g1')).toBe('Fleet')
    l.invalidate('groups')
    await l.ensure('groups')
    expect(listAll).toHaveBeenCalledTimes(2)
  })
})

describe('password policy and TOTP enrolment sessions', () => {
  it('uses the server password minimum with the server default as fallback', () => {
    expect(passwordMinLength({ passwordMinLength: 12 })).toBe(12)
    expect(passwordMinLength(null)).toBe(DEFAULT_PASSWORD_MIN_LENGTH)
    expect(passwordMinLength({ passwordMinLength: 0 })).toBe(10)
  })
  it('detects restricted sessions', () => {
    expect(normalizeSession({ user: { id: 'u' }, csrfToken: 'c', totpSetupRequired: true })?.totpSetupRequired).toBe(true)
    expect(normalizeSession({ user: { id: 'u' }, csrfToken: 'c' })?.totpSetupRequired).toBe(false)
  })
})
