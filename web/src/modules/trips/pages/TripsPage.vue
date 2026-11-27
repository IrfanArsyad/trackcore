<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Download, Play, RefreshCw } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import type { Stop, Trip } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { saveBlob } from '@/shared/api/download'
import { usePreferences } from '@/shared/session/preferences'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { presetRange } from '@/shared/format/time'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import Tabs from '@/shared/ui/Tabs.vue'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import IconButton from '@/shared/ui/IconButton.vue'
import { normalizeSummary, stopColumns, tripColumns } from '../columns'
import { toCsv } from '../csv'

/** Trips, stops and summary for one device and period (TC-09-007, TC-28-010). */
const { t } = useI18n()
const fmt = useFormat()
const prefs = usePreferences()
const session = useSession()
const lookups = useLookups()
const route = useRoute()
const router = useRouter()

const initial = presetRange('today', prefs.timeZone)
const deviceId = ref<string | null | undefined>(typeof route.query.deviceId === 'string' ? route.query.deviceId : null)
const from = ref(typeof route.query.from === 'string' ? route.query.from : initial.from)
const to = ref(typeof route.query.to === 'string' ? route.query.to : initial.to)
// A deep-linked range is not "today": the preset select must say "Custom".
const initialPreset = typeof route.query.from === 'string' || typeof route.query.to === 'string' ? 'custom' : 'today'
const tab = ref<'trips' | 'stops' | 'summary'>('trips')

const valid = computed(() => !!deviceId.value && !!from.value && !!to.value && new Date(from.value) < new Date(to.value))
const params = computed(() => ({ deviceId: deviceId.value ?? undefined, from: from.value, to: to.value }))

const tripsQ = useQuery<Trip[]>((signal) => api.get<{ items: Trip[] } | Trip[]>('/trips', params.value, { signal }).then(itemsOf), { immediate: false, initial: [] })
const stopsQ = useQuery<Stop[]>((signal) => api.get<{ items: Stop[] } | Stop[]>('/stops', params.value, { signal }).then(itemsOf), { immediate: false, initial: [] })
const summaryQ = useQuery((signal) => api.get<unknown>('/trips/summary', params.value, { signal }).then(normalizeSummary), { immediate: false, initial: null })

const loadedKey = ref<Record<string, string>>({})
function load(force = false) {
  if (!valid.value) return
  const key = JSON.stringify(params.value)
  if (!force && loadedKey.value[tab.value] === key) return
  loadedKey.value = { ...loadedKey.value, [tab.value]: key }
  if (tab.value === 'trips') void tripsQ.reload()
  else if (tab.value === 'stops') void stopsQ.reload()
  else void summaryQ.reload()
}
watch([params, tab], () => load(), { immediate: true })
watch(deviceId, (id) => void router.replace({ query: { ...route.query, deviceId: id ?? undefined } }))

const tripCols = computed(() => tripColumns(t, fmt))
const stopCols = computed(() => stopColumns(t, fmt))
/** Count badge only once that tab's data for the current filters has loaded (no "0" for unloaded tabs). */
function countFor(name: 'trips' | 'stops', q: { data: { value: unknown[] | null | undefined }; loading: { value: boolean }; error: { value: unknown } }): number | undefined {
  if (!valid.value || loadedKey.value[name] !== JSON.stringify(params.value) || q.loading.value || q.error.value) return undefined
  return q.data.value?.length
}
const tabs = computed(() => [
  { value: 'trips', label: t('trips.tabTrips'), count: countFor('trips', tripsQ) },
  { value: 'stops', label: t('trips.tabStops'), count: countFor('stops', stopsQ) },
  { value: 'summary', label: t('trips.tabSummary') },
])
const tabModel = computed({ get: () => tab.value as string, set: (v: string) => (tab.value = v as typeof tab.value) })

const summaryItems = computed(() => {
  const s = summaryQ.data.value
  if (!s) return []
  return [
    { label: t('common.distance'), value: fmt.distance(s.distance) },
    { label: t('trips.drivingTime'), value: fmt.duration(s.drivingDuration) },
    { label: t('trips.stopTime'), value: fmt.duration(s.stopDuration) },
    { label: t('trips.idleTime'), value: fmt.duration(s.idleDuration) },
    { label: t('trips.averageSpeed'), value: fmt.speed(s.averageSpeed) },
    { label: t('trips.maxSpeed'), value: fmt.speed(s.maxSpeed) },
    { label: t('trips.engineHours'), value: fmt.duration(s.engineHours) },
    { label: t('trips.spentFuel'), value: fmt.volume(s.spentFuel) },
    ...(s.trips !== undefined ? [{ label: t('trips.tripCount'), value: fmt.number(s.trips, 0) }] : []),
    ...(s.stops !== undefined ? [{ label: t('trips.stopCount'), value: fmt.number(s.stops, 0) }] : []),
  ]
})

