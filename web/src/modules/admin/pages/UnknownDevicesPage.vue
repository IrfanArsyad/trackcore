<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw, Trash2, UserPlus } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import type { Tenant } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { useNow } from '@/shared/composables/dom'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import { useLookups } from '@/shared/session/lookups'
import DataTable from '@/shared/ui/DataTable.vue'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import TextField from '@/shared/ui/TextField.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import Badge from '@/shared/ui/Badge.vue'
import type { Column, MenuAction } from '@/shared/ui/types'

/**
 * Unknown identifiers (TC-03 / TC-26-004), gateway module:
 * `GET /admin/unknown-devices` (cursor list of `{uniqueId,protocol,remote,firstSeen,lastSeen,count,
 * quarantined,quarantinedUntil?}`), `POST …/{uniqueId}/register {tenantId, name?, protocol?}`
 * (the name is only recorded in the audit log), `DELETE …/{uniqueId}`.
 */
interface UnknownDevice {
  uniqueId: string
  protocol?: string
  remote?: string
  count?: number
  firstSeen?: string
  lastSeen?: string
  quarantined: boolean
  quarantinedUntil?: string
}

const { t } = useI18n()
const fmt = useFormat()
const now = useNow()
const lookups = useLookups()

const q = useQuery(
  () =>
    api.listAll<Record<string, unknown>>('/admin/unknown-devices', { limit: 500 }, 20).then((list) =>
      list.map(
        (d): UnknownDevice => ({
          uniqueId: String(d.uniqueId ?? ''),
          protocol: d.protocol as string | undefined,
          remote: (d.remote ?? d.remoteAddress) as string | undefined,
          count: typeof d.count === 'number' ? d.count : typeof d.attempts === 'number' ? d.attempts : undefined,
          firstSeen: d.firstSeen as string | undefined,
          lastSeen: d.lastSeen as string | undefined,
          quarantined: d.quarantined === true,
          quarantinedUntil: (d.quarantinedUntil as string | undefined) || undefined,
        }),
      ),
    ),
  { initial: [] as UnknownDevice[] },
)

const columns = computed<Column<UnknownDevice>[]>(() => [
  { key: 'uniqueId', label: t('admin.unknown.uniqueId'), sortable: true },
  { key: 'protocol', label: t('admin.unknown.protocol'), sortable: true },
  { key: 'remote', label: t('admin.unknown.remote'), hideOnMobile: true },
  { key: 'count', label: t('admin.unknown.count'), align: 'right', sortable: true, hideOnMobile: true },
  { key: 'firstSeen', label: t('admin.unknown.firstSeen'), sortable: true, hideOnMobile: true },
  { key: 'lastSeen', label: t('admin.unknown.lastSeen'), sortable: true },
  { key: 'quarantined', label: t('admin.unknown.quarantined'), sortable: true, sortValue: (r) => (r.quarantined ? 0 : 1) },
])

// ------------------------------------------------------------ register
const tenants = ref<Tenant[]>([])
const tenantsError = ref<unknown>(null)
const open = ref(false)
const current = ref<UnknownDevice | null>(null)
const form = ref({ tenantId: null as string | null, name: '' })
const errors = ref<Record<string, string>>({})
const formError = ref<unknown>(null)
const saving = ref(false)
const tenantOptions = computed(() => tenants.value.map((x) => ({ value: x.id, label: x.name })).sort((a, b) => a.label.localeCompare(b.label)))

async function openRegister(d: UnknownDevice) {
  current.value = d
  form.value = { tenantId: tenants.value.length === 1 ? tenants.value[0].id : null, name: d.uniqueId }
  errors.value = {}
  formError.value = null
  open.value = true
  if (!tenants.value.length) {
    try {
      tenants.value = await api.listAll<Tenant>('/tenants')
      tenantsError.value = null
      if (tenants.value.length === 1 && !form.value.tenantId) form.value.tenantId = tenants.value[0].id
    } catch (e) {
      tenantsError.value = e
    }
  }
}

async function register() {
  if (!current.value) return
  const e: Record<string, string> = {}
  if (!form.value.tenantId) e.tenantId = t('validation.required')
  errors.value = e
  if (Object.keys(e).length) return
  saving.value = true
  formError.value = null
  try {
    const body: Record<string, string> = { tenantId: form.value.tenantId as string }
    if (form.value.name.trim()) body.name = form.value.name.trim()
    if (current.value.protocol) body.protocol = current.value.protocol
    await api.post(`/admin/unknown-devices/${encodeURIComponent(current.value.uniqueId)}/register`, body)
    q.data.value = (q.data.value ?? []).filter((d) => d.uniqueId !== current.value?.uniqueId)
    lookups.invalidate('devices')
    toast.success(t('admin.unknown.registered', { name: form.value.name.trim() || current.value.uniqueId }))
    open.value = false
  } catch (err) {
    if (isApiError(err)) errors.value = err.fieldErrors
    formError.value = err
  } finally {
    saving.value = false
  }
}

