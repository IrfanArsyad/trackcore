import type { Principal } from '@/shared/api/types'

/**
 * Permission-aware navigation (TC-28-004). Mirrors the backend rules in
 * internal/core/auth/principal.go; the server remains the authority — these
 * checks only hide/disable UI and guard routes.
 */
export type Capability =
  | 'authenticated'
  | 'write' // any data modification
  | 'writeDevices' // device / group definitions
  | 'commands' // send device commands
  | 'manager' // manager or admin (user management)
  | 'admin' // tenant admin
  | 'serverAdmin' // server administrator
  | 'audit' // tenant admin or server admin

export function canWrite(p: Principal | null | undefined): boolean {
  return !!p && !p.readonly && p.role !== 'viewer'
}

export function can(p: Principal | null | undefined, cap: Capability | undefined): boolean {
  if (!cap) return true
  if (!p) return false
  switch (cap) {
    case 'authenticated':
      return true
    case 'write':
      return canWrite(p)
    case 'writeDevices':
      return canWrite(p) && !p.deviceReadonly
    case 'commands':
      return !p.limitCommands && p.role !== 'viewer' && !p.readonly
    case 'manager':
      return p.role === 'admin' || p.role === 'manager' || p.serverAdmin
    case 'admin':
      return p.role === 'admin' || p.serverAdmin
    case 'serverAdmin':
      return p.serverAdmin
    case 'audit':
      return p.role === 'admin' || p.serverAdmin
  }
}

export function canAll(p: Principal | null | undefined, caps: Capability[] | undefined): boolean {
  return (caps ?? []).every((c) => can(p, c))
}
