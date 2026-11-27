<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Info, Pencil, RefreshCw, TriangleAlert } from '@lucide/vue'
import { api, isApiError, itemsOf } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { toast } from '@/shared/composables/toast'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import DataTable from '@/shared/ui/DataTable.vue'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import IconButton from '@/shared/ui/IconButton.vue'
import Badge from '@/shared/ui/Badge.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import SwitchField from '@/shared/ui/SwitchField.vue'
import TextField from '@/shared/ui/TextField.vue'
import type { Column } from '@/shared/ui/types'
import StatusText from '../components/StatusText.vue'
import { conflictProblems, normalizeProtocol, validPort, type ProtocolInfo } from '../helpers'

/**
 * Protocol listeners & ports (TC-03 / TC-26-002), gateway module:
 * `GET /admin/protocols` (268 upstream manifests + implemented adapters with
 * `config` and `runtime`), `PUT /admin/protocols/{id}` `{enabled?, port?, transports?}`
 * (422 validation, 409 conflict with a problem list or bind error).
 */
const { t } = useI18n()

const q = useQuery((signal) => api.get<unknown>('/admin/protocols', undefined, { signal }).then((r) => itemsOf(r as { items: Record<string, unknown>[] }).map(normalizeProtocol)), {
  initial: [] as ProtocolInfo[],
})
const search = ref('')
const statusFilter = ref<string>('implemented')
const statusOptions = computed(() => [
  { value: 'implemented', label: t('admin.protocols.implemented') },
  { value: 'candidate', label: t('admin.protocols.candidate') },
  { value: 'all', label: t('admin.protocols.allProtocols') },
])
const rows = computed(() => {
  const s = search.value.trim().toLowerCase()
  return (q.data.value ?? []).filter(
    (p) =>
      (statusFilter.value === 'all' || p.status === statusFilter.value) &&
      (!s || p.name.toLowerCase().includes(s) || p.id.toLowerCase().includes(s) || String(p.port ?? '').includes(s)),
  )
})

const columns = computed<Column<ProtocolInfo>[]>(() => [
  { key: 'name', label: t('admin.protocols.name'), sortable: true },
  { key: 'port', label: t('admin.protocols.port'), sortable: true, align: 'right' },
  { key: 'transports', label: t('admin.protocols.transports'), format: (r) => r.transports.map((x) => x.toUpperCase()).join(', ') || '–', hideOnMobile: true },
  { key: 'enabled', label: t('admin.protocols.enabled'), sortable: true, sortValue: (r) => (r.enabled ? 0 : 1) },
  { key: 'state', label: t('admin.protocols.state'), hideOnMobile: true },
  { key: 'connections', label: t('admin.protocols.sessions'), align: 'right', sortable: true, hideOnMobile: true },
  { key: 'source', label: t('admin.protocols.source'), hideOnMobile: true, format: (r) => sourceLabel(r.source) },
])

function sourceLabel(s?: string): string {
  if (s === 'override') return t('admin.protocols.sourceOverride')
  if (s === 'config') return t('admin.protocols.sourceConfig')
  if (s === 'default') return t('admin.protocols.sourceDefault')
  return s ?? '–'
}

const open = ref(false)
const current = ref<ProtocolInfo | null>(null)
const form = ref({ enabled: true, port: null as number | null, transports: [] as string[] })
const errors = ref<Record<string, string>>({})
const formError = ref<unknown>(null)
const conflicts = ref<string[]>([])
const saving = ref(false)
const candidate = computed(() => current.value?.status === 'candidate')

function edit(p: ProtocolInfo) {
  current.value = p
  form.value = { enabled: p.enabled, port: p.port, transports: [...p.transports] }
  errors.value = {}
  formError.value = null
  conflicts.value = []
  open.value = true
}

function toggleTransport(tr: string, on: boolean) {
  const s = new Set(form.value.transports)
  if (on) s.add(tr)
  else s.delete(tr)
  form.value.transports = (current.value?.supportedTransports ?? []).filter((x) => s.has(x))
}

