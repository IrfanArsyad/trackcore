<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarPlus, Upload } from '@lucide/vue'
import { usePreferences } from '@/shared/session/preferences'
import { toast } from '@/shared/composables/toast'
import { uid } from '@/shared/composables/dom'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import { useFormat } from '@/shared/composables/useFormat'
import { buildWeeklySchedule, isTime, MAX_ICS_BYTES, validateICalendar, WEEKDAYS, type Weekday } from '../ical'

/** .ics import and weekly schedule builder; emits generated iCalendar text. */
const props = defineProps<{ name: string; disabled?: boolean }>()
const emit = defineEmits<{ data: [text: string] }>()
const { t } = useI18n()
const prefs = usePreferences()
const fileId = uid('ics')
const fmt = useFormat()
const maxSize = computed(() => fmt.bytes(MAX_ICS_BYTES))

const days = ref<Weekday[]>(['MO', 'TU', 'WE', 'TH', 'FR'])
const start = ref('08:00')
const end = ref('17:00')
const startDate = ref(new Date().toISOString().slice(0, 10))
const builderError = ref<string | null>(null)
const importError = ref<string | null>(null)

function toggleDay(d: Weekday, on: boolean) {
  days.value = on ? [...new Set([...days.value, d])] : days.value.filter((x) => x !== d)
}

function generate() {
  builderError.value = null
  if (!days.value.length) {
    builderError.value = t('calendars.errors.days')
    return
  }
  if (!isTime(start.value) || !isTime(end.value)) {
    builderError.value = t('validation.required')
    return
  }
  emit('data', buildWeeklySchedule({ name: props.name, days: days.value, start: start.value, end: end.value, timeZone: prefs.timeZone, startDate: startDate.value }))
  toast.success(t('calendars.generated'))
}

function onFile(e: Event) {
  importError.value = null
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  if (file.size > MAX_ICS_BYTES) {
    importError.value = t('calendars.importTooLarge', { max: maxSize.value })
    input.value = ''
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    const text = String(reader.result ?? '')
    const err = validateICalendar(text)
    if (err) importError.value = t(`calendars.errors.${err}`, { max: maxSize.value })
    else {
      emit('data', text)
      toast.success(t('calendars.imported'))
    }
    input.value = ''
  }
  reader.onerror = () => (importError.value = t('errors.unknown'))
  reader.readAsText(file)
}
</script>

<template>
  <div class="space-y-4 md:col-span-2">
    <div>
      <label :for="fileId" class="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md border border-border px-2.5 text-[13px] font-medium hover:bg-bg-hover focus-within:outline-2 focus-within:outline-focus" :class="disabled ? 'pointer-events-none opacity-50' : ''">
        <Upload class="size-4" aria-hidden="true" />{{ t('calendars.importFile') }}
      </label>
      <input :id="fileId" type="file" accept=".ics,text/calendar" class="sr-only" :disabled="disabled" data-testid="ics-input" @change="onFile" />
      <p v-if="importError" class="mt-1 text-xs text-danger" role="alert">{{ importError }}</p>
      <p v-else class="mt-1 text-xs text-muted">{{ t('calendars.importHint', { max: maxSize }) }}</p>
    </div>
    <fieldset class="rounded-lg border border-border bg-surface-muted p-3" :disabled="disabled">
      <legend class="px-1 text-[13px] font-semibold">{{ t('calendars.builder') }}</legend>
      <p class="mb-3 text-xs text-muted">{{ t('calendars.builderHint') }}</p>
      <fieldset class="mb-3">
        <legend class="tc-label">{{ t('calendars.days') }}</legend>
        <div class="flex flex-wrap gap-2">
          <label v-for="d in WEEKDAYS" :key="d" class="inline-flex items-center gap-1.5 rounded-md border border-border bg-surface px-2 py-1 text-[13px]">
            <input type="checkbox" class="size-4 accent-[var(--tc-primary)]" :checked="days.includes(d)" @change="toggleDay(d, ($event.target as HTMLInputElement).checked)" />
            {{ t(`calendars.weekdays.${d}`) }}
          </label>
        </div>
      </fieldset>
      <div class="grid gap-3 sm:grid-cols-3">
        <TextField v-model="start" type="time" :label="t('calendars.startTime')" />
        <TextField v-model="end" type="time" :label="t('calendars.endTime')" />
        <TextField v-model="startDate" type="date" :label="t('calendars.startDate')" />
      </div>
      <p v-if="builderError" class="mt-2 text-xs text-danger" role="alert">{{ builderError }}</p>
      <Button class="mt-3" size="sm" :icon="CalendarPlus" data-testid="generate-schedule" @click="generate">{{ t('calendars.generate') }}</Button>
    </fieldset>
  </div>
</template>
