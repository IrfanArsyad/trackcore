import type { Query } from '@/shared/api/client'
import type { Column } from '@/shared/ui/types'
import { describeEvent, eventTypeLabel } from '@/modules/events/eventTypes'
import { markerKey, type CombinedEvent } from './combined'

/** Report kinds served by `GET /reports/{kind}` (TC-21). */
export const REPORT_KINDS = ['combined', 'route', 'positions', 'events', 'trips', 'stops', 'summary', 'geofences', 'chart', 'statistics', 'drivers', 'maintenance'] as const
export type ReportKind = (typeof REPORT_KINDS)[number]
export type ReportFormat = 'json' | 'csv' | 'xlsx'
export const SCHEDULE_EVERY = ['daily', 'weekly', 'monthly'] as const

export type Row = Record<string, unknown>

export interface ReportFilters {
  kind: ReportKind
  deviceIds: string[]
  /** Groups (nested subgroups included server side); upstream `groupId` repeats. */
  groupIds: string[]
  from: string
  to: string
  timezone: string
  types: string[]
  keys: string[]
  /** Summary only: split per local day. */
  daily?: boolean
  /** Geofences report: only these geofences are reported (required, upstream semantics). */
  geofenceIds?: string[]
}

/** Every report kind (statistics included) needs at least one deviceId or groupId. */
export function needsTarget(_kind: ReportKind): boolean {
  return true
}

export function filtersValid(f: ReportFilters): boolean {
  if (!f.from || !f.to || Date.parse(f.from) >= Date.parse(f.to)) return false
  if (needsTarget(f.kind) && !f.deviceIds.length && !f.groupIds.length) return false
  if (f.kind === 'chart' && !f.keys.length) return false
  if (f.kind === 'geofences' && !f.geofenceIds?.length) return false
  return true
}

/**
 * Query string for `GET /reports/{kind}` (`deviceId`/`groupId`/`type`/`keys`
 * repeat-or-comma; the API client comma-joins arrays).
 */
export function reportQuery(f: ReportFilters, format: ReportFormat = 'json'): Query {
  const q: Query = { from: f.from, to: f.to, timezone: f.timezone, format }
  if (f.deviceIds.length) q.deviceId = [...f.deviceIds]
  if (f.groupIds.length) q.groupId = [...f.groupIds]
  if (f.kind === 'events' && f.types.length) q.type = [...f.types]
  if (f.kind === 'chart' && f.keys.length) q.keys = [...f.keys]
  if (f.kind === 'summary' && f.daily) q.daily = true
  if (f.kind === 'geofences' && f.geofenceIds?.length) q.geofenceId = [...f.geofenceIds]
  return q
}

/**
 * Wire `FiltersInput` for `POST /reports/jobs` and schedules
 * (`{deviceIds, groupIds, from, to, period, timezone, types, alarms, geofenceIds, driverIds, keys, daily}`;
 * unknown fields are rejected by the server).
 */
export interface FiltersInput {
  deviceIds?: string[]
  groupIds?: string[]
  from?: string
  to?: string
  timezone?: string
  types?: string[]
  keys?: string[]
  daily?: boolean
  geofenceIds?: string[]
}

function targetFilters(f: Pick<ReportFilters, 'kind' | 'deviceIds' | 'groupIds' | 'types' | 'keys' | 'daily' | 'geofenceIds'>): FiltersInput {
  const out: FiltersInput = {}
  if (f.deviceIds.length) out.deviceIds = [...f.deviceIds]
  if (f.groupIds.length) out.groupIds = [...f.groupIds]
  if (f.kind === 'events' && f.types.length) out.types = [...f.types]
  if (f.kind === 'chart' && f.keys.length) out.keys = [...f.keys]
  if (f.kind === 'summary' && f.daily) out.daily = true
  if (f.kind === 'geofences' && f.geofenceIds?.length) out.geofenceIds = [...f.geofenceIds]
  return out
}

/** Filters for a background job (absolute range). */
export function jobFilters(f: ReportFilters): FiltersInput {
  return { ...targetFilters(f), from: f.from, to: f.to, timezone: f.timezone }
}

/** Filters for a schedule (the server computes the period; from/to/period must be empty). */
export function scheduleFilters(f: Pick<ReportFilters, 'kind' | 'deviceIds' | 'groupIds' | 'types' | 'keys' | 'daily' | 'timezone' | 'geofenceIds'>): FiltersInput {
  return { ...targetFilters(f), timezone: f.timezone }
}

