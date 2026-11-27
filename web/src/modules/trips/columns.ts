import type { Stop, Trip } from '@/shared/api/types'
import type { Column } from '@/shared/ui/types'
import type { Formatter } from '@/shared/composables/useFormat'

type T = (k: string) => string

function addr(a: string | null | undefined, lat: number, lon: number, fmt: Formatter): string {
  return a || (Number.isFinite(lat) && Number.isFinite(lon) ? fmt.coords(lat, lon) : '–')
}

/** Odometer readings: 0 means the device reports none (upstream BaseReportItem default). */
function odometer(m: number | null | undefined, fmt: Formatter): string {
  return fmt.odometer(m)
}

export function tripColumns(t: T, fmt: Formatter): Column<Trip>[] {
  return [
    { key: 'startTime', label: t('trips.start'), sortable: true, format: (r) => fmt.dateTime(r.startTime), sortValue: (r) => Date.parse(r.startTime) },
    { key: 'startAddress', label: t('trips.startAddress'), format: (r) => addr(r.startAddress, r.startLat, r.startLon, fmt), hideOnMobile: true },
    { key: 'endTime', label: t('trips.end'), sortable: true, format: (r) => (isOpen(r) ? t('trips.ongoing') : fmt.dateTime(r.endTime)), sortValue: (r) => Date.parse(r.endTime) },
    { key: 'endAddress', label: t('trips.endAddress'), format: (r) => addr(r.endAddress, r.endLat, r.endLon, fmt), hideOnMobile: true },
    { key: 'distance', label: t('common.distance'), sortable: true, align: 'right', format: (r) => fmt.distance(r.distance) },
    { key: 'duration', label: t('common.duration'), sortable: true, align: 'right', format: (r) => fmt.duration(r.duration) },
    { key: 'averageSpeed', label: t('trips.averageSpeed'), sortable: true, align: 'right', format: (r) => fmt.speed(r.averageSpeed), hideOnMobile: true },
    { key: 'maxSpeed', label: t('trips.maxSpeed'), sortable: true, align: 'right', format: (r) => fmt.speed(r.maxSpeed) },
    { key: 'spentFuel', label: t('trips.spentFuel'), align: 'right', format: (r) => fmt.volume(r.spentFuel), hideOnMobile: true },
    { key: 'engineHours', label: t('trips.engineHours'), align: 'right', format: (r) => fmt.duration(r.engineHours), hideOnMobile: true },
    { key: 'startOdometer', label: t('trips.startOdometer'), align: 'right', format: (r) => odometer(r.startOdometer, fmt), hideOnMobile: true },
    { key: 'endOdometer', label: t('trips.endOdometer'), align: 'right', format: (r) => (isOpen(r) ? '–' : odometer(r.endOdometer, fmt)), hideOnMobile: true },
    { key: 'driverName', label: t('trips.driver'), format: (r) => r.driverName || r.driverUniqueId || '–', hideOnMobile: true },
  ]
}

export function stopColumns(t: T, fmt: Formatter): Column<Stop>[] {
  return [
    { key: 'startTime', label: t('trips.start'), sortable: true, format: (r) => fmt.dateTime(r.startTime), sortValue: (r) => Date.parse(r.startTime) },
    { key: 'endTime', label: t('trips.end'), sortable: true, format: (r) => (isOpen(r) ? t('trips.ongoing') : fmt.dateTime(r.endTime)), sortValue: (r) => Date.parse(r.endTime) },
    { key: 'duration', label: t('common.duration'), sortable: true, align: 'right', format: (r) => fmt.duration(r.duration) },
    { key: 'idle', label: t('trips.kind'), format: (r) => (r.idle ? t('trips.idleStop') : t('trips.parked')) },
    { key: 'address', label: t('common.address'), format: (r) => addr(r.address, r.latitude, r.longitude, fmt) },
    { key: 'engineHours', label: t('trips.engineHours'), align: 'right', format: (r) => fmt.duration(r.engineHours), hideOnMobile: true },
    { key: 'spentFuel', label: t('trips.spentFuel'), align: 'right', format: (r) => fmt.volume(r.spentFuel), hideOnMobile: true },
  ]
}

/**
 * `GET /trips/summary` → `{items:[{deviceId, from, to, distance, averageSpeed,
 * maxSpeed, engineHours, spentFuel, startOdometer, endOdometer, trips, stops,
 * drivingDuration, stopDuration, idleDuration, version}]}` (one row per device).
 */
export interface TripSummary {
  distance?: number
  averageSpeed?: number
  maxSpeed?: number
  engineHours?: number
  spentFuel?: number
  trips?: number
  stops?: number
  startOdometer?: number
  endOdometer?: number
  drivingDuration?: number
  stopDuration?: number
  idleDuration?: number
}

/** Merges per-device summary rows (sums; average speed = distance / driving time). */
export function normalizeSummary(raw: unknown): TripSummary | null {
  if (!raw || typeof raw !== 'object') return null
  const list: TripSummary[] = Array.isArray(raw)
    ? (raw as TripSummary[])
    : Array.isArray((raw as { items?: unknown }).items)
      ? (raw as { items: TripSummary[] }).items
      : [raw as TripSummary]
  if (!list.length) return null
  if (list.length === 1) return list[0]
  const sum = (k: keyof TripSummary) => list.reduce((s, x) => s + (Number(x[k]) || 0), 0)
  const distance = sum('distance')
  const driving = sum('drivingDuration')
  return {
    distance,
    drivingDuration: driving,
    stopDuration: sum('stopDuration'),
    idleDuration: sum('idleDuration'),
    averageSpeed: driving > 0 ? distance / driving : 0,
    maxSpeed: Math.max(...list.map((x) => Number(x.maxSpeed) || 0)),
    engineHours: sum('engineHours'),
    spentFuel: sum('spentFuel'),
    trips: sum('trips'),
    stops: sum('stops'),
  }
}

/** The ongoing (not yet closed) trip or stop carries `open: true`. */
export function isOpen(r: object): boolean {
  return (r as { open?: boolean }).open === true
}
