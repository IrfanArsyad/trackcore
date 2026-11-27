<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useCursorList } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { debounce } from '@/shared/composables/dom'
import { presetRange } from '@/shared/format/time'
import { usePreferences } from '@/shared/session/preferences'
import { useLookups } from '@/shared/session/lookups'
import type { User } from '@/shared/api/types'
import DataTable from '@/shared/ui/DataTable.vue'
import Dialog from '@/shared/ui/Dialog.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import TextField from '@/shared/ui/TextField.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import type { Column } from '@/shared/ui/types'
import JsonBlock from '../components/JsonBlock.vue'
import StatusText from '../components/StatusText.vue'
import { auditActorLabel } from '../helpers'

/**
 * Audit log (TC-26-006): `GET /admin/audit?from=&to=&action=(exact or prefix*)&actorId=&outcome=`
 * with cursor pagination, newest first. Rows: `{id,tenantId|null,occurredAt,actorType,actorId?,
 * actorEmail?,action,objectType,objectId,outcome: success|denied|failure,ip?,requestId?,details}`.
 * Tenant admins see their tenant, server admins all (server-level rows have `tenantId: null`).
 */
interface AuditEntry {
  id: string | number
  occurredAt?: string
  time?: string
  createdAt?: string
  actorType?: string
  actorId?: string
  actorName?: string
  actorEmail?: string
  actorOwnerEmail?: string
  action?: string
  objectType?: string
  objectId?: string
  remoteAddr?: string
  ip?: string
  outcome?: string
  requestId?: string
  tenantId?: string | null
  details?: unknown
  [k: string]: unknown
}

const { t } = useI18n()
const fmt = useFormat()
const prefs = usePreferences()
const lookups = useLookups()

const initial = presetRange('last7d', prefs.timeZone)
const from = ref(initial.from)
const to = ref(initial.to)
const actionInput = ref('')
const action = ref('')
const actorId = ref<string | null>(null)
const outcome = ref<string | null>(null)
const outcomeOptions = computed(() => ['success', 'denied', 'failure'].map((o) => ({ value: o, label: t(`admin.audit.outcomes.${o}`) })))
const setAction = debounce((v: string) => (action.value = v.trim()), 350)
watch(actionInput, (v) => setAction(v))

const users = ref<User[]>([])
onMounted(async () => {
  try {
    users.value = await lookups.ensure<User>('users')
  } catch {
    users.value = []
  }
})
const actorOptions = computed(() => users.value.map((u) => ({ value: u.id, label: u.name || u.email })).sort((a, b) => a.label.localeCompare(b.label)))

// Only valid ranges are sent; the picker shows its own validation message.
const range = ref({ from: from.value, to: to.value })
watch([from, to], ([f, tt]) => {
  if (f && tt && new Date(f) < new Date(tt)) range.value = { from: f, to: tt }
})
const list = useCursorList<AuditEntry>(
  '/admin/audit',
  () => ({ from: range.value.from, to: range.value.to, action: action.value || undefined, actorId: actorId.value || undefined, outcome: outcome.value || undefined }),
  100,
)

const timeOf = (e: AuditEntry) => (e.occurredAt ?? e.time ?? e.createdAt) as string | undefined
function actorOf(e: AuditEntry): string {
  return auditActorLabel(e, t, (id) => lookups.name('users', id) || undefined)
}
function outcomeLabel(o?: string): string {
  return o && ['success', 'denied', 'failure'].includes(o) ? t(`admin.audit.outcomes.${o}`) : (o ?? '–')
}
const remoteOf = (e: AuditEntry) => e.ip ?? e.remoteAddr ?? '–'
function objectOf(e: AuditEntry): string {
  if (!e.objectType && !e.objectId) return '–'
  return [e.objectType, e.objectId].filter(Boolean).join(' · ')
}

const columns = computed<Column<AuditEntry>[]>(() => [
  { key: 'time', label: t('admin.audit.time'), sortable: true, sortValue: (r) => timeOf(r) ?? '' },
  { key: 'actor', label: t('admin.audit.actor'), sortable: true, sortValue: actorOf },
  { key: 'action', label: t('admin.audit.action'), sortable: true },
  { key: 'outcome', label: t('admin.audit.outcome'), sortable: true },
  { key: 'object', label: t('admin.audit.object'), hideOnMobile: true },
  { key: 'remote', label: t('admin.audit.remote'), hideOnMobile: true, format: remoteOf },
])

