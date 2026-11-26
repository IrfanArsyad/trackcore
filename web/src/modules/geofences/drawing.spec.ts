import { describe, expect, it } from 'vitest'
import {
  addPoint,
  canUndo,
  cancel,
  createState,
  deleteVertex,
  finish,
  fromGeofence,
  insertVertex,
  midpoints,
  moveVertex,
  previewFeatures,
  radiusHandle,
  setCenter,
  setRadius,
  setRadiusTo,
  setWidth,
  startDraw,
  toGeometry,
  undo,
  validate,
} from './drawing'
import type { LngLat } from '@/shared/map/geo'

const A: LngLat = [106.8, -6.2]
const B: LngLat = [106.81, -6.2]
const C: LngLat = [106.81, -6.21]
const D: LngLat = [106.8, -6.21]

describe('drawing state machine', () => {
  it('starts idle and ignores points', () => {
    const s = createState()
    expect(s.mode).toBe('idle')
    expect(addPoint(s, A)).toBe(s)
    expect(validate(s)).toBe('noShape')
  })

  it('draws a polygon, rejects <3 vertices, finishes into edit mode', () => {
    let s = startDraw('polygon')
    s = addPoint(s, A)
    s = addPoint(s, B)
    expect(finish(s).error).toBe('polygonVertices')
    s = addPoint(s, C)
    s = addPoint(s, C) // duplicate double-click point ignored
    expect(s.vertices).toHaveLength(3)
    const f = finish(s)
    expect(f.error).toBeNull()
    expect(f.state.mode).toBe('edit')
    const g = toGeometry(f.state)!
    expect(g.type).toBe('polygon')
    expect(g.geometry).toEqual({ type: 'Polygon', coordinates: [[A, B, C, A]] })
    expect(g.radius).toBeNull()
  })

  it('rejects polygons whose vertices collapse to fewer than 3 distinct points', () => {
    let s = startDraw('polygon')
    s = addPoint(addPoint(s, A), B)
    s = { ...s, vertices: [A, B, A] }
    expect(validate(s)).toBe('polygonVertices')
  })

  it('draws a circle with centre + radius click', () => {
    let s = startDraw('circle')
    s = addPoint(s, A)
    expect(s.center).toEqual(A)
    expect(validate(s)).toBe('radius')
    s = addPoint(s, B)
    expect(s.mode).toBe('edit')
    expect(s.radius).toBeGreaterThan(1000)
    expect(s.radius).toBeLessThan(1200)
    const g = toGeometry(s)!
    expect(g.geometry).toEqual({ type: 'Point', coordinates: A })
    expect(g.radius).toBeGreaterThan(0)
    expect(radiusHandle(s)![0]).toBeGreaterThan(A[0])
  })

  it('edits circle centre and radius; rejects invalid radius', () => {
    let s = startDraw('circle')
    expect(validate(s)).toBe('circleCenter')
    s = setCenter(s, A)
    s = setRadius(s, 250)
    expect(s.radius).toBe(250)
    expect(setRadius(s, -5)).toBe(s)
    expect(setRadius(s, Number.NaN)).toBe(s)
    s = setRadiusTo(s, B)
    expect(s.radius).toBeGreaterThan(1000)
    expect(setCenter(startDraw('polygon'), A).center).toBeNull()
  })

  it('draws a polyline and a corridor with width', () => {
    let l = startDraw('polyline')
    l = addPoint(l, A)
    expect(finish(l).error).toBe('lineVertices')
    l = addPoint(l, B)
    expect(toGeometry(finish(l).state)).toMatchObject({ type: 'polyline', geometry: { type: 'LineString', coordinates: [A, B] }, width: 25 })

    let c = startDraw('corridor', 40)
    c = addPoint(addPoint(c, A), B)
    expect(c.width).toBe(40)
    c = setWidth(c, 0)
    expect(validate(c)).toBe('width')
    c = setWidth(c, 75)
    expect(toGeometry(c)).toMatchObject({ type: 'corridor', width: 75 })
    expect(setWidth(startDraw('polygon'), 10).width).toBe(0)
  })

  it('moves, inserts and deletes vertices respecting the minimum in edit mode', () => {
    let s = startDraw('polygon')
    for (const p of [A, B, C]) s = addPoint(s, p)
    s = finish(s).state
    s = moveVertex(s, 1, D)
    expect(s.vertices[1]).toEqual(D)
    expect(moveVertex(s, 9, A)).toBe(s)
    expect(deleteVertex(s, 0)).toBe(s) // would drop below 3
    s = insertVertex(s, 1, B)
    expect(s.vertices).toEqual([A, B, D, C])
    expect(insertVertex(s, 10, A)).toBe(s)
    s = deleteVertex(s, 1)
    expect(s.vertices).toEqual([A, D, C])
    // while drawing, deleting below the minimum is allowed
    let d = addPoint(startDraw('polyline'), A)
    d = deleteVertex(d, 0)
    expect(d.vertices).toEqual([])
  })

  it('undoes every operation and cancels', () => {
    let s = startDraw('polygon')
    expect(canUndo(s)).toBe(false)
    s = addPoint(s, A)
    s = addPoint(s, B)
    s = undo(s)
    expect(s.vertices).toEqual([A])
    s = undo(s)
    expect(s.vertices).toEqual([])
    expect(undo(s)).toBe(s)
    // undoing the circle's radius click returns to drawing
    let c = addPoint(addPoint(startDraw('circle'), A), B)
    c = undo(c)
    expect(c.mode).toBe('circle')
    expect(c.radius).toBe(0)
    expect(cancel().mode).toBe('idle')
  })

  it('caps the undo history', () => {
    let s = startDraw('polyline')
    for (let i = 0; i < 150; i++) s = addPoint(s, [106 + i * 0.001, -6])
    expect(s.history.length).toBe(100)
  })

  it('loads existing geofences of every type', () => {
    const poly = fromGeofence({ type: 'polygon', geometry: { type: 'Polygon', coordinates: [[A, B, C, A]] }, radius: null, width: null })
    expect(poly.mode).toBe('edit')
    expect(poly.vertices).toEqual([A, B, C])
    const circle = fromGeofence({ type: 'circle', geometry: { type: 'Point', coordinates: A }, radius: 300, width: null })
    expect(circle).toMatchObject({ center: A, radius: 300 })
    const corr = fromGeofence({ type: 'corridor', geometry: { type: 'LineString', coordinates: [A, B] }, radius: null, width: null })
    expect(corr.width).toBe(50)
    // a saved polyline keeps its server-side distance when edited again
    const line = fromGeofence({ type: 'polyline', geometry: { type: 'LineString', coordinates: [A, B] }, radius: null, width: 60 })
    expect(line.width).toBe(60)
    expect(toGeometry(line)?.width).toBe(60)
    const broken = fromGeofence({ type: 'polygon', geometry: { type: 'Point', coordinates: A }, radius: null, width: null })
    expect(broken.mode).toBe('polygon')
  })

  it('computes midpoints including the closing polygon edge', () => {
    let s = startDraw('polygon')
    for (const p of [A, B, C]) s = addPoint(s, p)
    expect(midpoints(s).map((m) => m.index)).toEqual([1, 2, 3])
    let l = startDraw('polyline')
    for (const p of [A, B, C]) l = addPoint(l, p)
    expect(midpoints(l)).toHaveLength(2)
    expect(midpoints(l)[0].point).toEqual([(A[0] + B[0]) / 2, -6.2])
  })

  it('builds preview features with rubber band and vertices', () => {
    let s = startDraw('polygon')
    s = addPoint(addPoint(s, A), B)
    const fc = previewFeatures(s, C)
    expect(fc.features.some((f) => f.properties?.role === 'area')).toBe(true)
    expect(fc.features.filter((f) => f.properties?.role === 'vertex')).toHaveLength(2)
    const corr = setWidth(addPoint(addPoint(startDraw('corridor'), A), B), 30)
    expect(previewFeatures(finish(corr).state).features.map((f) => f.properties?.role)).toEqual(['area', 'line'])
    const circ = addPoint(startDraw('circle'), A)
    expect(previewFeatures(circ, B).features[0].geometry.type).toBe('Polygon')
    expect(previewFeatures(createState()).features).toEqual([])
  })
})