async function save() {
  if (!current.value) return
  const e: Record<string, string> = {}
  if (!validPort(form.value.port)) e.port = t('admin.protocols.portRange')
  if (!form.value.transports.length) e.transports = t('admin.protocols.transportsRequired')
  errors.value = e
  if (Object.keys(e).length) return
  saving.value = true
  formError.value = null
  conflicts.value = []
  try {
    const res = await api.put<Record<string, unknown> | undefined>(`/admin/protocols/${encodeURIComponent(current.value.id)}`, {
      enabled: candidate.value ? false : form.value.enabled,
      port: form.value.port,
      transports: form.value.transports,
    })
    const updated = res && typeof res === 'object' && res.id ? normalizeProtocol(res) : { ...current.value, ...form.value }
    q.data.value = (q.data.value ?? []).map((p) => (p.id === current.value?.id ? updated : p))
    toast.success(t('admin.protocols.saved', { name: current.value.name }))
    open.value = false
  } catch (err) {
    if (isApiError(err) && err.status === 409) {
      conflicts.value = conflictProblems(err)
      errors.value = { port: conflicts.value.length ? t('admin.protocols.conflicts', { list: conflicts.value.join('; ') }) : err.message || t('admin.protocols.portConflict', { port: form.value.port ?? '' }) }
    } else if (isApiError(err) && Object.keys(err.fieldErrors).length) errors.value = err.fieldErrors
    formError.value = err
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" :loading="q.loading.value" @click="q.reload()">{{ t('common.refresh') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.protocols.intro') }}</p>
    <div class="flex flex-wrap items-end gap-3">
      <SearchInput v-model="search" class="w-full sm:w-72" :label="t('admin.protocols.search')" />
      <SelectField v-model="statusFilter" class="w-full sm:w-52" :label="t('admin.protocols.show')" :options="statusOptions" sr-only-label />
      <p class="text-xs text-muted sm:ml-auto" role="status">{{ t('admin.protocols.count', { count: rows.length }) }}</p>
    </div>
    <DataTable
      :columns="columns"
      :rows="rows"
      :caption="t('table.caption', { title: t('adminNav.protocols') })"
      :loading="q.loading.value"
      :error="q.error.value"
      :empty-title="search ? t('states.emptyFiltered') : t('admin.protocols.empty')"
      :empty-hint="search ? ' ' : t('admin.protocols.emptyHint')"
      clickable
      @retry="q.reload()"
      @row-click="edit"
    >
      <template #cell-name="{ row }">
        <span class="font-medium">{{ row.name }}</span>
        <span v-if="row.name !== row.id" class="ml-1 font-mono text-xs text-muted">{{ row.id }}</span>
        <Badge v-if="row.status === 'candidate'" class="ml-1">{{ t('admin.protocols.candidate') }}</Badge>
      </template>
      <template #cell-enabled="{ row }">
        <Badge :tone="row.enabled ? 'success' : 'neutral'">{{ row.enabled ? t('common.enabled') : t('common.disabled') }}</Badge>
      </template>
      <template #cell-state="{ row }">
        <StatusText :status="row.state" />
        <p v-if="row.listeners.length" class="font-mono text-[11px] text-muted">{{ row.listeners.join(', ') }}</p>
        <p v-if="row.error" class="max-w-64 truncate text-xs text-danger" :title="row.error">{{ row.error }}</p>
      </template>
      <template #actions="{ row }">
        <IconButton :icon="Pencil" size="sm" :label="t('admin.protocols.edit', { name: row.name })" @click="edit(row)" />
      </template>
    </DataTable>

    <Dialog v-model:open="open" :title="current ? t('admin.protocols.edit', { name: current.name }) : ''" size="md" persistent>
      <form id="protocol-form" class="flex flex-col gap-4" novalidate data-testid="protocol-form" @submit.prevent="save">
        <div v-if="candidate" class="flex items-start gap-2 rounded-lg border border-border bg-info-soft px-3 py-2 text-[13px] text-info" role="note">
          <Info class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <p>{{ t('admin.protocols.candidateNote') }}</p>
        </div>
        <div class="flex items-start gap-2 rounded-lg border border-border bg-warning-soft px-3 py-2 text-[13px] text-warning" role="note">
          <TriangleAlert class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <p>{{ t('admin.protocols.restartWarning') }}</p>
        </div>
        <div v-if="formError && !errors.port" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">
          <p>{{ errorMessage(formError) }}</p>
          <p v-if="errorRequestId(formError)" class="font-mono text-[11px] opacity-80">{{ t('states.requestId', { id: errorRequestId(formError) }) }}</p>
        </div>
        <SwitchField v-model="form.enabled" :label="t('admin.protocols.enabled')" :disabled="candidate" />
        <TextField v-model="form.port" :label="t('admin.protocols.port')" type="number" :min="1" :max="65535" step="1" required inputmode="numeric" :error="errors.port" />
        <fieldset>
          <legend class="tc-label">{{ t('admin.protocols.transports') }}</legend>
          <div class="flex flex-wrap gap-4">
            <label v-for="tr in current?.supportedTransports ?? []" :key="tr" class="inline-flex items-center gap-1.5 text-[13px]">
              <input
                type="checkbox"
                class="size-4 accent-[var(--tc-primary)]"
                :checked="form.transports.includes(tr)"
                @change="toggleTransport(tr, ($event.target as HTMLInputElement).checked)"
              />
              {{ tr.toUpperCase() }}
            </label>
          </div>
          <p v-if="errors.transports" class="mt-1 text-xs text-danger" role="alert">{{ errors.transports }}</p>
        </fieldset>
        <!-- developer notes from the protocol manifest are English-only: collapsed, labelled and marked lang="en";
             candidates only carry the inventory note already shown (localised) as candidateNote -->
        <details v-if="current?.notes && !candidate" class="text-xs text-muted" data-testid="protocol-notes">
          <summary class="cursor-pointer select-none">{{ t('admin.protocols.technicalNotes') }}</summary>
          <p lang="en" class="mt-1">{{ current.notes }}</p>
        </details>
      </form>
      <template #footer>
        <Button @click="open = false">{{ t('common.cancel') }}</Button>
        <Button variant="primary" type="submit" form="protocol-form" :loading="saving" data-testid="protocol-save">{{ t('common.save') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
