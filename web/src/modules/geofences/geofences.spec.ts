import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import type { Geofence } from '@/shared/api/types'
import { addPoint, startDraw, finish, setRadius, setCenter } from './drawing'
import { buildPayload, emptyForm, formFromGeofence, measure } from './geofenceForm'
import { normalizeVisit } from './visits'
import CoordinateEditor from './components/CoordinateEditor.vue'

describe('geofence payload', () => {
  it('builds a polygon payload with speed limit converted to m/s', () => {
    let s = startDraw('polygon')
    for (const p of [
      [106.8, -6.2],
      [106.81, -6.2],
      [106.81, -6.21],
    ] as [number, number][])
      s = addPoint(s, p)
    const body = buildPayload({ ...emptyForm(), name: ' Depot ', speedLimit: 36 }, finish(s).state, 'kmh')!
    expect(body).toMatchObject({ name: 'Depot', type: 'polygon', radius: null, width: null, speedLimit: 10, calendarId: null })
    expect(body.geometry.type).toBe('Polygon')
    expect(buildPayload(emptyForm(), startDraw('polygon'), 'kmh')).toBeNull()
  })

  it('round-trips form values from a geofence', () => {
    const g: Geofence = { id: '1', name: 'G', type: 'circle', geometry: { type: 'Point', coordinates: [1, 2] }, radius: 100, speedLimit: 10, attributes: { a: 1 } }
    expect(formFromGeofence(g, 'kmh')).toEqual({ name: 'G', description: '', calendarId: null, speedLimit: 36, attributes: { a: 1 } })
    expect(formFromGeofence({ ...g, speedLimit: null }, 'kmh').speedLimit).toBeNull()
  })

  it('measures area and length', () => {
    const c = setRadius(setCenter(startDraw('circle'), [106, -6]), 100)
    expect(measure(c)?.value).toBeCloseTo(Math.PI * 10000, 3)
    let l = startDraw('polyline')
    l = addPoint(addPoint(l, [106, -6]), [106.01, -6])
    expect(measure(l)).toMatchObject({ kind: 'length' })
    expect(measure(startDraw('polygon'))).toBeNull()
  })
})

describe('visits', () => {
  it('normalises alternative field names and computes durations', () => {
    expect(normalizeVisit({ deviceId: 'd', enterTime: '2026-01-01T00:00:00Z', exitTime: '2026-01-01T00:10:00Z' })).toMatchObject({ enter: '2026-01-01T00:00:00Z', duration: 600 })
    // open visit (real shape): exitTime and duration are null while inside
    const now = Date.parse('2026-01-01T00:05:00Z')
    expect(
      normalizeVisit({ id: 'v', deviceId: 'd', geofenceId: 'g', geofenceName: 'G', enterTime: '2026-01-01T00:00:00Z', exitTime: null, enterPositionId: 1, exitPositionId: null, duration: null, open: true }, 0, now),
    ).toMatchObject({ key: 'v', exit: null, duration: 300, open: true })
  })
})

describe('CoordinateEditor', () => {
  it('adds vertices and edits a coordinate through inputs', async () => {
    setActivePinia(createPinia())
    const w = mount(CoordinateEditor, { props: { modelValue: startDraw('polygon'), fallbackPoint: [106.8, -6.2] as [number, number], 'onUpdate:modelValue': (v: unknown) => w.setProps({ modelValue: v as never }) } })
    await w.get('[data-testid="add-vertex"]').trigger('click')
    await w.get('[data-testid="add-vertex"]').trigger('click')
    const state = () => w.props('modelValue') as ReturnType<typeof startDraw>
    expect(state().vertices).toHaveLength(2)
    const lat = w.get('input[aria-label="Vertex 1 Latitude"]')
    await lat.setValue('-6.25')
    await lat.trigger('change')
    expect(state().vertices[0][1]).toBe(-6.25)
    // out-of-range values are ignored
    await lat.setValue('-95')
    await lat.trigger('change')
    expect(state().vertices[0][1]).toBe(-6.25)
    await w.get('button[aria-label="Remove vertex 2"]').trigger('click')
    expect(state().vertices).toHaveLength(1)
  })

  it('edits circle centre and radius', async () => {
    const w = mount(CoordinateEditor, { props: { modelValue: startDraw('circle'), fallbackPoint: [106.8, -6.2] as [number, number], 'onUpdate:modelValue': (v: unknown) => w.setProps({ modelValue: v as never }) } })
    await w.get('#gf-c-lat').setValue('-6.3')
    await w.get('#gf-c-lat').trigger('change')
    await w.get('#gf-radius').setValue('250')
    await w.get('#gf-radius').trigger('change')
    const s = w.props('modelValue') as ReturnType<typeof startDraw>
    expect(s.center).toEqual([106.8, -6.3])
    expect(s.radius).toBe(250)
  })
})
