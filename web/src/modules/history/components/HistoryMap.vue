<script setup lang="ts">
import { watch } from 'vue'
import type { MapLayerMouseEvent, Map as MlMap } from 'maplibre-gl'
import { emptyFC, onMapReady, removeLayers, upsertGeoJSON, useMap } from '@/shared/map/context'
import { bboxOf, type LngLat } from '@/shared/map/geo'
import { usePrefersReducedMotion } from '@/shared/composables/dom'
import { markerImageExpression } from '@/shared/map/markers'
import { usePreferences } from '@/shared/session/preferences'
import { vehicleCategory } from '@/modules/vehicles/icons'
import { routeSegments, type Sample } from '../playback'
import type { ServerRoute } from '../route'

/**
 * History route layers (TC-28-008): speed-band coloured route, stop and
 * event markers (click to seek) and the rotated playback cursor.
 */
const props = defineProps<{ route: ServerRoute | null; sample: Sample | null; follow: boolean; category?: string | null }>()
const emit = defineEmits<{ seek: [t: number] }>()
const { map } = useMap()
const reduced = usePrefersReducedMotion()
const prefs = usePreferences()

const S = { route: 'history-route', stops: 'history-stops', events: 'history-events', cursor: 'history-cursor' }
const L = { casing: 'history-route-casing', line: 'history-route-line', stops: 'history-stops-points', events: 'history-events-points', cursor: 'history-cursor-symbol' }

function speedColors(): string[] {
  const css = getComputedStyle(document.documentElement)
  const fb = ['#008567', '#6aa84f', '#e0a400', '#e86a17', '#c81e1e']
  return fb.map((c, i) => css.getPropertyValue(`--tc-speed-${i + 1}`).trim() || c)
}

function routeFC(): GeoJSON.FeatureCollection {
  if (!props.route) return emptyFC()
  return {
    type: 'FeatureCollection',
    features: routeSegments(props.route).map((s) => ({ type: 'Feature', properties: { band: s.band }, geometry: { type: 'LineString', coordinates: s.coords } })),
  }
}

function stopsFC(): GeoJSON.FeatureCollection {
  return {
    type: 'FeatureCollection',
    features: (props.route?.stops ?? [])
      .filter((s) => Number.isFinite(s.latitude) && Number.isFinite(s.longitude))
      .map((s) => ({ type: 'Feature', properties: { t: Date.parse(s.startTime), idle: !!s.idle }, geometry: { type: 'Point', coordinates: [s.longitude, s.latitude] } })),
  }
}

function eventsFC(): GeoJSON.FeatureCollection {
  const r = props.route
  if (!r) return emptyFC()
  const byId = new Map(r.points.map((p) => [p.id, p]))
  const feats: GeoJSON.Feature[] = []
  for (const e of r.events ?? []) {
    const t = Date.parse(e.eventTime)
    // the route API places events itself (latitude/longitude of the event position)
    if (Number.isFinite(e.latitude) && Number.isFinite(e.longitude)) {
      feats.push({ type: 'Feature', properties: { t, type: e.type }, geometry: { type: 'Point', coordinates: [e.longitude as number, e.latitude as number] } })
      continue
    }
    const p = e.positionId !== null && e.positionId !== undefined ? byId.get(e.positionId) : undefined
    const at = p ?? r.points.reduce<(typeof r.points)[number] | undefined>((best, x) => (!best || Math.abs(Date.parse(x.t) - t) < Math.abs(Date.parse(best.t) - t) ? x : best), undefined)
    if (!at) continue
    feats.push({ type: 'Feature', properties: { t, type: e.type }, geometry: { type: 'Point', coordinates: [at.lon, at.lat] } })
  }
  return { type: 'FeatureCollection', features: feats }
}

function cursorFC(): GeoJSON.FeatureCollection {
  const s = props.sample
  if (!s) return emptyFC()
  return { type: 'FeatureCollection', features: [{ type: 'Feature', properties: { course: s.course, state: 'moving', selected: true, category: vehicleCategory(props.category) }, geometry: { type: 'Point', coordinates: [s.lon, s.lat] } }] }
}

