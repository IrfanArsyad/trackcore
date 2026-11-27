import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api, isApiError, setCsrfToken, type ApiError } from '@/shared/api/client'
import type { Account, Preferences, Principal, ServerInfo, SessionResponse } from '@/shared/api/types'
import { can as canCap, type Capability } from './permissions'
import { usePreferences } from './preferences'

export type SessionStatus = 'unknown' | 'authenticated' | 'anonymous'

/**
 * Normalises the `GET/POST /session` payload. The route plan says
 * "principal + csrfToken"; accept both `{principal, csrfToken}` and a flat
 * principal object carrying `csrfToken`.
 */
export function normalizeSession(raw: unknown): SessionResponse | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const csrf = typeof r.csrfToken === 'string' ? r.csrfToken : ''
  const candidate = (r.principal ?? r.user ?? r) as Record<string, unknown>
  if (!candidate || typeof candidate !== 'object' || (!candidate.userId && !candidate.id)) return null
  const p: Principal = {
    userId: String(candidate.userId ?? candidate.id),
    tenantId: String(candidate.tenantId ?? ''),
    email: String(candidate.email ?? ''),
    name: String(candidate.name ?? ''),
    role: (candidate.role as Principal['role']) ?? 'viewer',
    serverAdmin: !!candidate.serverAdmin,
    readonly: !!candidate.readonly,
    deviceReadonly: !!candidate.deviceReadonly,
    limitCommands: !!candidate.limitCommands,
    deviceLimit: typeof candidate.deviceLimit === 'number' ? candidate.deviceLimit : -1,
    userLimit: typeof candidate.userLimit === 'number' ? candidate.userLimit : -1,
    language: candidate.language as string | undefined,
    timezone: candidate.timezone as string | undefined,
    method: candidate.method as Principal['method'],
    tenantName: (candidate.tenantName ?? r.tenantName) as string | undefined,
  }
  return { principal: p, csrfToken: csrf, totpSetupRequired: r.totpSetupRequired === true }
}

/** Fallback when `server/info` is unavailable: the server default (security.passwordMinLength). */
export const DEFAULT_PASSWORD_MIN_LENGTH = 10

/** Minimum password length announced by `GET /server/info`. */
export function passwordMinLength(info: Pick<ServerInfo, 'passwordMinLength'> | null | undefined): number {
  const n = info?.passwordMinLength
  return typeof n === 'number' && n > 0 ? n : DEFAULT_PASSWORD_MIN_LENGTH
}

export type LoginResult = 'ok' | 'totp'

export function isTotpRequired(e: unknown): boolean {
  if (!isApiError(e)) return false
  if (e.code === 'totp_required' || e.code === 'totp') return true
  return Object.prototype.hasOwnProperty.call(e.fieldErrors, 'totp') && e.status !== 422
}

export const useSession = defineStore('session', () => {
  const principal = ref<Principal | null>(null)
  const csrfToken = ref<string | null>(null)
  const serverInfo = ref<ServerInfo | null>(null)
  const serverInfoError = ref<ApiError | null>(null)
  const account = ref<Account | null>(null)
  const status = ref<SessionStatus>('unknown')
  const expired = ref(false)
  /** The session may only enrol TOTP (403 `totp_setup_required` everywhere else). */
  const totpSetupRequired = ref(false)
  const minPasswordLength = computed(() => passwordMinLength(serverInfo.value))

  const isAuthenticated = computed(() => status.value === 'authenticated' && !!principal.value)
  function can(cap: Capability | undefined): boolean {
    return canCap(principal.value, cap)
  }

  function setSession(s: SessionResponse | null): void {
    principal.value = s?.principal ?? null
    csrfToken.value = s?.csrfToken || null
    setCsrfToken(csrfToken.value)
    status.value = s ? 'authenticated' : 'anonymous'
    totpSetupRequired.value = !!s?.totpSetupRequired
    if (s) expired.value = false
  }

  async function loadServerInfo(force = false): Promise<ServerInfo | null> {
    if (serverInfo.value && !force) return serverInfo.value
    try {
      serverInfo.value = await api.get<ServerInfo>('/server/info', undefined, { skipAuthRedirect: true })
      serverInfoError.value = null
    } catch (e) {
      serverInfoError.value = isApiError(e) ? e : null
      serverInfo.value = null
    }
    return serverInfo.value
  }

  async function loadAccount(): Promise<void> {
    const prefs = usePreferences()
    try {
      account.value = await api.get<Account>('/account', undefined, { skipAuthRedirect: true })
      const p: Preferences = { ...(account.value?.preferences ?? {}) }
      if (!p.language && principal.value?.language) p.language = principal.value.language
      if (!p.timezone && principal.value?.timezone) p.timezone = principal.value.timezone
      prefs.replace(p)
    } catch {
      // Preferences are optional for rendering; fall back to local/browser values.
      if (principal.value?.language || principal.value?.timezone) {
        prefs.apply({ language: principal.value.language, timezone: principal.value.timezone })
      }
    }
  }

  /** Probes the current session (cookie). */
  async function restore(): Promise<boolean> {
    try {
      const raw = await api.get<unknown>('/session', undefined, { skipAuthRedirect: true })
      const s = normalizeSession(raw)
      setSession(s)
      if (s && !s.totpSetupRequired) await loadAccount()
      return !!s
    } catch (e) {
      if (isApiError(e) && (e.status === 401 || e.status === 404)) {
        setSession(null)
        return false
      }
      setSession(null)
      throw e
    }
  }

  async function login(email: string, password: string, totp?: string): Promise<LoginResult> {
    try {
      const body: Record<string, string> = { email, password }
      if (totp) body.totp = totp
      const raw = await api.post<unknown>('/session', body, { skipAuthRedirect: true })
      const s = normalizeSession(raw)
      if (!s) throw new Error('invalid session response')
      setSession(s)
      if (!s.csrfToken) await restore()
      else if (!s.totpSetupRequired) await loadAccount()
      return 'ok'
    } catch (e) {
      if (!totp && isTotpRequired(e)) return 'totp'
      throw e
    }
  }

  async function logout(): Promise<void> {
    try {
      await api.delete('/session', { skipAuthRedirect: true })
    } catch {
      /* the session may already be gone */
    }
    account.value = null
    setSession(null)
  }

  function markExpired(): void {
    if (status.value === 'authenticated') expired.value = true
    account.value = null
    setSession(null)
  }

  async function updatePreferences(p: Partial<Preferences>): Promise<void> {
    const prefs = usePreferences()
    prefs.apply(p)
    if (!isAuthenticated.value) return
    const next = { ...(account.value?.preferences ?? {}), ...p }
    const saved = await api.put<Account>('/account', {
      name: account.value?.name ?? principal.value?.name ?? '',
      phone: account.value?.phone ?? '',
      preferences: next,
    })
    account.value = saved ?? { ...(account.value as Account), preferences: next }
  }

  return {
    principal,
    csrfToken,
    serverInfo,
    serverInfoError,
    account,
    status,
    expired,
    totpSetupRequired,
    minPasswordLength,
    isAuthenticated,
    can,
    setSession,
    loadServerInfo,
    loadAccount,
    restore,
    login,
    logout,
    markExpired,
    updatePreferences,
  }
})
