<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { resolveSnap, snapHeights, stepSnap, type SheetSnap } from './sheet'

/**
 * Draggable bottom sheet for the mobile map layout (TC-28-011).
 * Pointer drag with velocity-based snapping (peek / half / full); the handle
 * is a button: Enter/Space toggles, ArrowUp/ArrowDown step between snaps.
 */
const snap = defineModel<SheetSnap>('snap', { default: 'peek' })
const props = withDefaults(defineProps<{ label: string; peek?: number }>(), { peek: 132 })
const { t } = useI18n()

const viewport = ref(typeof window !== 'undefined' ? window.innerHeight : 800)
const heights = computed(() => snapHeights(viewport.value, props.peek))
const dragHeight = ref<number | null>(null)
const height = computed(() => dragHeight.value ?? heights.value[snap.value])

function onResize() {
  viewport.value = window.innerHeight
}
onMounted(() => window.addEventListener('resize', onResize))
onBeforeUnmount(() => window.removeEventListener('resize', onResize))

let startY = 0
let startH = 0
let lastY = 0
let lastT = 0
let velocity = 0
let moved = false

function onPointerDown(e: PointerEvent) {
  const el = e.currentTarget as HTMLElement
  el.setPointerCapture?.(e.pointerId)
  startY = lastY = e.clientY
  startH = height.value
  lastT = performance.now()
  velocity = 0
  moved = false
  const move = (ev: PointerEvent) => {
    const now = performance.now()
    const dy = lastY - ev.clientY
    if (now > lastT) velocity = dy / (now - lastT)
    lastY = ev.clientY
    lastT = now
    if (Math.abs(ev.clientY - startY) > 4) moved = true
    dragHeight.value = Math.min(heights.value.full, Math.max(heights.value.peek * 0.6, startH + (startY - ev.clientY)))
  }
  const up = () => {
    el.removeEventListener('pointermove', move)
    el.removeEventListener('pointerup', up)
    el.removeEventListener('pointercancel', up)
    if (moved && dragHeight.value !== null) snap.value = resolveSnap(dragHeight.value, velocity, heights.value, snap.value)
    dragHeight.value = null
  }
  el.addEventListener('pointermove', move)
  el.addEventListener('pointerup', up)
  el.addEventListener('pointercancel', up)
}

function onClick() {
  if (moved) {
    moved = false
    return
  }
  snap.value = snap.value === 'peek' ? 'half' : 'peek'
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'ArrowUp') snap.value = stepSnap(snap.value, 1)
  else if (e.key === 'ArrowDown') snap.value = stepSnap(snap.value, -1)
  else if (e.key === 'Home') snap.value = 'full'
  else if (e.key === 'End') snap.value = 'peek'
  else return
  e.preventDefault()
}
</script>

<template>
  <section
    class="absolute inset-x-0 bottom-0 z-20 flex flex-col rounded-t-2xl border-t border-border bg-surface shadow-pop"
    :class="dragHeight === null ? 'transition-[height] duration-200 ease-out' : ''"
    :style="{ height: `${height}px` }"
    :aria-label="label"
    data-testid="bottom-sheet"
    :data-snap="snap"
  >
    <button
      type="button"
      class="flex h-7 w-full shrink-0 touch-none items-center justify-center rounded-t-2xl"
      :aria-label="t('sheet.handle')"
      :aria-expanded="snap !== 'peek'"
      :title="snap === 'peek' ? t('sheet.expand') : t('sheet.collapse')"
      data-testid="sheet-handle"
      @pointerdown="onPointerDown"
      @click="onClick"
      @keydown="onKey"
    >
      <span class="h-1.5 w-10 rounded-full bg-border-strong" aria-hidden="true" />
    </button>
    <div class="tc-scroll min-h-0 flex-1 overflow-y-auto">
      <slot :snap="snap" />
    </div>
  </section>
</template>
