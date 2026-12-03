<script setup lang="ts">
import { computed, nextTick, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Download, Eye, Gauge, History, Link2, ListTree, MapPin, Pencil, Plus, Trash2, Upload } from '@lucide/vue'
import { api, type Query } from '@/shared/api/client'
import { type Device, type ImportReport } from '@/shared/api/types'
import { useCursorList } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { confirm } from '@/shared/composables/confirm'
import { toast } from '@/shared/composables/toast'
import { debounce, useNow } from '@/shared/composables/dom'
import { download } from '@/shared/api/download'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { useTracking } from '@/modules/tracking/store'
import { connectionOf } from '@/shared/status/status'
import DataTable from '@/shared/ui/DataTable.vue'
import Button from '@/shared/ui/Button.vue'
import Badge from '@/shared/ui/Badge.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'
import ConnectionBadge from '@/shared/ui/ConnectionBadge.vue'
import FormDialog from '@/shared/crud/FormDialog.vue'
import CategoryPicker from '@/modules/vehicles/CategoryPicker.vue'
import VehicleIcon from '@/modules/vehicles/VehicleIcon.vue'
import { categoryLabelKey } from '@/modules/vehicles/icons'
import LinksDialog from '@/shared/crud/LinksDialog.vue'
import type { FieldDef, FieldStatus, FormModel, PropertyType } from '@/shared/crud/types'
import type { Column, MenuAction } from '@/shared/ui/types'
import DeviceImportDialog from '../components/DeviceImportDialog.vue'
import EffectiveAttributesDialog from '../components/EffectiveAttributesDialog.vue'
import AccumulatorsDialog from '../components/AccumulatorsDialog.vue'
import ImeiDetails from '../components/ImeiDetails.vue'
import { ACCUMULATORS_CAP } from '../accumulators'
import { deviceDefaults, deviceFromItem, devicePayload, isExpired, toPlain } from '../deviceForm'
import { checkImei } from '../imei'

/** Device registry (TC-05): CRUD, filters, connections, import/export. */
const { t } = useI18n()
const fmt = useFormat()
const now = useNow(30000)
const session = useSession()
const lookups = useLookups()
const tracking = useTracking()
const route = useRoute()
const router = useRouter()

const canWrite = computed(() => session.can('writeDevices'))

// ---- filters (server-side)
const search = ref('')
const q = ref('')
const status = ref<string | null>(null)
const groupId = ref<string | null>(null)
const setQ = debounce((v: string) => (q.value = v.trim()), 300)
watch(search, (v) => setQ(v))
const query = computed<Query>(() => ({ q: q.value, status: status.value, groupId: groupId.value }))
const list = useCursorList<Device>('/devices', () => query.value, 500)
const filtered = computed(() => !!(q.value || status.value || groupId.value))

onMounted(() => void lookups.ensure('groups').catch(() => undefined))

const statusOptions = computed(() => [
  { value: 'online', label: t('status.online') },
  { value: 'offline', label: t('status.offline') },
  { value: 'unknown', label: t('status.unknown') },
])

const columns = computed<Column<Device>[]>(() => [
  { key: 'name', label: t('devices.name'), sortable: true },
  { key: 'uniqueId', label: t('devices.uniqueId'), sortable: true },
  { key: 'status', label: t('common.status'), sortable: true },
  { key: 'groupId', label: t('devices.group'), sortable: true, sortValue: (d) => lookups.name('groups', d.groupId), hideOnMobile: true },
  { key: 'model', label: t('devices.model'), sortable: true, hideOnMobile: true },
  { key: 'phone', label: t('devices.phone'), hideOnMobile: true },
  { key: 'category', label: t('devices.category'), sortable: true, hideOnMobile: true },
  { key: 'protocol', label: t('devices.protocol'), sortable: true, hideOnMobile: true },
  { key: 'lastUpdate', label: t('devices.lastUpdate'), sortable: true, sortValue: (d) => (d.lastUpdate ? Date.parse(d.lastUpdate) : 0) },
])

function categoryLabel(c?: string) {
  const key = categoryLabelKey(c)
  return key ? t(key) : (c ?? '')
}

