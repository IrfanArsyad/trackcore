import { describe, expect, it } from 'vitest'
import { i18n } from '@/shared/i18n'
import { buildQuery } from '@/shared/api/client'
import { REPORT_KINDS, chartSeries, columnsFor, filtersValid, jobFilters, knownColumns, normalizeRows, reportQuery, scheduleFilters, type ColumnCtx, type ReportFilters } from './reportDefs'
import { chartKeysFromRegistry } from './sensors'
import { invalidRecipients, jobState, parseRecipients } from './jobs'

const base: ReportFilters = {
  kind: 'summary',
  deviceIds: ['d1', 'd2'],
  groupIds: [],
  from: '2026-01-01T00:00:00Z',
  to: '2026-01-02T00:00:00Z',
  timezone: 'Asia/Jakarta',
  types: ['alarm'],
  keys: ['fuel'],
}

const ctx: ColumnCtx = {
  t: (k, n) => (n ? i18n.global.t(k, n) : i18n.global.t(k)),
  te: (k) => i18n.global.te(k),
  dateTime: (v) => `DT(${v})`,
  speed: (v) => (v === undefined ? '–' : `${v} m/s`),
  distance: (v) => (v === undefined ? '–' : `${v} m`),
  duration: (v) => (v === undefined ? '–' : `${v} s`),
  volume: (v) => (v === undefined ? '–' : `${v} L`),
  number: (v) => (v === undefined ? '–' : String(v)),
  coords: (a, b) => `${a},${b}`,
  name: (k, id) => (k === 'devices' && id === 'd1' ? 'Truck' : ''),
}

describe('report query', () => {
  it('serialises filters with comma-joined device ids', () => {
    const q = reportQuery(base, 'csv')
    expect(buildQuery(q)).toBe('?from=2026-01-01T00%3A00%3A00Z&to=2026-01-02T00%3A00%3A00Z&timezone=Asia%2FJakarta&format=csv&deviceId=d1%2Cd2')
  })
  it('adds event types and chart keys only for their kinds', () => {
    expect(reportQuery({ ...base, kind: 'events' }).type).toEqual(['alarm'])
    expect(reportQuery(base).type).toBeUndefined()
    expect(reportQuery({ ...base, kind: 'chart' }).keys).toEqual(['fuel'])
  })
  it('keeps targets for statistics (per-device on the server)', () => {
    const q = reportQuery({ ...base, kind: 'statistics', groupIds: ['g', 'h'] })
    expect(q.deviceId).toEqual(['d1', 'd2'])
    expect(q.groupId).toEqual(['g', 'h'])
  })
  it('adds daily only for summary', () => {
    expect(reportQuery({ ...base, daily: true }).daily).toBe(true)
    expect(reportQuery({ ...base, kind: 'trips', daily: true }).daily).toBeUndefined()
  })
  it('builds FiltersInput for jobs (deviceIds/groupIds/types/keys)', () => {
    expect(jobFilters({ ...base, kind: 'events', groupIds: ['g'] })).toEqual({
      deviceIds: ['d1', 'd2'],
      groupIds: ['g'],
      types: ['alarm'],
      from: base.from,
      to: base.to,
      timezone: 'Asia/Jakarta',
    })
    expect(jobFilters(base)).not.toHaveProperty('deviceId')
    expect(jobFilters(base)).not.toHaveProperty('format')
  })
  it('schedule filters never carry a range', () => {
    const f = scheduleFilters({ ...base, kind: 'summary', daily: true })
    expect(f).toEqual({ deviceIds: ['d1', 'd2'], daily: true, timezone: 'Asia/Jakarta' })
  })
  it('validates target, range and chart keys', () => {
    expect(filtersValid(base)).toBe(true)
    expect(filtersValid({ ...base, deviceIds: [] })).toBe(false)
    expect(filtersValid({ ...base, deviceIds: [], groupIds: ['g'] })).toBe(true)
    expect(filtersValid({ ...base, kind: 'statistics', deviceIds: [] })).toBe(false)
    expect(filtersValid({ ...base, from: base.to })).toBe(false)
    expect(filtersValid({ ...base, kind: 'chart', keys: [] })).toBe(false)
  })
})

