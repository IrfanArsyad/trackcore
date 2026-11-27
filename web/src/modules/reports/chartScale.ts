import type { DistanceUnit, SpeedUnit, VolumeUnit } from '@/shared/api/types'
import { DISTANCE_LABEL, VOLUME_LABEL, convertDistance, convertSpeed, convertVolume } from '@/shared/format/units'

/**
 * Display scales for chart report values. The API returns SI values
 * (speed m/s, distance m, volume l, `hours` ms); the registry
 * (`GET /telemetry/sensors`) names each key's unit. Values are converted to
 * the user's speed/distance/volume units; everything else keeps its unit.
 */
export type ChartQuantity = 'speed' | 'distance' | 'altitude' | 'volume' | 'duration' | 'course' | 'other'

export interface ChartScale {
  quantity: ChartQuantity
  /** Display unit label ('' = unitless). */
  unit: string
  convert: (v: number) => number
  digits: number
}

export interface UnitPrefs {
  speedUnit: SpeedUnit
  distanceUnit: DistanceUnit
  volumeUnit: VolumeUnit
  /** Localised speed unit label (e.g. km/h, km/j). */
  speedLabel: string
}

/** Units of core position fields (not always in the registry). */
export const CORE_UNITS: Record<string, string> = {
  speed: 'm/s',
  altitude: 'm',
  accuracy: 'm',
  course: '°',
  distance: 'm',
  totalDistance: 'm',
  odometer: 'm',
  hours: 'ms',
}

/** Metre-valued keys that stay in metres (heights and precision, not travelled distance). */
const METRE_KEYS = new Set(['altitude', 'accuracy', 'hdop', 'vdop', 'pdop'])

const id = (v: number) => v

export function chartScale(key: string, registryUnit: string | undefined, p: UnitPrefs): ChartScale {
  const unit = (registryUnit || CORE_UNITS[key] || '').trim()
  switch (unit) {
    case 'm/s':
      return { quantity: 'speed', unit: p.speedLabel, convert: (v) => convertSpeed(v, p.speedUnit), digits: 1 }
    case 'km/h':
      return { quantity: 'speed', unit: p.speedLabel, convert: (v) => convertSpeed(v / 3.6, p.speedUnit), digits: 1 }
    case 'm':
      if (METRE_KEYS.has(key)) return { quantity: key === 'altitude' ? 'altitude' : 'other', unit: 'm', convert: id, digits: 0 }
      return { quantity: 'distance', unit: DISTANCE_LABEL[p.distanceUnit], convert: (v) => convertDistance(v, p.distanceUnit), digits: 2 }
    case 'l':
      return { quantity: 'volume', unit: VOLUME_LABEL[p.volumeUnit], convert: (v) => convertVolume(v, p.volumeUnit), digits: 2 }
    case 'ms':
      return { quantity: 'duration', unit: 'h', convert: (v) => v / 3_600_000, digits: 1 }
    case '°':
      return { quantity: key === 'course' ? 'course' : 'other', unit: '°', convert: id, digits: 0 }
    default:
      return { quantity: 'other', unit, convert: id, digits: 3 }
  }
}

/** Registry key → unit map from `GET /telemetry/sensors` (`{sensors:[{key, unit}]}`). */
export function unitsFromRegistry(raw: unknown): Record<string, string> {
  const list = Array.isArray(raw) ? raw : raw && typeof raw === 'object' && Array.isArray((raw as { sensors?: unknown }).sensors) ? (raw as { sensors: unknown[] }).sensors : []
  const out: Record<string, string> = {}
  for (const s of list) {
    if (!s || typeof s !== 'object') continue
    const o = s as { key?: unknown; unit?: unknown }
    if (typeof o.key === 'string' && typeof o.unit === 'string' && o.unit) out[o.key] = o.unit
  }
  return out
}

export interface ChartAxis {
  /** Axis title, e.g. "Speed (km/h)"; '' when the axis mixes units. */
  name: string
  unit: string
}

/**
 * Y axes for the given series: one per display unit when there are at most
 * two units (left, right), else one shared unnamed axis (the series names
 * carry their units). `index[i]` is series i's axis.
 */
export function chartAxes(
  series: { key: string; scale: ChartScale }[],
  quantityLabel: (q: ChartQuantity, key: string) => string,
): { axes: ChartAxis[]; index: number[] } {
  const units: string[] = []
  for (const s of series) if (!units.includes(s.scale.unit)) units.push(s.scale.unit)
  if (units.length > 2 || units.length === 0) return { axes: [{ name: '', unit: '' }], index: series.map(() => 0) }
  const axes = units.map((u) => {
    const members = series.filter((s) => s.scale.unit === u)
    const quantities = new Set(members.map((m) => m.scale.quantity))
    const keys = new Set(members.map((m) => m.key))
    const q = members[0].scale.quantity
    const title = quantities.size === 1 && (q !== 'other' || keys.size === 1) ? quantityLabel(q, members[0].key) : ''
    const name = title && u ? `${title} (${u})` : title || u
    return { name, unit: u }
  })
  return { axes, index: series.map((s) => units.indexOf(s.scale.unit)) }
}