function fit() {
  const m = map.value
  const pts = (props.route?.points ?? []).map((p) => [p.lon, p.lat] as LngLat)
  const bb = bboxOf(pts)
  if (!m || !bb) return
  if (bb[0] === bb[2] && bb[1] === bb[3]) {
    m.jumpTo({ center: [bb[0], bb[1]], zoom: 15 })
    return
  }
  m.fitBounds(
    [
      [bb[0], bb[1]],
      [bb[2], bb[3]],
    ],
    { padding: 56, maxZoom: 16, animate: !reduced.value },
  )
}

function onPointClick(e: MapLayerMouseEvent) {
  const t = Number(e.features?.[0]?.properties?.t)
  if (Number.isFinite(t)) emit('seek', t)
}
function pointer(on: boolean) {
  if (map.value) map.value.getCanvas().style.cursor = on ? 'pointer' : ''
}
const enter = () => pointer(true)
const leave = () => pointer(false)

watch(
  () => prefs.markerStyle,
  (style) => {
    const m = map.value
    if (m?.getLayer(L.cursor)) m.setLayoutProperty(L.cursor, 'icon-image', markerImageExpression(style))
  },
)
watch(
  () => props.category,
  () => {
    const m = map.value
    if (m?.getSource(S.cursor)) upsertGeoJSON(m, S.cursor, cursorFC())
  },
)

onMapReady(
  (m: MlMap) => {
    const colors = speedColors()
    upsertGeoJSON(m, S.route, routeFC())
    upsertGeoJSON(m, S.stops, stopsFC())
    upsertGeoJSON(m, S.events, eventsFC())
    upsertGeoJSON(m, S.cursor, cursorFC())
    m.addLayer({ id: L.casing, type: 'line', source: S.route, paint: { 'line-color': '#ffffff', 'line-width': 7, 'line-opacity': 0.9 }, layout: { 'line-cap': 'round', 'line-join': 'round' } })
    m.addLayer({
      id: L.line,
      type: 'line',
      source: S.route,
      paint: { 'line-color': ['match', ['get', 'band'], 1, colors[0], 2, colors[1], 3, colors[2], 4, colors[3], colors[4]], 'line-width': 4 },
      layout: { 'line-cap': 'round', 'line-join': 'round' },
    })
    m.addLayer({
      id: L.stops,
      type: 'circle',
      source: S.stops,
      paint: { 'circle-radius': 7, 'circle-color': ['case', ['get', 'idle'], '#f59e0b', '#3f3f46'], 'circle-stroke-color': '#ffffff', 'circle-stroke-width': 2 },
    })
    m.addLayer({
      id: L.events,
      type: 'circle',
      source: S.events,
      paint: { 'circle-radius': 5, 'circle-color': '#dc2626', 'circle-stroke-color': '#ffffff', 'circle-stroke-width': 2 },
    })
    m.addLayer({
      id: L.cursor,
      type: 'symbol',
      source: S.cursor,
      layout: { 'icon-image': markerImageExpression(prefs.markerStyle), 'icon-rotate': ['get', 'course'], 'icon-rotation-alignment': 'map', 'icon-allow-overlap': true, 'icon-ignore-placement': true },
    })
    for (const l of [L.stops, L.events]) {
      m.on('click', l, onPointClick)
      m.on('mouseenter', l, enter)
      m.on('mouseleave', l, leave)
    }
    fit()
  },
  (m: MlMap) => {
    for (const l of [L.stops, L.events]) {
      m.off('click', l, onPointClick)
      m.off('mouseenter', l, enter)
      m.off('mouseleave', l, leave)
    }
    removeLayers(m, Object.values(L), Object.values(S))
  },
)

watch(
  () => props.route,
  () => {
    const m = map.value
    if (!m?.getSource(S.route)) return
    upsertGeoJSON(m, S.route, routeFC())
    upsertGeoJSON(m, S.stops, stopsFC())
    upsertGeoJSON(m, S.events, eventsFC())
    fit()
  },
)
watch(
  () => props.sample,
  (s) => {
    const m = map.value
    if (!m?.getSource(S.cursor)) return
    upsertGeoJSON(m, S.cursor, cursorFC())
    if (s && props.follow) m.jumpTo({ center: [s.lon, s.lat] })
  },
)

defineExpose({ fit })
</script>

<template>
  <span class="hidden" />
</template>