/**
 * Normalises the `{kind, from, to, timezone, items}` envelope to flat rows.
 * `combined` items (`{deviceId, deviceName, route, events, positions}`) are
 * flattened to their events (with the map `markerKey` and the event
 * position's coordinates, speed and address); `chart` items (`{deviceId, deviceName, key,
 * points:[{t, v}]}`) to one row per point.
 */
export function normalizeRows(raw: unknown, kind: ReportKind): Row[] {
  let rows: Row[] = []
  if (Array.isArray(raw)) rows = raw as Row[]
  else if (raw && typeof raw === 'object') {
    const o = raw as Record<string, unknown>
    if (Array.isArray(o.items)) rows = o.items as Row[]
    else if (Array.isArray(o.rows)) rows = o.rows as Row[]
    else rows = [o]
  }
  if (kind === 'combined') {
    const flat: Row[] = []
    for (const r of rows) {
      if (Array.isArray(r.events)) {
        const byId = new Map((Array.isArray(r.positions) ? (r.positions as Row[]) : []).map((p) => [p.id, p]))
        ;(r.events as Row[]).forEach((e, i) => {
          const p = byId.get(e.positionId)
          const at = p
            ? {
                latitude: p.latitude,
                longitude: p.longitude,
                speed: p.speed,
                address: p.address,
              }
            : {}
          flat.push({
            deviceId: r.deviceId,
            deviceName: r.deviceName,
            ...at,
            ...e,
            markerKey: markerKey(String(r.deviceId), e as unknown as CombinedEvent, i),
          })
        })
      } else if (r.type && r.eventTime) flat.push(r)
    }
    return flat
  }
  if (kind === 'chart') {
    const flat: Row[] = []
    for (const r of rows) {
      if (!Array.isArray(r.points)) continue
      for (const p of r.points as Row[])
        flat.push({
          deviceId: r.deviceId,
          deviceName: r.deviceName,
          key: r.key,
          t: p.t,
          v: p.v,
        })
    }
    return flat
  }
  return rows.filter((r) => r && typeof r === 'object')
}

export function pick(r: Row, ...keys: string[]): unknown {
  for (const k of keys) {
    const v = r[k] ?? (r.attributes as Row | undefined)?.[k]
    if (v !== undefined && v !== null && v !== '') return v
  }
  return undefined
}
const num = (r: Row, ...k: string[]): number | undefined => {
  const v = pick(r, ...k)
  const n = typeof v === 'number' ? v : typeof v === 'string' && v.trim() !== '' ? Number(v) : NaN
  return Number.isFinite(n) ? n : undefined
}
const str = (r: Row, ...k: string[]): string => {
  const v = pick(r, ...k)
  return v === undefined ? '' : String(v)
}
const time = (r: Row, ...k: string[]) => {
  const v = str(r, ...k)
  const ts = Date.parse(v)
  return Number.isNaN(ts) ? undefined : ts
}

export interface ColumnCtx {
  t: (k: string, n?: Record<string, unknown>) => string
  te: (k: string) => boolean
  dateTime: (v: string) => string
  speed: (ms: number | undefined) => string
  distance: (m: number | undefined) => string
  /** Odometer reading in the preferred unit (falls back to distance); 0/missing is always shown as "–". */
  odometer?: (m: number | undefined) => string
  duration: (s: number | undefined) => string
  volume: (l: number | undefined) => string
  number: (v: number | undefined, d?: number) => string
  coords: (lat: number, lon: number) => string
  name: (kind: 'devices' | 'geofences' | 'drivers' | 'maintenance', id: string) => string
  /** Maintenance values in the item's unit (distance m, hours ms, date epoch s, raw attribute). */
  maintenanceValue?: (type: string, v: number | undefined) => string
  /** Chart report values in the user's units (SI → speed/distance/volume preference). */
  chartValue?: (key: string, v: number | undefined) => string
  /** Display label of a chart key. */
  chartKey?: (key: string) => string
}

type Col = Column<Row>

