<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Circle, Maximize2, Pencil, Spline, Hexagon, Route, Undo2 } from '@lucide/vue'
import type { GeofenceType } from '@/shared/api/types'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import { useFormat } from '@/shared/composables/useFormat'
import { usePreferences } from '@/shared/session/preferences'
import { SPEED_LABEL } from '@/shared/format/units'
import type { LngLat } from '@/shared/map/geo'
import Button from '@/shared/ui/Button.vue'
import TextField from '@/shared/ui/TextField.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import AttributesEditor from '@/shared/ui/AttributesEditor.vue'
import CoordinateEditor from './CoordinateEditor.vue'
import { canUndo, isDrawing, undo, type DrawError, type DrawState } from '../drawing'
import { measure, type GeofenceFormValues } from '../geofenceForm'

/** Side-panel editor: shape type, drawing tools, coordinates and properties. */
const shape = defineModel<DrawState>('shape', { required: true })
const form = defineModel<GeofenceFormValues>('form', { required: true })
defineProps<{
  mode: 'create' | 'edit'
  saving?: boolean
  error?: unknown
  drawError?: DrawError | null
  nameError?: string
  readonly?: boolean
  fallbackPoint: LngLat
}>()
const emit = defineEmits<{ save: []; cancel: []; setType: [type: GeofenceType]; finish: []; fit: [] }>()
const { t } = useI18n()
const fmt = useFormat()
const prefs = usePreferences()

const types: { value: GeofenceType; icon: typeof Circle }[] = [
  { value: 'circle', icon: Circle },
  { value: 'polygon', icon: Hexagon },
  { value: 'polyline', icon: Spline },
  { value: 'corridor', icon: Route },
]

const instruction = computed(() => {
  const s = shape.value
  if (!s.type || s.mode === 'idle') return t('geofences.instructions.idle')
  if (s.mode === 'edit') return t('geofences.instructions.edit')
  if (s.type === 'circle') return s.center ? t('geofences.instructions.circleRadius') : t('geofences.instructions.circle')
  return t(`geofences.instructions.${s.type}`)
})

const measured = computed(() => {
  const m = measure(shape.value)
  if (!m) return null
  if (m.kind === 'length') return `${t('geofences.length')}: ${fmt.distance(m.value)}`
  const km2 = m.value / 1e6
  return `${t('geofences.area')}: ${km2 >= 0.1 ? `${fmt.number(km2, 2)} km²` : `${fmt.number(m.value, 0)} m²`}`
})

function setField<K extends keyof GeofenceFormValues>(k: K, v: GeofenceFormValues[K]) {
  form.value = { ...form.value, [k]: v }
}
function onSpeed(v: string | number | null | undefined) {
  setField('speedLimit', typeof v === 'number' && Number.isFinite(v) ? v : null)
}
</script>

<template>
  <form class="flex flex-col gap-4" novalidate data-testid="geofence-editor" @submit.prevent="emit('save')">
    <div v-if="error" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert" data-testid="form-error">
      <p>{{ errorMessage(error) }}</p>
      <p v-if="errorRequestId(error)" class="font-mono text-[11px]">{{ t('states.requestId', { id: errorRequestId(error) }) }}</p>
    </div>

    <TextField :model-value="form.name" :label="t('common.name')" required :error="nameError" autocomplete="off" :disabled="readonly" name="name" @update:model-value="setField('name', String($event ?? ''))" />

    <fieldset :disabled="readonly">
      <legend class="tc-label">{{ t('geofences.type') }}</legend>
      <div class="grid grid-cols-2 gap-1.5 sm:grid-cols-4" role="radiogroup" :aria-label="t('geofences.type')">
        <label
          v-for="ty in types"
          :key="ty.value"
          class="flex cursor-pointer items-center justify-center gap-1.5 rounded-md border px-2 py-2 text-[13px] has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-focus"
          :class="shape.type === ty.value ? 'border-primary bg-primary-soft font-medium' : 'border-border hover:bg-bg-hover'"
        >
          <input type="radio" class="sr-only" name="gf-type" :value="ty.value" :checked="shape.type === ty.value" @change="emit('setType', ty.value)" />
          <component :is="ty.icon" class="size-4" aria-hidden="true" />{{ t(`geofences.types.${ty.value}`) }}
        </label>
      </div>
    </fieldset>

    <section class="rounded-lg border border-border bg-surface-muted p-3" :aria-label="t('geofences.shape')">
      <p class="text-[13px]" aria-live="polite" data-testid="draw-instructions">{{ instruction }}</p>
      <p v-if="drawError" class="mt-1 text-xs text-danger" role="alert" data-testid="draw-error">{{ t(`geofences.drawErrors.${drawError}`) }}</p>
      <div v-if="!readonly && shape.type" class="mt-2 flex flex-wrap gap-1.5">
        <Button v-if="isDrawing(shape)" size="sm" :icon="Check" data-testid="finish-draw" @click="emit('finish')">{{ t('geofences.finish') }}</Button>
        <Button v-else size="sm" :icon="Pencil" @click="emit('setType', shape.type!)">{{ t('geofences.redraw') }}</Button>
        <Button size="sm" variant="ghost" :icon="Undo2" :disabled="!canUndo(shape)" @click="shape = undo(shape)">{{ t('geofences.undo') }}</Button>
        <Button v-if="shape.mode === 'edit'" size="sm" variant="ghost" :icon="Maximize2" @click="emit('fit')">{{ t('geofences.fit') }}</Button>
      </div>
      <p v-if="measured" class="mt-2 text-xs text-muted">{{ measured }}</p>
    </section>

    <CoordinateEditor v-if="shape.type" v-model="shape" :readonly="readonly" :fallback-point="fallbackPoint" />

    <TextareaField :model-value="form.description" :label="t('common.description')" :rows="2" :disabled="readonly" @update:model-value="setField('description', String($event ?? ''))" />
    <div class="grid gap-4 sm:grid-cols-2">
      <EntitySelect :model-value="form.calendarId" kind="calendars" :label="t('geofences.calendar')" :hint="t('geofences.calendarHint')" :disabled="readonly" @update:model-value="setField('calendarId', $event ?? null)" />
      <TextField
        :model-value="form.speedLimit"
        type="number"
        min="0"
        step="any"
        :label="t('geofences.speedLimit', { unit: SPEED_LABEL[prefs.speedUnit] })"
        :disabled="readonly"
        @update:model-value="onSpeed"
      />
    </div>
    <AttributesEditor :model-value="form.attributes" :disabled="readonly" @update:model-value="setField('attributes', $event)" />

    <div class="sticky bottom-0 -mx-4 flex justify-end gap-2 border-t border-border bg-surface px-4 py-3">
      <Button @click="emit('cancel')">{{ readonly ? t('common.close') : t('common.cancel') }}</Button>
      <Button v-if="!readonly" type="submit" variant="primary" :loading="saving" data-testid="geofence-save">{{ t('common.save') }}</Button>
    </div>
  </form>
</template>