// ---- form
function imeiStatus(v: unknown): FieldStatus | undefined {
  const c = checkImei(v)
  switch (c?.kind) {
    case 'valid':
      return { tone: 'success', text: t('devices.imeiValid') }
    case 'checksum':
      return { tone: 'warning', text: t('devices.imeiChecksum', { expected: c.expected }) }
    case 'missingCheckDigit':
      return { tone: 'info', text: t('devices.imeiMissingCheckDigit', { full: c.full }) }
    case 'notImei':
      return { tone: 'info', text: t('devices.imeiNotImei') }
  }
  return undefined
}
const fields = computed<FieldDef[]>(() => [
  { key: 'name', label: t('devices.name'), type: 'text', required: true, autocomplete: 'off' },
  { key: 'uniqueId', label: t('devices.uniqueId'), type: 'text', required: true, full: true, hint: t('devices.uniqueIdHint'), autocomplete: 'off', validate: (v) => (typeof v === 'string' && /\s/.test(v.trim()) ? t('devices.uniqueIdHint') : undefined), status: imeiStatus },
  { key: 'groupId', label: t('devices.group'), type: 'entity', entity: 'groups' },
  { key: 'model', label: t('devices.model'), type: 'text' },
  { key: 'phone', label: t('devices.phone'), type: 'text', autocomplete: 'off' },
  { key: 'contact', label: t('devices.contact'), type: 'text' },
  { key: 'calendarId', label: t('devices.calendar'), type: 'entity', entity: 'calendars' },
  { key: 'expirationTime', label: t('devices.expirationTime'), type: 'datetime' },
  { key: 'disabled', label: t('devices.disabled'), type: 'switch', hint: t('devices.disabledHint') },
  { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
])

const dialogOpen = ref(false)
const mode = ref<'create' | 'edit'>('create')
const current = ref<Device | null>(null)
const initial = shallowRef<FormModel>(deviceDefaults())

function openCreate() {
  mode.value = 'create'
  current.value = null
  initial.value = deviceDefaults()
  dialogOpen.value = true
}
function openEdit(d: Device) {
  mode.value = 'edit'
  current.value = d
  initial.value = toPlain(deviceFromItem(d))
  dialogOpen.value = true
}

async function submit(form: FormModel) {
  const body = devicePayload(form)
  if (mode.value === 'create') return api.post<Device>('/devices', body)
  return api.put<Device>(`/devices/${current.value!.id}`, body)
}

function afterMutation() {
  lookups.invalidate('devices')
  tracking.resync()
}

function onSaved(res: unknown) {
  if (res && typeof res === 'object' && 'id' in res) list.upsert(res as Device)
  else void list.reload()
  toast.success(mode.value === 'create' ? t('common.created') : t('common.saved'))
  afterMutation()
}

async function remove(d: Device) {
  const ok = await confirm({ title: t('confirm.deleteTitle'), message: t('confirm.deleteMessage', { name: d.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.delete(`/devices/${d.id}`)
    list.remove(d.id)
    toast.success(t('common.deleted'))
    afterMutation()
  } catch (e) {
    toast.fromError(e)
  }
}

// ---- secondary dialogs
const linksOpen = ref(false)
const effectiveOpen = ref(false)
const accOpen = ref(false)
const importOpen = ref(false)
const target = ref<Device | null>(null)
const linkProps: PropertyType[] = ['geofence', 'notification', 'driver', 'attribute', 'command', 'maintenance', 'calendar']

async function openWith(d: Device, which: 'links' | 'effective' | 'acc') {
  target.value = d
  // mount the dialogs closed first so their open-watchers load data
  await nextTick()
  if (which === 'links') linksOpen.value = true
  else if (which === 'effective') effectiveOpen.value = true
  else accOpen.value = true
}

function actionsFor(d: Device): MenuAction[] {
  return [
    canWrite.value ? { label: t('common.edit'), icon: Pencil, onSelect: () => openEdit(d) } : { label: t('common.view'), icon: Eye, onSelect: () => openEdit(d) },
    { label: t('devices.showOnMap'), icon: MapPin, onSelect: () => void router.push({ name: 'fleet', query: { device: d.id } }) },
    { label: t('devices.showHistory'), icon: History, onSelect: () => void router.push({ name: 'history', query: { deviceId: d.id } }) },
    { label: t('devices.connections'), icon: Link2, onSelect: () => void openWith(d, 'links') },
    { label: t('devices.effectiveAttributes'), icon: ListTree, onSelect: () => void openWith(d, 'effective') },
    { label: t('devices.accumulators'), icon: Gauge, hidden: !session.can(ACCUMULATORS_CAP), onSelect: () => void openWith(d, 'acc') },
    { label: t('common.delete'), icon: Trash2, danger: true, hidden: !canWrite.value, onSelect: () => void remove(d) },
  ]
}

function onImported(r: ImportReport) {
  toast.success(t('devices.imported', { created: r.created, updated: r.updated, unchanged: r.unchanged ?? 0 }))
  void list.reload()
  afterMutation()
}

onMounted(() => {
  if (route.query.create === '1') {
    if (canWrite.value) openCreate()
    const qy = { ...route.query }
    delete qy.create
    void router.replace({ query: qy })
  }
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button v-if="canWrite" variant="primary" :icon="Plus" data-testid="create-button" @click="openCreate">
        <span class="max-sm:sr-only">{{ t('devices.add') }}</span>
      </Button>
    </Teleport>
    <ReadonlyNotice v-if="!canWrite" />

    <div class="flex flex-wrap items-end gap-2">
      <SearchInput v-model="search" class="w-full sm:w-72" :label="t('devices.searchLabel')" :placeholder="t('common.search')" />
      <SelectField v-model="status" class="w-full sm:w-44" :label="t('devices.statusFilter')" sr-only-label :options="statusOptions" :placeholder="t('devices.allStatuses')" />
      <EntitySelect v-model="groupId" class="w-full sm:w-52" kind="groups" :label="t('devices.groupFilter')" sr-only-label :placeholder="t('devices.allGroups')" />
      <div class="ml-auto flex flex-wrap gap-2">
        <Button v-if="canWrite" variant="outline" :icon="Upload" data-testid="import-button" @click="importOpen = true">{{ t('devices.import') }}</Button>
        <Button variant="outline" :icon="Download" @click="download('/devices/export')">{{ t('devices.export') }}</Button>
      </div>
    </div>

    <DataTable
      :columns="columns"
      :rows="list.items.value"
      :caption="t('table.caption', { title: t('devices.title') })"
      :loading="list.loading.value"
      :error="list.error.value"
      :has-more="list.hasMore.value"
      :loading-more="list.loadingMore.value"
      :empty-title="filtered ? t('states.emptyFiltered') : t('devices.emptyTitle')"
      :empty-hint="filtered ? ' ' : t('devices.emptyHint')"
      clickable
      density-toggle
      density-key="devices"
      @retry="list.reload()"
      @load-more="list.loadMore()"
      @row-click="openEdit"
    >
      <template #cell-name="{ row }">
        <span class="font-medium">{{ row.name }}</span>
        <Badge v-if="row.disabled" class="ml-1.5" tone="neutral">{{ t('status.disabled') }}</Badge>
        <Badge v-else-if="isExpired(row, now)" class="ml-1.5" tone="warning">{{ t('devices.expired') }}</Badge>
      </template>
      <template #cell-uniqueId="{ row }"><span class="font-mono text-xs">{{ row.uniqueId }}</span></template>
      <template #cell-status="{ row }"><ConnectionBadge :status="connectionOf(row)" variant="pill" /></template>
      <template #cell-groupId="{ row }">{{ row.groupId ? lookups.name('groups', row.groupId) || '–' : '–' }}</template>
      <template #cell-category="{ row }">
        <span class="inline-flex items-center gap-1.5"><VehicleIcon :category="row.category" marker-style="icon" :size="22" />{{ categoryLabel(row.category) }}</span>
      </template>
      <template #cell-protocol="{ row }">
        <span v-if="row.protocol" class="font-mono text-xs" data-testid="device-protocol">{{ row.protocol }}</span>
        <span v-else class="text-muted">–</span>
      </template>
      <template #cell-lastUpdate="{ row }">
        <time v-if="row.lastUpdate" :datetime="row.lastUpdate" :title="fmt.dateTime(row.lastUpdate)">{{ fmt.relative(row.lastUpdate, now) }}</time>
        <span v-else class="text-muted">{{ t('common.never') }}</span>
      </template>
      <template #actions="{ row }">
        <ActionMenu :actions="actionsFor(row)" :label="t('table.rowActions', { name: row.name })" />
      </template>
      <template v-if="canWrite && !filtered" #emptyAction>
        <Button variant="primary" :icon="Plus" @click="openCreate">{{ t('devices.add') }}</Button>
      </template>
    </DataTable>

    <FormDialog
      v-model:open="dialogOpen"
      :title="mode === 'create' ? t('devices.add') : (current?.name ?? t('devices.edit'))"
      :fields="fields"
      :initial="initial"
      :mode="mode"
      :readonly="!canWrite"
      :submit="submit"
      @saved="onSaved"
    >
      <template #field-uniqueId="{ value }">
        <ImeiDetails :unique-id="value" :current-id="mode === 'edit' ? current?.id : null" />
      </template>
      <template #default="{ form, set }">
        <CategoryPicker
          :model-value="String(form.category ?? 'default')"
          :label="t('devices.category')"
          collapsible
          :disabled="!canWrite"
          @update:model-value="set('category', $event || 'default')"
        />
        <p v-if="mode === 'edit' && current" class="text-xs text-muted" data-testid="device-protocol-detail">
          {{ t('devices.protocol') }}:
          <span v-if="current.protocol" class="font-mono text-fg">{{ current.protocol }}</span>
          <span v-else>{{ t('devices.protocolUnknown') }}</span>
        </p>
      </template>
    </FormDialog>
    <DeviceImportDialog v-model:open="importOpen" @imported="onImported" />
    <template v-if="target">
      <LinksDialog v-model:open="linksOpen" owner-type="device" :owner-id="target.id" :owner-name="target.name" :properties="linkProps" :readonly="!session.can('write')" />
      <EffectiveAttributesDialog v-model:open="effectiveOpen" :device-id="target.id" :device-name="target.name" />
      <AccumulatorsDialog v-model:open="accOpen" :device-id="target.id" :device-name="target.name" />
    </template>
  </div>
</template>
