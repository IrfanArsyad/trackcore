<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown } from '@lucide/vue'
import { uid } from '@/shared/composables/dom'
import { VEHICLE_CATEGORIES, categoryLabelKey, vehicleCategory, type VehicleCategory } from './icons'
import VehicleIcon from './VehicleIcon.vue'

/**
 * Visual vehicle-category picker (radiogroup with roving tabindex):
 * Arrow keys move and select, Home/End jump, Enter/Space select.
 * `collapsible` shows only the current category on a disclosure button and
 * opens the grid on demand, so long forms (device dialog) stay short.
 */
const model = defineModel<string | null | undefined>()
const props = defineProps<{ label?: string; hint?: string; disabled?: boolean; error?: string; collapsible?: boolean }>()
const { t } = useI18n()
const id = uid('cat')
const group = ref<HTMLElement | null>(null)

const current = computed<VehicleCategory>(() => vehicleCategory(model.value))
const options = computed(() => VEHICLE_CATEGORIES.map((c) => ({ value: c, label: t(categoryLabelKey(c)!) })))
const currentLabel = computed(() => t(categoryLabelKey(current.value)!))
const open = ref(!props.collapsible)

async function toggle() {
  open.value = !open.value
  if (!open.value) return
  await nextTick()
  group.value?.querySelector<HTMLButtonElement>('[aria-checked="true"]')?.focus()
}

function select(c: VehicleCategory) {
  if (props.disabled) return
  model.value = c
}

async function onKey(e: KeyboardEvent, index: number) {
  const n = VEHICLE_CATEGORIES.length
  let next = -1
  if (e.key === 'ArrowRight' || e.key === 'ArrowDown') next = (index + 1) % n
  else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') next = (index - 1 + n) % n
  else if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = n - 1
  else if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    select(VEHICLE_CATEGORIES[index])
    return
  } else return
  e.preventDefault()
  select(VEHICLE_CATEGORIES[next])
  await nextTick()
  group.value?.querySelector<HTMLButtonElement>(`[data-category="${VEHICLE_CATEGORIES[next]}"]`)?.focus()
}
</script>

<template>
  <div class="min-w-0 md:col-span-2">
    <p :id="`${id}-label`" class="tc-label">{{ label ?? t('vehicles.picker') }}</p>
    <button
      v-if="collapsible"
      type="button"
      class="tc-input flex w-full items-center gap-2 text-left sm:w-64"
      :class="open ? 'mb-2' : ''"
      :aria-expanded="open"
      :aria-controls="`${id}-grid`"
      :aria-labelledby="`${id}-label ${id}-current`"
      data-testid="category-toggle"
      @click="toggle"
    >
      <VehicleIcon :category="current" state="moving" marker-style="icon" :size="22" />
      <span :id="`${id}-current`" class="min-w-0 flex-1 truncate">{{ currentLabel }}</span>
      <ChevronDown class="size-4 shrink-0 text-muted transition-transform" :class="open ? 'rotate-180' : ''" aria-hidden="true" />
    </button>
    <div
      v-if="open"
      :id="`${id}-grid`"
      ref="group"
      role="radiogroup"
      :aria-labelledby="`${id}-label`"
      :aria-describedby="error ? `${id}-error` : `${id}-hint`"
      :aria-disabled="disabled || undefined"
      class="grid grid-cols-[repeat(auto-fill,minmax(5.25rem,1fr))] gap-1.5"
      data-testid="category-picker"
    >
      <button
        v-for="(o, i) in options"
        :key="o.value"
        type="button"
        role="radio"
        :aria-checked="current === o.value"
        :tabindex="current === o.value ? 0 : -1"
        :disabled="disabled"
        :data-category="o.value"
        class="flex min-h-[64px] flex-col items-center justify-center gap-1 rounded-lg border px-1 py-1.5 text-center text-[11px] leading-tight transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus disabled:opacity-50"
        :class="current === o.value ? 'border-primary bg-primary-soft font-semibold text-fg' : 'border-border hover:bg-bg-hover'"
        @click="select(o.value)"
        @keydown="onKey($event, i)"
      >
        <VehicleIcon :category="o.value" :state="current === o.value ? 'moving' : 'stationary'" marker-style="icon" :size="30" />
        <span class="line-clamp-2">{{ o.label }}</span>
      </button>
    </div>
    <p v-if="error" :id="`${id}-error`" class="mt-1 text-xs text-danger" role="alert">{{ error }}</p>
    <p v-else :id="`${id}-hint`" class="mt-1 text-xs text-muted">{{ hint ?? t('vehicles.pickerHint') }}</p>
  </div>
</template>
