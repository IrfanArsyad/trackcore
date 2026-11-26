<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, FileCheck2, Upload } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { ImportReport, ImportRow } from '@/shared/api/types'
import { saveBlob } from '@/shared/api/download'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import Badge from '@/shared/ui/Badge.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import CheckboxField from '@/shared/ui/CheckboxField.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import type { Column } from '@/shared/ui/types'
import { checkCsvHeader, csvTemplate, sortImportRows, summarizeImport } from '../importReport'

/**
 * Bulk CSV import (TC-05): validate with `?dryRun=true` first, show per-row
 * diagnostics, then run the real import.
 */
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ imported: [report: ImportReport] }>()
const { t } = useI18n()

const text = ref('')
const fileName = ref('')
const report = ref<ImportReport | null>(null)
const busy = ref<'dry' | 'run' | null>(null)
const error = ref<unknown>(null)
const localError = ref('')
const errorsOnly = ref(false)
const finished = ref(false)

watch(open, (o) => {
  if (o) {
    text.value = ''
    fileName.value = ''
    report.value = null
    error.value = null
    localError.value = ''
    errorsOnly.value = false
    finished.value = false
  }
})
watch(text, () => {
  if (!finished.value) report.value = null
})

const header = computed(() => (text.value.trim() ? checkCsvHeader(text.value) : null))
const summary = computed(() => summarizeImport(report.value))
const rows = computed(() => {
  const all = sortImportRows(report.value?.rows ?? [])
  return errorsOnly.value ? all.filter((r) => r.status === 'error') : all
})

async function onFile(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  if (!f) return
  fileName.value = f.name
  text.value = await f.text()
}

function tone(s: ImportRow['status']) {
  return s === 'error' ? 'danger' : s === 'created' ? 'success' : s === 'updated' ? 'info' : 'neutral'
}

const columns = computed<Column<ImportRow>[]>(() => [
  { key: 'row', label: t('devices.importRow'), align: 'right', width: '4rem' },
  { key: 'uniqueId', label: t('devices.uniqueId') },
  { key: 'status', label: t('common.status') },
  { key: 'message', label: t('devices.importMessage') },
])

async function send(dryRun: boolean) {
  localError.value = ''
  error.value = null
  if (!text.value.trim()) {
    localError.value = t('devices.importEmpty')
    return
  }
  if (!header.value?.ok) {
    localError.value = t('devices.importMissingHeader')
    return
  }
  busy.value = dryRun ? 'dry' : 'run'
  try {
    const res = await api.post<ImportReport>('/devices/import', text.value, { query: { dryRun }, contentType: 'text/csv; charset=utf-8' })
    report.value = res
    if (!dryRun) {
      finished.value = true
      emit('imported', res)
    }
  } catch (e) {
    error.value = e
  } finally {
    busy.value = null
  }
}

function template() {
  saveBlob(csvTemplate(), 'devices-template.csv', 'text/csv')
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('devices.importTitle')" :description="t('devices.importIntro')" size="xl" persistent>
    <div class="space-y-4" data-testid="device-import">
      <div v-if="!finished" class="grid gap-4 md:grid-cols-2">
        <div>
          <label for="dev-import-file" class="tc-label">{{ t('devices.importFile') }}</label>
          <input id="dev-import-file" type="file" accept=".csv,text/csv" class="tc-input file:mr-3 file:rounded file:border-0 file:bg-bg-active file:px-2 file:py-1" @change="onFile" />
          <p v-if="fileName" class="mt-1 truncate text-xs text-muted">{{ fileName }}</p>
          <Button class="mt-2" size="sm" variant="ghost" :icon="Download" @click="template">{{ t('devices.importTemplate') }}</Button>
        </div>
        <TextareaField v-model="text" :label="t('devices.importPaste')" :rows="6" mono placeholder="uniqueId,name,groupId,…" />
      </div>
      <p v-if="header?.unknown.length" class="text-xs text-warning" role="status">{{ t('devices.importUnknownColumns', { columns: header.unknown.join(', ') }) }}</p>
      <div v-if="localError" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">{{ localError }}</div>
      <div v-if="error" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert" data-testid="import-error">
        <p>{{ errorMessage(error) }}</p>
        <p v-if="errorRequestId(error)" class="font-mono text-[11px]">{{ t('states.requestId', { id: errorRequestId(error) }) }}</p>
      </div>

      <section v-if="report" aria-live="polite" data-testid="import-report">
        <h3 class="mb-2 text-[13px] font-semibold">{{ report.dryRun ? t('devices.importDryRunTitle') : t('devices.importDoneTitle') }}</h3>
        <dl class="mb-3 grid grid-cols-2 gap-2 text-[13px] sm:grid-cols-5">
          <div class="rounded-lg border border-border p-2"><dt class="text-xs text-muted">{{ t('devices.importTotal') }}</dt><dd class="font-semibold tabular-nums">{{ summary.total }}</dd></div>
          <div class="rounded-lg border border-border p-2"><dt class="text-xs text-muted">{{ t('devices.importCreated') }}</dt><dd class="font-semibold tabular-nums text-success" data-testid="import-created">{{ summary.created }}</dd></div>
          <div class="rounded-lg border border-border p-2"><dt class="text-xs text-muted">{{ t('devices.importUpdated') }}</dt><dd class="font-semibold tabular-nums">{{ summary.updated }}</dd></div>
          <div class="rounded-lg border border-border p-2"><dt class="text-xs text-muted">{{ t('devices.importUnchanged') }}</dt><dd class="font-semibold tabular-nums">{{ summary.unchanged }}</dd></div>
          <div class="rounded-lg border border-border p-2"><dt class="text-xs text-muted">{{ t('devices.importErrors') }}</dt><dd class="font-semibold tabular-nums text-danger" data-testid="import-errors">{{ summary.errors }}</dd></div>
        </dl>
        <CheckboxField v-if="summary.errors" v-model="errorsOnly" class="mb-2" :label="t('devices.importErrorsOnly')" />
        <DataTable :columns="columns" :rows="rows" row-key="row" :caption="t('devices.importTitle')" dense>
          <template #cell-status="{ row }">
            <Badge :tone="tone((row as ImportRow).status)">{{ t(`devices.importStatus.${(row as ImportRow).status}`) }}</Badge>
          </template>
          <template #cell-message="{ row }">
            <span :class="(row as ImportRow).status === 'error' ? 'text-danger' : 'text-muted'">{{ (row as ImportRow).message || '–' }}</span>
          </template>
        </DataTable>
      </section>
    </div>
    <template #footer>
      <Button @click="open = false">{{ finished ? t('common.close') : t('common.cancel') }}</Button>
      <template v-if="!finished">
        <Button :icon="FileCheck2" :loading="busy === 'dry'" :disabled="busy !== null" data-testid="import-dry-run" @click="send(true)">{{ t('devices.importValidate') }}</Button>
        <Button
          variant="primary"
          :icon="Upload"
          :loading="busy === 'run'"
          :disabled="busy !== null || !report?.dryRun || !summary.hasChanges"
          data-testid="import-run"
          @click="send(false)"
        >
          {{ summary.errors ? t('devices.importRunWithErrors') : t('devices.importRun') }}
        </Button>
      </template>
    </template>
  </Dialog>
</template>
