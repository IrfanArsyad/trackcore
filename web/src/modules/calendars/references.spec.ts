import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { api } from '@/shared/api/client'
import { findCalendarReferences, joinNames, referenceCount } from './references'

describe('calendar references (delete warning)', () => {
  beforeEach(() => setActivePinia(createPinia()))
  afterEach(() => vi.restoreAllMocks())

  it('collects devices, geofences, notifications and schedules that use the calendar', async () => {
    const data: Record<string, unknown[]> = {
      '/devices': [
        { id: 'd1', name: 'Truck 1', calendarId: 'cal-1' },
        { id: 'd2', name: 'Truck 2', calendarId: 'cal-2' },
      ],
      '/geofences': [{ id: 'g1', name: 'Depot', calendarId: 'cal-1' }],
      '/notifications': [
        { id: 'n1', type: 'geofenceEnter', description: '', calendarId: 'cal-1' },
        { id: 'n2', type: 'alarm', description: 'Night alarms', calendarId: 'cal-1' },
      ],
    }
    vi.spyOn(api, 'get').mockImplementation(async (path: string) => {
      if (path === '/reports/schedules') throw new Error('forbidden')
      return { items: data[path] ?? [] }
    })
    const refs = await findCalendarReferences('cal-1', (n) => n.description || n.type)
    expect(refs).toEqual({ devices: ['Truck 1'], geofences: ['Depot'], notifications: ['geofenceEnter', 'Night alarms'], schedules: [] })
    expect(referenceCount(refs)).toBe(4)
  })

  it('shortens long name lists', () => {
    expect(joinNames(['a', 'b'], (n) => `+${n}`)).toBe('a, b')
    expect(joinNames(['a', 'b', 'c', 'd'], (n) => `+${n}`, 2)).toBe('a, b +2')
  })
})
