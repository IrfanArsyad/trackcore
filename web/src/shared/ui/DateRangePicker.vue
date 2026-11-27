<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { usePreferences } from '@/shared/session/preferences'
import { isoToLocalInput, localInputToIso, presetRange, type RangePreset } from '@/shared/format/time'
import { uid } from '@/shared/composables/dom'
import DateTimeInput from './DateTimeInput.vue'

/**
 * Time-range picker with presets and custom date-time fields (app-language
 * display, `DateTimeInput`)
 * interpreted in the user's timezone. Model values are UTC ISO strings.
 */
const from = defineModel<string>('from', { required: true })
const to = defineModel<string>('to', { required: true })
const props = withDefaults(defineProps<{ presets?: RangePreset[]; initialPreset?: RangePreset; compact?: boolean }>(), {
  presets: () => ['today', 'yesterday', 'last24h', 'thisWeek', 'last7d', 'thisMonth', 'custom'],
  initialPreset: 'custom',
})
const { t } = useI18n()
const prefs = usePreferences()
const preset = ref<RangePreset>(props.initialPreset)
const id = uid('range')

const fromLocal = computed({
  get: () => isoToLocalInput(from.value, prefs.timeZone),
  set: (v: string) => {
    if (v) from.value = localInputToIso(v, prefs.timeZone)
  },
})
const toLocal = computed({
  get: () => isoToLocalInput(to.value, prefs.timeZone),
  set: (v: string) => {
    if (v) to.value = localInputToIso(v, prefs.timeZone)
  },
})
const invalid = computed(() => !!from.value && !!to.value && new Date(from.value) >= new Date(to.value))

watch(preset, (p) => {
  if (p === 'custom') return
  const r = presetRange(p, prefs.timeZone)
  from.value = r.from
  to.value = r.to
})
</script>

<template>
  <fieldset class="flex min-w-0 flex-wrap items-end gap-2">
    <legend class="sr-only">{{ t('range.label') }}</legend>
    <div class="min-w-36" :class="compact ? 'flex-1' : ''">
      <label :for="`${id}-preset`" class="tc-label">{{ t('range.label') }}</label>
      <select :id="`${id}-preset`" v-model="preset" class="tc-input">
        <option v-for="p in presets" :key="p" :value="p">{{ t(`range.${p}`) }}</option>
      </select>
    </div>
    <div class="min-w-44 flex-1">
      <label :for="`${id}-from`" class="tc-label">{{ t('common.from') }}</label>
      <DateTimeInput :id="`${id}-from`" v-model="fromLocal" type="datetime-local" :invalid="invalid" @change="preset = 'custom'" />
    </div>
    <div class="min-w-44 flex-1">
      <label :for="`${id}-to`" class="tc-label">{{ t('common.to') }}</label>
      <DateTimeInput
        :id="`${id}-to`"
        v-model="toLocal"
        type="datetime-local"
        :invalid="invalid"
        :describedby="invalid ? `${id}-err` : undefined"
        @change="preset = 'custom'"
      />
    </div>
    <p v-if="invalid" :id="`${id}-err`" class="w-full text-xs text-danger" role="alert">{{ t('range.invalid') }}</p>
  </fieldset>
</template>
