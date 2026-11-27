<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import MapView from '@/shared/map/MapView.vue'
import { eventMarkers, type CombinedItem } from '../combined'
import CombinedRouteLayers from './CombinedRouteLayers.vue'

/** Map of the combined report: per-device routes + event markers with a device legend. */
const props = defineProps<{ items: CombinedItem[]; selected: string | null }>()
const emit = defineEmits<{ select: [key: string] }>()
const { t } = useI18n()

function css(name: string, fb: string): string {
  if (typeof document === 'undefined') return fb
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fb
}
// Same categorical order as the chart report (route colours per device).
const colors = ['--tc-info', '--tc-speed-1', '--tc-speed-4', '--tc-speed-3', '--tc-stationary', '--tc-alarm'].map((v, i) =>
  css(v, ['#0b66b8', '#008567', '#e86a17', '#e0a400', '#64748b', '#dc2626'][i]),
)
const legend = computed(() =>
  props.items.map((it, i) => ({
    id: it.deviceId,
    name: it.deviceName || it.deviceId,
    color: colors[i % colors.length],
    events: eventMarkers([it]).length,
    points: it.route.length,
  })),
)
</script>

<template>
  <figure class="relative h-[22rem] overflow-hidden rounded-xl border border-border" data-testid="combined-map" :aria-label="t('reports.combinedMap')">
    <MapView :label="t('reports.combinedMap')">
      <CombinedRouteLayers :items="items" :colors="colors" :selected="selected" @select="emit('select', $event)" />
      <template #overlay>
        <figcaption class="pointer-events-auto absolute bottom-2 left-2 z-10 max-w-[calc(100%-1rem)] rounded-lg border border-border bg-surface/95 px-3 py-2 text-xs shadow-pop" data-testid="combined-legend">
          <ul class="flex flex-col gap-1">
            <li v-for="d in legend" :key="d.id" class="flex items-center gap-2">
              <span class="h-1 w-5 shrink-0 rounded-full" :style="{ background: d.color }" aria-hidden="true" />
              <span class="truncate font-medium">{{ d.name }}</span>
              <span class="shrink-0 text-muted tabular-nums">{{ t('reports.combinedLegend', { events: d.events, points: d.points }) }}</span>
            </li>
          </ul>
        </figcaption>
      </template>
    </MapView>
  </figure>
</template>
