<script setup lang="ts">
import { computed } from 'vue'
import type { MarkerState } from '@/shared/status/status'

/** Fleetly-style direction badge: status-coloured arrow rotated by course (decorative). */
const props = withDefaults(defineProps<{ state: MarkerState; course?: number; size?: number }>(), { course: 0, size: 32 })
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
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center justify-center rounded-full border border-border bg-surface"
    :style="{ width: `${size}px`, height: `${size}px` }"
    aria-hidden="true"
  >
    <svg viewBox="0 0 24 24" :width="size * 0.55" :height="size * 0.55" :style="{ transform: `rotate(${course}deg)` }">
      <path
        d="M12 2 20 21 12 16.5 4 21Z"
        :fill="state === 'offline' ? 'none' : color"
        :stroke="color"
        stroke-width="2"
        stroke-linejoin="round"
      />
    </svg>
  </span>
</template>
