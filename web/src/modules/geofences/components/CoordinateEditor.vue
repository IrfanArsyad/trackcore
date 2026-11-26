<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, Trash2 } from '@lucide/vue'
import type { LngLat } from '@/shared/map/geo'
import Button from '@/shared/ui/Button.vue'
import { addPoint, deleteVertex, isDrawing, minVertices, moveVertex, setCenter, setRadius, setWidth, type DrawState } from '../drawing'

/**
 * Keyboard-accessible alternative to map drawing: edit vertex coordinates,
 * circle centre/radius and corridor width / polyline distance directly. Kept in sync with the
 * map through the shared DrawState.
 */
const state = defineModel<DrawState>({ required: true })
const props = defineProps<{ readonly?: boolean; fallbackPoint: LngLat }>()
const { t } = useI18n()

const valid = (lat: number, lon: number) => Number.isFinite(lat) && Number.isFinite(lon) && Math.abs(lat) <= 90 && Math.abs(lon) <= 180
const num = (e: Event) => {
  const v = (e.target as HTMLInputElement).value
  return v === '' ? Number.NaN : Number(v)
}
const fmt = (v: number | undefined) => (v === undefined || !Number.isFinite(v) ? '' : String(Math.round(v * 1e6) / 1e6))

function setVertex(i: number, axis: 0 | 1, e: Event) {
  const v = state.value.vertices[i]
  if (!v) return
  const next: LngLat = axis === 0 ? [num(e), v[1]] : [v[0], num(e)]
  if (valid(next[1], next[0])) state.value = moveVertex(state.value, i, next)
}

function setCenterAxis(axis: 0 | 1, e: Event) {
  const c = state.value.center ?? [props.fallbackPoint[0], props.fallbackPoint[1]]
  const next: LngLat = axis === 0 ? [num(e), c[1]] : [c[0], num(e)]
  if (valid(next[1], next[0])) state.value = setCenter(state.value, next)
}

function addVertex() {
  const v = state.value.vertices
  const last = v[v.length - 1]
  const p: LngLat = last ? [last[0] + 0.001, last[1] + (v.length % 2 ? 0.001 : -0.0005)] : [props.fallbackPoint[0], props.fallbackPoint[1]]
  const s = state.value.mode === 'idle' && state.value.type ? { ...state.value, mode: state.value.type } : state.value
  state.value = addPoint(s, p)
}

const canDelete = computed(() => !(state.value.mode === 'edit' && state.value.vertices.length <= minVertices(state.value.type)))
const editable = computed(() => !props.readonly && (isDrawing(state.value) || state.value.mode === 'edit'))
</script>

<template>
  <fieldset class="min-w-0 space-y-3" :disabled="!editable" data-testid="coordinate-editor">
    <legend class="tc-label">{{ t('geofences.coordinates') }}</legend>
    <template v-if="state.type === 'circle'">
      <div class="grid grid-cols-2 gap-2">
        <div>
          <label for="gf-c-lat" class="tc-label text-xs">{{ t('geofences.center') }} · {{ t('common.latitude') }}</label>
          <input id="gf-c-lat" class="tc-input" type="number" step="any" min="-90" max="90" :value="fmt(state.center?.[1])" @change="setCenterAxis(1, $event)" />
        </div>
        <div>
          <label for="gf-c-lon" class="tc-label text-xs">{{ t('geofences.center') }} · {{ t('common.longitude') }}</label>
          <input id="gf-c-lon" class="tc-input" type="number" step="any" min="-180" max="180" :value="fmt(state.center?.[0])" @change="setCenterAxis(0, $event)" />
        </div>
      </div>
      <div>
        <label for="gf-radius" class="tc-label">{{ t('geofences.radius') }}</label>
        <input
          id="gf-radius"
          class="tc-input"
          type="number"
          step="1"
          min="1"
          :value="state.radius > 0 ? Math.round(state.radius) : ''"
          @change="state = setRadius(state, num($event))"
        />
      </div>
    </template>
    <template v-else-if="state.type">
      <ol class="space-y-2">
        <li v-for="(v, i) in state.vertices" :key="i" class="grid grid-cols-[2rem_1fr_1fr_auto] items-center gap-2">
          <span class="text-xs text-muted tabular-nums" aria-hidden="true">{{ i + 1 }}</span>
          <input
            class="tc-input"
            type="number"
            step="any"
            min="-90"
            max="90"
            :aria-label="`${t('geofences.vertex', { n: i + 1 })} ${t('common.latitude')}`"
            :value="fmt(v[1])"
            @change="setVertex(i, 1, $event)"
          />
          <input
            class="tc-input"
            type="number"
            step="any"
            min="-180"
            max="180"
            :aria-label="`${t('geofences.vertex', { n: i + 1 })} ${t('common.longitude')}`"
            :value="fmt(v[0])"
            @change="setVertex(i, 0, $event)"
          />
          <button
            type="button"
            class="inline-flex size-9 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-danger disabled:opacity-40"
            :aria-label="t('geofences.removeVertex', { n: i + 1 })"
            :disabled="!canDelete"
            @click="state = deleteVertex(state, i)"
          >
            <Trash2 class="size-4" aria-hidden="true" />
          </button>
        </li>
      </ol>
      <Button size="sm" variant="ghost" :icon="Plus" data-testid="add-vertex" @click="addVertex">{{ t('geofences.addVertex') }}</Button>
      <div v-if="state.type === 'corridor' || state.type === 'polyline'">
        <label for="gf-width" class="tc-label">{{ state.type === 'corridor' ? t('geofences.width') : t('geofences.lineDistance') }}</label>
        <input id="gf-width" class="tc-input" type="number" step="1" min="1" :value="state.width > 0 ? Math.round(state.width) : ''" @change="state = setWidth(state, num($event))" />
      </div>
    </template>
  </fieldset>
</template>
