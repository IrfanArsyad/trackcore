/** Small geodesy helpers (WGS84 sphere approximation, metres). */

export type LngLat = [number, number]
export const EARTH_RADIUS = 6371008.8

const rad = (d: number) => (d * Math.PI) / 180
const deg = (r: number) => (r * 180) / Math.PI

export function haversine(a: LngLat, b: LngLat): number {
  const dLat = rad(b[1] - a[1])
  const dLon = rad(b[0] - a[0])
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a[1])) * Math.cos(rad(b[1])) * Math.sin(dLon / 2) ** 2
  return 2 * EARTH_RADIUS * Math.asin(Math.min(1, Math.sqrt(h)))
}

export function destination(from: LngLat, distance: number, bearingDeg: number): LngLat {
  const δ = distance / EARTH_RADIUS
  const θ = rad(bearingDeg)
  const φ1 = rad(from[1])
  const λ1 = rad(from[0])
  const φ2 = Math.asin(Math.sin(φ1) * Math.cos(δ) + Math.cos(φ1) * Math.sin(δ) * Math.cos(θ))
  const λ2 = λ1 + Math.atan2(Math.sin(θ) * Math.sin(δ) * Math.cos(φ1), Math.cos(δ) - Math.sin(φ1) * Math.sin(φ2))
  return [((deg(λ2) + 540) % 360) - 180, deg(φ2)]
}

export function bearing(a: LngLat, b: LngLat): number {
  const φ1 = rad(a[1])
  const φ2 = rad(b[1])
  const Δλ = rad(b[0] - a[0])
  const y = Math.sin(Δλ) * Math.cos(φ2)
  const x = Math.cos(φ1) * Math.sin(φ2) - Math.sin(φ1) * Math.cos(φ2) * Math.cos(Δλ)
  return (deg(Math.atan2(y, x)) + 360) % 360
}

/** Closed ring approximating a circle (for display of circle geofences). */
export function circlePolygon(center: LngLat, radius: number, steps = 64): LngLat[] {
  const ring: LngLat[] = []
  for (let i = 0; i < steps; i++) ring.push(destination(center, radius, (i * 360) / steps))
  ring.push(ring[0])
  return ring
}

/**
 * Approximate buffer polygon around a polyline (corridor geofences): offsets
 * each vertex perpendicular to the averaged direction, in a local
 * equirectangular projection. Adequate for display at corridor scales.
 */
export function bufferLine(coords: LngLat[], width: number): LngLat[] {
  if (coords.length < 2 || width <= 0) return []
  const lat0 = rad(coords.reduce((s, c) => s + c[1], 0) / coords.length)
  const kx = EARTH_RADIUS * Math.cos(lat0) * (Math.PI / 180)
  const ky = EARTH_RADIUS * (Math.PI / 180)
  const pts = coords.map(([x, y]) => [x * kx, y * ky])
  const half = width / 2
  const left: number[][] = []
  const right: number[][] = []
  for (let i = 0; i < pts.length; i++) {
    const prev = pts[Math.max(0, i - 1)]
    const next = pts[Math.min(pts.length - 1, i + 1)]
    let dx = next[0] - prev[0]
    let dy = next[1] - prev[1]
    const len = Math.hypot(dx, dy) || 1
    dx /= len
    dy /= len
    left.push([pts[i][0] - dy * half, pts[i][1] + dx * half])
    right.push([pts[i][0] + dy * half, pts[i][1] - dx * half])
  }
  const ring = [...left, ...right.reverse()]
  ring.push(ring[0])
  return ring.map(([x, y]) => [x / kx, y / ky] as LngLat)
}

export type BBox = [number, number, number, number]

export function bboxOf(points: LngLat[]): BBox | null {
  if (!points.length) return null
  let [minX, minY, maxX, maxY] = [Infinity, Infinity, -Infinity, -Infinity]
  for (const [x, y] of points) {
    if (!Number.isFinite(x) || !Number.isFinite(y)) continue
    if (x < minX) minX = x
    if (y < minY) minY = y
    if (x > maxX) maxX = x
    if (y > maxY) maxY = y
  }
  return Number.isFinite(minX) ? [minX, minY, maxX, maxY] : null
}

/** All coordinate pairs of a GeoJSON geometry. */
export function geometryCoords(g: GeoJSON.Geometry | null | undefined): LngLat[] {
  if (!g) return []
  switch (g.type) {
    default:
      return []
    case 'Point':
      return [g.coordinates as LngLat]
    case 'MultiPoint':
    case 'LineString':
      return g.coordinates as LngLat[]
    case 'MultiLineString':
    case 'Polygon':
      return (g.coordinates as LngLat[][]).flat()
    case 'MultiPolygon':
      return (g.coordinates as LngLat[][][]).flat(2)
    case 'GeometryCollection':
      return g.geometries.flatMap(geometryCoords)
  }
}

export function polygonArea(ring: LngLat[]): number {
  if (ring.length < 4) return 0
  let area = 0
  for (let i = 0; i < ring.length - 1; i++) {
    const [x1, y1] = ring[i]
    const [x2, y2] = ring[i + 1]
    area += rad(x2 - x1) * (2 + Math.sin(rad(y1)) + Math.sin(rad(y2)))
  }
  return Math.abs((area * EARTH_RADIUS * EARTH_RADIUS) / 2)
}

export function lineLength(coords: LngLat[]): number {
  let d = 0
  for (let i = 1; i < coords.length; i++) d += haversine(coords[i - 1], coords[i])
  return d
}

/** Linear interpolation between two coordinates (adequate for short spans). */
export function lerpLngLat(a: LngLat, b: LngLat, f: number): LngLat {
  return [a[0] + (b[0] - a[0]) * f, a[1] + (b[1] - a[1]) * f]
}

export function interpolateAngle(a: number, b: number, f: number): number {
  const d = ((((b - a) % 360) + 540) % 360) - 180
  return (a + d * f + 360) % 360
}
