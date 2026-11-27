<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError, isApiError } from '@/shared/api/client'
import { toast } from '@/shared/composables/toast'
import { usePreferences } from '@/shared/session/preferences'
import { useTracking } from '@/modules/tracking/store'
import { distanceLabel } from '@/shared/format/units'
import { intlLocale } from '@/shared/i18n'
import FormDialog from '@/shared/crud/FormDialog.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import { ACCUMULATORS_PATH, fromPosition, toAccumulatorPayload } from '../accumulators'

/** `PUT /positions/accumulators/{deviceId} {totalDistance (m), hours (ms)}`. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ deviceId: string; deviceName: string }>()
const { t } = useI18n()
const prefs = usePreferences()
const tracking = useTracking()

const fields = computed<FieldDef[]>(() => [
  { key: 'distance', label: t('devices.totalDistance', { unit: distanceLabel(prefs.distanceUnit, intlLocale(prefs.locale)) }), type: 'number', required: true, min: 0, step: 0.01 },
  { key: 'hours', label: t('devices.hours'), type: 'number', required: true, min: 0, step: 0.01 },
])

// Snapshot when opening so live position updates don't reset the form being edited.
const initial = shallowRef<FormModel>({})
watch(
  open,
  (o) => {
    if (!o) return
    const pos = tracking.position(props.deviceId)
    const v = fromPosition(pos?.totalDistance, pos?.attributes?.hours, prefs.distanceUnit)
    initial.value = { distance: v.distance, hours: v.hours }
  },
  { flush: 'sync', immediate: true },
)

async function submit(form: FormModel) {
  try {
    await api.put(ACCUMULATORS_PATH(props.deviceId), toAccumulatorPayload({ distance: Number(form.distance), hours: Number(form.hours) }, prefs.distanceUnit))
  } catch (e) {
    // The server rejects resets for devices without any position (field `deviceId`).
    if (isApiError(e) && e.fieldErrors.deviceId) throw new ApiError(e.status, 'no_position', t('devices.accumulatorsNoPosition'), e.requestId)
    throw e
  }
}
</script>

<template>
  <FormDialog
    v-model:open="open"
    :title="`${t('devices.accumulators')} · ${deviceName}`"
    :description="t('devices.accumulatorsHint')"
    :fields="fields"
    :initial="initial"
    mode="edit"
    size="md"
    :submit="submit"
    @saved="toast.success(t('devices.accumulatorsSaved'))"
  />
</template>
