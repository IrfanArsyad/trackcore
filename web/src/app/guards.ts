import type { RouteLocationNormalized, RouteLocationRaw, Router } from 'vue-router'
import type { Principal, ServerInfo } from '@/shared/api/types'
import { canAll } from '@/shared/session/permissions'
import { useSession } from '@/shared/session/session'
import { t, te } from '@/shared/i18n'
import { adminChildren } from './routes'

export interface GuardState {
  authenticated: boolean
  principal: Principal | null
  serverInfo: ServerInfo | null
  /** Restricted session that must enrol TOTP first (security.totpEnforce). */
  totpSetupRequired?: boolean
}

/**
 * Pure navigation decision (unit tested): TOTP enrolment for restricted
 * sessions, setup wizard, then login, then capability checks → 403 page.
 */
export function resolveNavigation(to: Pick<RouteLocationNormalized, 'name' | 'fullPath' | 'meta' | 'matched'>, s: GuardState): true | RouteLocationRaw {
  const setupRequired = !!s.serverInfo?.setupRequired
  const restricted = s.authenticated && !!s.totpSetupRequired
  if (to.name === 'totp-enroll') return restricted ? true : s.authenticated ? { name: 'fleet' } : { name: 'login' }
  if (restricted && to.name !== 'public-share') return { name: 'totp-enroll' }
  if (to.meta.public) {
    if (setupRequired && to.meta.layout === 'auth' && to.name !== 'setup') return { name: 'setup' }
    if (!setupRequired && to.name === 'setup' && s.authenticated) return { name: 'fleet' }
    if (to.name === 'register' && s.serverInfo && !s.serverInfo.registration) return { name: 'login' }
    if (to.meta.guestOnly && s.authenticated) return { name: 'fleet' }
    return true
  }
  if (setupRequired) return { name: 'setup' }
  if (!s.authenticated) {
    return to.fullPath && to.fullPath !== '/' ? { name: 'login', query: { redirect: to.fullPath } } : { name: 'login' }
  }
  const caps = to.matched.flatMap((r) => r.meta?.caps ?? [])
  if (!canAll(s.principal, caps)) return { name: 'forbidden', query: { from: to.fullPath } }
  if (to.name === 'admin') {
    // Admin index: first admin page this principal may open.
    const first = adminChildren.find((r) => r.name && r.name !== 'admin' && canAll(s.principal, r.meta?.caps))
    return first ? { name: first.name as string } : { name: 'forbidden', query: { from: to.fullPath } }
  }
  return true
}

export function installGuards(router: Router): void {
  router.beforeEach(async (to) => {
    const session = useSession()
    if (session.status === 'unknown') {
      await session.loadServerInfo()
      try {
        await session.restore()
      } catch {
        // network/server error: treat as anonymous; login page shows the error
      }
    }
    return resolveNavigation(to, {
      authenticated: session.isAuthenticated,
      principal: session.principal,
      serverInfo: session.serverInfo,
      totpSetupRequired: session.totpSetupRequired,
    })
  })

  router.afterEach((to) => {
    const key = to.meta.titleKey
    const title = key && te(key) ? t(key) : ''
    document.title = title ? `${title} · TrackCore` : 'TrackCore'
  })
}
