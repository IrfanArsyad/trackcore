import { api } from '@/shared/api/client'
import type { MediaItem } from '@/shared/api/types'

export type MediaKind = 'image' | 'video' | 'audio' | 'file'

export function mediaKind(m: Pick<MediaItem, 'contentType'>): MediaKind {
  const ct = (m.contentType || '').toLowerCase()
  if (ct.startsWith('image/')) return 'image'
  if (ct.startsWith('video/')) return 'video'
  if (ct.startsWith('audio/')) return 'audio'
  return 'file'
}

/** Authorised content URL (cookie session; supports Range for video; served inline). */
export function contentUrl(m: Pick<MediaItem, 'id'>): string {
  return api.url(`/media/${encodeURIComponent(m.id)}/content`)
}

/** Same content as an attachment (`?download=1`). */
export function downloadUrl(m: Pick<MediaItem, 'id'>): string {
  return api.url(`/media/${encodeURIComponent(m.id)}/content`, { download: 1 })
}

/** Capture time (`capturedAt`, newest-first order of the list) with fallback to `createdAt`. */
export function mediaTime(m: Pick<MediaItem, 'createdAt'>): string {
  return (m as MediaItem & { capturedAt?: string }).capturedAt ?? m.createdAt
}

/** `GET /media/usage` (tenant admin) → `{bytes, files, quotaBytes, maxFileBytes, retentionDays}`. */
export interface MediaUsage {
  used: number
  /** 0 / null = unlimited. */
  quota: number | null
  count: number | null
  maxFileBytes: number | null
  retentionDays: number | null
}

export function normalizeUsage(raw: unknown): MediaUsage {
  const r = (raw ?? {}) as Record<string, unknown>
  const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : null)
  const quota = num(r.quotaBytes)
  return {
    used: num(r.bytes) ?? 0,
    quota: quota && quota > 0 ? quota : null,
    count: num(r.files),
    maxFileBytes: num(r.maxFileBytes),
    retentionDays: num(r.retentionDays),
  }
}
