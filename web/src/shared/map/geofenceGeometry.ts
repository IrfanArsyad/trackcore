import type { Geofence } from '@/shared/api/types'
import { bufferLine, circlePolygon, type LngLat } from './geo'

/**
 * Converts a geofence (`type` + GeoJSON `geometry` + `radius`/`width`) to
 * display features: circles and corridors become polygons, polylines stay
 * lines. Invalid geometries yield no feature.
 */
export function geofenceFeatures(g: Pick<Geofence, 'id' | 'name' | 'type' | 'geometry' | 'radius' | 'width'>, selected = false): GeoJSON.Feature[] {
  const props = { id: g.id, name: g.name, type: g.type, selected }
  const geom = g.geometry
  if (!geom) return []
  try {
    if (g.type === 'circle') {
      const c = geom.type === 'Point' ? (geom.coordinates as LngLat) : null
      if (!c || !g.radius || g.radius <= 0) return []
      return [{ type: 'Feature', properties: props, geometry: { type: 'Polygon', coordinates: [circlePolygon(c, g.radius)] } }]
    }
    if (g.type === 'polygon' && (geom.type === 'Polygon' || geom.type === 'MultiPolygon')) {
      return [{ type: 'Feature', properties: props, geometry: geom }]
    }
    if ((g.type === 'polyline' || g.type === 'corridor') && geom.type === 'LineString') {
      const line: GeoJSON.Feature = { type: 'Feature', properties: { ...props, kind: 'line' }, geometry: geom }
      if (g.type === 'corridor' && g.width && g.width > 0) {
        const ring = bufferLine(geom.coordinates as LngLat[], g.width)
        if (ring.length) return [{ type: 'Feature', properties: props, geometry: { type: 'Polygon', coordinates: [ring] } }, line]
      }
      return [line]
    }
  } catch {
    return []
  }
  return []
}

export function geofenceCollection(list: Geofence[], selectedId?: string | null): GeoJSON.FeatureCollection {
  return { type: 'FeatureCollection', features: list.flatMap((g) => geofenceFeatures(g, g.id === selectedId)) }
}

/** Label anchor: centroid of the vertices (good enough for labels/fit). */
export function geofenceCenter(g: Pick<Geofence, 'geometry'>): LngLat | null {
  const gm = g.geometry
  if (!gm) return null
  if (gm.type === 'Point') return gm.coordinates as LngLat
  const pts: LngLat[] =
    gm.type === 'Polygon' ? (gm.coordinates[0] as LngLat[]) : gm.type === 'LineString' ? (gm.coordinates as LngLat[]) : gm.type === 'MultiPolygon' ? (gm.coordinates[0][0] as LngLat[]) : []
  if (!pts.length) return null
  const sx = pts.reduce((s, p) => s + p[0], 0)
  const sy = pts.reduce((s, p) => s + p[1], 0)
  return [sx / pts.length, sy / pts.length]
}
