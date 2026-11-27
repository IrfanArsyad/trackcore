<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, itemsOf } from '@/shared/api/client'
import { useFormat } from '@/shared/composables/useFormat'
import Dialog from '@/shared/ui/Dialog.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import Badge from '@/shared/ui/Badge.vue'
import type { Column } from '@/shared/ui/types'
import { deliveryKindLabel, deliveryStatusLabel, deliveryStatusTone, type Forwarder } from '../forwarder'

/**
 * `GET /forwarders/{id}/deliveries` → `{items:[{id, forwarderId, eventId?, kind: position|event|raw, status: success|failure|dead,
 * test, attempt, httpStatus?, latencyMs, error?, createdAt}]}` (newest first).
 */
interface Delivery {
  id: number | string
  createdAt?: string
  kind?: string
  status?: string
  test?: boolean
  attempt?: number
  httpStatus?: number
  latencyMs?: number
  error?: string | null
}

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ forwarder: Forwarder | null }>()
const { t, te } = useI18n()
const fmt = useFormat()
const rows = ref<Delivery[]>([])
const loading = ref(false)
const error = ref<unknown>(null)

async function load() {
  if (!props.forwarder) return
  loading.value = true
  error.value = null
  try {
    rows.value = itemsOf(await api.get<{ items: Delivery[] } | Delivery[]>(`/forwarders/${props.forwarder.id}/deliveries`, { limit: 200 })).map((d, i) => ({ ...d, id: d.id ?? i }))
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}
watch(open, (o) => {
  if (o) void load()
})

const columns = computed<Column<Delivery>[]>(() => [
  { key: 'createdAt', label: t('forwarders.time'), sortable: true, format: (r) => fmt.dateTime(r.createdAt) },
  { key: 'status', label: t('forwarders.status') },
  { key: 'kind', label: t('forwarders.kind'), hideOnMobile: true, format: (r) => `${deliveryKindLabel(t, r.kind)}${r.test ? ` (${t('forwarders.testDelivery')})` : ''}` },
  { key: 'httpStatus', label: t('forwarders.statusCode'), align: 'right' },
  { key: 'latencyMs', label: t('forwarders.latency'), align: 'right', hideOnMobile: true, format: (r) => (typeof r.latencyMs === 'number' ? `${r.latencyMs} ms` : '–') },
  { key: 'attempt', label: t('forwarders.attempts'), align: 'right', hideOnMobile: true },
  { key: 'error', label: t('forwarders.error'), hideOnMobile: true },
])
function row(r: unknown) {
  return r as Delivery
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('forwarders.deliveriesTitle', { name: forwarder?.name ?? '' })" size="xl">
    <DataTable
      :columns="columns"
      :rows="rows"
      :caption="t('forwarders.deliveries')"
      :loading="loading"
      :error="error"
      :empty-title="t('forwarders.deliveriesEmpty')"
      :empty-hint="' '"
      dense
      @retry="load"
    >
      <template #cell-status="{ row: r }">
        <Badge :tone="deliveryStatusTone(row(r).status)" :title="row(r).status && te(`forwarders.deliveryStatusHints.${row(r).status}`) ? t(`forwarders.deliveryStatusHints.${row(r).status}`) : undefined">{{ deliveryStatusLabel(t, row(r).status) }}</Badge>
      </template>
    </DataTable>
  </Dialog>
</template>