function deviceCol(c: ColumnCtx): Col {
  const v = (r: Row) => str(r, 'deviceName') || c.name('devices', str(r, 'deviceId')) || str(r, 'deviceId') || '–'
  return {
    key: 'deviceId',
    label: c.t('common.device'),
    sortable: true,
    nowrap: true,
    format: v,
    sortValue: v,
  }
}
function timeCol(c: ColumnCtx, key: string, label: string, ...alt: string[]): Col {
  return {
    key,
    label,
    sortable: true,
    nowrap: true,
    sortValue: (r) => time(r, key, ...alt),
    format: (r) => (str(r, key, ...alt) ? c.dateTime(str(r, key, ...alt)) : '–'),
  }
}
function numCol(key: string, label: string, f: (n: number | undefined) => string, alt: string[] = [], hide = false): Col {
  return {
    key,
    label,
    sortable: true,
    align: 'right',
    sortValue: (r) => num(r, key, ...alt),
    format: (r) => f(num(r, key, ...alt)),
    hideOnMobile: hide,
  }
}
/**
 * Summary average speed is distance / engine hours (upstream); without an
 * `hours` accumulator the server reports 0, which is shown as unknown.
 */
export function summaryAverageSpeed(r: Row): number | undefined {
  const v = num(r, 'averageSpeed')
  if (v === undefined) return undefined
  if (v === 0 && (num(r, 'distance') ?? 0) > 0 && !(num(r, 'engineHours') ?? 0)) return undefined
  return v
}

/** Devices without an odometer report 0: shown as unknown, like the trips page. */
function odometerFormat(c: ColumnCtx): (n: number | undefined) => string {
  return (n) => (n ? (c.odometer ?? c.distance)(n) : '–')
}

function summaryAverageSpeedCol(c: ColumnCtx): Col {
  return {
    key: 'averageSpeed',
    label: c.t('reports.averageSpeed'),
    sortable: true,
    align: 'right',
    sortValue: (r) => summaryAverageSpeed(r),
    format: (r) => c.speed(summaryAverageSpeed(r)),
    hideOnMobile: true,
  }
}

function textCol(key: string, label: string, alt: string[] = [], hide = false): Col {
  return {
    key,
    label,
    sortable: true,
    sortValue: (r) => str(r, key, ...alt),
    format: (r) => str(r, key, ...alt) || '–',
    hideOnMobile: hide,
  }
}

