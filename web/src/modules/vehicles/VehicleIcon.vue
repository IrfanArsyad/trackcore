<script setup lang="ts">
import { computed } from 'vue'
import type { MarkerStylePref } from '@/shared/api/types'
import type { MarkerState } from '@/shared/status/status'
import { usePreferences } from '@/shared/session/preferences'
import DirectionIcon from '@/modules/tracking/components/DirectionIcon.vue'
import { DETAIL_OPACITY, VEHICLE_ICONS, vehicleCategory } from './icons'

/**
 * Vehicle marker glyph for lists, cards and forms. `markerStyle='arrow'`
 * renders the directional arrow badge; `'icon'` the category silhouette
 * rotated by course, filled with the status colour (offline: hollow).
 * Decorative unless `label` is given — callers always show status as text.
 */
const props = withDefaults(
  defineProps<{
    category?: string | null
    state?: MarkerState
    course?: number
    size?: number
    markerStyle?: MarkerStylePref
    label?: string
  }>(),
  { category: null, state: 'stationary', course: 0, size: 28, markerStyle: undefined, label: undefined },
)
const prefs = usePreferences()
const style = computed<MarkerStylePref>(() => props.markerStyle ?? prefs.markerStyle)
const icon = computed(() => VEHICLE_ICONS[vehicleCategory(props.category)])
const color = computed(
  () =>
    ({
      moving: 'var(--tc-moving)',
      idle: 'var(--tc-idle)',
      stationary: 'var(--tc-stationary)',
      alarm: 'var(--tc-alarm)',
      offline: 'var(--tc-stationary)',
    })[props.state],
)
const hollow = computed(() => props.state === 'offline')
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center justify-center"
    :role="label ? 'img' : undefined"
    :aria-label="label"
    :aria-hidden="label ? undefined : 'true'"
    :data-marker-style="style"
    :data-category="vehicleCategory(category)"
    data-testid="vehicle-icon"
  >
    <DirectionIcon v-if="style === 'arrow'" :state="state" :course="course" :size="size" />
    <span
      v-else
      class="inline-flex items-center justify-center rounded-full border border-border bg-surface"
      :style="{ width: `${size}px`, height: `${size}px` }"
    >
      <svg viewBox="0 0 32 32" :width="size * 0.82" :height="size * 0.82" :style="{ transform: `rotate(${course}deg)` }" focusable="false">
        <path
          :d="icon.paths[0]"
          :fill="hollow ? '#ffffff' : color"
          :stroke="hollow ? color : '#ffffff'"
          stroke-width="2"
          stroke-linejoin="round"
          paint-order="stroke"
        />
        <path
          v-for="(d, i) in icon.paths.slice(1)"
          :key="i"
          :d="d"
          :fill="hollow ? color : '#ffffff'"
          :fill-opacity="hollow ? 0.5 : DETAIL_OPACITY"
        />
      </svg>
    </span>
  </span>
</template>
