<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, itemsOf } from '@/shared/api/client'
import type { Driver } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { useLookups } from '@/shared/session/lookups'
import { usePreferences } from '@/shared/session/preferences'
import { presetRange } from '@/shared/format/time'
import Dialog from '@/shared/ui/Dialog.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import type { Column } from '@/shared/ui/types'
import { normalizeAssignments, type Assignment } from '../history'

/** Vehicle association history of a driver (`GET /drivers/{id}/history?from=&to=`). */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ driver: Driver | null }>()
const { t } = useI18n()
const fmt = useFormat()
const lookups = useLookups()
const prefs = usePreferences()

const r = presetRange('last7d', prefs.timeZone)
const from = ref(r.from)
const to = ref(r.to)
const valid = computed(() => Date.parse(from.value) < Date.parse(to.value))

const q = useQuery<Assignment[]>(
  async (signal) => {
    if (!props.driver || !valid.value) return []
    const [raw] = await Promise.all([
      api.get<unknown>(`/drivers/${props.driver.id}/history`, { from: from.value, to: to.value }, { signal }),
      lookups.ensure('devices').catch(() => []),
    ])
    return normalizeAssignments(itemsOf(raw as { items: Record<string, unknown>[] }), to.value)
  },
  { immediate: false, initial: [] },
)
watch([open, from, to], ([o]) => {
  if (o) void q.reload()
})

const columns = computed<Column<Assignment>[]>(() => [
  { key: 'deviceId', label: t('common.device'), sortable: true, format: (a) => a.deviceName || lookups.name('devices', a.deviceId) || a.deviceId || '–' },
  { key: 'from', label: t('common.from'), sortable: true, sortValue: (a) => Date.parse(a.from), format: (a) => fmt.dateTime(a.from) },
  { key: 'to', label: t('common.to'), format: (a) => (a.to ? fmt.dateTime(a.to) : t('drivers.current')) },
  { key: 'duration', label: t('common.duration'), align: 'right', format: (a) => fmt.duration(a.duration) },
])
</script>

<template>
  <Dialog v-model:open="open" :title="t('drivers.historyTitle', { name: driver?.name ?? '' })" size="xl">
    <div class="flex flex-col gap-4">
      <DateRangePicker v-model:from="from" v-model:to="to" initial-preset="last7d" />
      <div data-testid="driver-history">
        <DataTable
          :columns="columns"
          :rows="q.data.value ?? []"
          :caption="t('drivers.historyTitle', { name: driver?.name ?? '' })"
          :loading="q.loading.value"
          :error="q.error.value"
          :empty-title="t('drivers.noHistory')"
          :empty-hint="t('drivers.noHistoryHint')"
          @retry="q.reload()"
        />
      </div>
    </div>
  </Dialog>
</template>
