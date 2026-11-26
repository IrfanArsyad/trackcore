import type { ConnectionStatus, Device, Position } from '@/shared/api/types'
import { alarmOf, type MarkerState, type Motion } from '@/shared/status/status'
import { trackedAddress, trackedConnection, trackedMarker, trackedMotion } from './tracked'

/** Pure fleet list model: row building, filtering, sorting (TC-07-004). */

export type StatusFilter = 'all' | 'moving' | 'idle' | 'stationary' | 'offline' | 'alarm' | 'favorites'
export type SortKey = 'name' | 'lastUpdate' | 'speed' | 'status'

export const STATUS_FILTERS: StatusFilter[] = ['all', 'moving', 'idle', 'stationary', 'offline', 'alarm', 'favorites']
export const SORT_KEYS: SortKey[] = ['name', 'lastUpdate', 'speed', 'status']

export interface FleetRow {
  id: string
  device: Device
  position: Position | undefined
  motion: Motion | null
  connection: ConnectionStatus
  alarm: string | null
  marker: MarkerState
  /** epoch ms of the most recent communication / fix (0 = never). */
  lastUpdate: number
  speed: number
  /** Lower-cased haystack for search. */
  haystack: string
}

function ts(v: string | null | undefined): number {
  if (!v) return 0
  const n = Date.parse(v)
  return Number.isNaN(n) ? 0 : n
}

export function driverOf(d: Device, p?: Position): string {
  const a = p?.attributes ?? {}
  const v = a.driverName ?? a.driverUniqueId ?? d.attributes?.driverName ?? d.contact
  return typeof v === 'string' ? v : ''
}

export function buildRow(d: Device, p: Position | undefined): FleetRow {
  const lastUpdate = Math.max(ts(d.lastUpdate), ts(p?.serverTime), ts(p?.fixTime))
  return {
    id: d.id,
    device: d,
    position: p,
    motion: trackedMotion(d, p),
    connection: trackedConnection(d),
    alarm: alarmOf(p),
    marker: trackedMarker(d, p),
    lastUpdate,
    speed: p?.speed ?? 0,
    haystack: [d.name, d.uniqueId, d.model, d.contact, d.phone, trackedAddress(d, p), driverOf(d, p)].filter(Boolean).join(' ').toLowerCase(),
  }
}

export function buildRows(devices: Iterable<Device>, positions: Map<string, Position>): FleetRow[] {
  const out: FleetRow[] = []
  for (const d of devices) out.push(buildRow(d, positions.get(d.id)))
  return out
}

export function matchesStatus(r: FleetRow, s: StatusFilter, favorites: Set<string>): boolean {
  switch (s) {
    case 'all':
      return true
    case 'moving':
    case 'idle':
    case 'stationary':
      return r.motion === s
    case 'offline':
      return r.connection === 'offline'
    case 'alarm':
      return !!r.alarm
    case 'favorites':
      return favorites.has(r.id)
  }
}

export function filterRows(rows: FleetRow[], query: string, status: StatusFilter, favorites: Set<string>): FleetRow[] {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean)
  if (!terms.length && status === 'all') return rows
  return rows.filter((r) => matchesStatus(r, status, favorites) && terms.every((t) => r.haystack.includes(t)))
}

const STATUS_RANK: Record<MarkerState, number> = { alarm: 0, moving: 1, idle: 2, stationary: 3, offline: 4 }

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

export function sortRows(rows: FleetRow[], key: SortKey, favoritesFirst?: Set<string>): FleetRow[] {
  const byName = (a: FleetRow, b: FleetRow) => collator.compare(a.device.name, b.device.name)
  const cmp: Record<SortKey, (a: FleetRow, b: FleetRow) => number> = {
    name: byName,
    lastUpdate: (a, b) => b.lastUpdate - a.lastUpdate || byName(a, b),
    speed: (a, b) => b.speed - a.speed || byName(a, b),
    status: (a, b) => STATUS_RANK[a.marker] - STATUS_RANK[b.marker] || (a.position ? 0 : 1) - (b.position ? 0 : 1) || byName(a, b),
  }
  const c = cmp[key]
  const fav = favoritesFirst
  return [...rows].sort(fav?.size ? (a, b) => Number(fav.has(b.id)) - Number(fav.has(a.id)) || c(a, b) : c)
}

// ------------------------------------------------------------ sensors

export type SensorKind = 'speed' | 'boolean' | 'percent' | 'voltage' | 'volume' | 'temperature' | 'count' | 'distance' | 'duration' | 'text'

export interface Sensor {
  key: string
  kind: SensorKind
  value: number | boolean | string
}

const SENSOR_SPEC: [string, SensorKind][] = [
  ['ignition', 'boolean'],
  ['motion', 'boolean'],
  ['batteryLevel', 'percent'],
  ['battery', 'voltage'],
  ['power', 'voltage'],
  ['fuel', 'volume'],
  ['fuelLevel', 'percent'],
  ['temp1', 'temperature'],
  ['deviceTemp', 'temperature'],
  ['coolantTemp', 'temperature'],
  ['sat', 'count'],
  ['rssi', 'count'],
  ['hours', 'duration'],
  ['rpm', 'count'],
  ['door', 'boolean'],
  ['blocked', 'boolean'],
  ['charge', 'boolean'],
]

/** Known live sensor values from a position (typed for formatting). */
export function sensorsOf(p: Position | undefined): Sensor[] {
  if (!p) return []
  const a = p.attributes ?? {}
  const out: Sensor[] = [{ key: 'speed', kind: 'speed', value: p.speed ?? 0 }]
  for (const [key, kind] of SENSOR_SPEC) {
    const v = a[key]
    if (v === undefined || v === null || v === '') continue
    if (kind === 'boolean') {
      if (typeof v === 'boolean') out.push({ key, kind, value: v })
      continue
    }
    const n = typeof v === 'number' ? v : Number(v)
    if (!Number.isFinite(n)) continue
    // upstream `hours` is milliseconds of engine time
    out.push({ key, kind, value: key === 'hours' ? n / 1000 : n })
  }
  const odo = typeof a.odometer === 'number' ? a.odometer : p.totalDistance
  if (typeof odo === 'number' && odo > 0) out.push({ key: 'odometer', kind: 'distance', value: odo })
  return out
}
