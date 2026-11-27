import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from './client'
import { dispositionFilename, download, fetchDownload } from './download'
import { toasts } from '@/shared/composables/toast'

describe('downloads', () => {
  afterEach(() => vi.restoreAllMocks())

  it('reads the file name from Content-Disposition', () => {
    expect(dispositionFilename('attachment; filename=summary-2026-01-05.csv')).toBe('summary-2026-01-05.csv')
    expect(dispositionFilename('attachment; filename="route.gpx"')).toBe('route.gpx')
    expect(dispositionFilename("attachment; filename*=utf-8''laporan%20perjalanan.xlsx")).toBe('laporan perjalanan.xlsx')
    expect(dispositionFilename(null)).toBeUndefined()
  })

  it('saves successful responses under the server file name', async () => {
    const res = new Response('a,b\r\n', { status: 200, headers: { 'Content-Type': 'text/csv', 'Content-Disposition': 'attachment; filename=trips.csv' } })
    const req = vi.spyOn(api, 'request').mockResolvedValue(res as never)
    const create = vi.fn(() => 'blob:x')
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: create, revokeObjectURL: vi.fn() }))
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
    await expect(fetchDownload('/reports/trips', { format: 'csv' }, 'fallback.csv')).resolves.toBe('trips.csv')
    expect(req).toHaveBeenCalledWith('GET', '/reports/trips', expect.objectContaining({ raw: true, query: { format: 'csv' } }))
    expect(click).toHaveBeenCalledTimes(1)
    vi.unstubAllGlobals()
  })

  it('never saves an error document: the error is thrown / shown as a toast', async () => {
    const err = new ApiError(413, 'report_too_large', 'report exceeds the row limit', 'rid-1', { limit: 10, hint: 'use POST /api/v1/reports/jobs for large reports' })
    vi.spyOn(api, 'request').mockRejectedValue(err)
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
    await expect(fetchDownload('/reports/summary')).rejects.toBe(err)
    await expect(download('/history/export')).resolves.toBe(false)
    expect(click).not.toHaveBeenCalled()
    const last = toasts[toasts.length - 1]
    expect(last.tone).toBe('error')
    expect(last.message).toContain('10 rows')
  })
})