export function knownColumns(kind: ReportKind, c: ColumnCtx, _keys: string[] = []): Col[] {
  const t = c.t
  switch (kind) {
    case 'route':
    case 'positions':
      return [
        timeCol(c, 'fixTime', t('common.time'), 'deviceTime', 'serverTime'),
        deviceCol(c),
        {
          key: 'latitude',
          label: t('reports.coordinates'),
          format: (r) => {
            const lat = num(r, 'latitude', 'lat')
            const lon = num(r, 'longitude', 'lon')
            return lat !== undefined && lon !== undefined ? c.coords(lat, lon) : '–'
          },
        },
        numCol('speed', t('common.speed'), c.speed),
        numCol('course', t('common.course'), (n) => (n === undefined ? '–' : `${Math.round(n)}°`), [], true),
        numCol('altitude', t('common.altitude'), (n) => (n === undefined ? '–' : `${c.number(n, 0)} m`), [], true),
        textCol('address', t('common.address'), [], true),
      ]
    case 'combined':
      return [
        ...knownColumns('events', c),
        {
          key: 'latitude',
          label: t('reports.coordinates'),
          hideOnMobile: true,
          format: (r) => {
            const lat = num(r, 'latitude')
            const lon = num(r, 'longitude')
            return lat !== undefined && lon !== undefined ? c.coords(lat, lon) : '–'
          },
        },
        textCol('address', t('common.address'), [], true),
      ]
    case 'events':
      return [
        timeCol(c, 'eventTime', t('common.time')),
        deviceCol(c),
        {
          key: 'type',
          label: t('common.type'),
          sortable: true,
          format: (r) => eventTypeLabel(str(r, 'type'), c),
        },
        {
          key: 'details',
          label: t('common.details'),
          hideOnMobile: true,
          format: (r) =>
            describeEvent(
              {
                type: str(r, 'type'),
                geofenceId: str(r, 'geofenceId') || null,
                maintenanceId: str(r, 'maintenanceId') || null,
                attributes: (r.attributes as Row) ?? {},
              },
              {
                t: c.t,
                te: c.te,
                speed: (v) => c.speed(v),
                geofenceName: (id) => c.name('geofences', id),
                maintenanceName: (id) => c.name('maintenance', id),
              },
            ) || '–',
        },
      ]
    case 'trips':
      return [
        deviceCol(c),
        timeCol(c, 'startTime', t('reports.start')),
        timeCol(c, 'endTime', t('reports.end')),
        numCol('distance', t('common.distance'), c.distance),
        numCol('duration', t('common.duration'), c.duration),
        numCol('averageSpeed', t('reports.averageSpeed'), c.speed, [], true),
        numCol('maxSpeed', t('reports.maxSpeed'), c.speed),
        numCol('spentFuel', t('reports.spentFuel'), c.volume, [], true),
        textCol('startAddress', t('reports.from'), [], true),
        textCol('endAddress', t('reports.to'), [], true),
        textCol('driverName', t('reports.driver'), ['driverUniqueId'], true),
      ]
    case 'stops':
      return [
        deviceCol(c),
        timeCol(c, 'startTime', t('reports.start')),
        timeCol(c, 'endTime', t('reports.end')),
        numCol('duration', t('common.duration'), c.duration),
        textCol('address', t('common.address')),
        numCol('engineHours', t('reports.engineHours'), c.duration, [], true),
        numCol('spentFuel', t('reports.spentFuel'), c.volume, [], true),
      ]
    case 'summary':
      return [
        deviceCol(c),
        timeCol(c, 'startTime', t('reports.start')),
        timeCol(c, 'endTime', t('reports.end')),
        numCol('distance', t('common.distance'), c.distance),
        summaryAverageSpeedCol(c),
        numCol('maxSpeed', t('reports.maxSpeed'), c.speed),
        numCol('engineHours', t('reports.engineHours'), c.duration, [], true),
        numCol('spentFuel', t('reports.spentFuel'), c.volume, [], true),
        numCol('startOdometer', t('reports.startOdometer'), odometerFormat(c), [], true),
        numCol('endOdometer', t('reports.endOdometer'), odometerFormat(c), [], true),
      ]
    case 'geofences':
      return [
        deviceCol(c),
        {
          key: 'geofenceId',
          label: t('reports.geofence'),
          sortable: true,
          format: (r) => str(r, 'geofenceName') || c.name('geofences', str(r, 'geofenceId')) || str(r, 'geofenceId') || '–',
        },
        timeCol(c, 'startTime', t('reports.enter')),
        timeCol(c, 'endTime', t('reports.exit')),
        numCol('duration', t('common.duration'), c.duration),
      ]
    case 'statistics':
      return [
        deviceCol(c),
        numCol('positions', t('reports.positionCount'), (n) => c.number(n, 0)),
        numCol('distance', t('common.distance'), c.distance),
        numCol('maxSpeed', t('reports.maxSpeed'), c.speed, [], true),
        numCol('averageSpeed', t('reports.averageSpeed'), c.speed, [], true),
        numCol('trips', t('reports.tripCount'), (n) => c.number(n, 0)),
        numCol('drivingTime', t('reports.drivingTime'), c.duration, [], true),
        numCol('stops', t('reports.stopCount'), (n) => c.number(n, 0), [], true),
        numCol('stopTime', t('reports.stopTime'), c.duration, [], true),
        numCol('events', t('reports.eventCount'), (n) => c.number(n, 0)),
        timeCol(c, 'firstFix', t('reports.firstFix')),
        timeCol(c, 'lastFix', t('reports.lastFix')),
      ]
    case 'drivers':
      return [
        {
          key: 'driverName',
          label: t('reports.driver'),
          sortable: true,
          format: (r) => str(r, 'driverName') || c.name('drivers', str(r, 'driverId')) || str(r, 'driverUniqueId', 'uniqueId') || '–',
        },
        textCol('driverUniqueId', t('reports.driverId'), ['uniqueId'], true),
        {
          key: 'devices',
          label: t('common.devices'),
          hideOnMobile: true,
          format: (r) => (Array.isArray(r.devices) ? (r.devices as string[]).map((d) => c.name('devices', d) || d).join(', ') : '') || '–',
        },
        numCol('trips', t('reports.tripCount'), (n) => c.number(n, 0)),
        numCol('distance', t('common.distance'), c.distance),
        numCol('duration', t('common.duration'), c.duration),
        numCol('averageSpeed', t('reports.averageSpeed'), c.speed, [], true),
        numCol('maxSpeed', t('reports.maxSpeed'), c.speed, [], true),
        numCol('spentFuel', t('reports.spentFuel'), c.volume, [], true),
      ]
    case 'maintenance': {
      const mv = (r: Row, k: string) => (c.maintenanceValue ? c.maintenanceValue(str(r, 'type'), num(r, k)) : c.number(num(r, k), 2))
      return [
        deviceCol(c),
        {
          key: 'maintenanceId',
          label: t('reports.maintenance'),
          sortable: true,
          format: (r) => str(r, 'name', 'maintenanceName') || c.name('maintenance', str(r, 'maintenanceId')) || '–',
        },
        textCol('type', t('common.type'), [], true),
        {
          key: 'current',
          label: t('reports.currentValue'),
          align: 'right',
          format: (r) => mv(r, 'current'),
        },
        {
          key: 'nextDue',
          label: t('reports.nextDue'),
          align: 'right',
          format: (r) => mv(r, 'nextDue'),
        },
        {
          key: 'remaining',
          label: t('reports.remaining'),
          align: 'right',
          sortable: true,
          sortValue: (r) => num(r, 'remaining'),
          format: (r) => mv(r, 'remaining'),
        },
        {
          key: 'dueSoon',
          label: t('common.status'),
          format: (r) => (r.dueSoon === true ? t('reports.dueSoon') : t('reports.notDue')),
        },
        numCol('events', t('reports.eventCount'), (n) => c.number(n, 0), [], true),
      ]
    }
    case 'chart':
      return [
        timeCol(c, 't', t('common.time')),
        deviceCol(c),
        {
          key: 'key',
          label: t('reports.keys'),
          sortable: true,
          sortValue: (r) => str(r, 'key'),
          format: (r) => (c.chartKey ? c.chartKey(str(r, 'key')) : str(r, 'key')) || '–',
        },
        {
          key: 'v',
          label: t('common.value'),
          sortable: true,
          align: 'right',
          sortValue: (r) => num(r, 'v'),
          format: (r) => (c.chartValue ? c.chartValue(str(r, 'key'), num(r, 'v')) : c.number(num(r, 'v'), 3)),
        },
      ]
  }
}

