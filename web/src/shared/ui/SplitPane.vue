<script setup lang="ts">
import { computed, ref } from 'vue'

/**
 * Horizontal split: resizable side panel (default 360px, 340–380px per the
 * design system, user may widen up to `max`) + flexible main area.
 * The separator is keyboard operable (Left/Right/Home/End) and exposes
 * `role="separator"` with aria-valuenow.
 */
const props = withDefaults(defineProps<{ min?: number; max?: number; initial?: number; storageKey?: string; label: string }>(), {
  min: 340,
  max: 520,
  initial: 360,
})

function load(): number {
  if (!props.storageKey) return props.initial
  try {
    const v = Number(localStorage.getItem(props.storageKey))
    return Number.isFinite(v) && v >= props.min && v <= props.max ? v : props.initial
  } catch {
    return props.initial
  }
}

const width = ref(load())
const dragging = ref(false)
const clamp = (v: number) => Math.min(props.max, Math.max(props.min, Math.round(v)))
const style = computed(() => ({ width: `${width.value}px` }))

function persist() {
  if (!props.storageKey) return
  try {
    localStorage.setItem(props.storageKey, String(width.value))
  } catch {
    /* ignore */
  }
}

function onPointerDown(e: PointerEvent) {
  const el = e.currentTarget as HTMLElement
  el.setPointerCapture(e.pointerId)
  dragging.value = true
  const startX = e.clientX
  const startW = width.value
  const move = (ev: PointerEvent) => (width.value = clamp(startW + ev.clientX - startX))
  const up = () => {
    dragging.value = false
    el.removeEventListener('pointermove', move)
    el.removeEventListener('pointerup', up)
    el.removeEventListener('pointercancel', up)
    persist()
  }
  el.addEventListener('pointermove', move)
  el.addEventListener('pointerup', up)
  el.addEventListener('pointercancel', up)
}

function onKey(e: KeyboardEvent) {
  const step = e.shiftKey ? 40 : 10
  if (e.key === 'ArrowLeft') width.value = clamp(width.value - step)
  else if (e.key === 'ArrowRight') width.value = clamp(width.value + step)
  else if (e.key === 'Home') width.value = props.min
  else if (e.key === 'End') width.value = props.max
  else return
  e.preventDefault()
  persist()
}
</script>

<template>
  <div class="flex min-h-0 flex-1" :class="dragging ? 'select-none' : ''">
    <div class="flex min-h-0 shrink-0 flex-col" :style="style">
      <slot name="side" />
    </div>
    <div
      role="separator"
      aria-orientation="vertical"
      :aria-label="label"
      :aria-valuenow="width"
      :aria-valuemin="min"
      :aria-valuemax="max"
      tabindex="0"
      class="group relative z-10 w-3 shrink-0 cursor-col-resize touch-none"
      @pointerdown="onPointerDown"
      @keydown="onKey"
    >
      <span class="absolute inset-y-0 left-1/2 w-px -translate-x-1/2 bg-transparent transition-colors group-hover:bg-border-strong group-focus-visible:bg-focus" :class="dragging ? '!bg-primary' : ''" />
    </div>
    <div class="relative flex min-h-0 min-w-0 flex-1 flex-col">
      <slot />
    </div>
  </div>
</template>
