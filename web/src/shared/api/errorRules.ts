import type { ApiError } from './client'

/**
 * Localisation rules for API errors (`{"error":{code,message,details}}`).
 *
 * The server sends stable `code`s and English `message`s. `errorMessage()`
 * (shared/composables/errors.ts) resolves the UI text in this order:
 *  1. a {@link MessageRule} matching code + server message (most specific),
 *  2. a {@link CodeRule} for the code (optionally depending on `details`),
 *  3. `errors.<code>` for every non-generic code,
 *  4. generic codes (forbidden, conflict, …): the server message in English,
 *     the localised generic text otherwise (the server message is then shown
 *     as a secondary detail line),
 *  5. the server message, then `errors.unknown`.
 * Field messages of `validation_failed` details go through {@link FieldRule}s
 * (non-English locales only; English shows the server text unchanged).
 *
 * Modules add their own rules in `src/modules/<module>/errors.ts`
 * (`export default { messages, fields, codes } satisfies ErrorRules`), with
 * the translation keys in that module's `locales.ts`. They are collected
 * automatically (see web/README.md, "Error messages").
 */
export interface MessageRule {
  /** Error code(s) the rule applies to; omitted = any code. */
  code?: string | string[]
  /** Exact server message (case-insensitive) or a regular expression. */
  match: string | RegExp
  /** i18n key of the UI text. */
  key: string
  /** Named parameters for the key (regex groups, details …). */
  params?: (m: RegExpMatchArray | null, e: ApiError) => Record<string, unknown>
}

export interface CodeRule {
  code: string
  /** Applies only when this returns true (e.g. a details field is present). */
  when?: (e: ApiError) => boolean
  key: string
  params?: (e: ApiError) => Record<string, unknown>
}

export interface FieldRule {
  /** Exact field message (case-insensitive) or a regular expression. */
  match: string | RegExp
  key: string
  params?: (m: RegExpMatchArray | null, field: string) => Record<string, unknown>
}

export interface ErrorRules {
  messages?: MessageRule[]
  codes?: CodeRule[]
  fields?: FieldRule[]
}

/** Codes whose server message carries the specific reason. */
export const GENERIC_CODES = new Set(['forbidden', 'conflict', 'not_found', 'bad_request', 'unavailable', 'precondition_failed'])

/** Default server messages of the httpx sentinels (no extra information). */
export const SENTINEL_MESSAGES = new Set([
  'permission denied',
  'resource conflict',
  'resource not found',
  'malformed request',
  'service unavailable',
  'precondition failed',
  'validation failed',
  'request failed',
])

const details = (e: ApiError): Record<string, unknown> =>
  e.details && typeof e.details === 'object' && !Array.isArray(e.details) ? (e.details as Record<string, unknown>) : {}
const has = (k: string) => (e: ApiError) => details(e)[k] !== undefined

/** Cross-cutting rules (core httpx, quotas, generic validation texts). */
export const coreRules: ErrorRules = {
  codes: [
    { code: 'quota_exceeded', when: has('userLimit'), key: 'errors.quota.users', params: (e) => ({ limit: details(e).userLimit }) },
    { code: 'quota_exceeded', when: has('deviceLimit'), key: 'errors.quota.devices', params: (e) => ({ limit: details(e).deviceLimit }) },
    { code: 'quota_exceeded', when: has('maxTokens'), key: 'errors.quota.tokens', params: (e) => ({ limit: details(e).maxTokens }) },
    { code: 'quota_exceeded', when: has('quotaBytes'), key: 'errors.quota.storage' },
  ],
  messages: [
    { code: 'not_found', match: /^[\w -]+ not found$/i, key: 'errors.not_found' },
    { code: 'unsupported_media_type', match: 'expected application/json', key: 'errors.unsupported_media_type' },
  ],
  fields: [
    { match: 'required', key: 'validation.required' },
    { match: 'must be a valid email address', key: 'validation.email' },
    { match: /^must be at least (\d+) characters$/i, key: 'validation.minLength', params: (m) => ({ min: Number(m?.[1]) }) },
    { match: /^(?:must be )?at most (\d+) characters$/i, key: 'validation.maxLength', params: (m) => ({ max: Number(m?.[1]) }) },
    { match: /^must be >= (-?[\d.]+)$/, key: 'validation.min', params: (m) => ({ min: m?.[1] }) },
    { match: /^must be <= (-?[\d.]+)$/, key: 'validation.max', params: (m) => ({ max: m?.[1] }) },
    { match: /^must be (?:a (?:finite )?number)$/i, key: 'validation.number' },
    { match: 'must be an integer', key: 'validation.integer' },
    { match: 'must be a boolean', key: 'validation.boolean' },
    { match: /^must be an? uuid$/i, key: 'validation.uuid' },
    { match: /^must be one of (.+)$/i, key: 'validation.oneOf', params: (m) => ({ list: m?.[1] }) },
    { match: /^(?:too long|too large)$/i, key: 'validation.tooLarge' },
    { match: 'must be in the future', key: 'validation.future' },
    { match: 'must be -1 (unlimited) or a non-negative integer', key: 'validation.limit' },
    { match: 'invalid JSON value', key: 'validation.json' },
  ],
}
