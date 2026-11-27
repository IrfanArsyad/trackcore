<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/shared/api/client'
import type { Maintenance } from '@/shared/api/types'
import { usePreferences } from '@/shared/session/preferences'
import { distanceLabel, distanceToSI } from '@/shared/format/units'
import { intlLocale } from '@/shared/i18n'
import FormDialog from '@/shared/crud/FormDialog.vue'
import { hoursToApi } from '../units'
import type { FieldDef, FormModel } from '@/shared/crud/types'

/** `POST /maintenance/{id}/complete {deviceId, notes, odometer?, hours?}`. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ item: Maintenance | null; deviceId?: string | null }>()
const emit = defineEmits<{ completed: [] }>()
const { t } = useI18n()
const prefs = usePreferences()

const fields = computed<FieldDef[]>(() => [
  { key: 'deviceId', label: t('common.device'), type: 'entity', entity: 'devices', required: true },
  { key: 'odometer', label: t('maintenance.odometerAt', { unit: distanceLabel(prefs.distanceUnit, intlLocale(prefs.locale)) }), type: 'number', min: 0, hint: t('maintenance.optional') },
  { key: 'hours', label: t('maintenance.engineHoursAt'), type: 'number', min: 0, hint: t('maintenance.optional') },
  { key: 'notes', label: t('common.notes'), type: 'textarea', rows: 3 },
])
const initial = computed<FormModel>(() => ({ deviceId: props.deviceId ?? null, odometer: null, hours: null, notes: '' }))

async function submit(f: FormModel) {
  if (!props.item) return
  const body: Record<string, unknown> = { deviceId: f.deviceId, notes: String(f.notes ?? '') }
  if (typeof f.odometer === 'number') body.odometer = distanceToSI(f.odometer, prefs.distanceUnit)
  if (typeof f.hours === 'number') body.hours = hoursToApi(f.hours)
  await api.post(`/maintenance/${props.item.id}/complete`, body)
}
</script>

<template>
  <FormDialog
    v-model:open="open"
    :title="t('maintenance.completeTitle', { name: item?.name ?? '' })"
    :description="t('maintenance.completeHint')"
    :fields="fields"
    :initial="initial"
    :submit="submit"
    :submit-label="t('maintenance.markComplete')"
    size="md"
    @saved="emit('completed')"
  />
</template>
