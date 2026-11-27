import { describe, expect, it } from 'vitest'
import type { RouteLocationNormalized } from 'vue-router'
import type { Principal } from '@/shared/api/types'
import { resolveNavigation } from './guards'
import { ADMIN_NAV, NAV, QUICK_CREATE, SETTINGS_NAV, visibleNav } from './nav'
import { can } from '@/shared/session/permissions'
import { routes } from './routes'

function principal(over: Partial<Principal> = {}): Principal {
  return {
    userId: 'u',
    tenantId: 't',
    email: 'a@b.c',
    name: 'A',
    role: 'admin',
    serverAdmin: false,
    readonly: false,
    deviceReadonly: false,
    limitCommands: false,
    deviceLimit: -1,
    userLimit: -1,
    ...over,
  }
}

type To = Pick<RouteLocationNormalized, 'name' | 'fullPath' | 'meta' | 'matched'>
function to(name: string, fullPath: string, meta: To['meta'] = {}, parentCaps: string[] = []): To {
  return {
    name,
    fullPath,
    meta,
    matched: [{ meta: { caps: parentCaps } }, { meta }] as unknown as To['matched'],
  }
}

const info = { version: '1', setupRequired: false, registration: false, oidcEnabled: false, oidcForce: false }

describe('resolveNavigation', () => {
  it('sends anonymous users to login with a redirect', () => {
    expect(resolveNavigation(to('devices', '/devices'), { authenticated: false, principal: null, serverInfo: info })).toEqual({
      name: 'login',
      query: { redirect: '/devices' },
    })
  })

  it('forces the setup wizard while setup is required', () => {
    const s = { authenticated: false, principal: null, serverInfo: { ...info, setupRequired: true } }
    expect(resolveNavigation(to('fleet', '/fleet'), s)).toEqual({ name: 'setup' })
    expect(resolveNavigation(to('login', '/login', { public: true, layout: 'auth', guestOnly: true }), s)).toEqual({ name: 'setup' })
    expect(resolveNavigation(to('setup', '/setup', { public: true, layout: 'auth' }), s)).toBe(true)
  })

  it('keeps signed-in users away from guest pages and closed registration', () => {
    const s = { authenticated: true, principal: principal(), serverInfo: info }
    expect(resolveNavigation(to('login', '/login', { public: true, guestOnly: true, layout: 'auth' }), s)).toEqual({ name: 'fleet' })
    const anon = { authenticated: false, principal: null, serverInfo: info }
    expect(resolveNavigation(to('register', '/register', { public: true, guestOnly: true, layout: 'auth' }), anon)).toEqual({ name: 'login' })
  })

  it('allows public pages without a session', () => {
    expect(resolveNavigation(to('public-share', '/share/x', { public: true, layout: 'public' }), { authenticated: false, principal: null, serverInfo: null })).toBe(true)
  })

  it('denies routes whose capabilities are missing (403 page)', () => {
    const viewer = { authenticated: true, principal: principal({ role: 'viewer' }), serverInfo: info }
    expect(resolveNavigation(to('settings-users', '/settings/users', { caps: ['manager'] }), viewer)).toEqual({ name: 'forbidden', query: { from: '/settings/users' } })
    expect(resolveNavigation(to('admin-server', '/admin/server', { caps: ['serverAdmin'] }, ['audit']), viewer)).toEqual({
      name: 'forbidden',
      query: { from: '/admin/server' },
    })
    expect(resolveNavigation(to('devices', '/devices'), viewer)).toBe(true)
  })

  it('resolves the admin index to the first permitted page', () => {
    const tenantAdmin = { authenticated: true, principal: principal({ role: 'admin', serverAdmin: false }), serverInfo: info }
    expect(resolveNavigation(to('admin', '/admin', {}, ['audit']), tenantAdmin)).toEqual({ name: 'admin-audit' })
    const sa = { authenticated: true, principal: principal({ serverAdmin: true }), serverInfo: info }
    expect(resolveNavigation(to('admin', '/admin', {}, ['audit']), sa)).toEqual({ name: 'admin-server' })
  })
})

