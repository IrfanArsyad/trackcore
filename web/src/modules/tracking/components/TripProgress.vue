<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleDot, MapPin, Truck } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import type { Position, Trip } from '@/shared/api/types'
import { useFormat } from '@/shared/composables/useFormat'
import type { Motion } from '@/shared/status/status'
import { currentTrip, type LiveTrip } from '../trip'
import { useTracking } from '../store'

/** Fleety-style trip progress: start → now with elapsed time and distance. */
const props = defineProps<{ deviceId: string; motion: Motion | null; position?: Position; now: number; stale?: boolean }>()
const { t } = useI18n()
const fmt = useFormat()

const trips = ref<LiveTrip[]>([])
const tracking = useTracking()
/** Trips can span midnight, so look back a full day. */
const LOOKBACK_MS = 24 * 3600 * 1000
const loading = ref(false)
const failed = ref(false)
let gen = 0
let timer: ReturnType<typeof setInterval> | null = null

async function load() {
  const my = ++gen
  loading.value = !trips.value.length
  failed.value = false
  try {
    const now = new Date()
    const res = await api.get<{ items: Trip[] } | Trip[]>('/trips', {
      deviceId: props.deviceId,
      from: new Date(now.getTime() - LOOKBACK_MS).toISOString(),
      to: now.toISOString(),
    })
    if (my === gen) trips.value = itemsOf(res)
  } catch {
    if (my === gen) failed.value = true
  } finally {
    if (my === gen) loading.value = false
  }
}

watch(
  () => [props.deviceId, props.motion === 'moving'] as const,
  ([, moving], old) => {
    if (!old || old[0] !== props.deviceId) trips.value = []
    void load()
    if (timer) clearInterval(timer)
    timer = moving ? setInterval(() => void load(), 60_000) : null
  },
  { immediate: true },
)
// `trips.updated` deltas (segmentation/recalculation) refresh the card.
const offTrips = tracking.onTrips((u) => {
  if (u.deviceId === props.deviceId) void load()
})
onBeforeUnmount(() => {
  offTrips()
  gen++
  if (timer) clearInterval(timer)
})

const state = computed(() => currentTrip(trips.value, props.motion, props.now, props.stale, props.position?.fixTime))
const elapsed = computed(() => (state.value.kind === 'ongoing' && state.value.start ? (props.now - Date.parse(state.value.start)) / 1000 : null))
</script>

<template>
  <section class="rounded-xl border border-border p-3" :aria-label="t('tracking.trip.title')" data-testid="trip-progress">
    <div class="mb-2 flex items-center justify-between">
      <h3 class="text-xs font-semibold text-muted uppercase">{{ t('tracking.trip.title') }}</h3>
      <span
        v-if="state.kind !== 'none'"
        class="rounded-md px-1.5 py-0.5 text-[11px] font-semibold"
        :class="state.kind === 'ongoing' ? 'bg-moving-soft text-moving-text' : state.kind === 'stale' ? 'bg-neutral-soft text-muted' : 'bg-stationary-soft text-stationary-text'"
        data-testid="trip-state"
        >{{ state.kind === 'ongoing' ? t('tracking.trip.ongoing') : state.kind === 'stale' ? t('tracking.trip.stale') : t('tracking.trip.parked') }}</span
      >
    </div>
    <p v-if="loading" class="text-xs text-muted" role="status">{{ t('tracking.trip.loading') }}</p>
    <p v-else-if="failed" class="text-xs text-muted">{{ t('tracking.trip.error') }}</p>
    <template v-else-if="state.kind === 'ongoing'">
      <div class="flex items-end justify-between text-xs">
        <div>
          <p class="text-muted">{{ t('tracking.trip.start') }}</p>
          <p class="text-[15px] font-semibold tabular-nums">{{ state.start ? fmt.time(state.start) : '–' }}</p>
        </div>
        <div class="text-right">
          <p class="text-muted">{{ t('tracking.trip.now') }}</p>
          <p class="text-[15px] font-semibold tabular-nums">{{ fmt.time(now) }}</p>
        </div>
      </div>
      <div class="my-2 flex items-center gap-1" role="img" :aria-label="t('tracking.trip.progress', { start: state.start ? fmt.time(state.start) : '–' })">
        <CircleDot class="size-4 shrink-0 text-info" aria-hidden="true" />
        <span class="h-0.5 flex-1 rounded bg-info" />
        <Truck class="size-4 shrink-0 text-info" aria-hidden="true" />
        <span class="h-0 flex-1 border-t-2 border-dashed border-border-strong" />
        <MapPin class="size-4 shrink-0 text-muted" aria-hidden="true" />
      </div>
      <div class="flex justify-between gap-3 text-xs text-muted">
        <span class="line-clamp-2">{{ state.startAddress || '–' }}</span>
        <span class="line-clamp-2 text-right">{{ position?.address || t('tracking.noAddress') }}</span>
      </div>
      <dl class="mt-2 grid grid-cols-3 gap-2 border-t border-border pt-2 text-xs">
        <div>
          <dt class="text-muted">{{ t('tracking.trip.elapsed') }}</dt>
          <dd class="font-medium">{{ elapsed !== null ? fmt.duration(elapsed) : '–' }}</dd>
        </div>
        <div>
          <dt class="text-muted">{{ t('tracking.trip.distance') }}</dt>
          <dd class="font-medium">{{ state.distance !== null ? fmt.distance(state.distance) : '–' }}</dd>
        </div>
        <div>
          <dt class="text-muted">{{ t('tracking.trip.maxSpeed') }}</dt>
          <dd class="font-medium">{{ state.maxSpeed !== null ? fmt.speed(state.maxSpeed) : '–' }}</dd>
        </div>
      </dl>
    </template>
    <template v-else-if="state.kind === 'parked'">
      <p class="text-[13px] font-medium">{{ t('tracking.trip.parkedSince', { time: fmt.time(state.since) }) }} · {{ fmt.duration((now - Date.parse(state.since)) / 1000) }}</p>
      <p class="mt-1 text-xs text-muted">
        {{ fmt.time(state.trip.startTime) }} {{ state.trip.startAddress || '' }} → {{ fmt.time(state.trip.endTime) }} {{ state.trip.endAddress || '' }} ·
        {{ fmt.distance(state.trip.distance) }}
      </p>
    </template>
    <template v-else-if="state.kind === 'stale'">
      <p v-if="state.since" class="text-[13px] font-medium">
        {{ t('tracking.trip.staleSince', { time: fmt.dateTime(state.since) }) }} · {{ fmt.duration((now - Date.parse(state.since)) / 1000) }}
      </p>
      <p v-if="state.trip" class="mt-1 text-xs text-muted">
        {{ t('tracking.trip.lastTrip') }}: {{ fmt.time(state.trip.startTime) }} {{ state.trip.startAddress || '' }} → {{ fmt.time(state.trip.endTime) }}
        {{ state.trip.endAddress || '' }} · {{ fmt.distance(state.trip.distance) }}
      </p>
    </template>
    <p v-else class="text-xs text-muted">{{ t('tracking.trip.noTrip') }}</p>
  </section>
</template>
