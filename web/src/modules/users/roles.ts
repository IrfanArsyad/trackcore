import type { Attributes, Principal, Role, User } from '@/shared/api/types'
import type { FormModel } from '@/shared/crud/types'

export const ROLES: Role[] = ['admin', 'manager', 'operator', 'viewer']

export function roleRank(r: Role | string | undefined): number {
  switch (r) {
    case 'admin':
      return 4
    case 'manager':
      return 3
    case 'operator':
      return 2
    case 'viewer':
      return 1
    default:
      return 0
  }
}

/**
 * Roles the principal may assign: never above its own tenant role
 * (identity `CreateUser`/`UpdateUser` compare `Role.Rank()`; server
 * administration does not lift this limit).
 */
export function assignableRoles(p: Pick<Principal, 'role' | 'serverAdmin'> | null | undefined): Role[] {
  if (!p) return []
  return ROLES.filter((r) => roleRank(r) <= roleRank(p.role))
}

export interface UserPayloadOptions {
  /** Only tenant admins may set quotas (`deviceLimit`, `userLimit`); others get 403. */
  quotas: boolean
  /** Only server admins may send `serverAdmin`. */
  serverAdmin: boolean
}

export function userToForm(u: User): FormModel {
  return {
    email: u.email,
    name: u.name,
    phone: u.phone ?? '',
    password: '',
    role: u.role,
    readonly: !!u.readonly,
    deviceReadonly: !!u.deviceReadonly,
    limitCommands: !!u.limitCommands,
    disabled: !!u.disabled,
    expirationTime: u.expirationTime ?? null,
    deviceLimit: u.deviceLimit ?? -1,
    userLimit: u.userLimit ?? 0,
    serverAdmin: !!(u as User & { serverAdmin?: boolean }).serverAdmin,
    attributes: { ...(u.attributes ?? {}) },
  }
}

/**
 * Builds the create/update body (`UserInput`, partial on update); an empty
 * password is omitted (unchanged on edit). Quota and server-admin fields are
 * only sent when the caller may change them.
 */
export function formToUser(f: FormModel, opts: UserPayloadOptions = { quotas: true, serverAdmin: false }): Record<string, unknown> {
  const out: Record<string, unknown> = {
    email: String(f.email ?? '').trim(),
    name: String(f.name ?? '').trim(),
    phone: String(f.phone ?? '').trim(),
    role: f.role,
    readonly: !!f.readonly,
    deviceReadonly: !!f.deviceReadonly,
    limitCommands: !!f.limitCommands,
    disabled: !!f.disabled,
    expirationTime: f.expirationTime || null,
    attributes: (f.attributes as Attributes) ?? {},
  }
  if (opts.quotas) {
    out.deviceLimit = typeof f.deviceLimit === 'number' ? f.deviceLimit : -1
    out.userLimit = typeof f.userLimit === 'number' ? f.userLimit : 0
  }
  if (opts.serverAdmin) out.serverAdmin = !!f.serverAdmin
  if (typeof f.password === 'string' && f.password) out.password = f.password
  return out
}
