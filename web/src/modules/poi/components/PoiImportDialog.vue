<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { FileCheck, Upload } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import Badge from '@/shared/ui/Badge.vue'
import type { Column } from '@/shared/ui/types'
import { inspectGeoJson, normalizeImportReport, type ImportReport, type ImportRow } from '../poi'

/**
 * `POST /poi/import?dryRun=` with an `application/geo+json` FeatureCollection
 * (≤ 5 MiB, ≤ 5000 Point features). A dry run first returns per-feature
 * diagnostics; the real import then stores every valid feature.
 */
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ imported: [r: ImportReport] }>()
const { t } = useI18n()

const text = ref('')
const fileName = ref('')
const busy = ref(false)
const error = ref<unknown>(null)
const report = ref<ImportReport | null>(null)

watch(open, (o) => {
  if (o) {
    text.value = ''
    fileName.value = ''
    error.value = null
    report.value = null
  }
})

const check = computed(() => (text.value ? inspectGeoJson(text.value) : null))
const done = computed(() => !!report.value && !report.value.dryRun)
const problemRows = computed(() => (report.value?.rows ?? []).filter((r) => r.status !== 'created'))

const columns = computed<Column<ImportRow>[]>(() => [
  { key: 'index', label: t('poi.importRow'), format: (r) => String(r.index + 1), align: 'right', width: '5rem' },
  { key: 'name', label: t('common.name') },
  { key: 'status', label: t('common.status') },
  { key: 'message', label: t('common.details') },
])

const rowKey = (r: ImportRow) => r.index

async function onFile(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  if (!f) return
  fileName.value = f.name
  report.value = null
  error.value = null
  text.value = await f.text()
}

async function run(dryRun: boolean) {
  if (!check.value?.ok) return
  busy.value = true
  error.value = null
  try {
    const res = await api.post<unknown>('/poi/import', text.value, { contentType: 'application/geo+json', query: { dryRun } })
    report.value = normalizeImportReport(res)
    if (!dryRun) emit('imported', report.value)
  } catch (e) {
    error.value = e
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('poi.importTitle')" :description="t('poi.importIntro')" size="lg">
    <div class="space-y-3" data-testid="poi-import">
      <div v-if="!done">
        <label for="poi-import-file" class="tc-label">{{ t('poi.importFile') }}</label>
        <input id="poi-import-file" type="file" accept=".geojson,.json,application/geo+json,application/json" class="tc-input" @change="onFile" />
        <p v-if="fileName" class="mt-1 truncate text-xs text-muted">{{ fileName }}</p>
      </div>
      <p v-if="check && !check.ok" class="text-[13px] text-danger" role="alert">{{ t('poi.importInvalid') }}</p>
      <p v-else-if="check && !report" class="text-[13px]" role="status">{{ t('poi.importPreview', { points: check.points, skipped: check.skipped }) }}</p>
      <div v-if="error" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">
        <p>{{ errorMessage(error) }}</p>
        <p v-if="errorRequestId(error)" class="font-mono text-[11px]">{{ t('states.requestId', { id: errorRequestId(error) }) }}</p>
      </div>
      <template v-if="report">
        <p
          class="rounded-lg px-3 py-2 text-[13px]"
          :class="report.errors ? 'bg-warning-soft text-warning' : 'bg-moving-soft text-moving-text'"
          role="status"
          data-testid="poi-import-result"
        >
          {{ report.dryRun ? t('poi.importDryRun', { created: report.created, errors: report.errors }) : t('poi.importResult', { created: report.created, errors: report.errors }) }}
        </p>
        <DataTable v-if="problemRows.length" :columns="columns" :rows="problemRows" :row-key="rowKey" :caption="t('poi.importRowsCaption')" dense>
          <template #cell-status="{ row }">
            <Badge :tone="row.status === 'created' ? 'success' : 'danger'">{{ row.status === 'created' ? t('poi.importStatus.created') : t('poi.importStatus.error') }}</Badge>
          </template>
        </DataTable>
      </template>
    </div>
    <template #footer>
      <Button @click="open = false">{{ done ? t('common.close') : t('common.cancel') }}</Button>
      <template v-if="!done">
        <Button :icon="FileCheck" :loading="busy && !report" :disabled="!check?.ok || busy" data-testid="poi-import-check" @click="run(true)">{{ t('poi.importCheck') }}</Button>
        <Button
          variant="primary"
          :icon="Upload"
          :loading="busy && !!report"
          :disabled="!check?.ok || busy || (report !== null && report.created === 0)"
          data-testid="poi-import-run"
          @click="run(false)"
          >{{ t('poi.importRun') }}</Button
        >
      </template>
    </template>
  </Dialog>
</template>
