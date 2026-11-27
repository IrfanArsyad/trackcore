import type { ApiError } from '@/shared/api/client'
import type { ErrorRules } from '@/shared/api/errorRules'
import { i18n, intlLocale, t, te } from '@/shared/i18n'

/**
 * Report error messages (internal/modules/reports) → `reports.errors.*`.
 *
 * - `413 report_too_large` carries `details.limit` (rows) and `details.hint`
 *   (sync reports: use background jobs; scans: narrow the selection).
 * - `validation_failed` with a `to` field "range exceeds maximum of 744h0m0s"
 *   (reports.maxRange; also trips/history ranges).
 * - Failed background jobs / schedules store the server message as text:
 *   "report exceeds the row limit (limit N rows)".
 */
const details = (e: ApiError): Record<string, unknown> =>
  e.details && typeof e.details === 'object' && !Array.isArray(e.details) ? (e.details as Record<string, unknown>) : {}

function num(v: unknown): string {
  const n = Number(v)
  return Number.isFinite(n) ? new Intl.NumberFormat(intlLocale(String(i18n.global.locale.value))).format(n) : String(v ?? '')
}

/** Go duration ("744h0m0s", "2160h0m0s") → whole hours, or null. */
export function goDurationHours(s: string): number | null {
  const m = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+(?:\.\d+)?)s)?$/.exec(s.trim())
  if (!m || (!m[1] && !m[2] && !m[3])) return null
  return Number(m[1] ?? 0) + Number(m[2] ?? 0) / 60 + Number(m[3] ?? 0) / 3600
}

const RANGE_RE = /^range exceeds maximum of (\S+)$/i

function rangeField(e: ApiError): string | null {
  if (!Array.isArray(e.details)) return null
  for (const d of e.details as { field?: string; message?: string }[]) {
    const m = RANGE_RE.exec(String(d?.message ?? ''))
    if (m) return m[1]
  }
  return null
}

function rangeParams(max: string): Record<string, unknown> {
  const h = goDurationHours(max)
  if (h !== null && h >= 24 && h % 24 === 0) return { max: t('reports.errors.days', { n: num(h / 24) }) }
  if (h !== null) return { max: t('reports.errors.hours', { n: num(Math.round(h * 10) / 10) }) }
  return { max }
}

const sync = (e: ApiError) => String(details(e).hint ?? '').includes('/reports/jobs')

export default {
  codes: [
    { code: 'report_too_large', when: (e) => details(e).limit !== undefined && sync(e), key: 'reports.errors.tooLargeSync', params: (e) => ({ limit: num(details(e).limit) }) },
    { code: 'report_too_large', when: (e) => details(e).limit !== undefined, key: 'reports.errors.tooLarge', params: (e) => ({ limit: num(details(e).limit) }) },
    { code: 'validation_failed', when: (e) => rangeField(e) !== null, key: 'reports.errors.rangeTooLong', params: (e) => rangeParams(rangeField(e) ?? '') },
  ],
  fields: [{ match: RANGE_RE, key: 'reports.errors.rangeTooLong', params: (m) => rangeParams(m?.[1] ?? '') }],
} satisfies ErrorRules

/**
 * Localised text of a failed background job / schedule run (`error` /
 * `lastError` are stored server messages); unknown messages are returned as is.
 */
export function storedErrorText(msg: string | null | undefined): string {
  const s = String(msg ?? '').trim()
  if (!s) return ''
  let m = /^report exceeds the row limit(?: \(limit (\d+) rows\))?$/i.exec(s)
  if (m) return m[1] ? t('reports.errors.tooLarge', { limit: num(m[1]) }) : t('reports.errors.tooLargeNoLimit')
  m = /^report attachment exceeds (\d+) MiB; use background jobs$/i.exec(s)
  if (m) return t('reports.errors.attachmentTooLarge', { size: num(m[1]) })
  const known: Record<string, string> = {
    'internal error while generating report': 'internal',
    'failed to write report file': 'writeFailed',
    'failed to render report': 'writeFailed',
    'mailer not configured': 'noMailer',
    'calendar inactive for period': 'calendarInactive',
    'calendar evaluation failed': 'calendarFailed',
    'calendars module not available': 'calendarFailed',
  }
  const k = known[s.toLowerCase()]
  if (k && te(`reports.errors.${k}`)) return t(`reports.errors.${k}`)
  if (/^mail delivery failed/i.test(s) && te('reports.errors.mailFailed')) return t('reports.errors.mailFailed')
  return s
}