async function remove(d: UnknownDevice) {
  const ok = await confirm({
    title: t('admin.unknown.deleteTitle'),
    message: t('admin.unknown.deleteMessage', { uniqueId: d.uniqueId }),
    confirmLabel: t('common.delete'),
    danger: true,
  })
  if (!ok) return
  try {
    await api.delete(`/admin/unknown-devices/${encodeURIComponent(d.uniqueId)}`)
    q.data.value = (q.data.value ?? []).filter((x) => x.uniqueId !== d.uniqueId)
    toast.success(t('admin.unknown.deleted'))
  } catch (e) {
    toast.fromError(e)
  }
}

function actions(d: UnknownDevice): MenuAction[] {
  return [
    { label: t('admin.unknown.register'), icon: UserPlus, onSelect: () => void openRegister(d) },
    { label: t('common.delete'), icon: Trash2, danger: true, onSelect: () => void remove(d) },
  ]
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" :loading="q.loading.value" @click="q.reload()">{{ t('common.refresh') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.unknown.intro') }}</p>
    <DataTable
      :columns="columns"
      :rows="q.data.value ?? []"
      row-key="uniqueId"
      :caption="t('table.caption', { title: t('adminNav.unknownDevices') })"
      :loading="q.loading.value"
      :error="q.error.value"
      :empty-title="t('admin.unknown.empty')"
      :empty-hint="t('admin.unknown.emptyHint')"
      @retry="q.reload()"
    >
      <template #cell-uniqueId="{ row }"><span class="font-mono text-xs font-medium">{{ row.uniqueId }}</span></template>
      <template #cell-remote="{ row }"><span class="font-mono text-xs">{{ row.remote ?? '–' }}</span></template>
      <template #cell-firstSeen="{ row }">
        <time :datetime="row.firstSeen" :title="fmt.dateTime(row.firstSeen)">{{ fmt.relative(row.firstSeen, now) }}</time>
      </template>
      <template #cell-lastSeen="{ row }">
        <time :datetime="row.lastSeen" :title="fmt.dateTime(row.lastSeen)">{{ fmt.relative(row.lastSeen, now) }}</time>
      </template>
      <template #cell-quarantined="{ row }">
        <Badge v-if="row.quarantined" tone="warning" :title="row.quarantinedUntil ? t('admin.unknown.quarantinedUntil', { time: fmt.dateTime(row.quarantinedUntil) }) : undefined">
          {{ t('admin.unknown.quarantined') }}
        </Badge>
        <span v-else>–</span>
      </template>
      <template #actions="{ row }">
        <div class="flex items-center justify-end gap-1">
          <Button size="sm" :icon="UserPlus" class="max-sm:hidden" :aria-label="`${t('admin.unknown.register')} ${row.uniqueId}`" @click="openRegister(row)">{{ t('admin.unknown.register') }}</Button>
          <ActionMenu :actions="actions(row)" :label="t('table.rowActions', { name: row.uniqueId })" />
        </div>
      </template>
    </DataTable>

    <Dialog v-model:open="open" :title="current ? t('admin.unknown.registerTitle', { uniqueId: current.uniqueId }) : ''" size="sm" persistent>
      <form id="register-unknown" class="flex flex-col gap-4" novalidate data-testid="register-form" @submit.prevent="register">
        <div v-if="formError || tenantsError" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">
          <p>{{ errorMessage(formError ?? tenantsError) }}</p>
          <p v-if="errorRequestId(formError ?? tenantsError)" class="font-mono text-[11px] opacity-80">
            {{ t('states.requestId', { id: errorRequestId(formError ?? tenantsError) }) }}
          </p>
        </div>
        <SelectField v-model="form.tenantId" :label="t('admin.unknown.tenant')" :options="tenantOptions" :placeholder="t('common.select')" required :error="errors.tenantId" />
        <TextField v-model="form.name" :label="t('admin.unknown.name')" autocomplete="off" :hint="t('admin.unknown.nameHint')" :error="errors.name" />
      </form>
      <template #footer>
        <Button @click="open = false">{{ t('common.cancel') }}</Button>
        <Button variant="primary" type="submit" form="register-unknown" :loading="saving" data-testid="register-submit">{{ t('admin.unknown.register') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
