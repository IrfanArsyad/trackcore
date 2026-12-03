<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { BellRing, CircleAlert, History, Info, TriangleAlert } from '@lucide/vue'
import type { Event } from '@/shared/api/types'
import { useCursorList } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { usePreferences } from '@/shared/session/preferences'
import { useLookups } from '@/shared/session/lookups'
import { presetRange } from '@/shared/format/time'
import { useTracking } from '@/modules/tracking/store'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import Button from '@/shared/ui/Button.vue'
import Badge from '@/shared/ui/Badge.vue'
import type { Column } from '@/shared/ui/types'
import EventDetailDialog from '../components/EventDetailDialog.vue'
import { EVENT_TYPES, describeEvent, eventSeverity, eventTone, eventTypeLabel, historyWindow, matchesFilter } from '../eventTypes'

/** Activity: filterable event history with live arrivals (TC-13-009, TC-28-010). */
const { t, te } = useI18n()
const fmt = useFormat()
const prefs = usePreferences()
const lookups = useLookups()
const tracking = useTracking()

const r = presetRange('last24h', prefs.timeZone)
const deviceId = ref<string | null | undefined>(null)
const type = ref<string | null | undefined>(null)
const from = ref(r.from)
const to = ref(r.to)
const valid = computed(() => new Date(from.value) < new Date(to.value))

const list = useCursorList<Event>('/events', () => ({ deviceId: deviceId.value, type: type.value, from: from.value, to: to.value }), 100)

onMounted(() => {
  for (const k of ['devices', 'geofences', 'maintenance'] as const) void lookups.ensure(k).catch(() => undefined)
})

const typeOptions = computed(() => EVENT_TYPES.map((v) => ({ value: v as string, label: eventTypeLabel(v, { t, te }) })).sort((a, b) => a.label.localeCompare(b.label)))

const deps = computed(() => ({
  t,
  te,
  speed: (v: number) => fmt.speed(v),
  geofenceName: (id: string) => lookups.name('geofences', id),
  maintenanceName: (id: string) => lookups.name('maintenance', id),
}))

const columns = computed<Column<Event>[]>(() => [
  { key: 'eventTime', label: t('common.time'), sortable: true, sortValue: (e) => Date.parse(e.eventTime), format: (e) => fmt.dateTime(e.eventTime) },
  { key: 'deviceId', label: t('common.device'), sortable: true, sortValue: (e) => lookups.name('devices', e.deviceId), format: (e) => lookups.name('devices', e.deviceId) || e.deviceId },
  { key: 'type', label: t('common.type'), sortable: true, sortValue: (e) => eventTypeLabel(e.type, { t, te }) },
  { key: 'details', label: t('common.details'), format: (e) => describeEvent(e, deps.value) || '–', hideOnMobile: true },
])

const sevIcon = { alarm: CircleAlert, warning: TriangleAlert, info: Info }

// live events
const pending = ref<Event[]>([])
let off: (() => unknown) | null = null
onMounted(() => {
  off = tracking.onEvent((e) => {
    if (!valid.value) return
    if (!matchesFilter(e, { deviceId: deviceId.value, type: type.value, from: from.value, to: to.value })) return
    if (pending.value.some((p) => p.id === e.id) || list.items.value.some((p) => p.id === e.id)) return
    pending.value = [e, ...pending.value].slice(0, 500)
  })
})
onBeforeUnmount(() => off?.())
watch([deviceId, type, from, to], () => (pending.value = []))

function showPending() {
  list.items.value = [...pending.value, ...list.items.value]
  pending.value = []
}

const detailOpen = ref(false)
const selected = ref<Event | null>(null)
function openDetail(e: Event) {
  linkedId.value = null
  selected.value = e
  detailOpen.value = true
}

// /event/<id> links from e-mail and push notifications open that event
const route = useRoute()
const router = useRouter()
const linkedId = ref<string | null>(null)
watch(
  () => route.query.event,
  (id) => {
    if (typeof id !== 'string' || !/^[0-9a-f-]{36}$/i.test(id)) return
    selected.value = null
    linkedId.value = id
    detailOpen.value = true
  },
  { immediate: true },
)
watch(detailOpen, (o) => {
  if (!o && route.query.event) void router.replace({ query: { ...route.query, event: undefined } })
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <div class="flex flex-wrap items-end gap-3">
      <EntitySelect v-model="deviceId" kind="devices" :label="t('common.device')" :placeholder="t('common.all')" class="w-full sm:w-56" />
      <SelectField v-model="type" :label="t('common.type')" :options="typeOptions" :placeholder="t('eventTypes.allEvents')" class="w-full sm:w-56" data-testid="event-type-filter" />
      <DateRangePicker v-model:from="from" v-model:to="to" initial-preset="last24h" class="min-w-0 flex-1" />
    </div>

    <div v-if="pending.length" class="flex flex-wrap items-center gap-2 rounded-lg border border-info-border bg-info-soft px-3 py-2 text-[13px] text-info" role="status" data-testid="new-events-banner">
      <BellRing class="size-4" aria-hidden="true" />
      <span>{{ t('events.newEvents', { count: pending.length }, pending.length) }}</span>
      <Button size="sm" class="ml-auto" @click="showPending">{{ t('events.showNew') }}</Button>
    </div>

    <DataTable
      :columns="columns"
      :rows="list.items.value"
      :caption="t('nav.activity')"
      :loading="list.loading.value"
      :error="list.error.value"
      :has-more="list.hasMore.value"
      :loading-more="list.loadingMore.value"
      :empty-title="t('events.empty')"
      :empty-hint="t('events.emptyHint')"
      clickable
      density-toggle
      density-key="activity"
      @retry="list.reload()"
      @load-more="list.loadMore()"
      @row-click="openDetail"
    >
      <template #cell-type="{ row }">
        <Badge :tone="eventTone(row.type)" :icon="sevIcon[eventSeverity(row.type)]" size="md" :data-severity="eventSeverity(row.type)">{{ eventTypeLabel(row.type, { t, te }) }}</Badge>
      </template>
      <template #actions="{ row }">
        <RouterLink
          :to="{ name: 'history', query: { deviceId: row.deviceId, ...historyWindow(row.eventTime) } }"
          class="inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
          :aria-label="t('events.showOnHistory')"
          :title="t('events.showOnHistory')"
        >
          <History class="size-4" aria-hidden="true" />
        </RouterLink>
      </template>
    </DataTable>

    <EventDetailDialog v-model:open="detailOpen" :event-id="selected?.id ?? linkedId" :preview="selected" />
  </div>
</template>
