import { describe, expect, it } from 'vitest'
import type { User } from '@/shared/api/types'
import { assignableRoles, formToUser, normalizeQuotaDefaults, roleRank, userToForm } from './roles'

describe('assignableRoles', () => {
  it('limits assignment to roles at or below the own rank', () => {
    expect(assignableRoles({ role: 'manager', serverAdmin: false })).toEqual(['manager', 'operator', 'viewer'])
    expect(assignableRoles({ role: 'operator', serverAdmin: false })).toEqual(['operator', 'viewer'])
    expect(assignableRoles({ role: 'viewer', serverAdmin: false })).toEqual(['viewer'])
    expect(assignableRoles({ role: 'admin', serverAdmin: false })).toEqual(['admin', 'manager', 'operator', 'viewer'])
  })
  it('does not let server administration lift the role limit (backend compares tenant roles)', () => {
    expect(assignableRoles({ role: 'viewer', serverAdmin: true })).toEqual(['viewer'])
  })
  it('returns nothing without a principal', () => {
    expect(assignableRoles(null)).toEqual([])
    expect(roleRank('unknown')).toBe(0)
  })
})

describe('user form mapping', () => {
  const user: User = {
    id: 'u1',
    email: 'a@b.c',
    name: 'A',
    role: 'operator',
    readonly: false,
    deviceReadonly: true,
    limitCommands: false,
    disabled: false,
    deviceLimit: 10,
    userLimit: 0,
    attributes: { team: 'north' },
  }
  it('omits an empty password on update', () => {
    const body = formToUser(userToForm(user))
    expect(body).not.toHaveProperty('password')
    expect(body).toMatchObject({ email: 'a@b.c', role: 'operator', deviceReadonly: true, deviceLimit: 10, attributes: { team: 'north' } })
  })
  it('omits quotas for non-admins and serverAdmin unless allowed', () => {
    const body = formToUser(userToForm(user), { quotas: false, serverAdmin: false })
    expect(body).not.toHaveProperty('deviceLimit')
    expect(body).not.toHaveProperty('userLimit')
    expect(body).not.toHaveProperty('serverAdmin')
    expect(formToUser({ ...userToForm(user), serverAdmin: true }, { quotas: true, serverAdmin: true }).serverAdmin).toBe(true)
  })
  it('sends a new password when provided', () => {
    expect(formToUser({ ...userToForm(user), password: 'n3w-secret' }).password).toBe('n3w-secret')
  })
})

describe('userLimit semantics (upstream: -1 unlimited, 0 none)', () => {
  const base: User = { id: 'u', email: 'm@x.y', name: 'M', role: 'manager', readonly: false, deviceReadonly: false, limitCommands: false, disabled: false, deviceLimit: -1, userLimit: -1, attributes: {} }
  it('sends the user limit only for managers and only when quotas may be set', () => {
    expect(formToUser({ ...userToForm(base), userLimit: -1 }, { quotas: true, serverAdmin: false }).userLimit).toBe(-1)
    expect(formToUser({ ...userToForm(base), userLimit: 3 }, { quotas: true, serverAdmin: false }).userLimit).toBe(3)
    expect(formToUser({ ...userToForm(base), role: 'operator' }, { quotas: true, serverAdmin: false })).not.toHaveProperty('userLimit')
    expect(formToUser(userToForm(base), { quotas: false, serverAdmin: false })).not.toHaveProperty('userLimit')
  })
  it('treats a missing user limit as unlimited', () => {
    expect(userToForm({ ...base, userLimit: undefined as unknown as number }).userLimit).toBe(-1)
  })
})

describe('quota defaults of new accounts (GET /users/defaults)', () => {
  const create = { email: 'n@x.y', name: 'N', role: 'manager', deviceLimit: 5, userLimit: 2, attributes: {} }
  const qd = { deviceLimit: 5, userLimit: 2 }
  it('omits quotas still equal to the prefilled server defaults so the server default applies', () => {
    const body = formToUser(create, { quotas: true, serverAdmin: false, quotaDefaults: qd })
    expect(body).not.toHaveProperty('deviceLimit')
    expect(body).not.toHaveProperty('userLimit')
  })
  it('sends changed quotas, including -1 (unlimited) and 0 (none)', () => {
    const body = formToUser({ ...create, deviceLimit: -1, userLimit: 0 }, { quotas: true, serverAdmin: false, quotaDefaults: qd })
    expect(body.deviceLimit).toBe(-1)
    expect(body.userLimit).toBe(0)
    expect(formToUser({ ...create, role: 'operator', userLimit: 9 }, { quotas: true, serverAdmin: false, quotaDefaults: qd })).not.toHaveProperty('userLimit')
  })
  it('normalises the server document and falls back to unlimited', () => {
    expect(normalizeQuotaDefaults({ deviceLimit: 10, userLimit: 0 })).toEqual({ deviceLimit: 10, userLimit: 0 })
    expect(normalizeQuotaDefaults({ deviceLimit: -5, userLimit: 'x' })).toEqual({ deviceLimit: -1, userLimit: -1 })
    expect(normalizeQuotaDefaults(null)).toEqual({ deviceLimit: -1, userLimit: -1 })
  })
})