describe('report rows and columns', () => {
  it('reads the {kind, from, to, timezone, items} envelope', () => {
    expect(normalizeRows({ kind: 'summary', from: 'a', to: 'b', timezone: 'UTC', items: [{ deviceId: 'd1' }] }, 'summary')).toEqual([{ deviceId: 'd1' }])
  })
  it('normalises arrays, {items} and single objects', () => {
    expect(normalizeRows([{ a: 1 }], 'summary')).toHaveLength(1)
    expect(normalizeRows({ items: [{ a: 1 }, { a: 2 }] }, 'summary')).toHaveLength(2)
    expect(normalizeRows({ a: 1 }, 'summary')).toEqual([{ a: 1 }])
    expect(normalizeRows(null, 'summary')).toEqual([])
  })
  it('flattens combined reports to device events', () => {
    const rows = normalizeRows({ items: [{ deviceId: 'd1', deviceName: 'Bus', route: [[106.7, -6.2]], positions: [], events: [{ id: 'e', type: 'alarm', eventTime: 'x' }] }] }, 'combined')
    expect(rows).toEqual([{ deviceId: 'd1', deviceName: 'Bus', id: 'e', type: 'alarm', eventTime: 'x', markerKey: 'e' }])
  })
  it('defines columns for every kind', () => {
    for (const k of REPORT_KINDS) expect(knownColumns(k, ctx, ['fuel']).length).toBeGreaterThan(1)
  })
  it('formats summary rows with units and device names', () => {
    const cols = columnsFor('summary', [{ deviceId: 'd1', distance: 1200, maxSpeed: 20 }], ctx)
    const row = { deviceId: 'd1', distance: 1200, maxSpeed: 20 }
    expect(cols.find((c) => c.key === 'deviceId')?.format?.(row)).toBe('Truck')
    expect(cols.find((c) => c.key === 'distance')?.format?.(row)).toBe('1200 m')
    expect(cols.find((c) => c.key === 'maxSpeed')?.format?.(row)).toBe('20 m/s')
    // no odometer (0) is unknown, like the trips page
    const odo = columnsFor('summary', [{ deviceId: 'd1', startOdometer: 0, endOdometer: 5000 }], { ...ctx, odometer: (v) => `ODO(${v})` })
    expect(odo.find((c) => c.key === 'startOdometer')?.format?.({ startOdometer: 0 })).toBe('–')
    expect(odo.find((c) => c.key === 'endOdometer')?.format?.({ endOdometer: 5000 })).toBe('ODO(5000)')
  })
  it('falls back to generic columns for unexpected shapes', () => {
    const cols = columnsFor('summary', [{ foo: 1, bar: 'x', nested: { a: 1 } }], ctx)
    expect(cols.map((c) => c.key)).toEqual(['foo', 'bar'])
  })
  it('flattens chart items and builds one series per device and key', () => {
    const rows = normalizeRows(
      {
        items: [
          { deviceId: 'd1', deviceName: 'Bus', key: 'speed', points: [{ t: '2026-01-01T00:02:00Z', v: 4 }, { t: '2026-01-01T00:01:00Z', v: 3 }] },
          { deviceId: 'd2', deviceName: 'Van', key: 'speed', points: [{ t: '2026-01-01T00:01:00Z', v: 7 }, { t: 'bad', v: 1 }] },
        ],
      },
      'chart',
    )
    expect(rows).toHaveLength(4)
    expect(rows[0]).toEqual({ deviceId: 'd1', deviceName: 'Bus', key: 'speed', t: '2026-01-01T00:02:00Z', v: 4 })
    const d = chartSeries(rows, ['speed'])
    expect(d.series.map((s) => s.key)).toEqual(['Bus · speed', 'Van · speed'])
    expect(d.series[0].data.map((p) => p[1])).toEqual([3, 4])
    expect(d.times).toHaveLength(2)
    expect(chartSeries(rows.filter((r) => r.deviceId === 'd1')).series[0].key).toBe('speed')
  })
  it('formats statistics and maintenance rows', () => {
    const stat = { deviceId: 'd1', deviceName: 'Bus', positions: 959, distance: 1000, trips: 26, events: 105 }
    const cols = columnsFor('statistics', [stat], ctx)
    expect(cols.find((c) => c.key === 'positions')?.format?.(stat)).toBe('959')
    expect(cols.find((c) => c.key === 'deviceId')?.format?.(stat)).toBe('Bus')
    const m = { deviceId: 'd1', name: 'Oil', type: 'totalDistance', current: 476983, nextDue: 500000, remaining: 23017, dueSoon: false, events: 0 }
    const mc = columnsFor('maintenance', [m], { ...ctx, maintenanceValue: (ty, v) => `${ty}:${v}` })
    expect(mc.find((c) => c.key === 'nextDue')?.format?.(m)).toBe('totalDistance:500000')
    expect(mc.find((c) => c.key === 'maintenanceId')?.format?.(m)).toBe('Oil')
  })
  it('extracts numeric chart keys from the telemetry registry', () => {
    const keys = chartKeysFromRegistry({ sensors: [{ key: 'fuel', valueType: 'number' }, { key: 'ignition', valueType: 'boolean' }, { key: 'sat', valueType: 'integer' }], families: [] })
    expect(keys).toEqual(['speed', 'altitude', 'course', 'accuracy', 'fuel', 'sat'])
    expect(chartKeysFromRegistry(null)).toEqual(['speed', 'altitude', 'course', 'accuracy'])
  })
})

describe('jobs helpers', () => {
  it('maps job statuses', () => {
    expect(jobState('done')).toBe('done')
    expect(jobState('queued')).toBe('pending')
    expect(jobState('completed')).toBe('done')
    expect(jobState('FAILED')).toBe('failed')
    expect(jobState('running')).toBe('pending')
    expect(jobState(undefined)).toBe('pending')
  })
  it('parses and validates recipients', () => {
    expect(parseRecipients('a@x.io, b@y.io;c@z.io')).toEqual(['a@x.io', 'b@y.io', 'c@z.io'])
    expect(invalidRecipients(['a@x.io', 'nope'])).toEqual(['nope'])
  })
})
