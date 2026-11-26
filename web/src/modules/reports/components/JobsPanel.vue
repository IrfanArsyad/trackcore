<script setup lang="ts">
import { computed, onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert, CircleCheck, Download, LoaderCircle, RefreshCw } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import { downloadUrl } from '@/shared/api/download'
import type { ReportJob as BaseJob } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import DataTable from '@/shared/ui/DataTable.vue'
import Button from '@/shared/ui/Button.vue'
import type { Column } from '@/shared/ui/types'
import { jobState } from '../jobs'

type ReportJob = BaseJob & { progress?: number; rows?: number; fileSize?: number | null; expiresAt?: string | null }

/** Background report jobs (`GET /reports/jobs`), polled while any job is pending. */
const props = defineProps<{ refreshKey?: number }>()
const { t, te } = useI18n()
const fmt = useFormat()

const q = useQuery<ReportJob[]>((signal) => api.get<{ items: ReportJob[] } | ReportJob[]>('/reports/jobs', undefined, { signal }).then(itemsOf), { initial: [] })
watch(
  () => props.refreshKey,
  () => void q.reload(),
)

const pending = computed(() => (q.data.value ?? []).some((j) => jobState(j.status) === 'pending'))
let timer: ReturnType<typeof setInterval> | null = null
watch(
  pending,
  (p) => {
    if (p && !timer) timer = setInterval(() => void q.reload(), 3000)
    if (!p && timer) {
      clearInterval(timer)
      timer = null
    }
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})

const kindLabel = (k: string) => (te(`reports.kinds.${k}`) ? t(`reports.kinds.${k}`) : k)
const rows = computed(() => [...(q.data.value ?? [])].sort((a, b) => Date.parse(b.createdAt ?? '') - Date.parse(a.createdAt ?? '')))
const columns = computed<Column<ReportJob>[]>(() => [
  { key: 'createdAt', label: t('common.createdAt'), sortable: true, sortValue: (j) => Date.parse(j.createdAt ?? ''), format: (j) => fmt.dateTime(j.createdAt) },
  { key: 'kind', label: t('reports.kind'), sortable: true, format: (j) => kindLabel(j.kind) },
  { key: 'format', label: t('common.format'), format: (j) => (j.format ?? '').toUpperCase() || '–' },
  { key: 'status', label: t('common.status') },
  { key: 'rows', label: t('reports.rowCount'), align: 'right', hideOnMobile: true, format: (j) => (typeof j.rows === 'number' ? fmt.number(j.rows, 0) : '–') },
  { key: 'finishedAt', label: t('reports.finished'), hideOnMobile: true, format: (j) => (j.finishedAt ? fmt.dateTime(j.finishedAt) : '–') },
])
const icons = { pending: LoaderCircle, done: CircleCheck, failed: CircleAlert }
const tone = { pending: 'text-info', done: 'text-success', failed: 'text-danger' }
</script>

<template>
  <div class="flex flex-col gap-3">
    <div class="flex items-center justify-between gap-2">
      <p class="text-[13px] text-muted">{{ t('reports.jobsHint') }}</p>
      <Button size="sm" :icon="RefreshCw" :loading="q.loading.value" @click="q.reload()">{{ t('common.refresh') }}</Button>
    </div>
    <div data-testid="jobs-table">
      <DataTable
        :columns="columns"
        :rows="rows"
        :caption="t('reports.tabJobs')"
        :loading="q.loading.value"
        :error="q.error.value"
        :empty-title="t('reports.noJobs')"
        :empty-hint="t('reports.noJobsHint')"
        @retry="q.reload()"
      >
        <template #cell-status="{ row }">
          <span class="inline-flex items-center gap-1.5 font-medium" :class="tone[jobState(row.status)]">
            <component :is="icons[jobState(row.status)]" class="size-3.5" :class="jobState(row.status) === 'pending' ? 'animate-spin' : ''" aria-hidden="true" />
            {{ te(`reports.jobStatus.${jobState(row.status)}`) ? t(`reports.jobStatus.${jobState(row.status)}`) : row.status }}
          </span>
          <span v-if="row.status === 'running' && typeof row.progress === 'number'" class="ml-1 text-xs text-muted tabular-nums">{{ row.progress }}%</span>
          <p v-if="row.error" class="mt-0.5 text-xs text-danger">{{ row.error }}</p>
        </template>
        <template #actions="{ row }">
          <a
            v-if="jobState(row.status) === 'done'"
            :href="downloadUrl(`/reports/jobs/${row.id}/download`)"
            class="inline-flex h-8 items-center gap-1.5 rounded-md border border-border px-2.5 text-[13px] font-medium hover:bg-bg-hover"
            download
          >
            <Download class="size-4" aria-hidden="true" />{{ t('common.download') }}
          </a>
        </template>
      </DataTable>
    </div>
  </div>
</template>