describe('permission-aware navigation', () => {
  const names = (p: Principal | null) => visibleNav(p).flatMap((g) => g.items.map((i) => i.name))

  it('hides Admin from non-admin users and shows it to tenant and server admins', () => {
    expect(names(principal({ role: 'operator' }))).not.toContain('admin')
    expect(names(principal({ role: 'admin' }))).toContain('admin')
    expect(names(principal({ role: 'viewer', serverAdmin: true }))).toContain('admin')
  })

  it('filters quick-create targets and section links by capability', () => {
    const viewer = principal({ role: 'viewer' })
    expect(QUICK_CREATE.filter((q) => q.caps.every((c) => can(viewer, c)))).toEqual([])
    const devRo = principal({ role: 'operator', deviceReadonly: true })
    const allowed = QUICK_CREATE.filter((q) => q.caps.every((c) => can(devRo, c))).map((q) => q.to)
    expect(allowed).not.toContain('/devices?create=1')
    expect(allowed).toContain('/geofences?create=1')
    expect(SETTINGS_NAV.filter((l) => (l.caps ?? []).every((c) => can(viewer, c))).map((l) => l.name)).not.toContain('settings-users')
  })

  it('every nav entry points at a defined route', () => {
    const named = new Set<string>()
    const walk = (rs: typeof routes) => {
      for (const r of rs) {
        if (r.name) named.add(String(r.name))
        if (r.children) walk(r.children)
      }
    }
    walk(routes)
    for (const g of NAV) for (const i of g.items) expect(named.has(i.name), i.name).toBe(true)
    for (const l of [...SETTINGS_NAV, ...ADMIN_NAV]) expect(named.has(l.name), l.name).toBe(true)
  })
})

describe('capabilities', () => {
  it('mirrors backend principal rules', () => {
    expect(can(principal({ readonly: true }), 'write')).toBe(false)
    expect(can(principal({ role: 'viewer' }), 'write')).toBe(false)
    expect(can(principal({ deviceReadonly: true }), 'writeDevices')).toBe(false)
    expect(can(principal({ deviceReadonly: true }), 'write')).toBe(true)
    expect(can(principal({ limitCommands: true }), 'commands')).toBe(false)
    expect(can(principal({ role: 'operator' }), 'commands')).toBe(true)
    expect(can(principal({ role: 'manager' }), 'manager')).toBe(true)
    expect(can(principal({ role: 'manager' }), 'admin')).toBe(false)
    expect(can(principal({ role: 'operator', serverAdmin: true }), 'serverAdmin')).toBe(true)
    expect(can(null, 'authenticated')).toBe(false)
    expect(can(null, undefined)).toBe(true)
  })
})

describe('resolveNavigation with a TOTP-enrolment session (security.totpEnforce)', () => {
  const restricted = { authenticated: true, principal: principal({ role: 'operator' }), serverInfo: info, totpSetupRequired: true }
  const enroll = to('totp-enroll', '/setup-2fa', { public: true, layout: 'auth' })
  it('keeps restricted sessions on the enrolment page', () => {
    expect(resolveNavigation(to('fleet', '/fleet'), restricted)).toEqual({ name: 'totp-enroll' })
    expect(resolveNavigation(to('login', '/login', { public: true, guestOnly: true, layout: 'auth' }), restricted)).toEqual({ name: 'totp-enroll' })
    expect(resolveNavigation(enroll, restricted)).toBe(true)
    // public share links stay reachable
    expect(resolveNavigation(to('public-share', '/share/x', { public: true, layout: 'public' }), restricted)).toBe(true)
  })
  it('sends everybody else away from the enrolment page', () => {
    expect(resolveNavigation(enroll, { ...restricted, totpSetupRequired: false })).toEqual({ name: 'fleet' })
    expect(resolveNavigation(enroll, { authenticated: false, principal: null, serverInfo: info })).toEqual({ name: 'login' })
  })
  it('registers the enrolment route', () => {
    expect(routes.find((r) => r.name === 'totp-enroll')?.path).toBe('/setup-2fa')
  })
})
