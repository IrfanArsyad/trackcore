<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check } from '@lucide/vue'
import type { MapLayerConfig } from '@/shared/api/types'
import { basemapLabel } from './basemapLabels'

/**
 * Basemap swatch grid (radiogroup with roving focus: arrow keys move and
 * select, Home/End jump). Swatches show the catalogue `preview` colour and
 * the localized basemap name (falling back to the server name).
 */
const model = defineModel<string>({ required: true })
const props = defineProps<{ layers: MapLayerConfig[]; label: string; compact?: boolean }>()
const { t, te } = useI18n()
const root = ref<HTMLElement | null>(null)

function name(l: MapLayerConfig) {
  return basemapLabel(l, { t, te })
}

async function move(e: KeyboardEvent, idx: number) {
  const n = props.layers.length
  let next = idx
  if (e.key === 'ArrowRight' || e.key === 'ArrowDown') next = (idx + 1) % n
  else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') next = (idx - 1 + n) % n
  else if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = n - 1
  else return
  e.preventDefault()
  model.value = props.layers[next].id
  await nextTick()
  root.value?.querySelectorAll<HTMLElement>('[role="radio"]')[next]?.focus()
}

function isActive(l: MapLayerConfig, idx: number) {
  return model.value === l.id || (!props.layers.some((x) => x.id === model.value) && idx === 0)
}
</script>

<template>
  <div ref="root" role="radiogroup" :aria-label="label" class="grid gap-2" :class="compact ? 'grid-cols-3' : 'grid-cols-3 sm:grid-cols-5'" data-testid="basemap-picker">
    <button
      v-for="(l, i) in layers"
      :key="l.id"
      type="button"
      role="radio"
      :aria-checked="isActive(l, i)"
      :tabindex="isActive(l, i) ? 0 : -1"
      class="group flex min-w-0 flex-col items-stretch gap-1 rounded-lg p-1 text-left focus-visible:outline-2 focus-visible:outline-focus"
      :class="isActive(l, i) ? 'bg-primary-soft' : 'hover:bg-bg-hover'"
      :data-basemap="l.id"
      @click="model = l.id"
      @keydown="move($event, i)"
    >
      <span
        class="relative block h-10 w-full overflow-hidden rounded-md border"
        :class="isActive(l, i) ? 'border-primary' : 'border-border'"
        :style="{ background: l.preview ?? 'var(--tc-bg-active)' }"
        aria-hidden="true"
      >
        <span v-if="l.type === 'vector'" class="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 rotate-[-12deg] bg-white/80" />
        <span v-if="l.type === 'vector'" class="absolute inset-y-0 left-1/3 w-1 bg-white/70" />
        <span v-if="isActive(l, i)" class="absolute top-1 right-1 inline-flex size-4 items-center justify-center rounded-full bg-primary text-on-primary">
          <Check class="size-3" />
        </span>
      </span>
      <span class="truncate text-xs font-medium" :title="name(l)">{{ name(l) }}</span>
    </button>
    <p v-if="!layers.length" class="col-span-full text-xs text-muted">{{ t('map.noBasemaps') }}</p>
  </div>
</template>
