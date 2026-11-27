<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useCursorList } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import DataTable from '@/shared/ui/DataTable.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import Badge from '@/shared/ui/Badge.vue'
import type { Column } from '@/shared/ui/types'
import { channelLabel, deliveryRecipient, deliveryTypeLabel } from '../labels'

/**
 * Delivery ledger `GET /notifications/deliveries?status=&channel=&notificationId=&eventId=`:
 * `{id, notificationId, eventId, eventType, deviceId, userId, channel, recipient,
 * userName, userEmail (recipient user, resolved by the server), status: queued|sent|failed|dead, attempts, maxAttempts, nextAttemptAt, lastError,
 * responseStatus, subject, createdAt, updatedAt, sentAt}`.
 */
interface Delivery {
  id: string
  createdAt?: string
  sentAt?: string | null
  channel?: string
  eventType?: string
  recipient?: string
  userId?: string | null
  userName?: string
  userEmail?: string
  status?: string
  attempts?: number
  maxAttempts?: number
  lastError?: string | null
  responseStatus?: number | null
  subject?: string
}

const { t, te } = useI18n()
const fmt = useFormat()
const status = ref<string | null>(null)
const channel = ref<string | null>(null)
const { items, loading, loadingMore, error, hasMore, reload, loadMore } = useCursorList<Delivery>(
  '/notifications/deliveries',
  () => ({ status: status.value ?? undefined, channel: channel.value ?? undefined }),
  100,
)
const STATUSES = ['queued', 'sent', 'failed', 'dead']
const CHANNELS = ['web', 'push', 'mail', 'telegram', 'sms', 'webhook', 'command', 'pushover', 'firebase', 'traccar', 'whatsapp']
const statusOptions = computed(() => STATUSES.map((s) => ({ value: s, label: statusLabel(s) })))
const channelOptions = computed(() => CHANNELS.map((c) => ({ value: c, label: channelLabel(c) })))

const columns = computed<Column<Delivery>[]>(() => [
  { key: 'createdAt', label: t('notifications.time'), sortable: true, format: (r) => fmt.dateTime(r.sentAt ?? r.createdAt) },
  { key: 'channel', label: t('notifications.channel'), format: (r) => (r.channel ? channelLabel(r.channel) : '–') },
  { key: 'eventType', label: t('notifications.type'), hideOnMobile: true, format: (r) => deliveryTypeLabel(r.eventType) },
  { key: 'subject', label: t('notifications.subjectLine'), hideOnMobile: true },
  { key: 'recipient', label: t('notifications.recipient'), hideOnMobile: true, format: (r) => deliveryRecipient(r) },
  { key: 'status', label: t('notifications.status'), sortable: true },
  { key: 'attempts', label: t('notifications.attempts'), align: 'right', hideOnMobile: true, format: (r) => (r.maxAttempts ? `${r.attempts ?? 0}/${r.maxAttempts}` : String(r.attempts ?? 0)) },
  { key: 'lastError', label: t('notifications.error'), hideOnMobile: true, format: (r) => [r.responseStatus ? `${t('notifications.responseStatus')} ${r.responseStatus}` : '', r.lastError ?? ''].filter(Boolean).join(' · ') || '–' },
])

function tone(s?: string) {
  return s === 'dead' ? 'danger' : s === 'sent' ? 'success' : s === 'failed' ? 'warning' : 'info'
}
function statusLabel(s?: string) {
  if (!s) return '–'
  return te(`notifications.deliveryStatus.${s}`) ? t(`notifications.deliveryStatus.${s}`) : s
}
function row(r: unknown): Delivery {
  return r as Delivery
}
</script>

<template>
  <div class="mb-3 flex flex-wrap gap-2">
    <SelectField v-model="status" class="w-48" :label="t('notifications.status')" :options="statusOptions" :placeholder="t('common.all')" />
    <SelectField v-model="channel" class="w-48" :label="t('notifications.channel')" :options="channelOptions" :placeholder="t('common.all')" />
  </div>
  <DataTable
    :columns="columns"
    :rows="items"
    :caption="t('table.caption', { title: t('notifications.deliveries') })"
    :loading="loading"
    :error="error"
    :has-more="hasMore"
    :loading-more="loadingMore"
    :empty-title="t('notifications.deliveriesEmpty')"
    :empty-hint="' '"
    @retry="reload()"
    @load-more="loadMore()"
  >
    <template #cell-status="{ row: r }">
      <Badge :tone="tone(row(r).status)">{{ statusLabel(row(r).status) }}</Badge>
    </template>
  </DataTable>
</template>
