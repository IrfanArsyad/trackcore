<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, itemsOf } from '@/shared/api/client'
import type { Maintenance } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useLookups } from '@/shared/session/lookups'
import Dialog from '@/shared/ui/Dialog.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import type { Column } from '@/shared/ui/types'
import { useMaintenanceFormat } from '../useMaintenanceFormat'

/** Completion history (`GET /maintenance/{id}/history` → `{items:[Completion]}`). */
interface Entry {
  id?: string
  deviceId?: string
  completedAt?: string
  completedBy?: string | null
  value?: number | null
  notes?: string
  odometer?: number | null
  hours?: number | null
}

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ item: Maintenance | null }>()
const { t } = useI18n()
const lookups = useLookups()
const mf = useMaintenanceFormat()

const q = useQuery<Entry[]>(
  (signal) => (props.item ? api.get<{ items: Entry[] } | Entry[]>(`/maintenance/${props.item.id}/history`, undefined, { signal }).then(itemsOf) : Promise.resolve([])),
  { immediate: false, initial: [] },
)
watch(open, (o) => {
  if (!o) return
  void q.reload()
  void lookups.ensure('devices').catch(() => undefined)
})

const when = (e: Entry) => e.completedAt ?? ''
const rows = computed(() => (q.data.value ?? []).map((e, i) => ({ ...e, _key: e.id ?? `${when(e)}-${i}` })))
const columns = computed<Column<Entry & { _key: string }>[]>(() => [
  { key: 'completedAt', label: t('maintenance.completedAt'), sortable: true, sortValue: (e) => Date.parse(when(e)), format: (e) => mf.fmt.dateTime(when(e)) },
  { key: 'deviceId', label: t('common.device'), format: (e) => (e.deviceId ? lookups.name('devices', e.deviceId) || e.deviceId : '–') },
  { key: 'value', label: t('maintenance.valueAtService'), align: 'right', format: (e) => mf.value(props.item?.type ?? '', 'value', e.value) },
  { key: 'odometer', label: t('maintenance.odometer'), align: 'right', format: (e) => mf.value('totalDistance', 'value', e.odometer) },
  { key: 'hours', label: t('maintenance.engineHours'), align: 'right', hideOnMobile: true, format: (e) => mf.value('hours', 'value', e.hours) },
  { key: 'notes', label: t('common.notes'), format: (e) => e.notes || '–' },
])
</script>

<template>
  <Dialog v-model:open="open" :title="t('maintenance.historyTitle', { name: item?.name ?? '' })" size="lg">
    <DataTable
      :columns="columns"
      :rows="rows"
      row-key="_key"
      :caption="t('maintenance.historyTitle', { name: item?.name ?? '' })"
      :loading="q.loading.value"
      :error="q.error.value"
      :empty-title="t('maintenance.noHistory')"
      :empty-hint="t('maintenance.noHistoryHint')"
      @retry="q.reload()"
    />
  </Dialog>
</template>
