<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/shared/api/client'
import type { Order } from '@/shared/api/types'
import FormDialog from '@/shared/crud/FormDialog.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import { nextStatuses, statusKey } from '../lifecycle'

/** `POST /orders/{id}/transition {status, note}`. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ order: Order | null }>()
const emit = defineEmits<{ done: [order: Order | null] }>()
const { t } = useI18n()

const options = computed(() => nextStatuses(props.order?.status, !!props.order?.deviceId).map((s) => ({ value: s, label: t(`orders.statuses.${statusKey(s)}`) })))
const fields = computed<FieldDef[]>(() => [
  { key: 'status', label: t('orders.newStatus'), type: 'select', required: true, options: options.value, hint: props.order?.deviceId ? undefined : t('orders.deviceRequired') },
  { key: 'note', label: t('common.note'), type: 'textarea', rows: 3, hint: t('orders.noteHint') },
])
const initial = computed<FormModel>(() => ({ status: options.value[0]?.value ?? null, note: '' }))

async function submit(f: FormModel) {
  if (!props.order) return null
  return api.post<Order>(`/orders/${props.order.id}/transition`, { status: f.status, note: String(f.note ?? '').trim() })
}
function onSaved(res: unknown) {
  emit('done', res && typeof res === 'object' ? (res as Order) : null)
}
</script>

<template>
  <FormDialog
    v-model:open="open"
    :title="t('orders.transitionTitle', { id: order?.uniqueId || order?.description || '' })"
    :description="order ? t('orders.currentStatus', { status: t(`orders.statuses.${statusKey(order.status)}`) }) : undefined"
    :fields="fields"
    :initial="initial"
    :submit="submit"
    :submit-label="t('orders.transition')"
    size="md"
    @saved="onSaved"
  />
</template>
