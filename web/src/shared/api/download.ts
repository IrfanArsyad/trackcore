import { api, type Query } from './client'
import { toast } from '@/shared/composables/toast'

/** URL of an authenticated GET endpoint (cookie sessions authenticate it). */
export function downloadUrl(path: string, query?: Query): string {
  return api.url(path, query)
}

export function triggerDownload(href: string, filename?: string): void {
  const a = document.createElement('a')
  a.href = href
  if (filename) a.download = filename
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  a.remove()
}

/** File name from a Content-Disposition header (RFC 6266 `filename*` preferred). */
export function dispositionFilename(header: string | null | undefined): string | undefined {
  if (!header) return undefined
  const star = /filename\*\s*=\s*(?:UTF-8|utf-8)''([^;]+)/.exec(header)
  if (star) {
    try {
      return decodeURIComponent(star[1].trim().replace(/^"|"$/g, ''))
    } catch {
      /* fall through to the plain parameter */
    }
  }
  const plain = /filename\s*=\s*("([^"]*)"|[^;]+)/.exec(header)
  if (!plain) return undefined
  return (plain[2] ?? plain[1]).trim()
}

/**
 * Fetches an export and saves it. Error responses (`{"error":…}` with a 4xx/5xx
 * status, e.g. `413 report_too_large`) are thrown as `ApiError` instead of
 * being saved as a file. The body is buffered: exports are bounded server side
 * (sync report rows, history ranges, job files).
 */
export async function fetchDownload(path: string, query?: Query, fallbackName = 'download'): Promise<string> {
  const res = await api.request<Response>('GET', path, { query, raw: true, headers: { Accept: '*/*' } })
  const blob = await res.blob()
  const name = dispositionFilename(res.headers.get('Content-Disposition')) || fallbackName
  saveBlob(blob, name)
  return name
}

/**
 * Downloads an export, showing a localised error toast instead of saving an
 * error document when the server refuses it.
 */
export function download(path: string, query?: Query, filename?: string): Promise<boolean> {
  return fetchDownload(path, query, filename).then(
    () => true,
    (e: unknown) => {
      toast.fromError(e)
      return false
    },
  )
}

/** Saves an in-memory string/Blob as a file. */
export function saveBlob(data: Blob | string, filename: string, type = 'text/plain'): void {
  const blob = typeof data === 'string' ? new Blob([data], { type }) : data
  const href = URL.createObjectURL(blob)
  triggerDownload(href, filename)
  setTimeout(() => URL.revokeObjectURL(href), 1000)
}
