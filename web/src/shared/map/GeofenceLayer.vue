<script setup lang="ts">
import { watch } from 'vue'
import type { MapLayerMouseEvent } from 'maplibre-gl'
import type { Geofence } from '@/shared/api/types'
import { onMapReady, removeLayers, upsertGeoJSON, useMap } from './context'
import { geofenceCollection } from './geofenceGeometry'

/**
 * Renders geofences (fill + outline + polyline) below vehicle markers.
 * Must be placed inside <MapView>. Emits `select` on click.
 */
const props = withDefaults(defineProps<{ geofences: Geofence[]; visible?: boolean; selectedId?: string | null; idPrefix?: string }>(), {
  visible: true,
  selectedId: null,
  idPrefix: 'geofences',
})
const emit = defineEmits<{ select: [id: string] }>()
const { map } = useMap()
const src = props.idPrefix
const L = { fill: `${src}-fill`, line: `${src}-line`, path: `${src}-path` }

function vis() {
  return props.visible ? 'visible' : 'none'
}

function onClick(e: MapLayerMouseEvent) {
  const id = e.features?.[0]?.properties?.id
  if (typeof id === 'string') emit('select', id)
}

onMapReady(
  (m) => {
    upsertGeoJSON(m, src, geofenceCollection(props.geofences, props.selectedId))
    const before = m.getLayer('vehicles-clusters') ? 'vehicles-clusters' : undefined
    m.addLayer(
      {
        id: L.fill,
        type: 'fill',
        source: src,
        filter: ['==', ['geometry-type'], 'Polygon'],
        paint: { 'fill-color': ['case', ['get', 'selected'], '#FF914D', '#1d5fd1'], 'fill-opacity': ['case', ['get', 'selected'], 0.22, 0.1] },
        layout: { visibility: vis() },
      },
      before,
    )
    m.addLayer(
      {
        id: L.line,
        type: 'line',
        source: src,
        filter: ['==', ['geometry-type'], 'Polygon'],
        paint: { 'line-color': ['case', ['get', 'selected'], '#e8741f', '#1d5fd1'], 'line-width': ['case', ['get', 'selected'], 2.5, 1.5] },
        layout: { visibility: vis() },
      },
      before,
    )
    m.addLayer(
      {
        id: L.path,
        type: 'line',
        source: src,
        filter: ['==', ['geometry-type'], 'LineString'],
        paint: { 'line-color': ['case', ['get', 'selected'], '#e8741f', '#1d5fd1'], 'line-width': 3, 'line-dasharray': [2, 1] },
        layout: { visibility: vis(), 'line-cap': 'round', 'line-join': 'round' },
      },
      before,
    )
    m.on('click', L.fill, onClick)
    m.on('click', L.path, onClick)
  },
  (m) => {
    m.off('click', L.fill, onClick)
    m.off('click', L.path, onClick)
    removeLayers(m, [L.fill, L.line, L.path], [src])
  },
)

watch(
  () => [props.geofences, props.selectedId] as const,
  () => {
    if (map.value?.getSource(src)) upsertGeoJSON(map.value, src, geofenceCollection(props.geofences, props.selectedId))
  },
  { deep: true },
)
watch(
  () => props.visible,
  () => {
    const m = map.value
    if (!m) return
    for (const l of Object.values(L)) if (m.getLayer(l)) m.setLayoutProperty(l, 'visibility', vis())
  },
)
</script>

<template>
  <span class="hidden" />
</template>
