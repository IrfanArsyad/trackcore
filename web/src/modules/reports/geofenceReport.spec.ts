import { describe, expect, it } from 'vitest'
import { filtersValid, jobFilters, reportQuery, scheduleFilters, summaryAverageSpeed, type ReportFilters } from './reportDefs'

const base: ReportFilters = {
  kind: 'geofences',
  deviceIds: ['d1'],
  groupId: null,
  from: '2026-11-25T00:00:00Z',
  to: '2026-11-26T00:00:00Z',
  timezone: 'Asia/Jakarta',
  types: [],
  keys: [],
  geofenceIds: [],
}

describe('geofence report (upstream semantics: only listed geofences)', () => {
  it('requires at least one geofence', () => {
    expect(filtersValid(base)).toBe(false)
    expect(filtersValid({ ...base, geofenceIds: ['g1'] })).toBe(true)
    expect(filtersValid({ ...base, kind: 'summary' })).toBe(true)
  })

  it('sends geofenceId on the query, jobs and schedules', () => {
    const f = { ...base, geofenceIds: ['g1', 'g2'] }
    expect(reportQuery(f).geofenceId).toEqual(['g1', 'g2'])
    expect(jobFilters(f).geofenceIds).toEqual(['g1', 'g2'])
    expect(scheduleFilters(f).geofenceIds).toEqual(['g1', 'g2'])
    expect(reportQuery({ ...f, kind: 'trips' }).geofenceId).toBeUndefined()
  })
})

describe('summary average speed', () => {
  it('is unknown when the server reports 0 without an hours accumulator', () => {
    expect(summaryAverageSpeed({ averageSpeed: 0, distance: 1200, engineHours: 0 })).toBeUndefined()
    expect(summaryAverageSpeed({ averageSpeed: 0, distance: 0, engineHours: 0 })).toBe(0)
    expect(summaryAverageSpeed({ averageSpeed: 8.5, distance: 1200, engineHours: 3600 })).toBe(8.5)
  })
})
