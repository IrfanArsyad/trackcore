import { api, type Query } from './client'

/**
 * Triggers a browser download for an authenticated GET endpoint. Cookie
 * sessions authenticate the navigation, so a temporary anchor is enough and
 * large exports stream straight to disk.
 */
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

export function download(path: string, query?: Query, filename?: string): void {
  triggerDownload(downloadUrl(path, query), filename)
}

/** Saves an in-memory string/Blob as a file. */
export function saveBlob(data: Blob | string, filename: string, type = 'text/plain'): void {
  const blob = typeof data === 'string' ? new Blob([data], { type }) : data
  const href = URL.createObjectURL(blob)
  triggerDownload(href, filename)
  setTimeout(() => URL.revokeObjectURL(href), 1000)
}
