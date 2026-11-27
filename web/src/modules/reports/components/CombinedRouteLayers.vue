<script setup lang="ts">
import { watch } from 'vue'
import type { MapLayerMouseEvent, Map as MlMap } from 'maplibre-gl'
import { onMapReady, removeLayers, upsertGeoJSON, useMap } from '@/shared/map/context'
import { usePrefersReducedMotion } from '@/shared/composables/dom'
import { combinedBounds, eventMarkers, type CombinedItem } from '../combined'

/**
 * Combined report map layers (upstream CombinedReportPage): one coloured
 * route per device, the located events as markers (the selected one
 * enlarged); the map fits all routes.
 */
const props = defineProps<{ items: CombinedItem[]; colors: string[]; selected: string | null }>()
const emit = defineEmits<{ select: [key: string] }>()
const { map } = useMap()
const reduced = usePrefersReducedMotion()

const S = { routes: 'combined-routes', events: 'combined-events' }
const L = { casing: 'combined-routes-casing', line: 'combined-routes-line', events: 'combined-events-points' }

function routesFC(): GeoJSON.FeatureCollection {
  return {
    type: 'FeatureCollection',
    features: props.items
      .map((it, i) => ({ it, i }))
      .filter(({ it }) => it.route.length > 1)
      .map(({ it, i }) => ({ type: 'Feature', properties: { color: props.colors[i % props.colors.length], deviceId: it.deviceId }, geometry: { type: 'LineString', coordinates: it.route } })),
  }
}

function eventsFC(): GeoJSON.FeatureCollection {
  return {
    type: 'FeatureCollection',
    features: eventMarkers(props.items).map((m) => ({
      type: 'Feature',
      properties: { key: m.key, color: props.colors[m.deviceIndex % props.colors.length], selected: m.key === props.selected },
      geometry: { type: 'Point', coordinates: [m.lon, m.lat] },
    })),
  }
}

function fit() {
  const m = map.value
  const bb = combinedBounds(props.items)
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
    { padding: 48, maxZoom: 16, animate: !reduced.value },
  )
}

function onClick(e: MapLayerMouseEvent) {
  const key = e.features?.[0]?.properties?.key
  if (typeof key === 'string') emit('select', key)
}
const enter = () => map.value && (map.value.getCanvas().style.cursor = 'pointer')
const leave = () => map.value && (map.value.getCanvas().style.cursor = '')

onMapReady(
  (m: MlMap) => {
    upsertGeoJSON(m, S.routes, routesFC())
    upsertGeoJSON(m, S.events, eventsFC())
    m.addLayer({ id: L.casing, type: 'line', source: S.routes, paint: { 'line-color': '#ffffff', 'line-width': 7, 'line-opacity': 0.9 }, layout: { 'line-cap': 'round', 'line-join': 'round' } })
    m.addLayer({ id: L.line, type: 'line', source: S.routes, paint: { 'line-color': ['get', 'color'], 'line-width': 4 }, layout: { 'line-cap': 'round', 'line-join': 'round' } })
    m.addLayer({
      id: L.events,
      type: 'circle',
      source: S.events,
      paint: {
        'circle-radius': ['case', ['get', 'selected'], 9, 6],
        'circle-color': ['get', 'color'],
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': ['case', ['get', 'selected'], 3, 2],
      },
    })
    m.on('click', L.events, onClick)
    m.on('mouseenter', L.events, enter)
    m.on('mouseleave', L.events, leave)
    fit()
  },
  (m: MlMap) => {
    m.off('click', L.events, onClick)
    m.off('mouseenter', L.events, enter)
    m.off('mouseleave', L.events, leave)
    removeLayers(m, Object.values(L), Object.values(S))
  },
)

watch(
  () => props.items,
  () => {
    const m = map.value
    if (!m?.getSource(S.routes)) return
    upsertGeoJSON(m, S.routes, routesFC())
    upsertGeoJSON(m, S.events, eventsFC())
    fit()
  },
)
watch(
  () => props.selected,
  (key) => {
    const m = map.value
    if (!m?.getSource(S.events)) return
    upsertGeoJSON(m, S.events, eventsFC())
    const mk = key ? eventMarkers(props.items).find((x) => x.key === key) : undefined
    if (mk) m.easeTo({ center: [mk.lon, mk.lat], zoom: Math.max(m.getZoom(), 14), duration: reduced.value ? 0 : 400 })
  },
)

defineExpose({ fit })
</script>

<template>
  <span class="hidden" />
</template>
