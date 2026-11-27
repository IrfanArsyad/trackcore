<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { DropdownMenuContent, DropdownMenuItem, DropdownMenuPortal, DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { ChevronDown, FileSpreadsheet, FileText, Hourglass, Play } from '@lucide/vue'
import { api, ApiError, isApiError } from '@/shared/api/client'
import { fetchDownload } from '@/shared/api/download'
import { useFormat } from '@/shared/composables/useFormat'
import { errorMessage } from '@/shared/composables/errors'
import { toast } from '@/shared/composables/toast'
import { usePreferences } from '@/shared/session/preferences'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { presetRange, supportedTimeZones } from '@/shared/format/time'
import type { Device } from '@/shared/api/types'
import Tabs from '@/shared/ui/Tabs.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import TextField from '@/shared/ui/TextField.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import MultiSelect from '@/shared/ui/MultiSelect.vue'
import CheckboxField from '@/shared/ui/CheckboxField.vue'
import { useMaintenanceFormat } from '@/modules/maintenance/useMaintenanceFormat'
import { loadSensorRegistry } from '../sensors'
import { chartScale, type ChartScale } from '../chartScale'
import { combinedItems, type CombinedItem } from '../combined'
// ECharts and MapLibre are only downloaded when a chart / combined report is displayed.
const ReportChart = defineAsyncComponent(() => import('../components/ReportChart.vue'))
const CombinedReportMap = defineAsyncComponent(() => import('../components/CombinedReportMap.vue'))
import JobsPanel from '../components/JobsPanel.vue'
import SchedulesPanel from '../components/SchedulesPanel.vue'
import { EVENT_TYPES, eventTypeLabel } from '@/modules/events/eventTypes'
import {
  REPORT_KINDS,
  chartSeries,
  columnsFor,
  filtersValid,
  jobFilters,
  needsTarget,
  normalizeRows,
  reportQuery,
  type ColumnCtx,
  type ReportFilters,
  type ReportFormat,
  type ReportKind,
  type Row,
} from '../reportDefs'

/** Reports (TC-21): run on demand, export CSV/XLSX, background jobs, schedules. */
const { t, te } = useI18n()
const fmt = useFormat()
const prefs = usePreferences()
const session = useSession()
const lookups = useLookups()

const tab = ref('run')
const range = presetRange('today', prefs.timeZone)
const f = reactive<ReportFilters>({
  kind: 'summary',
  deviceIds: [],
  groupIds: [],
  from: range.from,
  to: range.to,
  timezone: prefs.timeZone,
  types: [],
  keys: [],
  daily: false,
  geofenceIds: [],
})
const mf = useMaintenanceFormat()
const keysText = ref('')
const sensorKeys = ref<string[]>([])
const sensorUnits = ref<Record<string, string>>({})

onMounted(async () => {
  for (const k of ['devices', 'groups', 'geofences', 'drivers', 'maintenance'] as const) void lookups.ensure(k).catch(() => undefined)
  const reg = await loadSensorRegistry((p) => api.get<unknown>(p))
  sensorKeys.value = reg.keys
  sensorUnits.value = reg.units
})

const kindLabel = (k: string) => (te(`reports.kinds.${k}`) ? t(`reports.kinds.${k}`) : k)
const kindOptions = computed(() => REPORT_KINDS.map((k) => ({ value: k as string, label: kindLabel(k) })))
const kindModel = computed({
  get: () => f.kind as string,
  set: (v: string | null | undefined) => {
    f.kind = (v ?? 'summary') as ReportKind
    rows.value = []
    combined.value = []
    ran.value = false
  },
})
const deviceOptions = computed(() =>
  lookups
    .list<Device>('devices')
    .map((d) => ({ value: d.id, label: d.name || d.uniqueId }))
    .sort((a, b) => a.label.localeCompare(b.label)),
)
const groupOptions = computed(() =>
  lookups
    .list<{ id: string; name: string }>('groups')
    .map((g) => ({ value: g.id, label: g.name || g.id }))
    .sort((a, b) => a.label.localeCompare(b.label)),
)
const geofenceOptions = computed(() =>
  lookups
    .list<{ id: string; name: string }>('geofences')
    .map((g) => ({ value: g.id, label: g.name || g.id }))
    .sort((a, b) => a.label.localeCompare(b.label)),
)
const typeOptions = computed(() => EVENT_TYPES.map((v) => ({ value: v as string, label: eventTypeLabel(v, { t, te }) })))
const keyLabel = (k: string) => (te(`reports.chartKeys.${k}`) ? t(`reports.chartKeys.${k}`) : k)
const keyOptions = computed(() => sensorKeys.value.map((k) => ({ value: k, label: keyLabel(k) === k ? k : `${keyLabel(k)} (${k})` })))
const tzOptions = supportedTimeZones().map((z) => ({ value: z, label: z }))
const tzModel = computed({ get: () => f.timezone, set: (v: string | null | undefined) => (f.timezone = v || prefs.timeZone) })

watch(keysText, (v) => {
  if (!sensorKeys.value.length) f.keys = v.split(/[,\s]+/).map((s) => s.trim()).filter(Boolean)
})

const valid = computed(() => filtersValid(f))
const problem = computed(() => {
  if (!f.from || !f.to || Date.parse(f.from) >= Date.parse(f.to)) return t('range.invalid')
  if (needsTarget(f.kind) && !f.deviceIds.length && !f.groupIds.length) return t('reports.targetRequired')
  if (f.kind === 'chart' && !f.keys.length) return t('reports.keysRequired')
  if (f.kind === 'geofences' && !f.geofenceIds?.length) return t('reports.geofencesRequired')
  return ''
})

const rows = shallowRef<Row[]>([])
const combined = shallowRef<CombinedItem[]>([])
const selectedEvent = ref<string | null>(null)
const ran = ref(false)
const loading = ref(false)
const error = ref<unknown>(null)
const shownKind = ref<ReportKind>('summary')
const shownKeys = ref<string[]>([])

/** API errors keep their request id but carry the localised text (limits included). */
function localized(e: unknown): unknown {
  return isApiError(e) ? new ApiError(e.status, e.code, errorMessage(e), e.requestId, e.details) : e
}

async function run() {
  if (!valid.value) return
  loading.value = true
  error.value = null
  selectedEvent.value = null
  try {
    const res = await api.get<unknown>(`/reports/${f.kind}`, reportQuery(f, 'json'))
    shownKind.value = f.kind
    shownKeys.value = [...f.keys]
    rows.value = normalizeRows(res, f.kind)
    combined.value = f.kind === 'combined' ? combinedItems(res) : []
    ran.value = true
  } catch (e) {
    error.value = localized(e)
    rows.value = []
    combined.value = []
    ran.value = true
  } finally {
    loading.value = false
  }
}

const unitPrefs = computed(() => ({ speedUnit: prefs.speedUnit, distanceUnit: prefs.distanceUnit, volumeUnit: prefs.volumeUnit, speedLabel: fmt.speedLabel() }))
const scaleFor = (key: string): ChartScale => chartScale(key, sensorUnits.value[key], unitPrefs.value)
function chartValue(key: string, v: number | undefined): string {
  if (v === undefined) return '–'
  const sc = scaleFor(key)
  return `${fmt.number(sc.convert(v), sc.digits)}${sc.unit ? ` ${sc.unit}` : ''}`
}

const ctx = computed<ColumnCtx>(() => ({
  t,
  te,
  dateTime: (v) => fmt.dateTime(v),
  speed: (v) => fmt.speed(v),
  distance: (v) => fmt.distance(v),
  odometer: (v) => fmt.odometer(v),
  duration: (v) => fmt.duration(v),
  volume: (v) => fmt.volume(v),
  number: (v, d) => fmt.number(v, d),
  coords: (a, b) => fmt.coords(a, b),
  name: (k, id) => lookups.name(k, id),
  maintenanceValue: (type, v) => mf.value(type, 'value', v),
  chartValue,
  chartKey: keyLabel,
}))
const columns = computed(() => columnsFor(shownKind.value, rows.value, ctx.value, shownKeys.value))
const chart = computed(() => (shownKind.value === 'chart' ? chartSeries(rows.value, shownKeys.value) : null))
const showMap = computed(() => shownKind.value === 'combined' && !error.value && combined.value.some((c) => c.route.length > 0 || c.positions.length > 0))
let rowSeq = 0
const keyed = new WeakMap<Row, number>()
function rowKey(r: Row): string | number {
  if (typeof r.markerKey === 'string') return r.markerKey
  if (typeof r.id === 'string' || typeof r.id === 'number') return r.id
  if (!keyed.has(r)) keyed.set(r, ++rowSeq)
  return keyed.get(r) as number
}
function onRowClick(r: Row) {
  if (shownKind.value === 'combined' && typeof r.markerKey === 'string') selectedEvent.value = r.markerKey
}

const exporting = ref<ReportFormat | null>(null)
async function exportReport(format: ReportFormat) {
  if (!valid.value || exporting.value) return
  exporting.value = format
  try {
    await fetchDownload(`/reports/${f.kind}`, reportQuery(f, format), `${f.kind}.${format}`)
  } catch (e) {
    toast.fromError(e)
  } finally {
    exporting.value = null
  }
}

const queuing = ref(false)
const jobsKey = ref(0)
async function queueJob(format: ReportFormat) {
  if (!valid.value) return
  queuing.value = true
  try {
    await api.post('/reports/jobs', { kind: f.kind, filters: jobFilters(f), format })
    toast.success(t('reports.jobQueued'))
    jobsKey.value++
    tab.value = 'jobs'
  } catch (e) {
    toast.fromError(e)
  } finally {
    queuing.value = false
  }
}

const tabs = computed(() => [
  { value: 'run', label: t('reports.tabRun') },
  { value: 'jobs', label: t('reports.tabJobs') },
  { value: 'schedules', label: t('reports.tabSchedules') },
])
</script>

<template>
  <Tabs v-model="tab" :tabs="tabs" :label="t('nav.reports')">
    <template #run>
      <div class="flex flex-col gap-4">
        <form class="grid grid-cols-1 gap-3 rounded-xl border border-border p-4 md:grid-cols-2 xl:grid-cols-4" novalidate data-testid="report-form" @submit.prevent="run">
          <SelectField v-model="kindModel" :label="t('reports.kind')" :options="kindOptions" data-testid="report-kind" />
          <template v-if="needsTarget(f.kind)">
            <MultiSelect v-model="f.deviceIds" :label="t('common.devices')" :options="deviceOptions" :placeholder="t('reports.noDevices')" testid="report-devices" />
            <MultiSelect v-model="f.groupIds" :label="t('reports.groups')" :options="groupOptions" :placeholder="t('reports.noGroups')" testid="report-groups" />
          </template>
          <SelectField v-model="tzModel" :label="t('common.timezone')" :options="tzOptions" />
          <DateRangePicker v-model:from="f.from" v-model:to="f.to" initial-preset="today" class="md:col-span-2 xl:col-span-4" />
          <CheckboxField v-if="f.kind === 'summary'" v-model="f.daily" :label="t('reports.daily')" :hint="t('reports.dailyHint')" class="md:col-span-2" />
          <MultiSelect
            v-if="f.kind === 'geofences'"
            v-model="f.geofenceIds"
            :label="t('reports.geofencesFilter')"
            :options="geofenceOptions"
            :placeholder="t('reports.noGeofences')"
            class="md:col-span-2"
            testid="report-geofences"
          />
          <MultiSelect v-if="f.kind === 'events'" v-model="f.types" :label="t('reports.eventTypes')" :options="typeOptions" :placeholder="t('eventTypes.allEvents')" class="md:col-span-2" />
          <template v-if="f.kind === 'chart'">
            <MultiSelect v-if="keyOptions.length" v-model="f.keys" :label="t('reports.keys')" :options="keyOptions" :placeholder="t('common.select')" :hint="t('reports.keysUnitsHint')" class="md:col-span-2" />
            <TextField v-else v-model="keysText" :label="t('reports.keys')" :hint="t('reports.keysHint')" placeholder="speed, fuel, power" class="md:col-span-2" />
          </template>
          <div class="flex flex-wrap items-center gap-2 md:col-span-2 xl:col-span-4">
            <Button type="submit" variant="primary" :icon="Play" :loading="loading" :disabled="!valid" data-testid="report-run">{{ t('reports.show') }}</Button>
            <template v-if="valid">
              <Button variant="outline" :icon="FileText" :loading="exporting === 'csv'" :disabled="!!exporting" data-testid="report-csv" @click="exportReport('csv')">CSV</Button>
              <Button variant="outline" :icon="FileSpreadsheet" :loading="exporting === 'xlsx'" :disabled="!!exporting" data-testid="report-xlsx" @click="exportReport('xlsx')">XLSX</Button>
              <DropdownMenuRoot :modal="false">
                <DropdownMenuTrigger as-child>
                  <Button :icon="Hourglass" :loading="queuing" data-testid="report-queue">
                    {{ t('reports.runInBackground') }}
                    <ChevronDown class="size-3.5 text-muted" aria-hidden="true" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuPortal>
                  <DropdownMenuContent align="start" :side-offset="4" class="z-50 min-w-44 rounded-lg border border-border bg-surface-raised p-1 text-[13px] shadow-pop">
                    <DropdownMenuItem
                      v-for="fm in ['xlsx', 'csv'] as const"
                      :key="fm"
                      class="flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 outline-none data-[highlighted]:bg-bg-hover"
                      :data-testid="`report-queue-${fm}`"
                      @select="queueJob(fm)"
                    >
                      <component :is="fm === 'xlsx' ? FileSpreadsheet : FileText" class="size-4" aria-hidden="true" />
                      {{ t('reports.queueAs', { format: fm.toUpperCase() }) }}
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenuPortal>
              </DropdownMenuRoot>
            </template>
            <p v-else class="text-[13px] text-muted" role="status">{{ problem }}</p>
          </div>
        </form>

        <section v-if="ran || loading" :aria-label="t('reports.results')" aria-live="polite">
          <States v-if="chart && !error" :loading="loading" :empty="!loading && !rows.length" :empty-title="t('reports.noData')" :empty-hint="t('reports.noDataHint')">
            <ReportChart :data="chart" :scale-for="scaleFor" :key-label="keyLabel" />
            <details class="mt-3">
              <summary class="cursor-pointer text-[13px] font-medium">{{ t('reports.dataTable') }}</summary>
              <div class="mt-2"><DataTable :columns="columns" :rows="rows" :row-key="rowKey" :caption="kindLabel(shownKind)" dense /></div>
            </details>
          </States>
          <template v-else>
            <CombinedReportMap v-if="showMap && !loading" class="mb-3" :items="combined" :selected="selectedEvent" @select="selectedEvent = $event" />
            <p v-if="rows.length" class="mb-2 text-xs text-muted">
              {{ t('common.itemsCount', { count: rows.length }) }}<template v-if="showMap"> · {{ t('reports.combinedHint') }}</template>
            </p>
            <div data-testid="report-table">
              <DataTable
                :columns="columns"
                :rows="rows"
                :row-key="rowKey"
                :caption="kindLabel(shownKind)"
                :loading="loading"
                :error="error"
                :empty-title="t('reports.noData')"
                :empty-hint="shownKind === 'combined' && combined.length ? t('reports.combinedNoEvents') : t('reports.noDataHint')"
                :selected-key="shownKind === 'combined' ? selectedEvent : null"
                :clickable="shownKind === 'combined'"
                @row-click="onRowClick"
                @retry="run"
              />
            </div>
          </template>
        </section>
      </div>
    </template>
    <template #jobs>
      <JobsPanel :refresh-key="jobsKey" />
    </template>
    <template #schedules>
      <SchedulesPanel v-if="session.can('authenticated')" />
    </template>
  </Tabs>
</template>