function playback(start: string, end: string) {
  void router.push({ name: 'history', query: { deviceId: deviceId.value ?? undefined, from: start, to: end } })
}

function fileName(kind: string) {
  const dev = lookups.name('devices', deviceId.value) || 'device'
  return `${kind}-${dev.replace(/[^\w-]+/g, '_')}-${from.value.slice(0, 10)}.csv`
}

const canExport = computed(() => (tab.value === 'trips' ? !!tripsQ.data.value?.length : tab.value === 'stops' ? !!stopsQ.data.value?.length : false))
function exportCsv() {
  if (tab.value === 'trips') saveBlob(toCsv(tripsQ.data.value ?? [], tripCols.value), fileName('trips'), 'text/csv;charset=utf-8')
  else if (tab.value === 'stops') saveBlob(toCsv(stopsQ.data.value ?? [], stopCols.value), fileName('stops'), 'text/csv;charset=utf-8')
}

const recalculating = ref(false)
async function recalculate() {
  if (!valid.value) return
  const ok = await confirm({ title: t('trips.recalculate'), message: t('trips.recalculateConfirm'), confirmLabel: t('trips.recalculate') })
  if (!ok) return
  recalculating.value = true
  try {
    const res = await api.post<{ changed?: boolean; trips?: number; stops?: number; from?: string; to?: string }>('/trips/recalculate', {
      deviceId: deviceId.value,
      from: from.value,
      to: to.value,
    })
    const span = res?.changed && res.from && res.to ? t('trips.recalculatedSpan', { from: fmt.dateTime(res.from), to: fmt.dateTime(res.to) }) : undefined
    toast.success(res?.changed === false ? t('trips.recalculateUnchanged') : t('trips.recalculateDone', { trips: res?.trips ?? 0, stops: res?.stops ?? 0 }), span)
    load(true)
  } catch (e) {
    toast.fromError(e)
  } finally {
    recalculating.value = false
  }
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button v-if="session.can('admin')" :icon="RefreshCw" :loading="recalculating" :disabled="!valid" data-testid="trips-recalculate" @click="recalculate">
        <span class="max-sm:sr-only">{{ t('trips.recalculate') }}</span>
      </Button>
      <Button variant="primary" :icon="Download" :disabled="!canExport" data-testid="trips-export" @click="exportCsv">
        <span class="max-sm:sr-only">{{ t('trips.exportCsv') }}</span>
      </Button>
    </Teleport>

    <div class="flex flex-wrap items-end gap-3">
      <EntitySelect v-model="deviceId" kind="devices" :label="t('common.device')" :placeholder="t('common.select')" class="w-full sm:w-64" required />
      <DateRangePicker v-model:from="from" v-model:to="to" :initial-preset="initialPreset" class="min-w-0 flex-1" />
    </div>

    <States v-if="!deviceId" empty :empty-title="t('trips.selectDevice')" :empty-hint="t('trips.selectDeviceHint')" />
    <Tabs v-else v-model="tabModel" :tabs="tabs" :label="t('trips.tabsLabel')">
      <template #trips>
        <DataTable
          :columns="tripCols"
          :rows="tripsQ.data.value ?? []"
          :caption="t('trips.tabTrips')"
          :loading="tripsQ.loading.value"
          :error="tripsQ.error.value"
          :empty-title="t('trips.noTrips')"
          :empty-hint="t('trips.noTripsHint')"
          @retry="load(true)"
        >
          <template #actions="{ row }">
            <IconButton :icon="Play" size="sm" :label="t('trips.playback')" data-testid="trip-playback" @click="playback(row.startTime, row.endTime)" />
          </template>
        </DataTable>
      </template>
      <template #stops>
        <DataTable
          :columns="stopCols"
          :rows="stopsQ.data.value ?? []"
          :caption="t('trips.tabStops')"
          :loading="stopsQ.loading.value"
          :error="stopsQ.error.value"
          :empty-title="t('trips.noStops')"
          :empty-hint="t('trips.noTripsHint')"
          @retry="load(true)"
        >
          <template #actions="{ row }">
            <IconButton :icon="Play" size="sm" :label="t('trips.playback')" @click="playback(row.startTime, row.endTime)" />
          </template>
        </DataTable>
      </template>
      <template #summary>
        <States :loading="summaryQ.loading.value" :error="summaryQ.error.value" :empty="!summaryQ.loading.value && !summaryItems.length" :empty-title="t('trips.noTrips')" :empty-hint="t('trips.noTripsHint')" @retry="load(true)">
          <dl class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4" data-testid="trips-summary">
            <div v-for="s in summaryItems" :key="s.label" class="rounded-lg border border-border p-3">
              <dt class="text-xs text-muted">{{ s.label }}</dt>
              <dd class="mt-1 text-base font-semibold tabular-nums">{{ s.value }}</dd>
            </div>
          </dl>
        </States>
      </template>
    </Tabs>
  </div>
</template>
