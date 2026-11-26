import { isApiError } from '@/shared/api/client'
import { t, te } from '@/shared/i18n'

/** Localised, user-facing message for any thrown value. */
export function errorMessage(e: unknown): string {
  if (isApiError(e)) {
    const key = `errors.${e.code}`
    // Prefer the server message for specific domain errors (safe-state etc.).
    if (te(key) && (e.code === 'validation_failed' || !e.message || e.message === 'Request failed')) return t(key)
    if (te(key) && ['network', 'csrf_failed', 'rate_limited', 'internal', 'unavailable', 'timeout'].includes(e.code)) return t(key)
    return e.message || (te(key) ? t(key) : t('errors.unknown'))
  }
  if (e instanceof Error && e.message) return e.message
  return t('errors.unknown')
}

export function errorRequestId(e: unknown): string | undefined {
  return isApiError(e) ? e.requestId : undefined
}
