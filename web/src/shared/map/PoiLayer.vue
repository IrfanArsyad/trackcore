<script setup lang="ts">
import { computed, watch } from 'vue'
import type { MapLayerMouseEvent } from 'maplibre-gl'
import type { Poi } from '@/shared/api/types'
import { onMapReady, removeLayers, upsertGeoJSON, useMap } from './context'

/** Points of interest as small diamond-free circle markers (inside <MapView>). */
const props = withDefaults(defineProps<{ pois: Poi[]; visible?: boolean; selectedId?: string | null; idPrefix?: string }>(), {
  visible: true,
  selectedId: null,
  idPrefix: 'poi',
})
const emit = defineEmits<{ select: [id: string] }>()
const { map } = useMap()
const src = props.idPrefix
const layer = `${src}-points`

const fc = computed<GeoJSON.FeatureCollection>(() => ({
  type: 'FeatureCollection',
  features: props.pois
    .filter((p) => Number.isFinite(p.latitude) && Number.isFinite(p.longitude))
    .map((p) => ({
      type: 'Feature',
      properties: { id: p.id, name: p.name, selected: p.id === props.selectedId },
      geometry: { type: 'Point', coordinates: [p.longitude, p.latitude] },
    })),
}))

function onClick(e: MapLayerMouseEvent) {
  const id = e.features?.[0]?.properties?.id
  if (typeof id === 'string') emit('select', id)
}

onMapReady(
  (m) => {
    upsertGeoJSON(m, src, fc.value)
    m.addLayer({
      id: layer,
      type: 'circle',
      source: src,
      paint: {
        'circle-radius': ['case', ['get', 'selected'], 8, 5.5],
        'circle-color': '#7c3aed',
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': 2,
      },
      layout: { visibility: props.visible ? 'visible' : 'none' },
    })
    m.on('click', layer, onClick)
  },
  (m) => {
    m.off('click', layer, onClick)
    removeLayers(m, [layer], [src])
  },
)

watch(fc, (v) => {
  if (map.value?.getSource(src)) upsertGeoJSON(map.value, src, v)
})
watch(
  () => props.visible,
  (v) => {
    if (map.value?.getLayer(layer)) map.value.setLayoutProperty(layer, 'visibility', v ? 'visible' : 'none')
  },
)
</script>

<template>
  <span class="hidden" />
</template>
