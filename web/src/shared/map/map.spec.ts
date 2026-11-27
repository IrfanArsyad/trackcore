import { describe, expect, it } from 'vitest'
import { bboxOf, bearing, bufferLine, circlePolygon, destination, geometryCoords, haversine, interpolateAngle, lineLength, polygonArea } from './geo'
import { geofenceCenter, geofenceCollection, geofenceFeatures } from './geofenceGeometry'
import { centerOf, normalizeMapConfig, OSM_DEFAULT } from './mapConfig'
import { activeBaseLayerId, basePaint, buildStyle } from './style'
import { alarmOf, connectionOf, markerStateOf, motionOf } from '@/shared/status/status'

describe('geo helpers', () => {
  it('measures distances and bearings', () => {
    expect(haversine([106.8, -6.2], [106.8, -6.2])).toBe(0)
    expect(haversine([0, 0], [0, 1])).toBeCloseTo(111195, -2)
    expect(bearing([0, 0], [1, 0])).toBeCloseTo(90)
    const d = destination([106.8, -6.2], 1000, 0)
    expect(haversine([106.8, -6.2], d)).toBeCloseTo(1000, 0)
    expect(lineLength([[0, 0], [0, 1], [0, 2]])).toBeCloseTo(222390, -2)
  })

  it('builds circle and corridor polygons', () => {
    const ring = circlePolygon([106.8, -6.2], 500, 32)
    expect(ring).toHaveLength(33)
    expect(ring[0]).toEqual(ring[32])
    for (const p of ring) expect(haversine([106.8, -6.2], p)).toBeCloseTo(500, 0)
    const area = polygonArea(ring)
    expect(area / (Math.PI * 500 * 500)).toBeGreaterThan(0.98)
    const corridor = bufferLine([[106.8, -6.2], [106.81, -6.2]], 100)
    expect(corridor.length).toBe(5)
    expect(bufferLine([[106.8, -6.2]], 100)).toEqual([])
  })

  it('computes bounding boxes and coordinates', () => {
    expect(bboxOf([[1, 2], [3, -1], [NaN, 0]])).toEqual([1, -1, 3, 2])
    expect(bboxOf([])).toBeNull()
    expect(geometryCoords({ type: 'Polygon', coordinates: [[[0, 0], [1, 0], [1, 1], [0, 0]]] })).toHaveLength(4)
    expect(interpolateAngle(350, 10, 0.5)).toBeCloseTo(0)
  })
})

describe('geofence display geometry', () => {
  const base = { id: 'g', name: 'G', radius: null, width: null }
  it('turns circles into polygons and validates input', () => {
    expect(geofenceFeatures({ ...base, type: 'circle', geometry: { type: 'Point', coordinates: [106.8, -6.2] }, radius: 100 })[0].geometry.type).toBe('Polygon')
    expect(geofenceFeatures({ ...base, type: 'circle', geometry: { type: 'Point', coordinates: [106.8, -6.2] }, radius: 0 })).toEqual([])
  })
  it('renders corridors as buffer + centre line and polylines as lines', () => {
    const line = { type: 'LineString' as const, coordinates: [[106.8, -6.2], [106.81, -6.21]] }
    expect(geofenceFeatures({ ...base, type: 'corridor', geometry: line, width: 50 }).map((f) => f.geometry.type)).toEqual(['Polygon', 'LineString'])
    expect(geofenceFeatures({ ...base, type: 'polyline', geometry: line }).map((f) => f.geometry.type)).toEqual(['LineString'])
    expect(geofenceFeatures({ ...base, type: 'polygon', geometry: line })).toEqual([])
  })
  it('marks the selected geofence and finds centres', () => {
    const fc = geofenceCollection(
      [{ ...base, id: 'a', type: 'polygon', geometry: { type: 'Polygon', coordinates: [[[0, 0], [2, 0], [2, 2], [0, 0]]] }, attributes: {} }],
      'a',
    )
    expect(fc.features[0].properties?.selected).toBe(true)
    expect(geofenceCenter({ geometry: { type: 'Point', coordinates: [1, 2] } })).toEqual([1, 2])
  })
})

