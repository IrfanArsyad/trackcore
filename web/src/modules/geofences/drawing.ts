import type { Geofence, GeofenceType } from '@/shared/api/types'
import { bufferLine, circlePolygon, destination, haversine, type LngLat } from '@/shared/map/geo'

/**
 * Pure geofence drawing/editing state machine (TC-28-009). The map layer
 * and the coordinate editor both dispatch these operations; every operation
 * returns a new state and records an undo snapshot.
 *
 * Modes: `idle` (nothing), `circle` / `polygon` / `polyline` / `corridor`
 * (drawing in progress), `edit` (finished shape, editable handles).
 */
export type DrawMode = 'idle' | GeofenceType | 'edit'

export interface Shape {
  vertices: LngLat[]
  center: LngLat | null
  radius: number
  width: number
}

export interface DrawState extends Shape {
  mode: DrawMode
  type: GeofenceType | null
  history: Shape[]
}

export type DrawError = 'polygonVertices' | 'lineVertices' | 'circleCenter' | 'radius' | 'width' | 'noShape'

const MAX_HISTORY = 100
export const DEFAULT_CORRIDOR_WIDTH = 50
/**
 * Polylines carry `width` too: the maximum distance (m) from the line that
 * still counts as inside (upstream `polylineDistance`, server default 25 m).
 * Corridors use `width` as the total corridor width.
 */
export const DEFAULT_POLYLINE_DISTANCE = 25

const hasWidth = (t: GeofenceType | null) => t === 'corridor' || t === 'polyline'

export function createState(): DrawState {
  return { mode: 'idle', type: null, vertices: [], center: null, radius: 0, width: 0, history: [] }
}

function shapeOf(s: DrawState): Shape {
  return { vertices: s.vertices.map((v) => [v[0], v[1]] as LngLat), center: s.center ? [s.center[0], s.center[1]] : null, radius: s.radius, width: s.width }
}

function withHistory(s: DrawState, next: Partial<DrawState>): DrawState {
  const history = [...s.history, shapeOf(s)].slice(-MAX_HISTORY)
  return { ...s, ...next, history }
}

export function isDrawing(s: DrawState): boolean {
  return s.mode === 'circle' || s.mode === 'polygon' || s.mode === 'polyline' || s.mode === 'corridor'
}

/** Starts drawing a new shape of `type` (discards the current shape). */
export function startDraw(type: GeofenceType, width?: number): DrawState {
  const w = type === 'corridor' ? (width ?? DEFAULT_CORRIDOR_WIDTH) : type === 'polyline' ? (width ?? DEFAULT_POLYLINE_DISTANCE) : 0
  return { ...createState(), mode: type, type, width: w }
}

/** Map click / "add vertex" while drawing. Circle: 1st point = centre, 2nd = radius (finishes). */
export function addPoint(s: DrawState, p: LngLat): DrawState {
  if (!isDrawing(s) && s.mode !== 'edit') return s
  if (s.type === 'circle') {
    if (!s.center) return withHistory(s, { center: p })
    const radius = haversine(s.center, p)
    if (radius <= 0) return s
    return withHistory(s, { radius, mode: 'edit' })
  }
  const last = s.vertices[s.vertices.length - 1]
  if (last && last[0] === p[0] && last[1] === p[1]) return s // double-click duplicate
  return withHistory(s, { vertices: [...s.vertices, p] })
}

export function setCenter(s: DrawState, p: LngLat): DrawState {
  if (s.type !== 'circle') return s
  return withHistory(s, { center: p })
}

export function setRadius(s: DrawState, radius: number): DrawState {
  if (s.type !== 'circle' || !Number.isFinite(radius) || radius < 0) return s
  return withHistory(s, { radius })
}

/** Radius from the centre to a dragged handle position. */
export function setRadiusTo(s: DrawState, p: LngLat): DrawState {
  if (s.type !== 'circle' || !s.center) return s
  return setRadius(s, haversine(s.center, p))
}

