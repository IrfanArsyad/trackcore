<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { History, Send } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column, MenuAction } from '@/shared/ui/types'
import Badge from '@/shared/ui/Badge.vue'
import ForwarderDeliveriesDialog from '../components/ForwarderDeliveriesDialog.vue'
import { AUTH_TYPES, dataOptionsFor, FORWARDER_TYPES, formToForwarder, forwarderToForm, isRaw, validAddress, validHeaderLines, validUrl, type Forwarder } from '../forwarder'
import { useLookups } from '@/shared/session/lookups'
import { EVENT_TYPES } from '@/modules/events/eventTypes'

/** Forwarders (TC-23, tenant admin): JSON/URL/TCP/UDP targets, filters, auth, signing, test, delivery log. */
const { t, te } = useI18n()
const session = useSession()
const canWrite = computed(() => session.can('admin') && session.can('write'))
const lookups = useLookups()
void lookups.ensure('devices').catch(() => undefined)
void lookups.ensure('groups').catch(() => undefined)
// Event filter options come from the single UI copy of the server registry
// (contracts.EventTypes, guarded by forwarder.spec.ts); the server rejects unknown types.
function eventLabel(e: string): string {
  return te(`eventTypes.${e}`) ? t(`eventTypes.${e}`) : e
}
const deliveriesOpen = ref(false)
const current = ref<Forwarder | null>(null)

const columns = computed<Column<Forwarder>[]>(() => [
  { key: 'name', label: t('common.name'), sortable: true },
  { key: 'type', label: t('forwarders.type'), format: (r) => (te(`forwarders.types.${r.type}`) ? t(`forwarders.types.${r.type}`) : r.type) },
  { key: 'url', label: t('forwarders.target'), hideOnMobile: true },
  { key: 'data', label: t('forwarders.payloads'), hideOnMobile: true, format: (r) => (te(`forwarders.payloadKinds.${r.data}`) ? t(`forwarders.payloadKinds.${r.data}`) : r.data) },
  {
    key: 'deliveredCount',
    label: t('forwarders.counters'),
    align: 'right',
    hideOnMobile: true,
    format: (r) => t('forwarders.countersValue', { ok: r.deliveredCount ?? 0, failed: (r.failedCount ?? 0) + (r.deadCount ?? 0), queue: r.queueDepth ?? 0 }),
  },
  { key: 'enabled', label: t('forwarders.enabled') },
])

const fields = (mode: 'create' | 'edit', item?: Forwarder): FieldDef[] => [
  { key: 'name', label: t('common.name'), type: 'text', required: true },
  { key: 'type', label: t('forwarders.type'), type: 'select', required: true, options: () => FORWARDER_TYPES.map((v) => ({ value: v, label: t(`forwarders.types.${v}`) })) },
  {
    key: 'data',
    label: t('forwarders.payloads'),
    type: 'select',
    required: true,
    hint: t('forwarders.dataHint'),
    options: () => (['positions', 'events', 'raw'] as const).map((v) => ({ value: v, label: t(`forwarders.payloadKinds.${v}`) })),
    validate: (v, f) => (dataOptionsFor(f.type).includes(v as never) ? undefined : t('forwarders.invalidCombo')),
  },
  {
    key: 'url',
    label: t('forwarders.url'),
    type: 'text',
    required: true,
    full: true,
    hint: t('forwarders.urlHint'),
    visible: (f) => !isRaw(f.type),
    validate: (v) => (validUrl(v) ? undefined : t('forwarders.invalidUrl')),
  },
  {
    key: 'address',
    label: t('forwarders.tcpUrl'),
    type: 'text',
    required: true,
    full: true,
    hint: t('forwarders.tcpUrlHint'),
    visible: (f) => isRaw(f.type),
    validate: (v) => (validAddress(v) ? undefined : t('forwarders.invalidHost')),
  },
  { key: 'enabled', label: t('forwarders.enabled'), type: 'switch' },
  {
    key: 'authType',
    label: t('forwarders.authType'),
    type: 'select',
    required: true,
    visible: (f) => !isRaw(f.type),
    options: () => AUTH_TYPES.map((v) => ({ value: v, label: t(`forwarders.authTypes.${v}`) })),
  },
  { key: 'authUsername', label: t('forwarders.authUsername'), type: 'text', required: true, visible: (f) => !isRaw(f.type) && f.authType === 'basic' },
  {
    key: 'authSecret',
    label: t('forwarders.authSecret'),
    type: 'textarea',
    rows: 2,
    required: mode === 'create' || !item?.authSecretSet,
    hint: mode === 'edit' && item?.authSecretSet ? t('forwarders.secretKeep') : t('forwarders.authSecretHint'),
    visible: (f) => !isRaw(f.type) && f.authType !== 'none',
    validate: (v, f) => (f.authType === 'header' && typeof v === 'string' && v && !validHeaderLines(v) ? t('forwarders.invalidHeaders') : undefined),
  },
  {
    key: 'signingSecret',
    label: t('forwarders.secret'),
    type: 'password',
    hint: mode === 'edit' && item?.signingSecretSet ? t('forwarders.secretKeep') : t('forwarders.secretHint'),
    autocomplete: 'new-password',
    visible: (f) => !isRaw(f.type) && f.clearSigningSecret !== true,
    validate: (v) => (typeof v === 'string' && v && v.length < 16 ? t('validation.minLength', { min: 16 }) : undefined),
  },
  {
    key: 'clearSigningSecret',
    label: t('forwarders.clearSecret'),
    type: 'switch',
    hint: t('forwarders.clearSecretHint'),
    visible: (f) => mode === 'edit' && !!item?.signingSecretSet && !isRaw(f.type),
  },
  {
    key: 'deviceIds',
    label: t('forwarders.devices'),
    type: 'multiselect',
    hint: t('forwarders.filterHint'),
    options: () => lookups.list<{ id: string; name: string }>('devices').map((d) => ({ value: d.id, label: d.name })),
  },
  {
    key: 'groupIds',
    label: t('forwarders.groups'),
    type: 'multiselect',
    options: () => lookups.list<{ id: string; name: string }>('groups').map((g) => ({ value: g.id, label: g.name })),
  },
  {
    key: 'eventTypes',
    label: t('forwarders.eventTypes'),
    type: 'multiselect',
    hint: t('forwarders.eventTypesHint'),
    visible: (f) => f.data === 'events',
    options: () => EVENT_TYPES.map((e) => ({ value: e, label: eventLabel(e) })),
  },
  { key: 'timeoutMs', label: t('forwarders.timeoutMs'), type: 'number', min: 100, max: 60000, step: 100, required: true },
  { key: 'maxQueue', label: t('forwarders.maxQueue'), type: 'number', min: 1, max: 1000000, step: 1, required: true },
]

