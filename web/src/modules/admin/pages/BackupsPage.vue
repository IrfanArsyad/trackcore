<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArchiveRestore, DatabaseBackup, Download, RefreshCw, Trash2 } from '@lucide/vue'
import { api, isApiError, itemsOf } from '@/shared/api/client'
import { downloadUrl, triggerDownload } from '@/shared/api/download'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import DataTable from '@/shared/ui/DataTable.vue'
import Button from '@/shared/ui/Button.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import type { Column, MenuAction } from '@/shared/ui/types'
import { restorePhrase } from '../helpers'

/**
 * Encrypted backups (TC-30 / TC-26-007), admin module:
 * `GET /admin/backups` → `{items:[{name,size,createdAt,sha256}]}`; `POST /admin/backups` → 201
 * (412 without `backup.passphrase`, 409 while another backup/restore runs);
 * `GET …/{name}/download`; `DELETE …/{name}`; `POST …/{name}/restore {confirm:"RESTORE <name>"}` →
 * `{name,restoredAt,durationMs,restartRequired}`.
 */
interface Backup {
  name: string
  size?: number
  createdAt?: string
  sha256?: string
}

const { t } = useI18n()
const fmt = useFormat()

const q = useQuery(
  (signal) =>
    api.get<unknown>('/admin/backups', undefined, { signal }).then((r) =>
      itemsOf(r as { items: Record<string, unknown>[] }).map(
        (b): Backup => ({
          name: String(b.name ?? b.id ?? ''),
          size: typeof b.size === 'number' ? b.size : undefined,
          createdAt: (b.createdAt ?? b.time) as string | undefined,
          sha256: (b.sha256 as string | undefined) || undefined,
        }),
      ),
    ),
  { initial: [] as Backup[] },
)
const columns = computed<Column<Backup>[]>(() => [
  { key: 'name', label: t('admin.backups.name'), sortable: true },
  { key: 'size', label: t('admin.backups.size'), align: 'right', sortable: true, format: (r) => (r.size !== undefined ? fmt.bytes(r.size) : '–') },
  { key: 'createdAt', label: t('admin.backups.createdAt'), sortable: true, format: (r) => fmt.dateTime(r.createdAt), hideOnMobile: true },
  { key: 'sha256', label: t('admin.backups.sha256'), hideOnMobile: true },
])
const notConfigured = ref(false)

const creating = ref(false)
async function create() {
  creating.value = true
  try {
    await api.post('/admin/backups')
    notConfigured.value = false
    toast.success(t('admin.backups.created'))
    void q.reload()
  } catch (e) {
    if (isApiError(e) && e.status === 412) notConfigured.value = true
    else toast.fromError(e)
  } finally {
    creating.value = false
  }
}

function download(b: Backup) {
  triggerDownload(downloadUrl(`/admin/backups/${encodeURIComponent(b.name)}/download`), b.name)
}

async function restore(b: Backup) {
  const ok = await confirm({
    title: t('admin.backups.restoreTitle'),
    message: t('admin.backups.restoreMessage', { name: b.name }),
    confirmLabel: t('admin.backups.restore'),
    danger: true,
    typeToConfirm: restorePhrase(b.name),
  })
  if (!ok) return
  try {
    const res = await api.post<{ durationMs?: number } | undefined>(`/admin/backups/${encodeURIComponent(b.name)}/restore`, { confirm: restorePhrase(b.name) })
    if (res && typeof res.durationMs === 'number') toast.warning(t('admin.backups.restoredDone', { duration: fmt.duration(res.durationMs / 1000) }))
    else toast.warning(t('admin.backups.restored'))
  } catch (e) {
    toast.fromError(e)
  }
}

async function remove(b: Backup) {
  const ok = await confirm({ title: t('confirm.deleteTitle'), message: t('admin.backups.deleteMessage', { name: b.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.delete(`/admin/backups/${encodeURIComponent(b.name)}`)
    q.data.value = (q.data.value ?? []).filter((x) => x.name !== b.name)
    toast.success(t('admin.backups.deleted'))
  } catch (e) {
    toast.fromError(e)
  }
}

function actions(b: Backup): MenuAction[] {
  return [
    { label: t('admin.backups.download'), icon: Download, onSelect: () => download(b) },
    { label: t('admin.backups.restore'), icon: ArchiveRestore, danger: true, onSelect: () => void restore(b) },
    { label: t('common.delete'), icon: Trash2, danger: true, onSelect: () => void remove(b) },
  ]
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" class="max-sm:hidden" :loading="q.loading.value" @click="q.reload()">{{ t('common.refresh') }}</Button>
      <Button variant="primary" :icon="DatabaseBackup" :loading="creating" data-testid="backup-create" @click="create">{{ t('admin.backups.create') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.backups.intro') }}</p>
    <div v-if="notConfigured" class="rounded-lg border border-border bg-warning-soft px-3 py-2 text-[13px] text-warning" role="alert" data-testid="backup-not-configured">
      {{ t('admin.backups.noPassphrase') }}
    </div>
    <DataTable
      :columns="columns"
      :rows="q.data.value ?? []"
      row-key="name"
      :caption="t('table.caption', { title: t('adminNav.backups') })"
      :loading="q.loading.value"
      :error="q.error.value"
      :empty-title="t('admin.backups.empty')"
      :empty-hint="t('admin.backups.emptyHint')"
      @retry="q.reload()"
    >
      <template #cell-name="{ row }"><span class="font-mono text-xs font-medium break-all">{{ row.name }}</span></template>
      <template #cell-sha256="{ row }">
        <span v-if="row.sha256" class="block max-w-40 truncate font-mono text-xs" :title="row.sha256">{{ row.sha256 }}</span>
        <span v-else>–</span>
      </template>
      <template #actions="{ row }">
        <div class="flex items-center justify-end gap-1">
          <Button size="sm" :icon="Download" class="max-sm:hidden" :aria-label="`${t('admin.backups.download')} ${row.name}`" @click="download(row)">{{ t('admin.backups.download') }}</Button>
          <ActionMenu :actions="actions(row)" :label="t('table.rowActions', { name: row.name })" />
        </div>
      </template>
    </DataTable>
  </div>
</template>
