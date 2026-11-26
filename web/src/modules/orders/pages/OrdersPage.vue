<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRightLeft, History } from '@lucide/vue'
import type { Order } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import SelectField from '@/shared/ui/SelectField.vue'
import Badge from '@/shared/ui/Badge.vue'
import type { Column, MenuAction } from '@/shared/ui/types'
import { isTerminal, normalizeStatus, ORDER_STATUSES, statusKey, statusTone } from '../lifecycle'
import TransitionDialog from '../components/TransitionDialog.vue'
import OrderHistoryDialog from '../components/OrderHistoryDialog.vue'

/** Orders with lifecycle transitions and history (TC-19). */
const { t } = useI18n()
const session = useSession()
const lookups = useLookups()
void lookups.ensure('devices').catch(() => undefined)

const status = ref<string | null | undefined>(null)
const query = computed(() => ({ status: status.value ?? undefined }))
const statusOptions = computed(() => ORDER_STATUSES.map((s) => ({ value: s as string, label: t(`orders.statuses.${statusKey(s)}`) })))

const fields = computed<FieldDef[]>(() => [
  { key: 'uniqueId', label: t('orders.uniqueId'), type: 'text', required: true, hint: t('orders.uniqueIdHint') },
  { key: 'deviceId', label: t('orders.assignedDevice'), type: 'entity', entity: 'devices' },
  { key: 'description', label: t('common.description'), type: 'textarea', rows: 2 },
  { key: 'fromAddress', label: t('orders.fromAddress'), type: 'text', autocomplete: 'off' },
  { key: 'toAddress', label: t('orders.toAddress'), type: 'text', autocomplete: 'off' },
  { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
])

function defaults(): FormModel {
  return { uniqueId: '', deviceId: null, description: '', fromAddress: '', toAddress: '' }
}
function fromItem(o: Order): FormModel {
  return {
    uniqueId: o.uniqueId ?? '',
    deviceId: o.deviceId ?? null,
    description: o.description ?? '',
    fromAddress: o.fromAddress ?? '',
    toAddress: o.toAddress ?? '',
    attributes: { ...(o.attributes ?? {}) },
  }
}
function toPayload(f: FormModel) {
  const s = (k: string) => String(f[k] ?? '').trim()
  return { uniqueId: s('uniqueId'), deviceId: f.deviceId || null, description: s('description'), fromAddress: s('fromAddress'), toAddress: s('toAddress'), attributes: f.attributes ?? {} }
}

const columns = computed<Column<Order>[]>(() => [
  { key: 'uniqueId', label: t('orders.uniqueId'), sortable: true },
  { key: 'status', label: t('common.status'), sortable: true, sortValue: (o) => ORDER_STATUSES.indexOf(normalizeStatus(o.status)) },
  { key: 'deviceId', label: t('orders.assignedDevice'), sortable: true, format: (o) => (o.deviceId ? lookups.name('devices', o.deviceId) || o.deviceId : '–') },
  { key: 'fromAddress', label: t('orders.fromAddress'), hideOnMobile: true },
  { key: 'toAddress', label: t('orders.toAddress'), hideOnMobile: true },
  { key: 'description', label: t('common.description'), hideOnMobile: true },
])

const page = ref<{ upsert: (o: Order) => void; reload: () => Promise<void> } | null>(null)
const transitionOpen = ref(false)
const historyOpen = ref(false)
const current = ref<Order | null>(null)
function extraActions(o: Order): MenuAction[] {
  return [
    {
      label: t('orders.transition'),
      icon: ArrowRightLeft,
      hidden: !session.can('write') || isTerminal(o.status),
      onSelect: () => {
        current.value = o
        transitionOpen.value = true
      },
    },
    {
      label: t('common.history'),
      icon: History,
      onSelect: () => {
        current.value = o
        historyOpen.value = true
      },
    },
  ]
}
function onTransitioned(o: Order | null) {
  if (o && o.id) page.value?.upsert(o)
  else void page.value?.reload()
}
const itemName = (o: Order) => o.uniqueId || o.description || o.id
</script>

<template>
  <div>
    <ResourcePage
      ref="page"
      path="/orders"
      :title="t('nav.orders')"
      :columns="columns"
      :fields="fields"
      :item-name="itemName"
      :create-label="t('orders.create')"
      :can-write="session.can('write')"
      :defaults="defaults"
      :from-item="fromItem"
      :to-payload="toPayload"
      :query="query"
      :extra-actions="extraActions"
      :search-keys="['uniqueId', 'description', 'fromAddress', 'toAddress']"
      :empty-title="t('orders.empty')"
      :empty-hint="t('orders.emptyHint')"
    >
      <template #filters>
        <SelectField v-model="status" :label="t('common.status')" :options="statusOptions" :placeholder="t('common.all')" sr-only-label class="w-full sm:w-48" data-testid="order-status-filter" />
      </template>
      <template #cell-status="{ row }">
        <Badge :tone="statusTone(row.status)">{{ t(`orders.statuses.${statusKey(row.status)}`) }}</Badge>
      </template>
    </ResourcePage>
    <TransitionDialog v-model:open="transitionOpen" :order="current" @done="onTransitioned" />
    <OrderHistoryDialog v-model:open="historyOpen" :order="current" />
  </div>
</template>
