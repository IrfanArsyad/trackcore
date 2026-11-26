<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/shared/api/client'
import { useFormat } from '@/shared/composables/useFormat'
import { useLookups } from '@/shared/session/lookups'
import { usePreferences } from '@/shared/session/preferences'
import { presetRange } from '@/shared/format/time'
import Dialog from '@/shared/ui/Dialog.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import Button from '@/shared/ui/Button.vue'
import type { Column } from '@/shared/ui/types'
import { normalizeVisit, type Visit } from '../visits'

/** `GET /geofences/visits?geofenceId=&deviceId=&from=&to=&limit=&cursor=` (TC-10 visit report). */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ geofenceId: string; geofenceName: string }>()
const { t } = useI18n()
const fmt = useFormat()
const lookups = useLookups()
const prefs = usePreferences()

const initialRange = presetRange('last7d', prefs.timeZone)
const from = ref(initialRange.from)
const to = ref(initialRange.to)
const deviceId = ref<string | null>(null)
const rows = ref<Visit[]>([])
const loading = ref(false)
const error = ref<unknown>(null)

async function load() {
  if (new Date(from.value) >= new Date(to.value)) return
  loading.value = true
  error.value = null
  try {
    // cursor-paginated (`limit`/`cursor`); follow every page of the bounded range
    const res = await api.listAll<Record<string, unknown>>('/geofences/visits', {
      geofenceId: props.geofenceId,
      deviceId: deviceId.value,
      from: from.value,
      to: to.value,
      limit: 500,
    })
    rows.value = res.map((r, i) => normalizeVisit(r, i))
  } catch (e) {
    rows.value = []
    error.value = e
  } finally {
    loading.value = false
  }
}
// immediate: the page mounts this dialog already open on first use
watch(
  open,
  (o) => {
    if (o) {
      void lookups.ensure('devices').catch(() => undefined)
      void load()
    }
  },
  { immediate: true },
)

const columns = computed<Column<Visit>[]>(() => [
  { key: 'deviceId', label: t('common.device'), sortable: true, sortValue: (v) => lookups.name('devices', v.deviceId) },
  { key: 'enter', label: t('geofences.enter'), sortable: true, sortValue: (v) => (v.enter ? Date.parse(v.enter) : 0) },
  { key: 'exit', label: t('geofences.exit'), sortable: true, sortValue: (v) => (v.exit ? Date.parse(v.exit) : 0) },
  { key: 'duration', label: t('common.duration'), align: 'right', sortable: true },
])
</script>

<template>
  <Dialog v-model:open="open" :title="t('geofences.visitsTitle', { name: geofenceName })" size="xl">
    <form class="mb-4 flex flex-wrap items-end gap-2" @submit.prevent="load">
      <DateRangePicker v-model:from="from" v-model:to="to" initial-preset="last7d" class="flex-1" />
      <EntitySelect v-model="deviceId" class="w-full sm:w-52" kind="devices" :label="t('common.device')" :placeholder="t('common.all')" />
      <Button type="submit" variant="primary" :loading="loading">{{ t('common.apply') }}</Button>
    </form>
    <DataTable
      :columns="columns"
      :rows="rows"
      row-key="key"
      :caption="t('geofences.visits')"
      :loading="loading"
      :error="error"
      :empty-title="t('geofences.visitsEmpty')"
      :empty-hint="' '"
      @retry="load"
    >
      <template #cell-deviceId="{ row }">{{ lookups.name('devices', row.deviceId) || row.deviceId }}</template>
      <template #cell-enter="{ row }">{{ fmt.dateTime(row.enter) }}</template>
      <template #cell-exit="{ row }">{{ row.open || !row.exit ? t('geofences.stillInside') : fmt.dateTime(row.exit) }}</template>
      <template #cell-duration="{ row }">{{ fmt.duration(row.duration) }}</template>
    </DataTable>
  </Dialog>
</template>
