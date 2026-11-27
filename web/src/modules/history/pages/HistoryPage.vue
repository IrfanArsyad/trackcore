<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { DropdownMenuContent, DropdownMenuItem, DropdownMenuPortal, DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { ChevronDown, Download, LoaderCircle, MapPinned, OctagonAlert, ParkingSquare } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import type { Device } from '@/shared/api/types'
import { download } from '@/shared/api/download'
import { useFormat } from '@/shared/composables/useFormat'
import { debounce } from '@/shared/composables/dom'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import { presetRange } from '@/shared/format/time'
import { useLookups } from '@/shared/session/lookups'
import { usePreferences } from '@/shared/session/preferences'
import MapView from '@/shared/map/MapView.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import CheckboxField from '@/shared/ui/CheckboxField.vue'
import { useTracking } from '@/modules/tracking/store'
import HistoryMap from '../components/HistoryMap.vue'
import PlaybackTimeline from '../components/PlaybackTimeline.vue'
import { buildTrack, colorSlot, routeStats } from '../playback'
import { fetchRoute, type ServerRoute } from '../route'
import { usePlayback } from '../usePlayback'

/**
 * History playback (TC-28-008, TC-08): device + range (deep link
 * `?deviceId=&from=&to=`), speed-coloured route, stops/events, timeline
 * with play/pause/seek/rate, summary statistics and exports.
 */
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const fmt = useFormat()
const prefs = usePreferences()
const tracking = useTracking()
const lookups = useLookups()

const q = (k: string) => (typeof route.query[k] === 'string' ? (route.query[k] as string) : '')
const today = presetRange('today', prefs.timeZone)
const deviceId = ref<string | null>(q('deviceId') || null)
const from = ref(q('from') && !Number.isNaN(Date.parse(q('from'))) ? q('from') : today.from)
const to = ref(q('to') && !Number.isNaN(Date.parse(q('to'))) ? q('to') : today.to)
const initialPreset = q('from') ? 'custom' : 'today'

const data = shallowRef<ServerRoute | null>(null)
const loading = ref(false)
const error = shallowRef<unknown>(null)
const follow = ref(false)
let gen = 0

const devices = computed<Device[]>(() => {
  const list = tracking.deviceList.length ? tracking.deviceList : lookups.devices()
  return [...list].sort((a, b) => a.name.localeCompare(b.name))
})
const deviceOptions = computed(() => devices.value.map((d) => ({ value: d.id, label: d.name })))
const rangeValid = computed(() => !!from.value && !!to.value && Date.parse(from.value) < Date.parse(to.value))

onMounted(() => {
  if (!tracking.deviceList.length) void lookups.ensure('devices').catch(() => undefined)
})

async function load() {
  const my = ++gen
  if (!deviceId.value || !rangeValid.value) {
    data.value = null
    error.value = null
    loading.value = false
    return
  }
  loading.value = true
  error.value = null
  try {
    const query = { deviceId: deviceId.value, from: from.value, to: to.value }
    // keyset pagination: follow `nextCursor` so long ranges play back completely
    const res = await fetchRoute((cursor) => api.get<Partial<ServerRoute>>('/history/route', { ...query, cursor }))
    if (my !== gen) return
    data.value = res
  } catch (e) {
    if (my !== gen) return
    data.value = null
    error.value = e
  } finally {
    if (my === gen) loading.value = false
  }
}
const loadSoon = debounce(() => void load(), 250)

watch(
  [deviceId, from, to],
  () => {
    const query: Record<string, string> = {}
    if (deviceId.value) query.deviceId = deviceId.value
    if (from.value) query.from = from.value
    if (to.value) query.to = to.value
    void router.replace({ query })
    loadSoon()
  },
  { immediate: true },
)

const track = computed(() => buildTrack(data.value?.points))
const pb = usePlayback(track)
const stats = computed(() => (data.value ? routeStats(data.value) : null))
/** Device category for the playback vehicle icon. */
const deviceCategory = computed(() => (deviceId.value ? (tracking.device(deviceId.value)?.category ?? lookups.devices().find((d) => d.id === deviceId.value)?.category ?? null) : null))
const empty = computed(() => !!data.value && !track.value)
// `?at=<ISO>` (event detail link): place the playback cursor at that moment once the route has loaded
let pendingAt: number | null = q('at') && !Number.isNaN(Date.parse(q('at'))) ? Date.parse(q('at')) : null
watch(track, (tr) => {
  if (tr && pendingAt !== null) {
    pb.seek(pendingAt)
    pendingAt = null
  }
})

function seekTo(t: number) {
  pb.pause()
  pb.seek(t)
}

function exportAs(format: 'gpx' | 'kml' | 'csv' | 'geojson') {
  if (!deviceId.value || !rangeValid.value) return
  download('/history/export', { deviceId: deviceId.value, from: from.value, to: to.value, format })
}

const forbidden = computed(() => isApiError(error.value) && error.value.status === 403)
/** Speed legend from the server's `bands` (thresholds in the user's unit); generic labels otherwise. */
const legend = computed(() => {
  const defs = data.value?.bands ?? []
  if (!defs.length) return [1, 2, 3, 4, 5].map((slot) => ({ slot, label: t(`history.bands.b${slot}`) }))
  const n = (ms: number) => fmt.number(fmt.speedValue(ms), 0)
  const unit = fmt.speedLabel()
  return defs.map((b) => ({
    slot: colorSlot(b.index, defs.length),
    label: b.maxMps !== undefined && b.maxMps !== null ? t('history.bandRange', { min: n(b.minMps), max: n(b.maxMps), unit }) : t('history.bandAbove', { min: n(b.minMps), unit }),
  }))
})
/** Field-level validation details (e.g. "range exceeds maximum of 744h"). */
const errorDetails = computed(() => (isApiError(error.value) ? Object.values(error.value.fieldErrors) : []))
const FORMATS = ['gpx', 'kml', 'csv', 'geojson'] as const
const eventLabel = (type: string) => (te(`eventTypes.${type}`) ? t(`eventTypes.${type}`) : type)
</script>

<template>
  <Teleport defer to="#page-actions">
    <DropdownMenuRoot>
      <DropdownMenuTrigger
        class="inline-flex h-8 items-center gap-1.5 rounded-md border border-border bg-surface px-3 text-[13px] font-medium hover:bg-bg-hover disabled:opacity-50"
        :disabled="!deviceId || !rangeValid"
        data-testid="history-export"
      >
        <Download class="size-4" aria-hidden="true" /><span class="max-sm:sr-only">{{ t('history.export') }}</span><ChevronDown class="size-3.5" aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuPortal>
        <DropdownMenuContent align="end" :side-offset="4" class="z-50 min-w-40 rounded-lg border border-border bg-surface-raised p-1 text-[13px] shadow-pop">
          <DropdownMenuItem
            v-for="f in FORMATS"
            :key="f"
            class="cursor-pointer rounded-md px-2.5 py-1.5 outline-none data-[highlighted]:bg-bg-hover"
            :data-testid="`export-${f}`"
            @select="exportAs(f)"
          >
            {{ t('history.exportAs', { format: f.toUpperCase() }) }}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenuPortal>
    </DropdownMenuRoot>
  </Teleport>

  <div class="flex min-h-0 flex-1 max-md:flex-col max-md:overflow-y-auto">
    <aside class="tc-scroll flex shrink-0 flex-col gap-4 p-4 md:w-[360px] md:overflow-y-auto md:border-r md:border-border" :aria-label="t('history.chooseDevice')">
      <SelectField v-model="deviceId" :label="t('history.device')" :options="deviceOptions" :placeholder="t('history.selectDevice')" data-testid="history-device" />
      <DateRangePicker v-model:from="from" v-model:to="to" :initial-preset="initialPreset" />

      <p v-if="data?.partial" class="rounded-md bg-warning-soft px-2.5 py-2 text-xs text-warning" role="status" data-testid="history-partial">
        {{ t('history.partial', { count: data.points.length }) }}
      </p>
      <section v-if="stats" :aria-label="t('history.stats')" data-testid="history-stats">
        <h2 class="mb-2 text-xs font-semibold text-muted uppercase">{{ t('history.stats') }}</h2>
        <dl class="grid grid-cols-2 gap-2 text-xs">
          <div class="rounded-lg bg-surface-muted p-2">
            <dt class="text-muted">{{ t('history.distance') }}</dt>
            <dd class="text-[13px] font-semibold">{{ fmt.distance(stats.distance) }}</dd>
          </div>
          <div class="rounded-lg bg-surface-muted p-2">
            <dt class="text-muted">{{ t('history.duration') }}</dt>
            <dd class="text-[13px] font-semibold">{{ fmt.duration(stats.duration) }}</dd>
          </div>
          <div class="rounded-lg bg-surface-muted p-2">
            <dt class="text-muted">{{ t('history.maxSpeed') }}</dt>
            <dd class="text-[13px] font-semibold">{{ fmt.speed(stats.maxSpeed) }}</dd>
          </div>
          <div class="rounded-lg bg-surface-muted p-2">
            <dt class="text-muted">{{ t('history.averageSpeed') }}</dt>
            <dd class="text-[13px] font-semibold">{{ fmt.speed(stats.averageSpeed) }}</dd>
          </div>
          <div class="col-span-2 rounded-lg bg-surface-muted p-2">
            <dt class="text-muted">{{ t('history.stops') }}</dt>
            <dd class="text-[13px] font-semibold">
              {{ stats.stops ?? '–' }} · <span class="font-normal text-muted">{{ t('history.pointsCount', { count: data?.points.length ?? 0 }) }}</span>
            </dd>
          </div>
        </dl>
      </section>

      <section v-if="data && track" :aria-label="t('history.stops')">
        <h2 class="mb-1.5 text-xs font-semibold text-muted uppercase">{{ t('history.stops') }}</h2>
        <p v-if="!data.stops.length" class="text-xs text-muted">{{ t('history.noStops') }}</p>
        <ul v-else class="divide-y divide-border rounded-lg border border-border" data-testid="history-stops">
          <li v-for="s in data.stops" :key="`${s.positionId ?? ''}-${s.startTime}`">
            <button type="button" class="flex w-full items-start gap-2 px-2.5 py-2 text-left text-xs hover:bg-bg-hover" @click="seekTo(Date.parse(s.startTime))">
              <ParkingSquare class="mt-0.5 size-3.5 shrink-0 text-stationary-text" aria-hidden="true" />
              <span class="min-w-0">
                <span class="block font-medium">{{ t('history.stopAt', { time: fmt.time(s.startTime), duration: fmt.duration(s.duration) }) }}</span>
                <span class="block truncate text-muted">{{ s.address || fmt.coords(s.latitude, s.longitude) }}</span>
              </span>
            </button>
          </li>
        </ul>
      </section>

      <section v-if="data && track" :aria-label="t('history.events')">
        <h2 class="mb-1.5 text-xs font-semibold text-muted uppercase">{{ t('history.events') }}</h2>
        <p v-if="!data.events.length" class="text-xs text-muted">{{ t('history.noEvents') }}</p>
        <ul v-else class="divide-y divide-border rounded-lg border border-border" data-testid="history-events">
          <li v-for="e in data.events" :key="e.id">
            <button type="button" class="flex w-full items-center gap-2 px-2.5 py-2 text-left text-xs hover:bg-bg-hover" @click="seekTo(Date.parse(e.eventTime))">
              <OctagonAlert class="size-3.5 shrink-0 text-alarm-text" aria-hidden="true" />
              <span class="font-medium">{{ t('history.eventAt', { type: eventLabel(e.type), time: fmt.time(e.eventTime) }) }}</span>
            </button>
          </li>
        </ul>
      </section>
    </aside>

    <section class="flex min-h-[60vh] min-w-0 flex-1 flex-col gap-2 p-3 md:min-h-0">
      <div class="relative min-h-[45vh] flex-1 overflow-hidden rounded-xl border border-border md:min-h-0">
        <MapView marker-style-control>
          <HistoryMap :route="data" :sample="pb.sample.value" :follow="follow" :category="deviceCategory" @seek="seekTo" />
          <template #overlay>
            <div
              v-if="loading || error || !deviceId || empty"
              class="pointer-events-none absolute inset-0 z-10 flex items-center justify-center p-6"
            >
              <div class="pointer-events-auto max-w-sm rounded-xl border border-border bg-surface/95 px-5 py-4 text-center shadow-pop" data-testid="history-state" :role="error ? 'alert' : 'status'">
                <template v-if="loading">
                  <LoaderCircle class="mx-auto mb-2 size-5 animate-spin text-muted" aria-hidden="true" />
                  <p class="text-[13px]">{{ t('history.loadingRoute') }}</p>
                </template>
                <template v-else-if="error">
                  <p class="font-semibold">{{ forbidden ? t('states.forbidden') : t('states.error') }}</p>
                  <p class="mt-1 text-[13px] text-muted">{{ forbidden ? t('states.forbiddenHint') : errorMessage(error) }}</p>
                  <p v-for="d in errorDetails" :key="d" class="mt-1 text-[13px] text-danger" data-testid="history-error-detail">{{ d }}</p>
                  <p v-if="errorRequestId(error)" class="mt-1 font-mono text-[11px] text-muted">{{ t('states.requestId', { id: errorRequestId(error) }) }}</p>
                  <button v-if="!forbidden" type="button" class="mt-3 rounded-md border border-border px-3 py-1.5 text-[13px] hover:bg-bg-hover" @click="load">{{ t('common.retry') }}</button>
                </template>
                <template v-else-if="!deviceId">
                  <MapPinned class="mx-auto mb-2 size-6 text-subtle" aria-hidden="true" />
                  <p class="font-semibold">{{ t('history.chooseDevice') }}</p>
                  <p class="mt-1 text-[13px] text-muted">{{ t('history.chooseDeviceHint') }}</p>
                </template>
                <template v-else>
                  <p class="font-semibold">{{ t('history.noData') }}</p>
                  <p class="mt-1 text-[13px] text-muted">{{ t('history.noDataHint') }}</p>
                </template>
              </div>
            </div>
            <section v-if="track" class="absolute bottom-8 left-3 z-10 rounded-lg border border-border bg-surface/95 px-2.5 py-2 text-[11px] shadow-sm" :aria-label="t('history.speedLegend')">
              <p class="mb-1 font-semibold text-muted">{{ t('history.speedLegend') }}</p>
              <ul class="space-y-0.5">
                <li v-for="b in legend" :key="b.label" class="flex items-center gap-1.5">
                  <span class="h-1 w-4 rounded" :style="{ background: `var(--tc-speed-${b.slot})` }" aria-hidden="true" />{{ b.label }}
                </li>
              </ul>
            </section>
          </template>
        </MapView>
      </div>
      <PlaybackTimeline
        v-model:rate="pb.rate.value"
        :start="track?.start ?? 0"
        :end="track?.end ?? 0"
        :time="pb.time.value"
        :playing="pb.playing.value"
        :disabled="!track"
        @toggle="pb.toggle"
        @seek="pb.seek"
        @step="pb.step"
      />
      <CheckboxField v-model="follow" :label="t('history.follow')" :disabled="!track" />
    </section>
  </div>
</template>
