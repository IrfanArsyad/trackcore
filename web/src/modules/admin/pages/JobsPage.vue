<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Play, RefreshCw, Undo2 } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { useNow } from '@/shared/composables/dom'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import DataTable from '@/shared/ui/DataTable.vue'
import Tabs from '@/shared/ui/Tabs.vue'
import Button from '@/shared/ui/Button.vue'
import type { Column } from '@/shared/ui/types'
import StatusText from '../components/StatusText.vue'
import { isDestructiveJob, jobNameKey } from '../helpers'

/**
 * Scheduler jobs and durable outbox (TC-01 / TC-26):
 *  - `GET /admin/jobs` → `{items:[{name,intervalSeconds,enabled,nextRunAt,lastRunAt?,lastStatus?,
 *    lastError?,lastDurationMs?,runCount}]}`; `POST /admin/jobs/{name}/run` (synchronous) →
 *    `{name,ran,status,error?,durationMs}` (409 when another instance holds the lock).
 *  - `GET /admin/outbox` → `{consumers:[{consumer,pending,leased,dead,lagSeconds}],processed,failed}`;
 *    `POST /admin/outbox/{consumer}/requeue` (dead → pending) → `{consumer,requeued}`.
 */
interface Job {
  name: string
  intervalSeconds?: number
  enabled: boolean
  lastRun?: string
  nextRun?: string
  status?: string
  error?: string
  durationMs?: number
  runCount?: number
}
interface OutboxRow {
  consumer: string
  pending: number
  leased: number
  dead: number
  lagSeconds: number
}

const { t, te } = useI18n()
const fmt = useFormat()
const now = useNow()

function jobLabel(name: string): string {
  return te(jobNameKey(name)) ? t(jobNameKey(name)) : name
}
const tab = ref('jobs')

const jobs = useQuery(
  (signal) =>
    api.get<unknown>('/admin/jobs', undefined, { signal }).then((r) =>
      itemsOf(r as { items: Record<string, unknown>[] }).map(
        (j): Job => ({
          name: String(j.name ?? j.id ?? ''),
          intervalSeconds: typeof j.intervalSeconds === 'number' ? j.intervalSeconds : undefined,
          enabled: j.enabled !== false,
          lastRun: (j.lastRunAt ?? j.lastRun) as string | undefined,
          nextRun: (j.nextRunAt ?? j.nextRun) as string | undefined,
          status: (j.lastStatus ?? j.status) as string | undefined,
          error: ((j.lastError ?? j.error) as string | undefined) || undefined,
          durationMs: typeof j.lastDurationMs === 'number' ? j.lastDurationMs : undefined,
          runCount: typeof j.runCount === 'number' ? j.runCount : undefined,
        }),
      ),
    ),
  { initial: [] as Job[] },
)
const outbox = useQuery(
  (signal) =>
    api.get<unknown>('/admin/outbox', undefined, { signal }).then((r) => {
      const o = (r && typeof r === 'object' && !Array.isArray(r) ? r : {}) as Record<string, unknown>
      const list = Array.isArray(r) ? r : Array.isArray(o.consumers) ? o.consumers : itemsOf(o as { items?: unknown[] })
      return {
        processed: typeof o.processed === 'number' ? o.processed : undefined,
        failed: typeof o.failed === 'number' ? o.failed : undefined,
        rows: (list as Record<string, unknown>[]).map(
          (c): OutboxRow => ({
            consumer: String(c.consumer ?? c.name ?? ''),
            pending: Number(c.pending ?? 0),
            leased: Number(c.leased ?? 0),
            dead: Number(c.dead ?? c.failed ?? 0),
            lagSeconds: Number(c.lagSeconds ?? 0),
          }),
        ),
      }
    }),
  { initial: { processed: undefined, failed: undefined, rows: [] as OutboxRow[] } as { processed?: number; failed?: number; rows: OutboxRow[] } },
)
const outboxRows = computed(() => outbox.data.value?.rows ?? [])

