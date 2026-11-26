/**
 * Location shares (internal/modules/sharing):
 *  - `POST /shares {name?, deviceIds[], groupIds[], expiresAt?}` → share + `token` + `url` (returned ONCE)
 *  - `GET /shares` → `{items:[{id, name, deviceIds, groupIds, createdBy, createdAt, expiresAt,
 *    revokedAt?, lastAccessAt?, accessCount, status: active|expired|revoked}]}` (never tokens)
 *  - `DELETE /shares/{id}` revokes; `GET /shares/{id}/access-log` → `{items:[{id, accessedAt, ip, userAgent, outcome}]}`
 * The public link is `<server.publicUrl>/share/<token>` (UI route `/share/:token`).
 */
export interface ShareRecord {
  id: string
  name?: string
  deviceIds: string[]
  groupIds: string[]
  createdBy?: string
  createdAt?: string
  expiresAt: string
  revokedAt?: string | null
  lastAccessAt?: string | null
  accessCount?: number
  status?: string
  token?: string
  url?: string
}

export interface ShareInput {
  name?: string
  deviceIds: string[]
  groupIds: string[]
  expiresAt: string
}

export function normalizeShare(raw: unknown): ShareRecord {
  const r = (raw ?? {}) as Record<string, unknown>
  const ids = (v: unknown) => (Array.isArray(v) ? v.map(String) : [])
  return {
    ...(r as unknown as ShareRecord),
    id: String(r.id ?? ''),
    deviceIds: ids(r.deviceIds),
    groupIds: ids(r.groupIds),
    expiresAt: String(r.expiresAt ?? ''),
  }
}

/** Public link: the server-provided URL, or `${origin}/share/${token}`. */
export function shareUrl(share: Pick<ShareRecord, 'url' | 'token'>, origin: string = typeof location !== 'undefined' ? location.origin : ''): string | null {
  if (share.url) {
    if (/^https?:\/\//i.test(share.url)) return share.url
    if (share.url.startsWith('/')) return `${origin}${share.url}`
  }
  if (share.token) return `${origin}/share/${encodeURIComponent(share.token)}`
  return null
}

export type ShareStatus = 'active' | 'expired' | 'revoked'

/** Server `status` when present, else derived from revokedAt / expiresAt. */
export function shareStatus(share: Pick<ShareRecord, 'expiresAt' | 'revokedAt' | 'status'>, now: number = Date.now()): ShareStatus {
  if (share.status === 'active' || share.status === 'expired' || share.status === 'revoked') {
    if (share.status === 'active' && !Number.isNaN(Date.parse(share.expiresAt)) && Date.parse(share.expiresAt) <= now) return 'expired'
    return share.status
  }
  if (share.revokedAt) return 'revoked'
  const exp = Date.parse(share.expiresAt)
  if (!Number.isNaN(exp) && exp <= now) return 'expired'
  return 'active'
}

export const EXPIRY_PRESETS = ['1h', '24h', '7d', '30d', 'custom'] as const
export type ExpiryPreset = (typeof EXPIRY_PRESETS)[number]

const HOURS: Record<Exclude<ExpiryPreset, 'custom'>, number> = { '1h': 1, '24h': 24, '7d': 24 * 7, '30d': 24 * 30 }

export function expiryFromPreset(p: Exclude<ExpiryPreset, 'custom'>, now: number = Date.now()): string {
  return new Date(now + HOURS[p] * 3600_000).toISOString()
}

export function shareBody(o: { name?: string; deviceIds?: string[]; groupIds?: string[]; expiresAt: string }): ShareInput {
  const body: ShareInput = { deviceIds: o.deviceIds ?? [], groupIds: o.groupIds ?? [], expiresAt: o.expiresAt }
  const name = o.name?.trim()
  if (name) body.name = name
  return body
}
