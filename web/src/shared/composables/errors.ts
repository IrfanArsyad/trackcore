import { isApiError, setFieldMessageTranslator, type ApiError } from '@/shared/api/client'
import { coreRules, GENERIC_CODES, SENTINEL_MESSAGES, type CodeRule, type ErrorRules, type FieldRule, type MessageRule } from '@/shared/api/errorRules'
import { i18n, t, te } from '@/shared/i18n'

/**
 * Localised error texts (see shared/api/errorRules.ts for the resolution
 * order). Module rules come from `src/modules/<module>/errors.ts`.
 */
const moduleRules = import.meta.glob<{ default: ErrorRules }>('../../modules/*/errors.ts', { eager: true })

const all: Required<ErrorRules> = { messages: [], codes: [], fields: [] }
for (const r of [...Object.values(moduleRules).map((m) => m.default), coreRules]) {
  all.messages.push(...(r.messages ?? []))
  all.codes.push(...(r.codes ?? []))
  all.fields.push(...(r.fields ?? []))
}

/** Adds rules at runtime (tests, late-loaded modules). Returns a remover. */
export function registerErrorRules(r: ErrorRules): () => void {
  const added: [unknown[], unknown[]][] = [
    [all.messages, r.messages ?? []],
    [all.codes, r.codes ?? []],
    [all.fields, r.fields ?? []],
  ]
  for (const [list, items] of added) list.unshift(...items)
  return () => {
    for (const [list, items] of added) for (const it of items) list.splice(list.indexOf(it), 1)
  }
}

function test(match: string | RegExp, text: string): RegExpMatchArray | null | false {
  if (typeof match === 'string') return match.toLowerCase() === text.trim().toLowerCase() ? null : false
  const m = text.trim().match(match)
  return m ?? false
}

function locale(): string {
  return String(i18n.global.locale.value)
}

function codeMatches(rule: MessageRule, code: string): boolean {
  if (!rule.code) return true
  return Array.isArray(rule.code) ? rule.code.includes(code) : rule.code === code
}

/** Rule-based text for an API error, or null when no rule applies. */
function ruleText(e: ApiError): string | null {
  for (const r of all.messages) {
    if (!codeMatches(r, e.code) || !te(r.key)) continue
    const m = test(r.match, e.message ?? '')
    if (m !== false) return t(r.key, r.params?.(m, e) ?? {})
  }
  for (const r of all.codes as CodeRule[]) {
    if (r.code === e.code && (!r.when || r.when(e)) && te(r.key)) return t(r.key, r.params?.(e) ?? {})
  }
  return null
}

function isSentinel(e: ApiError): boolean {
  return !e.message || SENTINEL_MESSAGES.has(e.message.trim().toLowerCase())
}

/** Localised, user-facing message for any thrown value. */
export function errorMessage(e: unknown): string {
  if (isApiError(e)) {
    const ruled = ruleText(e)
    if (ruled) return ruled
    const key = `errors.${e.code}`
    if (!GENERIC_CODES.has(e.code) && te(key)) return t(key)
    if (GENERIC_CODES.has(e.code) && te(key)) {
      if (isSentinel(e) || locale() !== 'en') return t(key)
      return e.message
    }
    return e.message || t('errors.unknown')
  }
  if (e instanceof Error && e.message) return e.message
  return t('errors.unknown')
}

/**
 * The server's own message when `errorMessage()` replaced it with a generic
 * localised text (shown as a secondary line for support), else undefined.
 */
export function errorDetail(e: unknown): string | undefined {
  if (!isApiError(e) || !e.message || isSentinel(e) || ruleText(e)) return undefined
  if (!GENERIC_CODES.has(e.code) || locale() === 'en') return undefined
  return e.message
}

export function errorRequestId(e: unknown): string | undefined {
  return isApiError(e) ? e.requestId : undefined
}

/**
 * Localises a validation field message (`validation_failed` details). English
 * keeps the server text; other locales use the field rules and fall back to
 * the server text.
 */
export function localizeFieldMessage(message: string, field = ''): string {
  if (locale() === 'en') return message
  for (const r of all.fields as FieldRule[]) {
    if (!te(r.key)) continue
    const m = test(r.match, message)
    if (m !== false) return t(r.key, r.params?.(m, field) ?? {})
  }
  return message
}

setFieldMessageTranslator(localizeFieldMessage)
