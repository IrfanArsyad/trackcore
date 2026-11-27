import { isApiError, newIdempotencyKey } from '@/shared/api/client'
import type { Attributes, CommandRecord, CommandType } from '@/shared/api/types'

/** Request body of `POST /commands/send`. */
export interface SendCommandBody {
  deviceId: string
  type: string
  attributes: Attributes
  savedCommandId?: string
  channel: 'auto' | 'tcp' | 'sms'
}

/** One typed command attribute (`AttrSpec` in internal/modules/commands/catalog.go). */
export interface CommandParam {
  key: string
  type?: string
  required?: boolean
  min?: number
  max?: number
  maxLength?: number
  integer?: boolean
}

/**
 * Normalises `GET /commands/types?deviceId=` -> `{items:[{type, attributes:[AttrSpec],
 * risky, retryable}]}`. The typed `attributes` specs become `parameters`.
 */
export function normalizeTypes(raw: unknown): CommandType[] {
  const list = Array.isArray(raw) ? raw : raw && typeof raw === 'object' && Array.isArray((raw as { items?: unknown[] }).items) ? (raw as { items: unknown[] }).items : []
  const out: CommandType[] = []
  for (const x of list) {
    if (typeof x === 'string') {
      out.push({ type: x })
      continue
    }
    if (!x || typeof x !== 'object' || typeof (x as CommandType).type !== 'string') continue
    const r = x as CommandType & { attributes?: CommandParam[] }
    const specs: CommandParam[] = Array.isArray(r.attributes) ? r.attributes : (r.parameters ?? [])
    const item: CommandType = { type: r.type, risky: !!r.risky, parameters: specs.filter((p) => p && typeof p.key === 'string') }
    if (r.channels) item.channels = r.channels
    out.push(item)
  }
  return out
}

/** Stable fingerprint of a send payload (key order independent). */
export function fingerprint(body: SendCommandBody): string {
  const sortKeys = (v: unknown): unknown => {
    if (Array.isArray(v)) return v.map(sortKeys)
    if (v && typeof v === 'object') {
      return Object.fromEntries(
        Object.keys(v as object)
          .sort()
          .map((k) => [k, sortKeys((v as Record<string, unknown>)[k])]),
      )
    }
    return v
  }
  return JSON.stringify(sortKeys(body))
}

/**
 * Idempotency-Key management for one dialog session: the key is created
 * when the dialog opens and reused for every retry of the same payload, so a
 * retried request after a timeout or 5xx can never dispatch the command
 * twice. Editing the payload after a failed attempt starts a new logical
 * command and therefore a new key; `reset()` is called after success.
 */
export class IdempotencyKeys {
  private key: string
  private lastPrint: string | null = null
  private readonly gen: () => string

  constructor(gen: () => string = newIdempotencyKey) {
    this.gen = gen
    this.key = gen()
  }

  keyFor(body: SendCommandBody): string {
    const fp = fingerprint(body)
    if (this.lastPrint !== null && this.lastPrint !== fp) this.key = this.gen()
    this.lastPrint = fp
    return this.key
  }

  reset(): void {
    this.key = this.gen()
    this.lastPrint = null
  }

  get current(): string {
    return this.key
  }
}

export type SendErrorKind = 'unsafe' | 'forbidden' | 'offline' | 'validation' | 'retryable' | 'other'

/**
 * Classifies `POST /commands/send` (and approve) failures for user messaging.
 * Safe-state rejections are `409 unsafe_state` with `details.reasons[]`.
 */
export function classifySendError(e: unknown): SendErrorKind {
  if (!isApiError(e)) return 'other'
  if (e.code === 'unsafe_state') return 'unsafe'
  if (e.status === 403) return 'forbidden'
  if (e.status === 422 || e.code === 'validation_failed') return 'validation'
  if (e.isNetwork || e.status >= 500 || e.status === 429 || e.status === 408) return 'retryable'
  return 'other'
}

/** `unsafe_state` rejection reasons (`details.reasons`, English server messages). */
export function unsafeReasons(e: unknown): string[] {
  if (!isApiError(e) || e.code !== 'unsafe_state') return []
  const d = e.details as { reasons?: unknown } | null | undefined
  return Array.isArray(d?.reasons) ? d.reasons.map(String) : []
}

/**
 * One structured safe-state reason (`details.reasonCodes[]`,
 * `SafeReason` in internal/modules/commands/dispatch.go). Params carry SI
 * values: `speed`/`maxSpeed` in m/s, `ageSeconds`/`maxAgeSeconds` in s.
 */
