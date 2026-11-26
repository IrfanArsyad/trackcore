import type { Attributes } from '@/shared/api/types'
import type { FormModel } from '@/shared/crud/types'

/**
 * Real contracts (internal/modules/notifications):
 *  - rule `{id, type, always, description, calendarId, channels[], commandId, attributes}`;
 *    `attributes.alarms` (comma string, required for `alarm`), `attributes.geofenceIds`,
 *    `attributes.webhookUrl` (required for the webhook channel), `attributes.priority`.
 *  - `GET /notifications/types` → `{items:[{type, alarms?}]}` (alarm carries its subtypes).
 *  - `GET /notifications/channels` → `{items:[{channel, enabled, configured, implemented, vapidPublicKey?}]}`;
 *    a channel is usable in rules only when enabled AND configured — except
 *    `webhook`, which is always available (URL and optional signing secret are per rule).
 *  - webhook rules may carry `attributes.webhookSecret` (16–256 chars, read back
 *    masked as `********`; sending the mask back keeps the stored secret). A
 *    rule with neither a per-rule nor a global secret is rejected with 422.
 *  - `POST /notifications/test {channel?, webhookUrl?}` → `{items:[{channel, status: sent|failed|skipped, recipient?, error?}]}`.
 */

/** Fallback alarm subtypes (internal/core/contracts AlarmTypes) when the server omits them. */
export const ALARM_TYPES = [
  'general', 'sos', 'vibration', 'movement', 'lowspeed', 'overspeed', 'fallDown', 'lowPower', 'lowBattery', 'fault', 'powerOff',
  'powerOn', 'door', 'lock', 'unlock', 'geofence', 'geofenceEnter', 'geofenceExit', 'gpsAntennaCut', 'accident', 'tow', 'idle',
  'highRpm', 'hardAcceleration', 'hardBraking', 'hardCornering', 'laneChange', 'fatigueDriving', 'powerCut', 'powerRestored',
  'jamming', 'temperature', 'parking', 'bonnet', 'footBrake', 'fuelLeak', 'tampering', 'removing',
] as const

export interface Rule {
  id: string
  type: string
  always: boolean
  description?: string
  calendarId?: string | null
  channels?: string[]
  commandId?: string | null
  attributes: Attributes
}

export interface ChannelInfo {
  channel: string
  enabled: boolean
  configured: boolean
  /** VAPID public key for web push (only when push is configured). */
  publicKey?: string
}

export interface TypeInfo {
  type: string
  alarms: string[]
}

export interface TestResult {
  channel: string
  status: string
  recipient?: string
  error?: string
}

function listOf(raw: unknown): unknown[] {
  if (Array.isArray(raw)) return raw
  if (raw && typeof raw === 'object' && Array.isArray((raw as { items?: unknown[] }).items)) return (raw as { items: unknown[] }).items
  return []
}

export function normalizeTypes(raw: unknown): TypeInfo[] {
  const out: TypeInfo[] = []
  for (const x of listOf(raw)) {
    if (typeof x === 'string') out.push({ type: x, alarms: [] })
    else if (x && typeof x === 'object' && typeof (x as TypeInfo).type === 'string') {
      const a = (x as { alarms?: unknown }).alarms
      out.push({ type: (x as TypeInfo).type, alarms: Array.isArray(a) ? a.map(String) : [] })
    }
  }
  return out
}

export function normalizeChannels(raw: unknown): ChannelInfo[] {
  const out: ChannelInfo[] = []
  for (const x of listOf(raw)) {
    if (!x || typeof x !== 'object') continue
    const o = x as Record<string, unknown>
    if (typeof o.channel !== 'string') continue
    out.push({
      channel: o.channel,
      enabled: o.enabled !== false,
      configured: o.configured !== false,
      publicKey: typeof o.vapidPublicKey === 'string' && o.vapidPublicKey ? o.vapidPublicKey : undefined,
    })
  }
  return out
}

/** Channels that can be selected in a rule (server: enabled and configured). */
export function usableChannels(list: ChannelInfo[]): string[] {
  return list.filter((c) => c.enabled && (c.configured || c.channel === 'webhook')).map((c) => c.channel)
}

