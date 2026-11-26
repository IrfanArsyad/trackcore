<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleCheck, CircleHelp, Clock, TriangleAlert, Wrench } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { Maintenance } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import States from '@/shared/ui/States.vue'
import IconButton from '@/shared/ui/IconButton.vue'
import type { Column } from '@/shared/ui/types'
import { normalizeStatus, STATE_ORDER, type MaintenanceStatusRow } from '../status'
import { useMaintenanceFormat } from '../useMaintenanceFormat'
import CompleteDialog from './CompleteDialog.vue'

/** Per-device maintenance status (`GET /maintenance/status?deviceId=`). */
const { t } = useI18n()
const session = useSession()
const lookups = useLookups()
const mf = useMaintenanceFormat()
const deviceId = ref<string | null | undefined>(null)

const q = useQuery<MaintenanceStatusRow[]>(
  async (signal) => {
    if (!deviceId.value) return []
    const [raw] = await Promise.all([api.get<unknown>('/maintenance/status', { deviceId: deviceId.value }, { signal }), lookups.ensure('maintenance').catch(() => [])])
    return normalizeStatus(raw, lookups.list<Maintenance>('maintenance'))
  },
  { immediate: false, initial: [] },
)
watch(deviceId, () => void q.reload())

const rows = computed(() => [...(q.data.value ?? [])].sort((a, b) => STATE_ORDER[a.state] - STATE_ORDER[b.state]))
const columns = computed<Column<MaintenanceStatusRow>[]>(() => [
  { key: 'name', label: t('common.name'), sortable: true },
  { key: 'type', label: t('common.type'), format: (r) => mf.typeLabel(r.type), hideOnMobile: true },
  { key: 'current', label: t('maintenance.current'), align: 'right', format: (r) => mf.value(r.type, 'value', r.current), hideOnMobile: true },
  { key: 'next', label: t('maintenance.nextDue'), align: 'right', format: (r) => mf.value(r.type, 'value', r.next) },
  { key: 'lastCompletedAt', label: t('maintenance.lastCompleted'), hideOnMobile: true, format: (r) => (r.lastCompletedAt ? mf.fmt.dateTime(r.lastCompletedAt) : '–') },
  { key: 'state', label: t('common.status'), sortable: true, sortValue: (r) => STATE_ORDER[r.state] },
])
const view = {
  overdue: { icon: TriangleAlert, cls: 'bg-danger-soft text-danger' },
  due: { icon: Clock, cls: 'bg-warning-soft text-warning' },
  ok: { icon: CircleCheck, cls: 'bg-moving-soft text-moving-text' },
  unknown: { icon: CircleHelp, cls: 'bg-bg-active text-muted' },
}

const completeOpen = ref(false)
const completing = ref<Maintenance | null>(null)
function complete(r: MaintenanceStatusRow) {
  completing.value = lookups.list<Maintenance>('maintenance').find((m) => m.id === r.maintenanceId) ?? { id: r.maintenanceId, name: r.name, type: r.type, start: 0, period: 0, attributes: {} }
  completeOpen.value = true
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <EntitySelect v-model="deviceId" kind="devices" :label="t('common.device')" :placeholder="t('common.select')" class="w-full sm:w-72" />
    <States v-if="!deviceId" empty :empty-title="t('maintenance.selectDevice')" :empty-hint="t('maintenance.selectDeviceHint')" />
    <div v-else data-testid="maintenance-status">
      <DataTable
        :columns="columns"
        :rows="rows"
        :caption="t('maintenance.tabStatus')"
        :loading="q.loading.value"
        :error="q.error.value"
        :empty-title="t('maintenance.noStatus')"
        :empty-hint="t('maintenance.noStatusHint')"
        @retry="q.reload()"
      >
        <template #cell-state="{ row }">
          <span class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-semibold" :class="view[row.state].cls">
            <component :is="view[row.state].icon" class="size-3.5" aria-hidden="true" />{{ t(`maintenance.states.${row.state}`) }}
          </span>
        </template>
        <template #actions="{ row }">
          <IconButton v-if="session.can('write')" :icon="Wrench" size="sm" :label="t('maintenance.markComplete')" @click="complete(row)" />
        </template>
      </DataTable>
    </div>
    <CompleteDialog v-model:open="completeOpen" :item="completing" :device-id="deviceId" @completed="q.reload()" />
  </div>
</template>
