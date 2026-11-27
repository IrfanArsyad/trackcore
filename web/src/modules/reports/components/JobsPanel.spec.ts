import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { api } from '@/shared/api/client'
import JobsPanel from './JobsPanel.vue'

describe('JobsPanel', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
  })
  afterEach(() => vi.useRealTimers())

  it('lists jobs, offers downloads for finished ones and polls while pending', async () => {
    const get = vi
      .spyOn(api, 'get')
      .mockResolvedValueOnce({
        items: [
          { id: 'j1', kind: 'summary', format: 'xlsx', status: 'running', createdAt: '2026-01-01T10:00:00Z' },
          { id: 'j2', kind: 'trips', format: 'csv', status: 'done', createdAt: '2026-01-01T09:00:00Z' },
        ],
      })
      .mockResolvedValue({ items: [{ id: 'j1', kind: 'summary', format: 'xlsx', status: 'done', createdAt: '2026-01-01T10:00:00Z' }] })

    const w = mount(JobsPanel, { global: { plugins: [createPinia()] } })
    await flushPromises()
    expect(w.text()).toContain('Summary')
    expect(w.text()).toContain('In progress')
    expect(w.findAll('[data-testid="job-download"]')).toHaveLength(1)

    await vi.advanceTimersByTimeAsync(3100)
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(2)
    expect(w.text()).toContain('Ready')
    // nothing pending anymore → polling stops
    await vi.advanceTimersByTimeAsync(10000)
    expect(get).toHaveBeenCalledTimes(2)
    w.unmount()
  })

  it('downloads through fetch and shows a localised toast instead of saving an error document', async () => {
    const { ApiError } = await import('@/shared/api/client')
    const { toasts } = await import('@/shared/composables/toast')
    vi.spyOn(api, 'get').mockResolvedValue({
      items: [
        { id: 'j2', kind: 'trips', format: 'csv', status: 'done', createdAt: '2026-01-01T09:00:00Z' },
        { id: 'j3', kind: 'summary', format: 'xlsx', status: 'failed', error: 'report exceeds the row limit (limit 100000 rows)', createdAt: '2026-01-01T08:00:00Z' },
      ],
    })
    const req = vi.spyOn(api, 'request').mockRejectedValue(new ApiError(404, 'not_found', 'report job not found'))
    const w = mount(JobsPanel, { global: { plugins: [createPinia()] } })
    await flushPromises()
    expect(w.find('[data-testid="job-error"]').text()).toBe('The report exceeds the limit of 100,000 rows. Narrow the period or the selection.')
    await w.find('[data-testid="job-download"]').trigger('click')
    await flushPromises()
    expect(req).toHaveBeenCalledWith('GET', '/reports/jobs/j2/download', expect.objectContaining({ raw: true }))
    expect(toasts.some((x) => x.tone === 'error')).toBe(true)
    w.unmount()
  })

  it('shows the error state with request id', async () => {
    const { ApiError } = await import('@/shared/api/client')
    vi.spyOn(api, 'get').mockRejectedValue(new ApiError(500, 'internal', 'boom', 'rid-42'))
    const w = mount(JobsPanel, { global: { plugins: [createPinia()] } })
    await flushPromises()
    expect(w.find('[data-testid="state-error"]').exists()).toBe(true)
    expect(w.text()).toContain('rid-42')
    w.unmount()
  })
})