const defaults = (): FormModel => ({
  name: '',
  type: 'json',
  data: 'positions',
  url: '',
  address: '',
  enabled: true,
  deviceIds: [],
  groupIds: [],
  eventTypes: [],
  authType: 'none',
  authUsername: '',
  authSecret: '',
  signingSecret: '',
  clearSigningSecret: false,
  timeoutMs: 10000,
  maxQueue: 10000,
  attributes: {},
})

async function test(f: Forwarder) {
  try {
    // → `{success, httpStatus?, latencyMs, error?}` (synchronous synthetic delivery)
    const res = await api.post<{ success?: boolean; httpStatus?: number; latencyMs?: number; error?: string } | undefined>(`/forwarders/${f.id}/test`)
    const detail = [res?.httpStatus ? `HTTP ${res.httpStatus}` : '', typeof res?.latencyMs === 'number' ? `${res.latencyMs} ms` : ''].filter(Boolean).join(' · ') || undefined
    if (res && res.success === false) toast.error(res.error || t('forwarders.testFailed'), detail)
    else toast.success(t('forwarders.testOk'), detail)
  } catch (e) {
    toast.fromError(e)
  }
}

function extraActions(f: Forwarder): MenuAction[] {
  return [
    { label: t('forwarders.test'), icon: Send, hidden: !canWrite.value, onSelect: () => void test(f) },
    {
      label: t('forwarders.deliveries'),
      icon: History,
      onSelect: () => {
        current.value = f
        deliveriesOpen.value = true
      },
    },
  ]
}
function asFwd(r: unknown) {
  return r as Forwarder
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <p class="text-[13px] text-muted">{{ t('forwarders.intro') }}</p>
    <ResourcePage
      path="/forwarders"
      :title="t('forwarders.title')"
      :columns="columns"
      :fields="fields"
      :item-name="(f: Forwarder) => f.name"
      :create-label="t('forwarders.create')"
      :can-write="canWrite"
      :defaults="defaults"
      :from-item="forwarderToForm"
      :to-payload="formToForwarder"
      :search-keys="['name', 'url', 'address']"
      update-method="patch"
      :extra-actions="extraActions"
      :empty-title="t('forwarders.empty')"
      :empty-hint="t('forwarders.emptyHint')"
      dialog-size="lg"
    >
      <template #cell-enabled="{ row }">
        <Badge :tone="asFwd(row).enabled ? 'success' : 'neutral'">{{ asFwd(row).enabled ? t('common.enabled') : t('common.disabled') }}</Badge>
      </template>
      <template #cell-url="{ row }">
        <span class="font-mono text-xs break-all">{{ asFwd(row).url || asFwd(row).address }}</span>
        <span v-if="asFwd(row).lastError" class="block text-xs text-danger" :title="asFwd(row).lastError ?? ''">{{ t('forwarders.lastError') }}: {{ asFwd(row).lastError }}</span>
      </template>
    </ResourcePage>
    <ForwarderDeliveriesDialog v-model:open="deliveriesOpen" :forwarder="current" />
  </div>
</template>