export function setWidth(s: DrawState, width: number): DrawState {
  if (!hasWidth(s.type) || !Number.isFinite(width) || width < 0) return s
  return withHistory(s, { width })
}

export function moveVertex(s: DrawState, i: number, p: LngLat): DrawState {
  if (i < 0 || i >= s.vertices.length) return s
  const vertices = s.vertices.slice()
  vertices[i] = p
  return withHistory(s, { vertices })
}

/** Inserts `p` so it becomes vertex index `i`. */
export function insertVertex(s: DrawState, i: number, p: LngLat): DrawState {
  if (i < 0 || i > s.vertices.length) return s
  const vertices = s.vertices.slice()
  vertices.splice(i, 0, p)
  return withHistory(s, { vertices })
}

export function minVertices(type: GeofenceType | null): number {
  return type === 'polygon' ? 3 : type === 'polyline' || type === 'corridor' ? 2 : 0
}

/** Removes a vertex; in edit mode the shape never drops below its minimum. */
export function deleteVertex(s: DrawState, i: number): DrawState {
  if (i < 0 || i >= s.vertices.length) return s
  if (s.mode === 'edit' && s.vertices.length <= minVertices(s.type)) return s
  const vertices = s.vertices.slice()
  vertices.splice(i, 1)
  return withHistory(s, { vertices })
}

export function undo(s: DrawState): DrawState {
  if (!s.history.length) return s
  const prev = s.history[s.history.length - 1]
  const next: DrawState = { ...s, ...prev, history: s.history.slice(0, -1) }
  // Undoing the circle-finishing click returns to drawing mode.
  if (s.type === 'circle' && s.mode === 'edit' && next.radius <= 0) next.mode = 'circle'
  return next
}

export function canUndo(s: DrawState): boolean {
  return s.history.length > 0
}

export function cancel(): DrawState {
  return createState()
}

export function validate(s: DrawState): DrawError | null {
  switch (s.type) {
    case null:
      return 'noShape'
    case 'circle':
      if (!s.center) return 'circleCenter'
      return s.radius > 0 ? null : 'radius'
    case 'polygon': {
      const distinct = new Set(s.vertices.map((v) => `${v[0]},${v[1]}`))
      return distinct.size >= 3 ? null : 'polygonVertices'
    }
    case 'polyline':
    case 'corridor':
      if (s.vertices.length < 2) return 'lineVertices'
      return s.width > 0 ? null : 'width'
  }
}

/** Completes drawing (double-click / Enter / Finish). Invalid shapes stay in drawing mode. */
export function finish(s: DrawState): { state: DrawState; error: DrawError | null } {
  const error = validate(s)
  if (error) return { state: s, error }
  return { state: { ...s, mode: 'edit' }, error: null }
}

export interface GeofenceGeometry {
  type: GeofenceType
  geometry: GeoJSON.Geometry
  radius: number | null
  width: number | null
}

const round = (v: number) => Math.round(v * 1e7) / 1e7

/** API representation: circle = Point + radius, polygon = closed ring, polyline/corridor = LineString (+ width). */
export function toGeometry(s: DrawState): GeofenceGeometry | null {
  if (validate(s)) return null
  const pts = s.vertices.map((v) => [round(v[0]), round(v[1])] as LngLat)
  switch (s.type) {
    case 'circle':
      return { type: 'circle', geometry: { type: 'Point', coordinates: [round(s.center![0]), round(s.center![1])] }, radius: Math.round(s.radius * 10) / 10, width: null }
    case 'polygon':
      return { type: 'polygon', geometry: { type: 'Polygon', coordinates: [[...pts, pts[0]]] }, radius: null, width: null }
    case 'polyline':
      return { type: 'polyline', geometry: { type: 'LineString', coordinates: pts }, radius: null, width: Math.round(s.width * 10) / 10 }
    case 'corridor':
      return { type: 'corridor', geometry: { type: 'LineString', coordinates: pts }, radius: null, width: Math.round(s.width * 10) / 10 }
    default:
      return null
  }
}