const jobColumns = computed<Column<Job>[]>(() => [
  { key: 'name', label: t('admin.jobs.name'), sortable: true },
  { key: 'schedule', label: t('admin.jobs.schedule'), hideOnMobile: true, sortable: true, sortValue: (r) => r.intervalSeconds ?? 0 },
  { key: 'lastRun', label: t('admin.jobs.lastRun'), sortable: true },
  { key: 'nextRun', label: t('admin.jobs.nextRun'), sortable: true, hideOnMobile: true },
  { key: 'status', label: t('admin.jobs.status') },
  { key: 'runCount', label: t('admin.jobs.runs'), align: 'right', sortable: true, hideOnMobile: true },
  { key: 'durationMs', label: t('admin.jobs.duration'), align: 'right', sortable: true, hideOnMobile: true },
  { key: 'error', label: t('admin.jobs.error'), hideOnMobile: true },
])
const outboxColumns = computed<Column<OutboxRow>[]>(() => [
  { key: 'consumer', label: t('admin.jobs.consumer'), sortable: true },
  { key: 'pending', label: t('admin.jobs.pending'), align: 'right', sortable: true },
  { key: 'leased', label: t('admin.jobs.leased'), align: 'right', sortable: true, hideOnMobile: true },
  { key: 'dead', label: t('admin.jobs.dead'), align: 'right', sortable: true },
  { key: 'lagSeconds', label: t('admin.jobs.lag'), align: 'right', sortable: true, hideOnMobile: true },
])
const tabs = computed(() => [
  { value: 'jobs', label: t('admin.jobs.tabJobs'), count: jobs.data.value?.length },
  { value: 'outbox', label: t('admin.jobs.tabOutbox'), count: outboxRows.value.length },
])

const running = ref<Set<string>>(new Set())
async function run(j: Job) {
  // "Run now" bypasses the schedule; jobs that delete data need the name typed.
  const destructive = isDestructiveJob(j.name)
  const label = jobLabel(j.name)
  const schedule = j.intervalSeconds ? t('admin.jobs.interval', { duration: fmt.duration(j.intervalSeconds) }) : t('admin.jobs.scheduleUnknown')
  const ok = await confirm({
    title: destructive ? t('admin.jobs.runDestructiveTitle', { name: label }) : t('admin.jobs.runTitle', { name: label }),
    message: destructive ? t('admin.jobs.runDestructiveMessage', { name: label }) : t('admin.jobs.runMessage', { name: label, schedule }),
    confirmLabel: t('admin.jobs.runConfirm'),
    danger: destructive,
    typeToConfirm: destructive ? j.name : undefined,
  })
  if (!ok) return
  running.value = new Set(running.value).add(j.name)
  try {
    const res = await api.post<{ ran?: boolean; status?: string; error?: string } | undefined>(`/admin/jobs/${encodeURIComponent(j.name)}/run`)
    const status = res?.error || res?.status || ''
    if (res && res.ran === false) toast.warning(t('admin.jobs.notRan', { name: j.name, status }))
    else if (res?.error || res?.status === 'failed' || res?.status === 'error') toast.error(t('admin.jobs.finished', { name: j.name, status }))
    else toast.success(res?.status ? t('admin.jobs.finished', { name: j.name, status }) : t('admin.jobs.started', { name: j.name }))
    void jobs.reload()
  } catch (e) {
    toast.fromError(e)
  } finally {
    const s = new Set(running.value)
    s.delete(j.name)
    running.value = s
  }
}

async function requeue(o: OutboxRow) {
  const ok = await confirm({ title: t('admin.jobs.requeueTitle'), message: t('admin.jobs.requeueMessage', { consumer: o.consumer }), confirmLabel: t('admin.jobs.requeue') })
  if (!ok) return
  try {
    await api.post<{ requeued?: number } | undefined>(`/admin/outbox/${encodeURIComponent(o.consumer)}/requeue`)
    toast.success(t('admin.jobs.requeued', { consumer: o.consumer }))
    void outbox.reload()
  } catch (e) {
    toast.fromError(e)
  }
}

