import { api } from '@/shared/api/client'

/** `GET /media/limits` (any authenticated user). */
export interface MediaLimits {
  maxFileBytes: number
  contentTypes: string[]
  extensions: string[]
  retentionDays: number
  quotaLimited: boolean
}

export function normalizeLimits(raw: unknown): MediaLimits {
  const r = (raw ?? {}) as Partial<MediaLimits>
  return {
    maxFileBytes: typeof r.maxFileBytes === 'number' && r.maxFileBytes > 0 ? r.maxFileBytes : 0,
    contentTypes: Array.isArray(r.contentTypes) ? r.contentTypes.map((x) => String(x).toLowerCase()) : [],
    extensions: Array.isArray(r.extensions) ? r.extensions.map((x) => String(x).toLowerCase().replace(/^\./, '')) : [],
    retentionDays: typeof r.retentionDays === 'number' ? r.retentionDays : 0,
    quotaLimited: !!r.quotaLimited,
  }
}

let cached: Promise<MediaLimits> | null = null
/** Cached for the page lifetime (server sends `Cache-Control: private, max-age=300`). */
export function fetchLimits(force = false): Promise<MediaLimits> {
  if (!cached || force) {
    cached = api.get<unknown>('/media/limits').then(normalizeLimits)
    cached.catch(() => (cached = null))
  }
  return cached
}

/** `accept` attribute for the file input. */
export function acceptAttr(l: MediaLimits | null): string {
  if (!l || (!l.contentTypes.length && !l.extensions.length)) return 'image/*,video/*,audio/*'
  return [...l.contentTypes, ...l.extensions.map((e) => `.${e}`)].join(',')
}

export type FileProblem = { kind: 'tooLarge'; max: number } | { kind: 'type'; allowed: string[] } | null

/** Client-side pre-check; the server stays authoritative. */
export function checkFile(file: Pick<File, 'name' | 'size' | 'type'>, l: MediaLimits | null): FileProblem {
  if (!l) return null
  if (l.maxFileBytes && file.size > l.maxFileBytes) return { kind: 'tooLarge', max: l.maxFileBytes }
  const ext = (file.name.split('.').pop() ?? '').toLowerCase()
  const type = (file.type || '').toLowerCase()
  const typeOk = !l.contentTypes.length || (type !== '' && l.contentTypes.includes(type))
  const extOk = !l.extensions.length || l.extensions.includes(ext)
  if (!(typeOk || (type === '' && extOk)) || !extOk) return { kind: 'type', allowed: l.extensions }
  return null
}
