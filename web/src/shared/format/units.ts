import type { CoordinateFormat, DistanceUnit, SpeedUnit, VolumeUnit } from '@/shared/api/types'

/** API values are SI: speed m/s, distance m, volume litres. */

const SPEED_FACTOR: Record<SpeedUnit, number> = { kmh: 3.6, mph: 2.2369362920544, kn: 1.9438444924406 }
const DISTANCE_FACTOR: Record<DistanceUnit, number> = { km: 0.001, mi: 0.000621371192237, nmi: 0.000539956803456 }
const VOLUME_FACTOR: Record<VolumeUnit, number> = { ltr: 1, usGal: 0.264172052358, impGal: 0.219969248299 }

export const SPEED_UNITS: SpeedUnit[] = ['kmh', 'mph', 'kn']
export const DISTANCE_UNITS: DistanceUnit[] = ['km', 'mi', 'nmi']
export const VOLUME_UNITS: VolumeUnit[] = ['ltr', 'usGal', 'impGal']

/** Unit symbols per UI language (`en` is the fallback). Indonesian writes km/j (kilometer per jam). */
const SPEED_LABELS: Record<string, Record<SpeedUnit, string>> = {
  en: { kmh: 'km/h', mph: 'mph', kn: 'kn' },
  id: { kmh: 'km/j', mph: 'mph', kn: 'kn' },
}
const DISTANCE_LABELS: Record<string, Record<DistanceUnit, string>> = {
  en: { km: 'km', mi: 'mi', nmi: 'nmi' },
}
const VOLUME_LABELS: Record<string, Record<VolumeUnit, string>> = {
  en: { ltr: 'L', usGal: 'US gal', impGal: 'imp gal' },
}
/**
 * Distance / volume symbols (identical in every UI language today).
 * @deprecated prefer `distanceLabel()` / `volumeLabel()` (or `useFormat()`), which follow the UI language.
 * There is deliberately no SPEED_LABEL: speed symbols differ per language (km/h vs km/j).
 */
export const DISTANCE_LABEL: Readonly<Record<DistanceUnit, string>> = DISTANCE_LABELS.en
/** @deprecated prefer `volumeLabel()`. */
export const VOLUME_LABEL: Readonly<Record<VolumeUnit, string>> = VOLUME_LABELS.en

function lang(locale: string | undefined): string {
  return (locale ?? 'en').toLowerCase().split(/[-_]/)[0]
}

/** Localized speed unit symbol (`locale` is a UI language or BCP 47 tag such as `id-ID`). */
export function speedLabel(unit: SpeedUnit, locale?: string): string {
  return (SPEED_LABELS[lang(locale)] ?? SPEED_LABELS.en)[unit]
}
export function distanceLabel(unit: DistanceUnit, locale?: string): string {
  return (DISTANCE_LABELS[lang(locale)] ?? DISTANCE_LABELS.en)[unit]
}
export function volumeLabel(unit: VolumeUnit, locale?: string): string {
  return (VOLUME_LABELS[lang(locale)] ?? VOLUME_LABELS.en)[unit]
}

export function convertSpeed(ms: number, unit: SpeedUnit): number {
  return ms * SPEED_FACTOR[unit]
}
export function speedToSI(v: number, unit: SpeedUnit): number {
  return v / SPEED_FACTOR[unit]
}
export function convertDistance(m: number, unit: DistanceUnit): number {
  return m * DISTANCE_FACTOR[unit]
}
export function distanceToSI(v: number, unit: DistanceUnit): number {
  return v / DISTANCE_FACTOR[unit]
}
export function convertVolume(l: number, unit: VolumeUnit): number {
  return l * VOLUME_FACTOR[unit]
}

function num(locale: string, v: number, digits: number): string {
  return new Intl.NumberFormat(locale, { maximumFractionDigits: digits, minimumFractionDigits: 0 }).format(v)
}

export function formatNumber(v: number | null | undefined, locale: string, digits = 2): string {
  if (v === null || v === undefined || Number.isNaN(v)) return '–'
  return num(locale, v, digits)
}

export function formatSpeed(ms: number | null | undefined, unit: SpeedUnit, locale: string): string {
  if (ms === null || ms === undefined || Number.isNaN(ms)) return '–'
  const v = convertSpeed(ms, unit)
  return `${num(locale, v, v < 10 ? 1 : 0)} ${speedLabel(unit, locale)}`
}

export function formatDistance(m: number | null | undefined, unit: DistanceUnit, locale: string): string {
  if (m === null || m === undefined || Number.isNaN(m)) return '–'
  const v = convertDistance(m, unit)
  if (unit === 'km' && Math.abs(v) < 1) return `${num(locale, m, 0)} m`
  return `${num(locale, v, v < 100 ? 2 : 1)} ${distanceLabel(unit, locale)}`
}

/**
 * Distance always in the preferred unit (km/mi/nmi, never switching to
 * metres), for values shown side by side such as maintenance start/interval
 * or odometer readings.
 */
export function formatDistanceInUnit(m: number | null | undefined, unit: DistanceUnit, locale: string): string {
  if (m === null || m === undefined || Number.isNaN(m)) return '–'
  const v = convertDistance(m, unit)
  return `${num(locale, v, Math.abs(v) < 100 ? 2 : 1)} ${distanceLabel(unit, locale)}`
}

/** Odometer reading: devices without an odometer report 0, shown as unknown ("–"). */
export function formatOdometer(m: number | null | undefined, unit: DistanceUnit, locale: string): string {
  if (!m || Number.isNaN(m)) return '–'
  return formatDistanceInUnit(m, unit, locale)
}

export function formatVolume(l: number | null | undefined, unit: VolumeUnit, locale: string): string {
  if (l === null || l === undefined || Number.isNaN(l)) return '–'
  return `${num(locale, convertVolume(l, unit), 2)} ${volumeLabel(unit, locale)}`
}

const COMPASS = ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'] as const
export type Compass = (typeof COMPASS)[number]

export function compass(course: number | null | undefined): Compass {
  const c = (((course ?? 0) % 360) + 360) % 360
  return COMPASS[Math.round(c / 45) % 8]
}

function dms(v: number, pos: string, neg: string, minutesOnly: boolean): string {
  const hemi = v >= 0 ? pos : neg
  const a = Math.abs(v)
  const d = Math.floor(a)
  const mFloat = (a - d) * 60
  if (minutesOnly) return `${d}° ${mFloat.toFixed(3)}′ ${hemi}`
  const m = Math.floor(mFloat)
  const s = (mFloat - m) * 60
  return `${d}° ${m}′ ${s.toFixed(1)}″ ${hemi}`
}

export function formatCoordinates(lat: number, lon: number, fmt: CoordinateFormat = 'dd'): string {
  if (fmt === 'ddm') return `${dms(lat, 'N', 'S', true)}, ${dms(lon, 'E', 'W', true)}`
  if (fmt === 'dms') return `${dms(lat, 'N', 'S', false)}, ${dms(lon, 'E', 'W', false)}`
  return `${lat.toFixed(6)}, ${lon.toFixed(6)}`
}

export function formatBytes(bytes: number, locale: string): string {
  if (!Number.isFinite(bytes)) return '–'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = bytes
  let i = 0
  while (Math.abs(v) >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${num(locale, v, i === 0 ? 0 : 1)} ${units[i]}`
}
