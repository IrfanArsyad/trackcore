<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { History } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { Event } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { useLookups } from '@/shared/session/lookups'
import Dialog from '@/shared/ui/Dialog.vue'
import States from '@/shared/ui/States.vue'
import { eventTypeLabel, historyWindow } from '../eventTypes'

/** Event detail (`GET /events/{id}`) with attributes and a playback link. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ eventId: string | null; preview?: Event | null }>()
const { t, te } = useI18n()
const fmt = useFormat()
const lookups = useLookups()

const q = useQuery<Event | null>((signal) => (props.eventId ? api.get<Event>(`/events/${props.eventId}`, undefined, { signal }) : Promise.resolve(null)), {
  immediate: false,
  initial: null,
})
watch(
  () => [open.value, props.eventId] as const,
  ([o, id]) => {
    if (o && id) void q.reload()
  },
  { immediate: true },
)

const ev = computed(() => q.data.value ?? props.preview ?? null)
const attrs = computed(() => Object.entries(ev.value?.attributes ?? {}))
const win = computed(() => (ev.value ? historyWindow(ev.value.eventTime) : null))
function show(v: unknown): string {
  if (v === null || v === undefined) return '–'
  if (typeof v === 'object') return JSON.stringify(v)
  if (typeof v === 'boolean') return v ? t('common.true') : t('common.false')
  return String(v)
}
</script>

<template>
  <Dialog v-model:open="open" :title="ev ? eventTypeLabel(ev.type, { t, te }) : t('events.detail')" size="md">
    <States :loading="q.loading.value && !ev" :error="!ev ? q.error.value : null" @retry="q.reload()">
      <dl v-if="ev" class="grid grid-cols-[minmax(7rem,auto)_1fr] gap-x-4 gap-y-2 text-[13px]" data-testid="event-detail">
        <dt class="text-muted">{{ t('common.time') }}</dt>
        <dd>{{ fmt.dateTime(ev.eventTime) }}</dd>
        <dt class="text-muted">{{ t('common.device') }}</dt>
        <dd>{{ lookups.name('devices', ev.deviceId) || ev.deviceId }}</dd>
        <template v-if="ev.geofenceId">
          <dt class="text-muted">{{ t('events.geofence') }}</dt>
          <dd>{{ lookups.name('geofences', ev.geofenceId) || ev.geofenceId }}</dd>
        </template>
        <template v-if="ev.positionId">
          <dt class="text-muted">{{ t('events.position') }}</dt>
          <dd class="font-mono text-xs">{{ ev.positionId }}</dd>
        </template>
        <template v-for="[k, v] in attrs" :key="k">
          <dt class="font-mono text-xs text-muted">{{ k }}</dt>
          <dd class="break-all">{{ k === 'alarm' && te(`alarms.${v}`) ? t(`alarms.${v}`) : show(v) }}</dd>
        </template>
      </dl>
      <RouterLink
        v-if="ev && win"
        :to="{ name: 'history', query: { deviceId: ev.deviceId, from: win.from, to: win.to } }"
        class="mt-4 inline-flex h-9 items-center gap-1.5 rounded-md border border-border px-3 text-[13px] font-medium hover:bg-bg-hover"
      >
        <History class="size-4" aria-hidden="true" />{{ t('events.showOnHistory') }}
      </RouterLink>
    </States>
  </Dialog>
</template>
