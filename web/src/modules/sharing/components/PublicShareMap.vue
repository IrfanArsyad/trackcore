<script setup lang="ts">
import { computed, watch } from 'vue'
import type { Map as MlMap } from 'maplibre-gl'
import type { SharePublicDevice } from '@/shared/api/types'
import { onMapReady, removeLayers, upsertGeoJSON, useMap } from '@/shared/map/context'
import { bboxOf, type LngLat } from '@/shared/map/geo'
import { isStale, markerStateOf } from '@/shared/status/status'
import { useNow } from '@/shared/composables/dom'
import { markerImageExpression } from '@/shared/map/markers'
import { usePreferences } from '@/shared/session/preferences'

/** Markers for the public share page (no clustering; few vehicles). */
const prefs = usePreferences()
const props = defineProps<{ items: SharePublicDevice[] }>()
const { map } = useMap()
const now = useNow(30_000)
const SRC = 'shared-vehicles'
const LAYER = 'shared-vehicles-markers'
let fitted = false

const fc = computed<GeoJSON.FeatureCollection>(() => ({
  type: 'FeatureCollection',
  features: props.items
    .filter((d) => Number.isFinite(d.latitude) && Number.isFinite(d.longitude))
    .map((d) => ({
      type: 'Feature',
      properties: {
        state: markerStateOf({ status: d.status }, { speed: d.speed, attributes: {} }, isStale(d.status, d.fixTime, now.value)),
        course: d.course ?? 0,
      },
      geometry: { type: 'Point', coordinates: [d.longitude, d.latitude] },
    })),
}))

function fit(m: MlMap) {
  const pts = fc.value.features.map((f) => (f.geometry as GeoJSON.Point).coordinates as LngLat)
  const bb = bboxOf(pts)
  if (!bb) return
  fitted = true
  if (pts.length === 1) m.jumpTo({ center: pts[0], zoom: 15 })
  else m.fitBounds([[bb[0], bb[1]], [bb[2], bb[3]]], { padding: 64, maxZoom: 15, animate: false })
}

watch(
  () => prefs.markerStyle,
  (style) => {
    if (map.value?.getLayer(LAYER)) map.value.setLayoutProperty(LAYER, 'icon-image', markerImageExpression(style))
  },
)

onMapReady(
  (m) => {
    upsertGeoJSON(m, SRC, fc.value)
    m.addLayer({
      id: LAYER,
      type: 'symbol',
      source: SRC,
      layout: {
        'icon-image': markerImageExpression(prefs.markerStyle),
        'icon-rotate': ['get', 'course'],
        'icon-rotation-alignment': 'map',
        'icon-allow-overlap': true,
      },
    })
    fit(m)
  },
  (m) => removeLayers(m, [LAYER], [SRC]),
)

watch(fc, (v) => {
  const m = map.value
  if (!m?.getSource(SRC)) return
  upsertGeoJSON(m, SRC, v)
  if (!fitted) fit(m)
})

defineExpose({ fit: () => map.value && fit(map.value) })
</script>

<template>
  <span class="hidden" />
</template>