/** Columns derived from the payload itself (unknown kinds / unexpected shapes). */
export function genericColumns(rows: Row[]): Col[] {
  const keys: string[] = []
  for (const r of rows.slice(0, 20)) for (const k of Object.keys(r)) if (!keys.includes(k) && (typeof r[k] !== 'object' || r[k] === null)) keys.push(k)
  return keys
    .filter((k) => k !== 'tenantId')
    .slice(0, 10)
    .map((k) => textCol(k, k))
}

/** Known columns when the rows look like the documented shape, else generic. */
export function columnsFor(kind: ReportKind, rows: Row[], c: ColumnCtx, keys: string[] = []): Col[] {
  const known = knownColumns(kind, c, keys)
  if (!rows.length) return known
  const sample = rows.slice(0, 10)
  const hits = known.filter((col) => sample.some((r) => r[col.key] !== undefined || (r.attributes as Row | undefined)?.[col.key] !== undefined)).length
  return hits >= Math.min(2, known.length) ? known : genericColumns(rows)
}

export interface ChartSeriesData {
  /** Display name: "key" (single device) or "device · key". */
  key: string
  /** Telemetry key as requested. */
  rawKey: string
  /** Device name when several devices are charted, else ''. */
  device: string
  data: [number, number | null][]
}

export interface ChartData {
  times: number[]
  series: ChartSeriesData[]
}

/**
 * Chart series from flattened chart rows (`{deviceId, deviceName, key, t, v}`):
 * one line per device and key, named "key" (single device) or "device · key".
 */
export function chartSeries(rows: Row[], keys: string[] = []): ChartData {
  const devices = new Set(rows.map((r) => str(r, 'deviceId')))
  const groups = new Map<string, ChartSeriesData>()
  const times = new Set<number>()
  for (const r of rows) {
    const ts = time(r, 't')
    if (ts === undefined) continue
    const k = str(r, 'key')
    if (keys.length && !keys.includes(k)) continue
    const id = `${str(r, 'deviceId')}|${k}`
    const device = devices.size > 1 ? str(r, 'deviceName') || str(r, 'deviceId') : ''
    const name = device ? `${device} · ${k}` : k
    if (!groups.has(id)) groups.set(id, { key: name, rawKey: k, device, data: [] })
    groups.get(id)!.data.push([ts, num(r, 'v') ?? null])
    times.add(ts)
  }
  const series = [...groups.values()].map((s) => ({
    ...s,
    data: s.data.sort((a, b) => a[0] - b[0]),
  }))
  return { times: [...times].sort((a, b) => a - b), series }
}
