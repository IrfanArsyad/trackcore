<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import maplibregl, { type Map as MlMap, type MapMouseEvent, type Marker } from 'maplibre-gl'
import { onMapReady, removeLayers, upsertGeoJSON, useMap } from '@/shared/map/context'
import type { LngLat } from '@/shared/map/geo'
import {
  addPoint,
  cancel,
  deleteVertex,
  finish,
  insertVertex,
  isDrawing,
  midpoints,
  moveVertex,
  previewFeatures,
  radiusHandle,
  setCenter,
  setRadiusTo,
  undo,
  type DrawError,
  type DrawState,
} from '../drawing'

/**
 * MapLibre integration of the drawing state machine (TC-28-009): click to
 * add vertices, double-click / Enter to finish, Escape to cancel,
 * Backspace / Ctrl+Z to undo; in edit mode focusable, draggable handles
 * (arrow keys nudge, Delete removes) and midpoint handles to insert.
 */
const state = defineModel<DrawState>({ required: true })
const emit = defineEmits<{ error: [e: DrawError | null]; cancel: [] }>()
const { t } = useI18n()
const { map } = useMap()

const SRC = 'geofence-draw'
const LAYERS = ['geofence-draw-fill', 'geofence-draw-line', 'geofence-draw-vertex']
const cursor = ref<LngLat | null>(null)
let markers: { key: string; marker: Marker }[] = []
let signature = ''

function render(m: MlMap, s: DrawState = state.value) {
  upsertGeoJSON(m, SRC, previewFeatures(s, cursor.value))
}

function commit(next: DrawState) {
  state.value = next
}

// ---------------------------------------------------------------- map events
function fromEvent(e: MapMouseEvent): LngLat {
  return [e.lngLat.lng, e.lngLat.lat]
}
function onMarkerTarget(e: MapMouseEvent): boolean {
  const target = e.originalEvent?.target as HTMLElement | null
  return !!target?.closest?.('.maplibregl-marker')
}

function onClick(e: MapMouseEvent) {
  if (!isDrawing(state.value) || onMarkerTarget(e)) return
  const before = state.value
  const next = addPoint(before, fromEvent(e))
  commit(next)
  if (before.type === 'circle' && next.mode === 'edit') emit('error', null)
}
function onDblClick(e: MapMouseEvent) {
  if (!isDrawing(state.value)) return
  e.preventDefault()
  doFinish()
}
function onMove(e: MapMouseEvent) {
  if (!isDrawing(state.value)) {
    if (cursor.value) cursor.value = null
    return
  }
  cursor.value = fromEvent(e)
  if (map.value) render(map.value)
}

function doFinish() {
  const r = finish(state.value)
  commit(r.state)
  emit('error', r.error)
}

function isEditable(el: EventTarget | null): boolean {
  const h = el as HTMLElement | null
  if (!h || !h.tagName) return false
  return ['INPUT', 'TEXTAREA', 'SELECT'].includes(h.tagName) || h.isContentEditable || !!h.closest?.('[role="dialog"]')
}

function onDocKey(e: KeyboardEvent) {
  if (isEditable(e.target)) return
  const drawing = isDrawing(state.value)
  if ((e.key === 'z' || e.key === 'Z') && (e.ctrlKey || e.metaKey) && state.value.mode !== 'idle') {
    commit(undo(state.value))
  } else if (!drawing) {
    return
  } else if (e.key === 'Enter') {
    doFinish()
  } else if (e.key === 'Escape') {
    commit(cancel())
    emit('cancel')
  } else if (e.key === 'Backspace') {
    commit(undo(state.value))
  } else {
    return
  }
  e.preventDefault()
}

// ---------------------------------------------------------------- handles
function lngLatOf(mk: Marker): LngLat {
  const p = mk.getLngLat()
  return [p.lng, p.lat]
}

function nudge(m: MlMap, p: LngLat, e: KeyboardEvent): LngLat | null {
  const d = e.shiftKey ? 20 : 4
  const delta = { ArrowLeft: [-d, 0], ArrowRight: [d, 0], ArrowUp: [0, -d], ArrowDown: [0, d] }[e.key]
  if (!delta) return null
  const px = m.project(p)
  const ll = m.unproject([px.x + delta[0], px.y + delta[1]])
  return [ll.lng, ll.lat]
}

function handleEl(label: string, kind: 'vertex' | 'mid' | 'center' | 'radius'): HTMLButtonElement {
  const b = document.createElement('button')
  b.type = 'button'
  b.setAttribute('aria-label', label)
  b.title = label
  b.className =
    kind === 'mid'
      ? 'block size-3 rounded-full border-2 border-white bg-[#e8741f]/70 shadow outline-none focus-visible:ring-2 focus-visible:ring-[var(--tc-focus)] hover:bg-[#e8741f]'
      : kind === 'radius'
        ? 'block size-4 rounded-sm border-2 border-white bg-[#1d5fd1] shadow outline-none focus-visible:ring-2 focus-visible:ring-[var(--tc-focus)]'
        : 'block size-4 rounded-full border-2 border-white bg-[#e8741f] shadow outline-none focus-visible:ring-2 focus-visible:ring-[var(--tc-focus)] cursor-move'
  b.dataset.handle = kind
  return b
}

function clearMarkers() {
  for (const m of markers) m.marker.remove()
  markers = []
}

function sigOf(s: DrawState) {
  return `${s.mode}|${s.type}|${s.vertices.length}|${!!s.center}|${s.radius > 0}`
}

