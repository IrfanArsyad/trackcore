import type { Attributes, Geofence, SpeedUnit } from '@/shared/api/types'
import { convertSpeed, speedToSI } from '@/shared/format/units'
import { lineLength, polygonArea, type LngLat } from '@/shared/map/geo'
import { toGeometry, type DrawState } from './drawing'

export interface GeofenceFormValues {
  name: string
  description: string
  calendarId: string | null
  /** In the user's speed unit; null = no limit. */
  speedLimit: number | null
  attributes: Attributes
}

export function emptyForm(): GeofenceFormValues {
  return { name: '', description: '', calendarId: null, speedLimit: null, attributes: {} }
}

export function formFromGeofence(g: Geofence, unit: SpeedUnit): GeofenceFormValues {
  return {
    name: g.name,
    description: g.description ?? '',
    calendarId: g.calendarId ?? null,
    speedLimit: typeof g.speedLimit === 'number' && g.speedLimit > 0 ? Math.round(convertSpeed(g.speedLimit, unit) * 10) / 10 : null,
    attributes: { ...(g.attributes ?? {}) },
  }
}

export interface GeofencePayload {
  name: string
  description: string
  type: Geofence['type']
  geometry: GeoJSON.Geometry
  radius: number | null
  width: number | null
  calendarId: string | null
  speedLimit: number | null
  attributes: Attributes
}

/** Builds the POST/PUT body; returns null when the shape is invalid. */
export function buildPayload(f: GeofenceFormValues, s: DrawState, unit: SpeedUnit): GeofencePayload | null {
  const geo = toGeometry(s)
  if (!geo) return null
  const limit = typeof f.speedLimit === 'number' && Number.isFinite(f.speedLimit) && f.speedLimit > 0 ? Math.round(speedToSI(f.speedLimit, unit) * 1000) / 1000 : null
  return {
    name: f.name.trim(),
    description: f.description.trim(),
    type: geo.type,
    geometry: geo.geometry,
    radius: geo.radius,
    width: geo.width,
    calendarId: f.calendarId || null,
    speedLimit: limit,
    attributes: f.attributes ?? {},
  }
}

/** Area (m²) for areas, length (m) for lines; null when not computable. */
export function measure(s: DrawState): { kind: 'area' | 'length'; value: number } | null {
  if (s.type === 'circle' && s.radius > 0) return { kind: 'area', value: Math.PI * s.radius * s.radius }
  if (s.type === 'polygon' && s.vertices.length >= 3) return { kind: 'area', value: polygonArea([...s.vertices, s.vertices[0]] as LngLat[]) }
  if ((s.type === 'polyline' || s.type === 'corridor') && s.vertices.length >= 2) return { kind: 'length', value: lineLength(s.vertices) }
  return null
}
