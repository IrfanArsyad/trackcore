import { describe, expect, it } from 'vitest'
import type { User } from '@/shared/api/types'
import { assignableRoles, formToUser, roleRank, userToForm } from './roles'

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