export interface UnsafeReason {
  code: string
  message: string
  params?: Record<string, unknown>
}

/** Structured reasons; falls back to the plain messages of older servers (code ''). */
export function unsafeReasonDetails(e: unknown): UnsafeReason[] {
  if (!isApiError(e) || e.code !== 'unsafe_state') return []
  const d = e.details as { reasonCodes?: unknown } | null | undefined
  if (Array.isArray(d?.reasonCodes)) {
    const out: UnsafeReason[] = []
    for (const r of d.reasonCodes) {
      if (!r || typeof r !== 'object') continue
      const x = r as Partial<UnsafeReason>
      out.push({
        code: typeof x.code === 'string' ? x.code : '',
        message: typeof x.message === 'string' ? x.message : '',
        params: x.params && typeof x.params === 'object' ? x.params : undefined,
      })
    }
    if (out.length) return out
  }
  return unsafeReasons(e).map((message) => ({ code: '', message }))
}

export interface ReasonDeps {
  t: (key: string, named: Record<string, unknown>) => string
  te: (key: string) => boolean
  speed: (ms: number) => string
  duration: (s: number) => string
}

/** Localised text of a safe-state reason (unknown codes show the server message). */
export function describeUnsafeReason(r: UnsafeReason, d: ReasonDeps): string {
  const p = r.params ?? {}
  const num = (k: string) => (typeof p[k] === 'number' ? (p[k] as number) : undefined)
  let code = r.code
  if (code === 'position_stale' && num('ageSeconds') === undefined) code = 'position_stale_no_time'
  const key = `commands.unsafeReasons.${code}`
  if (!code || !d.te(key)) return r.message || r.code
  const named: Record<string, string> = {}
  const sp = num('speed')
  const max = num('maxSpeed')
  const age = num('ageSeconds')
  const maxAge = num('maxAgeSeconds')
  if (sp !== undefined) named.speed = d.speed(sp)
  if (max !== undefined) named.maxSpeed = d.speed(max)
  if (age !== undefined) named.age = d.duration(age)
  if (maxAge !== undefined) named.maxAge = d.duration(maxAge)
  return d.t(key, named)
}

/** The risky-command confirmation accepts the localised word, ignoring case and surrounding spaces. */
export function confirmMatches(input: string, word: string): boolean {
  const norm = (s: string) => s.trim().toLocaleUpperCase()
  return !!word && norm(input) === norm(word)
}

/**
 * Command lifecycle (internal/modules/commands/entity.go):
 * queued -> (pending_approval) -> authorized -> dispatched -> acknowledged | result | timeout;
 * open states may end in expired | failed | cancelled.
 */
export const COMMAND_STATES = ['queued', 'pending_approval', 'authorized', 'dispatched', 'acknowledged', 'result', 'timeout', 'expired', 'failed', 'cancelled'] as const
export const FINAL_STATES = new Set(['acknowledged', 'result', 'timeout', 'expired', 'failed', 'cancelled'])
/** `commands.Open()`: states that can still be cancelled. */
export const CANCELLABLE_STATES = new Set(['queued', 'pending_approval', 'authorized'])

export type StateTone = 'neutral' | 'success' | 'warning' | 'danger' | 'info'

export function stateTone(state: string | undefined): StateTone {
  switch (state) {
    case 'acknowledged':
    case 'result':
      return 'success'
    case 'failed':
    case 'expired':
    case 'timeout':
      return 'danger'
    case 'pending_approval':
      return 'warning'
    case 'queued':
    case 'authorized':
    case 'dispatched':
      return 'info'
    default:
      return 'neutral'
  }
}

export function isAwaitingApproval(c: Pick<CommandRecord, 'state'> | null | undefined): boolean {
  return !!c && c.state === 'pending_approval'
}

/** Builds the attributes payload from typed parameter inputs. */
export function paramAttributes(params: CommandParam[] | undefined, values: Record<string, string>): Attributes {
  const out: Attributes = {}
  for (const p of params ?? []) {
    const raw = values[p.key]
    if (raw === undefined || raw === '') continue
    if (p.type === 'number' || p.type === 'integer') out[p.key] = p.integer ? Math.trunc(Number(raw)) : Number(raw)
    else if (p.type === 'boolean') out[p.key] = raw === 'true'
    else out[p.key] = raw
  }
  return out
}