describe('map configuration', () => {
  it('falls back to grayscale OSM when nothing usable is configured', () => {
    const c = normalizeMapConfig({ layers: [{ id: 'broken' }] })
    expect(c.layers).toEqual([OSM_DEFAULT])
    expect(centerOf(c)).toEqual([106.8456, -6.2088])
  })
  it('normalises layers, defaults and centre formats', () => {
    const c = normalizeMapConfig({ layers: [{ id: 'a', tiles: ['t/{z}/{x}/{y}'] }, { id: 'b', url: 'https://x/tiles.json', name: 'B' }], defaultLayer: 'b', center: { latitude: 1, longitude: 2 } })
    expect(c.layers.map((l) => l.name)).toEqual(['a', 'B'])
    expect(c.layers[0].grayscale).toBe(true)
    expect(activeBaseLayerId(c, 'missing')).toBe('b')
    expect(activeBaseLayerId(c, 'a')).toBe('a')
    expect(centerOf(c)).toEqual([2, 1])
  })
  it('reads the real /tracking/map-config shape (url = tile template, default flag, overlays)', () => {
    const c = normalizeMapConfig({
      defaults: { latitude: -6.2886, longitude: 106.7179, zoom: 12 },
      tileUrl: 'https://tile.openstreetmap.org/{z}/{x}/{y}.png',
      attribution: '© OpenStreetMap contributors',
      layers: [
        { id: 'tiles', name: 'Tiles', type: 'raster', url: 'https://a/{z}/{x}/{y}.png', maxZoom: 19 },
        { id: 'sat', name: 'Sat', type: 'raster', url: 'https://b/{z}/{x}/{y}.jpg', default: true },
        { id: 'rail', name: 'Rail', type: 'raster', url: 'https://c/{z}/{x}/{y}.png', overlay: true },
        { id: 'vec', name: 'Vector', type: 'vector', url: 'https://d/style.json' },
      ],
      clustering: { enabled: true, maxZoom: 14, radius: 50 },
    })
    // vector entries are basemaps (MapLibre style URLs) since the basemap catalogue
    expect(c.layers.map((l) => l.id)).toEqual(['tiles', 'sat', 'rail', 'vec'])
    expect(c.layers[3]).toMatchObject({ type: 'vector', url: 'https://d/style.json' })
    expect(c.layers[0].tiles).toEqual(['https://a/{z}/{x}/{y}.png'])
    expect(c.layers[0].attribution).toBe('© OpenStreetMap contributors')
    expect(c.defaultLayer).toBe('sat')
    expect(c.layers[2].overlay).toBe(true)
    expect(centerOf(c)).toEqual([106.7179, -6.2886])
    expect(c.zoom).toBe(12)
    expect(c.clustering?.maxZoom).toBe(14)
  })
  it('reads the public server/info map block and tenant overlays from map-config', () => {
    const c = normalizeMapConfig({ tileUrl: 'https://t/{z}/{x}/{y}.png', attribution: 'A', defaultLatitude: -6, defaultLongitude: 106, defaultZoom: 9 })
    expect(c.layers[0].tiles).toEqual(['https://t/{z}/{x}/{y}.png'])
    expect(centerOf(c)).toEqual([106, -6])
    const withOverlays = normalizeMapConfig({
      layers: [
        { id: 'tiles', name: 'Tiles', type: 'raster', url: 'https://a/{z}/{x}/{y}.png', default: true },
        { id: 'overlay:b', name: 'WMS', type: 'raster', source: 'wms', url: 'https://w?bbox={bbox-epsg-3857}', overlay: true, opacity: 0.5, position: 2 },
        { id: 'overlay:a', name: 'XYZ', type: 'raster', source: 'xyz', url: 'https://x/{z}/{x}/{y}.png', overlay: true, position: 1 },
      ],
    })
    const ov = withOverlays.layers.filter((l) => l.overlay)
    expect(ov.map((o) => o.id)).toEqual(['overlay:a', 'overlay:b'])
    expect(ov[1].opacity).toBe(0.5)
    expect(ov.every((o) => o.grayscale === false)).toBe(true)
  })
  it('builds a style with a grayscale raster base layer and dark inversion', () => {
    const c = normalizeMapConfig(null)
    const style = buildStyle(c) as Exclude<ReturnType<typeof buildStyle>, string>
    expect(style.layers.map((l) => l.id)).toEqual(['background', 'base'])
    expect(basePaint(OSM_DEFAULT, false)['raster-saturation']).toBe(-1)
    const dark = basePaint(OSM_DEFAULT, true)
    expect(dark['raster-brightness-min']).toBeGreaterThan(dark['raster-brightness-max'])
  })
})

describe('status separation (connection vs motion)', () => {
  it('derives motion from position only', () => {
    expect(motionOf(null)).toBeNull()
    expect(motionOf({ speed: 5, attributes: {} })).toBe('moving')
    expect(motionOf({ speed: 0, attributes: { motion: true } })).toBe('moving')
    expect(motionOf({ speed: 0, attributes: { ignition: true } })).toBe('idle')
    expect(motionOf({ speed: 0.2, attributes: {} })).toBe('stationary')
  })
  it('derives connection from the device only', () => {
    expect(connectionOf({ status: 'online' })).toBe('online')
    expect(connectionOf({ status: 'weird' })).toBe('unknown')
    expect(connectionOf(null)).toBe('unknown')
  })
  it('prioritises alarm, then offline, for markers', () => {
    expect(alarmOf({ attributes: { alarm: 'sos' } })).toBe('sos')
    expect(alarmOf({ attributes: { alarm: true } })).toBe('general')
    expect(markerStateOf({ status: 'online' }, { speed: 9, attributes: { alarm: 'sos' } })).toBe('alarm')
    expect(markerStateOf({ status: 'offline' }, { speed: 9, attributes: {} })).toBe('offline')
    expect(markerStateOf({ status: 'online' }, { speed: 9, attributes: {} })).toBe('moving')
    expect(markerStateOf({ status: 'online' }, null)).toBe('stationary')
  })
})