function addHandle(m: MlMap, key: string, p: LngLat, el: HTMLButtonElement, draggable: boolean, onDrop: (p: LngLat) => DrawState, onKey?: (e: KeyboardEvent, p: LngLat) => DrawState | null) {
  const mk = new maplibregl.Marker({ element: el, draggable }).setLngLat(p).addTo(m)
  el.dataset.key = key
  if (draggable) {
    mk.on('drag', () => render(m, onDrop(lngLatOf(mk))))
    mk.on('dragend', () => commit(onDrop(lngLatOf(mk))))
  }
  el.addEventListener('keydown', (e) => {
    const next = onKey?.(e, lngLatOf(mk))
    if (next) {
      e.preventDefault()
      e.stopPropagation()
      commit(next)
    }
  })
  el.addEventListener('click', (e) => e.stopPropagation())
  markers.push({ key, marker: mk })
}

function syncHandles(m: MlMap, s: DrawState) {
  const sig = sigOf(s)
  if (sig !== signature) {
    const focusedKey = (document.activeElement as HTMLElement | null)?.dataset?.key
    signature = sig
    clearMarkers()
    if (s.mode === 'edit') buildHandles(m, s)
    if (focusedKey) (markers.find((x) => x.key === focusedKey)?.marker.getElement() as HTMLElement | undefined)?.focus()
    return
  }
  // same structure: move existing handles
  for (const { key, marker } of markers) {
    const [kind, idx] = key.split(':')
    let p: LngLat | null = null
    if (kind === 'v') p = s.vertices[Number(idx)] ?? null
    else if (kind === 'm') p = midpoints(s).find((x) => x.index === Number(idx))?.point ?? null
    else if (kind === 'c') p = s.center
    else if (kind === 'r') p = radiusHandle(s)
    if (p) marker.setLngLat(p)
  }
}

function buildHandles(m: MlMap, s: DrawState) {
  if (s.type === 'circle') {
    if (s.center) {
      addHandle(
        m,
        'c',
        s.center,
        handleEl(t('geofences.centerHandle'), 'center'),
        true,
        (p) => setCenter(state.value, p),
        (e, p) => {
          const n = nudge(m, p, e)
          return n ? setCenter(state.value, n) : null
        },
      )
    }
    const rh = radiusHandle(s)
    if (rh) {
      addHandle(
        m,
        'r',
        rh,
        handleEl(t('geofences.radiusHandle'), 'radius'),
        true,
        (p) => setRadiusTo(state.value, p),
        (e, p) => {
          const n = nudge(m, p, e)
          return n ? setRadiusTo(state.value, n) : null
        },
      )
    }
    return
  }
  s.vertices.forEach((v, i) => {
    addHandle(
      m,
      `v:${i}`,
      v,
      handleEl(t('geofences.vertexHandle', { n: i + 1 }), 'vertex'),
      true,
      (p) => moveVertex(state.value, i, p),
      (e, p) => {
        if (e.key === 'Delete' || e.key === 'Backspace') return deleteVertex(state.value, i)
        const n = nudge(m, p, e)
        return n ? moveVertex(state.value, i, n) : null
      },
    )
  })
  for (const mp of midpoints(s)) {
    const a = mp.index
    const b = mp.index + 1 > s.vertices.length ? 1 : mp.index + 1
    const el = handleEl(t('geofences.midpointHandle', { a, b }), 'mid')
    el.addEventListener('click', () => commit(insertVertex(state.value, mp.index, midpoints(state.value).find((x) => x.index === mp.index)?.point ?? mp.point)))
    addHandle(m, `m:${mp.index}`, mp.point, el, false, () => state.value)
  }
}

// ---------------------------------------------------------------- lifecycle
onMapReady(
  (m) => {
    upsertGeoJSON(m, SRC, previewFeatures(state.value))
    m.addLayer({ id: LAYERS[0], type: 'fill', source: SRC, filter: ['==', ['get', 'role'], 'area'], paint: { 'fill-color': '#FF914D', 'fill-opacity': 0.2 } })
    m.addLayer({
      id: LAYERS[1],
      type: 'line',
      source: SRC,
      filter: ['in', ['get', 'role'], ['literal', ['area', 'line']]],
      paint: { 'line-color': '#e8741f', 'line-width': 2.5 },
      layout: { 'line-join': 'round', 'line-cap': 'round' },
    })
    m.addLayer({
      id: LAYERS[2],
      type: 'circle',
      source: SRC,
      filter: ['==', ['get', 'role'], 'vertex'],
      paint: { 'circle-radius': 5, 'circle-color': '#ffffff', 'circle-stroke-color': '#e8741f', 'circle-stroke-width': 2 },
    })
    m.on('click', onClick)
    m.on('dblclick', onDblClick)
    m.on('mousemove', onMove)
    document.addEventListener('keydown', onDocKey)
    syncMode(m, state.value)
    syncHandles(m, state.value)
  },
  (m) => {
    m.off('click', onClick)
    m.off('dblclick', onDblClick)
    m.off('mousemove', onMove)
    clearMarkers()
    m.doubleClickZoom.enable()
    m.getCanvas().style.cursor = ''
    removeLayers(m, LAYERS, [SRC])
  },
)
onBeforeUnmount(() => document.removeEventListener('keydown', onDocKey))

function syncMode(m: MlMap, s: DrawState) {
  const drawing = isDrawing(s)
  if (drawing) m.doubleClickZoom.disable()
  else m.doubleClickZoom.enable()
  m.getCanvas().style.cursor = drawing ? 'crosshair' : ''
}

watch(
  state,
  (s) => {
    const m = map.value
    if (!m || !m.getSource(SRC)) return
    if (!isDrawing(s)) cursor.value = null
    render(m, s)
    syncMode(m, s)
    syncHandles(m, s)
  },
  { deep: true },
)
</script>

<template>
  <span class="hidden" />
</template>