const detail = ref<AuditEntry | null>(null)
const detailOpen = ref(false)
function openDetail(e: AuditEntry) {
  detail.value = e
  detailOpen.value = true
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <p class="text-[13px] text-muted">{{ t('admin.audit.intro') }}</p>
    <div class="flex flex-col gap-3 lg:flex-row lg:flex-wrap lg:items-end" role="search" :aria-label="t('admin.audit.filters')">
      <DateRangePicker v-model:from="from" v-model:to="to" initial-preset="last7d" class="lg:flex-1" />
      <div class="flex flex-wrap items-end gap-3">
        <TextField v-model="actionInput" class="w-full sm:w-52" :label="t('admin.audit.action')" :placeholder="t('admin.audit.actionPlaceholder')" autocomplete="off" />
        <SelectField v-model="actorId" class="w-full sm:w-52" :label="t('admin.audit.actor')" :options="actorOptions" :placeholder="t('admin.audit.anyActor')" />
        <SelectField v-model="outcome" class="w-full sm:w-40" :label="t('admin.audit.outcome')" :options="outcomeOptions" :placeholder="t('admin.audit.anyOutcome')" />
      </div>
    </div>
    <DataTable
      density-toggle
      density-key="audit"
      :columns="columns"
      :rows="list.items.value"
      :caption="t('table.caption', { title: t('adminNav.audit') })"
      :loading="list.loading.value"
      :error="list.error.value"
      :has-more="list.hasMore.value"
      :loading-more="list.loadingMore.value"
      :empty-title="t('admin.audit.empty')"
      :empty-hint="t('admin.audit.emptyHint')"
      clickable
      dense
      @retry="list.reload()"
      @load-more="list.loadMore()"
      @row-click="openDetail"
    >
      <template #cell-time="{ row }">
        <time :datetime="timeOf(row)" class="whitespace-nowrap">{{ fmt.dateTime(timeOf(row)) }}</time>
      </template>
      <template #cell-actor="{ row }">{{ actorOf(row) }}</template>
      <template #cell-action="{ row }"><span class="font-mono text-xs">{{ row.action ?? '–' }}</span></template>
      <template #cell-outcome="{ row }">
        <StatusText :status="row.outcome ?? 'unknown'" :label="outcomeLabel(row.outcome)" :tone="row.outcome === 'success' ? 'ok' : row.outcome ? 'bad' : 'neutral'" />
      </template>
      <template #cell-object="{ row }"><span class="font-mono text-xs break-all">{{ objectOf(row) }}</span></template>
    </DataTable>

    <Dialog v-model:open="detailOpen" :title="t('admin.audit.detail')" size="lg">
      <template v-if="detail">
        <dl class="mb-4 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[13px]">
          <dt class="text-muted">{{ t('admin.audit.time') }}</dt>
          <dd>{{ fmt.dateTime(timeOf(detail)) }}</dd>
          <dt class="text-muted">{{ t('admin.audit.actor') }}</dt>
          <dd>{{ actorOf(detail) }}</dd>
          <dt class="text-muted">{{ t('admin.audit.action') }}</dt>
          <dd class="font-mono">{{ detail.action ?? '–' }}</dd>
          <dt class="text-muted">{{ t('admin.audit.object') }}</dt>
          <dd class="font-mono break-all">{{ objectOf(detail) }}</dd>
          <dt class="text-muted">{{ t('admin.audit.remote') }}</dt>
          <dd class="font-mono">{{ remoteOf(detail) }}</dd>
          <dt class="text-muted">{{ t('admin.audit.outcome') }}</dt>
          <dd>{{ outcomeLabel(detail.outcome) }}</dd>
          <dt v-if="detail.requestId" class="text-muted">{{ t('admin.audit.requestId') }}</dt>
          <dd v-if="detail.requestId" class="font-mono text-xs break-all select-all">{{ detail.requestId }}</dd>
        </dl>
        <h3 class="mb-2 text-[13px] font-semibold">{{ t('admin.details') }}</h3>
        <JsonBlock :value="detail.details ?? detail" :label="t('admin.details')" />
      </template>
    </Dialog>
  </div>
</template>