export function normalizeTestResults(raw: unknown): TestResult[] {
  return listOf(raw)
    .filter((x): x is Record<string, unknown> => !!x && typeof x === 'object' && typeof (x as Record<string, unknown>).channel === 'string')
    .map((o) => ({
      channel: String(o.channel),
      status: String(o.status ?? ''),
      recipient: typeof o.recipient === 'string' ? o.recipient : undefined,
      error: typeof o.error === 'string' && o.error ? o.error : undefined,
    }))
}

function splitList(v: unknown): string[] {
  if (Array.isArray(v)) return v.map(String).filter(Boolean)
  if (typeof v === 'string' && v) return v.split(',').map((s) => s.trim()).filter(Boolean)
  return []
}

export function ruleToForm(r: Rule): FormModel {
  const attrs: Attributes = { ...(r.attributes ?? {}) }
  const alarms = splitList(attrs.alarms)
  const geofenceIds = splitList(attrs.geofenceIds)
  const webhookUrl = typeof attrs.webhookUrl === 'string' ? attrs.webhookUrl : ''
  const webhookSecret = typeof attrs.webhookSecret === 'string' ? attrs.webhookSecret : ''
  delete attrs.alarms
  delete attrs.geofenceIds
  delete attrs.webhookUrl
  delete attrs.webhookSecret
  return {
    type: r.type,
    description: r.description ?? '',
    always: !!r.always,
    channels: Array.isArray(r.channels) ? [...r.channels] : [],
    calendarId: r.calendarId ?? null,
    commandId: r.commandId ?? null,
    alarms,
    geofenceIds,
    webhookUrl,
    webhookSecret,
    attributes: attrs,
  }
}

export function isGeofenceType(type: unknown): boolean {
  return typeof type === 'string' && type.startsWith('geofence')
}

export function formToRule(f: FormModel): Omit<Rule, 'id'> {
  const attributes: Attributes = { ...((f.attributes as Attributes) ?? {}) }
  delete attributes.alarms
  delete attributes.geofenceIds
  delete attributes.webhookUrl
  delete attributes.webhookSecret
  const alarms = Array.isArray(f.alarms) ? (f.alarms as string[]) : []
  if (f.type === 'alarm' && alarms.length) attributes.alarms = alarms.join(',')
  const geofenceIds = Array.isArray(f.geofenceIds) ? (f.geofenceIds as string[]) : []
  if (isGeofenceType(f.type) && geofenceIds.length) attributes.geofenceIds = geofenceIds
  const channels = Array.isArray(f.channels) ? (f.channels as string[]) : []
  if (channels.includes('webhook') && typeof f.webhookUrl === 'string' && f.webhookUrl.trim()) attributes.webhookUrl = f.webhookUrl.trim()
  // the masked value is sent back unchanged to keep the stored secret
  if (channels.includes('webhook') && typeof f.webhookSecret === 'string' && f.webhookSecret) attributes.webhookSecret = f.webhookSecret
  return {
    type: String(f.type ?? ''),
    description: String(f.description ?? ''),
    always: !!f.always,
    channels,
    calendarId: (f.calendarId as string) || null,
    commandId: channels.includes('command') ? (f.commandId as string) || null : null,
    attributes,
  }
}

export const SECRET_MASK = '********'

/** Per-rule webhook secret: empty (use the global secret), the mask (keep), or 16–256 characters. */
export function webhookSecretValid(v: unknown): boolean {
  if (typeof v !== 'string' || v === '' || v === SECRET_MASK) return true
  return v.length >= 16 && v.length <= 256
}

/** Converts a base64url VAPID key to the Uint8Array PushManager expects. */
export function urlBase64ToUint8Array(base64: string): Uint8Array {
  const padding = '='.repeat((4 - (base64.length % 4)) % 4)
  const b64 = (base64 + padding).replace(/-/g, '+').replace(/_/g, '/')
  const raw = atob(b64)
  const out = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i)
  return out
}
