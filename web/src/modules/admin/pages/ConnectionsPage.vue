<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { useNow } from '@/shared/composables/dom'
import { useLookups } from '@/shared/session/lookups'
import DataTable from '@/shared/ui/DataTable.vue'
import Button from '@/shared/ui/Button.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import SwitchField from '@/shared/ui/SwitchField.vue'
import type { Column } from '@/shared/ui/types'
import StatusText from '../components/StatusText.vue'
import { normalizeConnections, type ConnectionSession } from '../helpers'
import { useAutoRefresh } from '../useAutoRefresh'

/**
 * Active device sessions (TC-26-003): `GET /admin/connections` →
 * `{stats:{sessions,devicesOnline,counters,ingest,quarantined,runningProtocols,...},
 * sessions:[{id,protocol,transport,remote,state,deviceId,uniqueId,connectedAt,lastSeen,bytesIn,bytesOut,framesIn,framesOut,errors}]}`.
 * Auto-refresh every 10 s.
 */
const { t } = useI18n()
const fmt = useFormat()
const now = useNow(5000)
const lookups = useLookups()
onMounted(() => void lookups.ensure('devices').catch(() => undefined))

const q = useQuery((signal) => api.get<unknown>('/admin/connections', undefined, { signal }).then(normalizeConnections), {
  initial: { stats: null, sessions: [] as ConnectionSession[] },
})
const updatedAt = ref<number>(Date.now())
async function refresh() {
  await q.reload()
  updatedAt.value = Date.now()
}
const auto = ref(true)
useAutoRefresh(refresh, 10_000, auto)

const stats = computed(() => q.data.value?.stats ?? null)
const sessions = computed(() => q.data.value?.sessions ?? [])
const search = ref('')
const protocol = ref<string | null>(null)
const protocols = computed(() =>
  [...new Set([...sessions.value.map((c) => c.protocol), ...(stats.value?.runningProtocols ?? [])].filter(Boolean))].sort().map((p) => ({ value: p, label: p })),
)
const deviceName = (c: ConnectionSession) => lookups.name('devices', c.deviceId) || ''
const rows = computed(() => {
  const s = search.value.trim().toLowerCase()
  return sessions.value.filter(
    (c) => (!protocol.value || c.protocol === protocol.value) && (!s || [c.uniqueId, c.remote ?? '', deviceName(c), c.protocol].some((x) => x.toLowerCase().includes(s))),
  )
})

const columns = computed<Column<ConnectionSession>[]>(() => [
  { key: 'device', label: t('admin.connections.device'), sortable: true, sortValue: (r) => deviceName(r) || r.uniqueId },
  { key: 'protocol', label: t('admin.connections.protocol'), sortable: true },
  { key: 'state', label: t('admin.connections.state'), hideOnMobile: true },
  { key: 'remote', label: t('admin.connections.remote'), hideOnMobile: true },
  { key: 'traffic', label: t('admin.connections.traffic'), hideOnMobile: true, sortable: true, sortValue: (r) => r.bytesIn + r.bytesOut },
  { key: 'connectedAt', label: t('admin.connections.connectedAt'), sortable: true, hideOnMobile: true },
  { key: 'lastSeen', label: t('admin.connections.lastSeen'), sortable: true },
])
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" :loading="q.loading.value" @click="refresh">{{ t('common.refresh') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.connections.intro') }}</p>
    <section v-if="stats" class="tc-card p-4" aria-labelledby="gw-summary" data-testid="gateway-summary">
      <h2 id="gw-summary" class="sr-only">{{ t('admin.connections.summary') }}</h2>
      <dl class="grid grid-cols-2 gap-3 text-[13px] sm:grid-cols-3 lg:grid-cols-5">
        <div>
          <dt class="text-xs text-muted">{{ t('admin.connections.sessions') }}</dt>
          <dd class="font-semibold tabular-nums">{{ fmt.number(stats.sessions, 0) }}</dd>
        </div>
        <div>
          <dt class="text-xs text-muted">{{ t('admin.connections.devicesOnline') }}</dt>
          <dd class="font-semibold tabular-nums">{{ fmt.number(stats.devicesOnline, 0) }}</dd>
        </div>
        <div>
          <dt class="text-xs text-muted">{{ t('admin.connections.ingestQueue') }}</dt>
          <dd class="font-semibold tabular-nums">{{ fmt.number(stats.ingestDepth, 0) }} / {{ fmt.number(stats.ingestCapacity, 0) }}</dd>
        </div>
        <div>
          <dt class="text-xs text-muted">{{ t('admin.connections.quarantined') }}</dt>
          <dd class="font-semibold tabular-nums">{{ fmt.number(stats.quarantined, 0) }}</dd>
        </div>
        <div>
          <dt class="text-xs text-muted">{{ t('admin.connections.runningProtocols') }}</dt>
          <dd class="font-medium">{{ stats.runningProtocols.join(', ') || '–' }}</dd>
        </div>
      </dl>
    </section>
    <div class="flex flex-wrap items-end gap-3">
      <SearchInput v-model="search" class="w-full sm:w-64" :label="t('admin.connections.search')" />
      <SelectField v-model="protocol" class="w-full sm:w-48" :label="t('admin.connections.protocol')" :options="protocols" :placeholder="t('admin.connections.allProtocols')" sr-only-label />
      <SwitchField v-model="auto" class="sm:ml-auto" :label="t('admin.autoRefresh', { seconds: 10 })" />
    </div>
    <p class="text-xs text-muted" role="status" aria-live="polite">
      {{ t('admin.connections.count', { count: rows.length }) }} · {{ t('admin.lastUpdated', { time: fmt.time(updatedAt) }) }}
    </p>
    <DataTable
      :columns="columns"
      :rows="rows"
      row-key="key"
      :caption="t('table.caption', { title: t('adminNav.connections') })"
      :loading="q.loading.value"
      :error="q.error.value"
      :empty-title="search || protocol ? t('states.emptyFiltered') : t('admin.connections.empty')"
      :empty-hint="search || protocol ? ' ' : t('admin.connections.emptyHint')"
      dense
      @retry="refresh"
    >
      <template #cell-device="{ row }">
        <span class="font-medium">{{ deviceName(row) || row.uniqueId || '–' }}</span>
        <span v-if="deviceName(row)" class="block font-mono text-xs text-muted">{{ row.uniqueId }}</span>
      </template>
      <template #cell-protocol="{ row }">
        {{ row.protocol }}<span v-if="row.transport" class="ml-1 text-xs text-muted">{{ row.transport.toUpperCase() }}</span>
      </template>
      <template #cell-state="{ row }"><StatusText :status="row.state ?? 'unknown'" /></template>
      <template #cell-remote="{ row }"><span class="font-mono text-xs">{{ row.remote ?? '–' }}</span></template>
      <template #cell-traffic="{ row }">
        <span class="text-xs whitespace-nowrap">{{ t('admin.connections.trafficValue', { in: fmt.bytes(row.bytesIn), out: fmt.bytes(row.bytesOut) }) }}</span>
        <span class="block text-xs text-muted">{{ t('admin.connections.frames', { in: row.framesIn, out: row.framesOut }) }}</span>
      </template>
      <template #cell-connectedAt="{ row }">
        <time :datetime="row.connectedAt" :title="fmt.dateTime(row.connectedAt)">{{ fmt.relative(row.connectedAt, now) }}</time>
      </template>
      <template #cell-lastSeen="{ row }">
        <time :datetime="row.lastSeen" :title="fmt.dateTime(row.lastSeen)">{{ fmt.relative(row.lastSeen, now) }}</time>
      </template>
    </DataTable>
  </div>
</template>