/** Loads an existing geofence into edit mode. */
export function fromGeofence(g: Pick<Geofence, 'type' | 'geometry' | 'radius' | 'width'>): DrawState {
  const base: DrawState = { ...createState(), mode: 'edit', type: g.type }
  const gm = g.geometry
  if (!gm) return { ...base, mode: g.type }
  if (g.type === 'circle' && gm.type === 'Point') return { ...base, center: gm.coordinates as LngLat, radius: g.radius ?? 0 }
  if (g.type === 'polygon' && gm.type === 'Polygon') {
    const ring = (gm.coordinates[0] ?? []) as LngLat[]
    const open = ring.length > 1 && ring[0][0] === ring[ring.length - 1][0] && ring[0][1] === ring[ring.length - 1][1] ? ring.slice(0, -1) : ring
    return { ...base, vertices: open.map((v) => [v[0], v[1]]) }
  }
  if ((g.type === 'polyline' || g.type === 'corridor') && gm.type === 'LineString') {
    return { ...base, vertices: (gm.coordinates as LngLat[]).map((v) => [v[0], v[1]]), width: g.width ?? (g.type === 'corridor' ? DEFAULT_CORRIDOR_WIDTH : DEFAULT_POLYLINE_DISTANCE) }
  }
  return { ...base, mode: g.type }
}

/** Midpoints between consecutive vertices (insert handles); polygons include the closing edge. */
export function midpoints(s: DrawState): { index: number; point: LngLat }[] {
  const v = s.vertices
  const out: { index: number; point: LngLat }[] = []
  const n = s.type === 'polygon' && v.length >= 3 ? v.length : v.length - 1
  for (let i = 0; i < n; i++) {
    const a = v[i]
    const b = v[(i + 1) % v.length]
    out.push({ index: i + 1, point: [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2] })
  }
  return out
}

/** Position of the circle radius handle (east of the centre). */
export function radiusHandle(s: DrawState): LngLat | null {
  if (s.type !== 'circle' || !s.center || s.radius <= 0) return null
  return destination(s.center, s.radius, 90)
}

/** Features for the preview layer; `cursor` draws the rubber band while drawing. */
export function previewFeatures(s: DrawState, cursor?: LngLat | null): GeoJSON.FeatureCollection {
  const features: GeoJSON.Feature[] = []
  const drawing = isDrawing(s)
  if (s.type === 'circle' && s.center) {
    const r = s.radius > 0 ? s.radius : drawing && cursor ? haversine(s.center, cursor) : 0
    if (r > 0) features.push({ type: 'Feature', properties: { role: 'area' }, geometry: { type: 'Polygon', coordinates: [circlePolygon(s.center, r)] } })
  }
  const v = s.vertices
  if (s.type === 'polygon' && v.length) {
    const ring = drawing && cursor ? [...v, cursor] : v
    if (ring.length >= 3) features.push({ type: 'Feature', properties: { role: 'area' }, geometry: { type: 'Polygon', coordinates: [[...ring, ring[0]]] } })
    else features.push({ type: 'Feature', properties: { role: 'line' }, geometry: { type: 'LineString', coordinates: ring.length > 1 ? ring : [ring[0], ring[0]] } })
  }
  if ((s.type === 'polyline' || s.type === 'corridor') && v.length) {
    const line = drawing && cursor ? [...v, cursor] : v
    if (s.type === 'corridor' && line.length >= 2 && s.width > 0) {
      const ring = bufferLine(line, s.width)
      if (ring.length) features.push({ type: 'Feature', properties: { role: 'area' }, geometry: { type: 'Polygon', coordinates: [ring] } })
    }
    if (line.length >= 2) features.push({ type: 'Feature', properties: { role: 'line' }, geometry: { type: 'LineString', coordinates: line } })
  }
  if (drawing) {
    for (const p of v) features.push({ type: 'Feature', properties: { role: 'vertex' }, geometry: { type: 'Point', coordinates: p } })
    if (s.center) features.push({ type: 'Feature', properties: { role: 'vertex' }, geometry: { type: 'Point', coordinates: s.center } })
  }
  return { type: 'FeatureCollection', features }
}
