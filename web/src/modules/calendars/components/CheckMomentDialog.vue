<script setup lang="ts">
import { useFormat } from '@/shared/composables/useFormat'
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleCheck, CircleSlash } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { Calendar } from '@/shared/api/types'
import { usePreferences } from '@/shared/session/preferences'
import { isoToLocalInput, localInputToIso } from '@/shared/format/time'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import Dialog from '@/shared/ui/Dialog.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'

/** `POST /calendars/{id}/check {time}` → `{active}`. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ calendar: Calendar | null }>()
const { t } = useI18n()
const prefs = usePreferences()
const moment = ref('')
const result = ref<boolean | null>(null)
const error = ref<unknown>(null)
const loading = ref(false)

watch(open, (o) => {
  if (o) {
    moment.value = isoToLocalInput(new Date(), prefs.timeZone)
    result.value = null
    error.value = null
  }
})

interface CalendarPeriod {
  start: string
  end: string
  summary?: string
}
const periods = ref<CalendarPeriod[]>([])
const fmt = useFormat()

async function check() {
  if (!props.calendar || !moment.value) return
  loading.value = true
  error.value = null
  result.value = null
  try {
    // → `{calendarId, time, active, periods:[{start, end, summary}]}`
    const res = await api.post<{ active?: boolean; periods?: CalendarPeriod[] }>(`/calendars/${props.calendar.id}/check`, { time: localInputToIso(moment.value, prefs.timeZone) })
    result.value = !!res?.active
    periods.value = Array.isArray(res?.periods) ? res.periods : []
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('calendars.checkTitle', { name: calendar?.name ?? '' })" :description="t('calendars.checkHint')" size="sm">
    <form class="space-y-3" novalidate @submit.prevent="check">
      <TextField v-model="moment" type="datetime-local" :label="`${t('calendars.moment')} (${prefs.timeZone})`" required />
      <div aria-live="polite">
        <p v-if="result !== null" class="flex items-center gap-2 text-[13px] font-medium" :class="result ? 'text-success' : 'text-muted'" data-testid="calendar-check-result">
          <component :is="result ? CircleCheck : CircleSlash" class="size-4" aria-hidden="true" />{{ result ? t('calendars.active') : t('calendars.inactive') }}
        </p>
        <ul v-if="result !== null && periods.length" class="mt-2 space-y-1 text-xs text-muted" data-testid="calendar-periods">
          <li v-for="(p, i) in periods" :key="i">{{ p.summary || t('calendars.period') }}: {{ fmt.dateTime(p.start) }} – {{ fmt.dateTime(p.end) }}</li>
        </ul>
        <p v-else-if="error" class="text-[13px] text-danger" role="alert">
          {{ errorMessage(error) }} <span v-if="errorRequestId(error)" class="font-mono text-[11px]">({{ errorRequestId(error) }})</span>
        </p>
      </div>
    </form>
    <template #footer>
      <Button @click="open = false">{{ t('common.close') }}</Button>
      <Button variant="primary" :loading="loading" @click="check">{{ t('common.check') }}</Button>
    </template>
  </Dialog>
</template>
