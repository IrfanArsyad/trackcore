<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useTracking } from '../store'

/**
 * Fleetly-style legend with live counts (text + colour, never colour alone).
 * Motion counts include current positions only; offline devices count as
 * offline and online devices with an outdated fix as "Outdated" (shown only
 * when there are any).
 */
const { t } = useI18n()
const tracking = useTracking()
const items = computed(() => [
  { key: 'moving', count: tracking.counts.moving, dot: 'bg-moving', text: 'text-moving-text' },
  { key: 'idle', count: tracking.counts.idle, dot: 'bg-idle', text: 'text-idle-text' },
  { key: 'stationary', count: tracking.counts.stationary, dot: 'bg-stationary', text: 'text-stationary-text' },
  ...(tracking.counts.stale ? [{ key: 'stale', count: tracking.counts.stale, dot: 'border-2 border-dashed border-stationary bg-surface', text: 'text-muted' }] : []),
  { key: 'offline', count: tracking.counts.offline, dot: 'border-2 border-stationary bg-surface', text: 'text-muted' },
])
</script>

<template>
  <section
    class="absolute right-3 bottom-8 z-10 rounded-lg border border-border bg-surface/95 px-3 py-2 text-xs shadow-sm"
    :aria-label="t('tracking.legend')"
    data-testid="map-legend"
  >
    <ul class="space-y-1">
      <li v-for="i in items" :key="i.key" class="flex items-center gap-2 font-semibold" :class="i.text" :data-status="i.key">
        <span class="size-2.5 rounded-full" :class="i.dot" aria-hidden="true" />
        <span class="tabular-nums">{{ i.count }}</span>
        <span>{{ t(`status.${i.key}`) }}</span>
      </li>
    </ul>
  </section>
</template>
