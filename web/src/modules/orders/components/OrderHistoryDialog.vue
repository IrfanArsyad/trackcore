<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, itemsOf } from '@/shared/api/client'
import type { Order } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { useLookups } from '@/shared/session/lookups'
import Dialog from '@/shared/ui/Dialog.vue'
import States from '@/shared/ui/States.vue'
import Badge from '@/shared/ui/Badge.vue'
import { statusKey, statusTone } from '../lifecycle'
import type { OrderHistoryEntry } from '../types'

/** Order history timeline (`GET /orders/{id}/history` → `{items:[{occurredAt, action, fromStatus, toStatus, deviceId, actorId, note}]}`). */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ order: Order | null }>()
const { t, te } = useI18n()
const fmt = useFormat()
const lookups = useLookups()

const q = useQuery<OrderHistoryEntry[]>(
  (signal) =>
    props.order ? api.get<{ items: OrderHistoryEntry[] }>(`/orders/${props.order.id}/history`, undefined, { signal }).then(itemsOf) : Promise.resolve([]),
  { immediate: false, initial: [] },
)
watch(open, (o) => {
  if (!o) return
  void q.reload()
  void lookups.ensure('devices').catch(() => undefined)
  void lookups.ensure('users').catch(() => undefined)
})
const entries = computed(() =>
  [...(q.data.value ?? [])].sort((a, b) => Date.parse(b.occurredAt) - Date.parse(a.occurredAt) || (b.id ?? 0) - (a.id ?? 0)),
)
const actionLabel = (a: string) => (te(`orders.actions.${a}`) ? t(`orders.actions.${a}`) : a)
const statusLabel = (s: string | null | undefined) => t(`orders.statuses.${statusKey(s)}`)
const changed = (e: OrderHistoryEntry) => !!e.fromStatus && e.fromStatus !== e.toStatus
</script>

<template>
  <Dialog v-model:open="open" :title="t('orders.historyTitle', { id: order?.uniqueId || order?.description || '' })" size="md">
    <States
      :loading="q.loading.value"
      :error="q.error.value"
      :empty="!q.loading.value && !entries.length"
      :empty-title="t('orders.noHistory')"
      :empty-hint="' '"
      compact
      @retry="q.reload()"
    >
      <ol class="relative ml-2 border-l border-border" data-testid="order-history">
        <li v-for="(e, i) in entries" :key="e.id ?? i" class="mb-4 ml-4">
          <span class="absolute -left-1.5 mt-1.5 size-3 rounded-full border-2 border-surface bg-border-strong" aria-hidden="true" />
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-[13px] font-medium">{{ actionLabel(e.action) }}</span>
            <template v-if="e.toStatus">
              <Badge v-if="changed(e)" :tone="statusTone(e.fromStatus)">{{ statusLabel(e.fromStatus) }}</Badge>
              <span v-if="changed(e)" class="text-xs text-muted" aria-hidden="true">→</span>
              <Badge :tone="statusTone(e.toStatus)">{{ statusLabel(e.toStatus) }}</Badge>
            </template>
          </div>
          <p class="mt-0.5 text-xs text-muted">
            <time :datetime="e.occurredAt">{{ fmt.dateTime(e.occurredAt) }}</time>
            <template v-if="e.actorId && lookups.name('users', e.actorId)"> · {{ lookups.name('users', e.actorId) }}</template>
            <template v-if="e.deviceId"> · {{ lookups.name('devices', e.deviceId) || e.deviceId }}</template>
          </p>
          <p v-if="e.note" class="mt-1 text-[13px]">{{ e.note }}</p>
        </li>
      </ol>
    </States>
  </Dialog>
</template>