function refresh() {
  void jobs.reload()
  void outbox.reload()
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" :loading="jobs.loading.value || outbox.loading.value" @click="refresh">{{ t('common.refresh') }}</Button>
    </Teleport>
    <Tabs v-model="tab" :tabs="tabs" :label="t('admin.jobs.tabs')">
      <template #jobs>
        <DataTable
          :columns="jobColumns"
          :rows="jobs.data.value ?? []"
          row-key="name"
          :caption="t('admin.jobs.tabJobs')"
          :loading="jobs.loading.value"
          :error="jobs.error.value"
          :empty-title="t('admin.jobs.emptyJobs')"
          :empty-hint="t('admin.jobs.emptyJobsHint')"
          @retry="jobs.reload()"
        >
          <template #cell-name="{ row }">
            <span class="flex flex-col"><span class="font-medium">{{ jobLabel(row.name) }}</span><span v-if="jobLabel(row.name) !== row.name" class="font-mono text-[11px] text-muted">{{ row.name }}</span></span>
          </template>
          <template #cell-schedule="{ row }">
            <span class="text-xs">{{ row.intervalSeconds ? t('admin.jobs.interval', { duration: fmt.duration(row.intervalSeconds) }) : '–' }}</span>
            <span v-if="!row.enabled" class="block text-xs text-muted">{{ t('common.disabled') }}</span>
          </template>
          <template #cell-durationMs="{ row }">{{ row.durationMs !== undefined ? t('admin.health.ms', { value: fmt.number(row.durationMs, 0) }) : '–' }}</template>
          <template #cell-runCount="{ row }">{{ row.runCount !== undefined ? fmt.number(row.runCount, 0) : '–' }}</template>
          <template #cell-lastRun="{ row }">
            <time v-if="row.lastRun" :datetime="row.lastRun" :title="fmt.dateTime(row.lastRun)">{{ fmt.relative(row.lastRun, now) }}</time>
            <span v-else class="text-muted">{{ t('common.never') }}</span>
          </template>
          <template #cell-nextRun="{ row }">
            <time v-if="row.nextRun" :datetime="row.nextRun" :title="fmt.dateTime(row.nextRun)">{{ fmt.relative(row.nextRun, now) }}</time>
            <span v-else>–</span>
          </template>
          <template #cell-status="{ row }">
            <StatusText v-if="row.status" :status="row.status" />
            <span v-else class="text-muted">{{ t('common.never') }}</span>
          </template>
          <template #cell-error="{ row }">
            <span v-if="row.error" class="block max-w-72 truncate text-xs text-danger" :title="row.error">{{ row.error }}</span>
            <span v-else>–</span>
          </template>
          <template #actions="{ row }">
            <Button size="sm" :icon="Play" :loading="running.has(row.name)" :aria-label="t('admin.jobs.runNamed', { name: row.name })" @click="run(row)">
              <span class="max-sm:sr-only">{{ t('admin.jobs.runNow') }}</span>
            </Button>
          </template>
        </DataTable>
      </template>
      <template #outbox>
        <p v-if="outbox.data.value?.processed !== undefined" class="mb-3 text-xs text-muted" data-testid="outbox-totals">
          {{ t('admin.jobs.totals', { processed: fmt.number(outbox.data.value.processed, 0), failed: fmt.number(outbox.data.value.failed ?? 0, 0) }) }}
        </p>
        <DataTable
          :columns="outboxColumns"
          :rows="outboxRows"
          row-key="consumer"
          :caption="t('admin.jobs.tabOutbox')"
          :loading="outbox.loading.value"
          :error="outbox.error.value"
          :empty-title="t('admin.jobs.emptyOutbox')"
          :empty-hint="t('admin.jobs.emptyOutboxHint')"
          @retry="outbox.reload()"
        >
          <template #cell-consumer="{ row }"><span class="font-mono text-xs font-medium">{{ row.consumer }}</span></template>
          <template #cell-dead="{ row }">
            <span :class="row.dead > 0 ? 'font-semibold text-danger' : ''">{{ fmt.number(row.dead, 0) }}</span>
          </template>
          <template #cell-pending="{ row }">{{ fmt.number(row.pending, 0) }}</template>
          <template #cell-leased="{ row }">{{ fmt.number(row.leased, 0) }}</template>
          <template #cell-lagSeconds="{ row }">{{ row.lagSeconds > 0 ? fmt.duration(row.lagSeconds) : '–' }}</template>
          <template #actions="{ row }">
            <Button size="sm" :icon="Undo2" :disabled="row.dead === 0" :aria-label="t('admin.jobs.requeueNamed', { consumer: row.consumer })" @click="requeue(row)">
              <span class="max-sm:sr-only">{{ t('admin.jobs.requeue') }}</span>
            </Button>
          </template>
        </DataTable>
      </template>
    </Tabs>
  </div>
</template>
