import type { Attributes } from '@/shared/api/types'
import type { FormModel } from '@/shared/crud/types'
import type { BadgeTone } from '@/shared/ui/tones'

/**
 * Forwarder (TC-23) as exchanged with `/forwarders` (internal/modules/forwarding):
 * `{name, type: json|url|tcp|udp, data: positions|events|raw, url, address (host:port),
 * enabled, deviceIds[], groupIds[], eventTypes[], authType: none|header|basic|bearer,
 * authUsername, authSecret (write-only), signingSecret (write-only, ≥16), timeoutMs,
 * maxQueue, attributes}`. Reads add counters, `lastError`, `authSecretSet`,
 * `signingSecretSet`. Valid combinations: json+positions|events, url+positions,
 * tcp|udp+raw. Updates are partial: an absent secret keeps the stored one,
 * `""` clears it (the form's explicit "remove signing secret" switch; audited
 * server-side as `signingSecretCleared`).
 */
export type ForwarderType = 'json' | 'url' | 'tcp' | 'udp'
export type ForwarderData = 'positions' | 'events' | 'raw'
export type AuthType = 'none' | 'header' | 'basic' | 'bearer'

export const FORWARDER_TYPES: ForwarderType[] = ['json', 'url', 'tcp', 'udp']
export const AUTH_TYPES: AuthType[] = ['none', 'header', 'basic', 'bearer']

export interface Forwarder {
  id: string
  name: string
  type: ForwarderType
  data: ForwarderData
  url?: string
  address?: string
  enabled: boolean
  deviceIds?: string[]
  groupIds?: string[]
  eventTypes?: string[]
  authType?: AuthType
  authUsername?: string
  timeoutMs?: number
  maxQueue?: number
  queueDepth?: number
  deliveredCount?: number
  failedCount?: number
  deadCount?: number
  droppedCount?: number
  skippedCount?: number
  lastSuccessAt?: string | null
  lastError?: string | null
  lastErrorAt?: string | null
  authSecretSet?: boolean
  signingSecretSet?: boolean
  attributes?: Attributes
}

/** Payload kinds allowed per transport type. */
export function dataOptionsFor(type: unknown): ForwarderData[] {
  switch (type) {
    case 'json':
      return ['positions', 'events']
    case 'url':
      return ['positions']
    case 'tcp':
    case 'udp':
      return ['raw']
    default:
      return []
  }
}

export function isRaw(type: unknown): boolean {
  return type === 'tcp' || type === 'udp'
}

export function forwarderToForm(f: Forwarder): FormModel {
  return {
    name: f.name,
    type: f.type ?? 'json',
    data: f.data ?? 'positions',
    url: f.url ?? '',
    address: f.address ?? '',
    enabled: f.enabled !== false,
    deviceIds: [...(f.deviceIds ?? [])],
    groupIds: [...(f.groupIds ?? [])],
    eventTypes: [...(f.eventTypes ?? [])],
    authType: f.authType ?? 'none',
    authUsername: f.authUsername ?? '',
    authSecret: '',
    signingSecret: '',
    clearSigningSecret: false,
    timeoutMs: f.timeoutMs ?? 10000,
    maxQueue: f.maxQueue ?? 10000,
    attributes: { ...(f.attributes ?? {}) },
  }
}

/**
 * Builds the create/update body. Secrets are only sent when typed (write-only);
 * on create with authType none they are omitted entirely. `clearSigningSecret`
 * sends `signingSecret: ""`, which removes the stored secret.
 */
export function formToForwarder(f: FormModel): Record<string, unknown> {
  const raw = isRaw(f.type)
  const authType = raw ? 'none' : ((f.authType as AuthType) ?? 'none')
  const out: Record<string, unknown> = {
    name: String(f.name ?? '').trim(),
    type: f.type,
    data: f.data,
    url: raw ? '' : String(f.url ?? '').trim(),
    address: raw ? String(f.address ?? '').trim() : '',
    enabled: !!f.enabled,
    deviceIds: Array.isArray(f.deviceIds) ? f.deviceIds : [],
    groupIds: Array.isArray(f.groupIds) ? f.groupIds : [],
    eventTypes: f.data === 'events' && Array.isArray(f.eventTypes) ? f.eventTypes : [],
    authType,
    authUsername: authType === 'basic' ? String(f.authUsername ?? '').trim() : '',
    timeoutMs: typeof f.timeoutMs === 'number' ? f.timeoutMs : 10000,
    maxQueue: typeof f.maxQueue === 'number' ? f.maxQueue : 10000,
    attributes: (f.attributes as Attributes) ?? {},
  }
  if (authType === 'none') out.authSecret = ''
  else if (typeof f.authSecret === 'string' && f.authSecret) out.authSecret = f.authSecret
  if (raw || f.clearSigningSecret === true) out.signingSecret = ''
  else if (typeof f.signingSecret === 'string' && f.signingSecret) out.signingSecret = f.signingSecret
  return out
}

export function validUrl(url: unknown): boolean {
  try {
    const u = new URL(String(url ?? '').trim())
    return u.protocol === 'http:' || u.protocol === 'https:'
  } catch {
    return false
  }
}

export function validAddress(address: unknown): boolean {
  const s = String(address ?? '').trim()
  return /^[A-Za-z0-9.-]+:\d{1,5}$/.test(s) || /^\[[0-9a-fA-F:]+\]:\d{1,5}$/.test(s)
}

/** Validates header lines "Name: value" (one per line) for authType header. */
export function validHeaderLines(v: unknown): boolean {
  const lines = String(v ?? '')
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean)
  return lines.length > 0 && lines.every((l) => /^[A-Za-z0-9-]+:\s*\S/.test(l))
}

/** Delivery-log statuses (internal/modules/forwarding/entity.go Status*). */
export const DELIVERY_STATUSES = ['success', 'failure', 'dead'] as const
/** Queue item kinds (entity.go Kind*). */
export const DELIVERY_KINDS = ['position', 'event', 'raw'] as const

type Translate = (key: string) => string

function known(list: readonly string[], v: string | undefined): v is string {
  return !!v && list.includes(v)
}

/** Localised delivery status; unknown values fall back to the raw string. */
export function deliveryStatusLabel(t: Translate, status: string | undefined): string {
  if (!status) return '–'
  return known(DELIVERY_STATUSES, status) ? t(`forwarders.deliveryStatuses.${status}`) : status
}

export function deliveryKindLabel(t: Translate, kind: string | undefined): string {
  if (!kind) return '–'
  return known(DELIVERY_KINDS, kind) ? t(`forwarders.deliveryKinds.${kind}`) : kind
}

/** success = teal, failure (will be retried) = amber, dead (discarded) = red. */
export function deliveryStatusTone(status: string | undefined): BadgeTone {
  switch (status) {
    case 'success':
      return 'success'
    case 'failure':
      return 'warning'
    case 'dead':
      return 'danger'
    default:
      return 'neutral'
  }
}
