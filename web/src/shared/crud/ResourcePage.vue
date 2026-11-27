<script setup lang="ts" generic="T extends { id: string }">
import { computed, onMounted, ref, useSlots, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Pencil, Plus, Trash2, Eye } from '@lucide/vue'
import { api, type Query } from '@/shared/api/client'
import { useCursorList } from '@/shared/composables/useQuery'
import { confirm } from '@/shared/composables/confirm'
import { toast } from '@/shared/composables/toast'
import { useLookups, type LookupKind } from '@/shared/session/lookups'
import DataTable from '@/shared/ui/DataTable.vue'
import Button from '@/shared/ui/Button.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'
import type { Column, MenuAction } from '@/shared/ui/types'
import FormDialog from './FormDialog.vue'
import type { FieldDef, FormModel } from './types'

/**
 * Generic list + create/edit/delete page for a REST collection
 * (`GET/POST {path}`, `GET/PUT/DELETE {path}/{id}`), with search, cursor
 * pagination, permission-aware actions and complete loading/empty/error
 * states.
 */
const props = withDefaults(
  defineProps<{
    path: string
    title: string
    columns: Column<T>[]
    fields: FieldDef[] | ((mode: 'create' | 'edit', item?: T) => FieldDef[])
    itemName: (item: T) => string
    createLabel: string
    canWrite: boolean
    canCreate?: boolean
    canDelete?: boolean
    query?: Query
    defaults: () => FormModel
    fromItem?: (item: T) => FormModel
    toPayload?: (form: FormModel, mode: 'create' | 'edit', item?: T) => unknown
    updateMethod?: 'put' | 'patch'
    searchKeys?: (keyof T & string)[]
    lookup?: LookupKind
    extraActions?: (item: T) => MenuAction[]
    emptyTitle?: string
    emptyHint?: string
    dialogSize?: 'sm' | 'md' | 'lg' | 'xl'
    readonlyMessage?: string
    pageSize?: number
    /** Show the form dialog for row clicks even without write permission (read-only view). */
    viewOnClick?: boolean
    /** Extra warning appended to the delete confirmation (e.g. objects that reference the item). */
    deleteNotice?: (item: T) => Promise<string | null | undefined>
    /** Replaces the generic delete confirmation (title, message, label, type-to-confirm text). */
    deleteConfirm?: (item: T) => { title?: string; message?: string; confirmLabel?: string; typeToConfirm?: string }
  }>(),
  { canCreate: undefined, canDelete: undefined, updateMethod: 'put', viewOnClick: true, pageSize: 200 },
)
const emit = defineEmits<{ saved: [item: T, mode: 'create' | 'edit']; deleted: [item: T] }>()
const { t } = useI18n()
const slots = useSlots()
const lookups = useLookups()

const search = ref('')
const query = computed(() => props.query ?? {})
const list = useCursorList<T>(props.path, () => query.value, props.pageSize)

const allowCreate = computed(() => props.canCreate ?? props.canWrite)
const allowDelete = computed(() => props.canDelete ?? props.canWrite)

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return list.items.value
  const keys = props.searchKeys ?? (['name', 'description'] as (keyof T & string)[])
  return list.items.value.filter((it) => keys.some((k) => String((it as Record<string, unknown>)[k] ?? '').toLowerCase().includes(q)))
})

const dialogOpen = ref(false)
const mode = ref<'create' | 'edit'>('create')
const current = ref<T | undefined>()
const initial = ref<FormModel>({})
const fieldList = computed(() => (typeof props.fields === 'function' ? props.fields(mode.value, current.value) : props.fields))

function openCreate(preset?: FormModel) {
  mode.value = 'create'
  current.value = undefined
  initial.value = { ...props.defaults(), ...(preset ?? {}) }
  dialogOpen.value = true
}
function openEdit(item: T) {
  mode.value = 'edit'
  current.value = item
  initial.value = props.fromItem ? props.fromItem(item) : { ...(item as unknown as FormModel) }
  dialogOpen.value = true
}

async function submit(form: FormModel) {
  const payload = props.toPayload ? props.toPayload(form, mode.value, current.value) : form
  if (mode.value === 'create') return api.post<T>(props.path, payload)
  const id = current.value!.id
  return props.updateMethod === 'patch' ? api.patch<T>(`${props.path}/${id}`, payload) : api.put<T>(`${props.path}/${id}`, payload)
}

function onSaved(res: unknown) {
  const item = (res && typeof res === 'object' ? res : { ...current.value, ...initial.value }) as T
  if (item && (item as { id?: string }).id) list.upsert(item)
  else void list.reload()
  if (props.lookup) lookups.invalidate(props.lookup)
  toast.success(mode.value === 'create' ? t('common.created') : t('common.saved'))
  emit('saved', item, mode.value)
}

async function remove(item: T) {
  let notice: string | null | undefined
  try {
    notice = await props.deleteNotice?.(item)
  } catch {
    notice = null
  }
  const custom = props.deleteConfirm?.(item) ?? {}
  const message = custom.message ?? t('confirm.deleteMessage', { name: props.itemName(item) })
  const ok = await confirm({
    title: custom.title ?? t('confirm.deleteTitle'),
    message: notice ? `${notice}\n\n${message}` : message,
    confirmLabel: custom.confirmLabel ?? t('common.delete'),
    typeToConfirm: custom.typeToConfirm,
    danger: true,
  })
  if (!ok) return
  try {
    await api.delete(`${props.path}/${item.id}`)
    list.remove(item.id)
    if (props.lookup) lookups.invalidate(props.lookup)
    toast.success(t('common.deleted'))
    emit('deleted', item)
  } catch (e) {
    toast.fromError(e)
  }
}

function actionsFor(item: T): MenuAction[] {
  return [
    props.canWrite
      ? { label: t('common.edit'), icon: Pencil, onSelect: () => openEdit(item) }
      : { label: t('common.view'), icon: Eye, onSelect: () => openEdit(item) },
    ...(props.extraActions?.(item) ?? []),
    { label: t('common.delete'), icon: Trash2, danger: true, hidden: !allowDelete.value, onSelect: () => void remove(item) },
  ]
}

function onRowClick(item: T) {
  if (props.canWrite || props.viewOnClick) openEdit(item)
}

const route = useRoute()
const router = useRouter()
onMounted(() => {
  if (route.query.create === '1' && allowCreate.value) {
    openCreate()
    const q = { ...route.query }
    delete q.create
    void router.replace({ query: q })
  }
})

const cellSlots = computed(() => Object.keys(slots).filter((n) => n.startsWith('cell-')))
watch(
  () => props.path,
  () => void list.reload(),
)

defineExpose({ reload: list.reload, openCreate, openEdit, items: list.items, upsert: list.upsert, remove: list.remove })
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport v-if="allowCreate" defer to="#page-actions">
      <Button variant="primary" :icon="Plus" data-testid="create-button" @click="openCreate()">{{ createLabel }}</Button>
    </Teleport>
    <ReadonlyNotice v-if="!canWrite" :message="readonlyMessage" />
    <slot name="above" />
    <div class="flex flex-wrap items-end gap-2">
      <SearchInput v-model="search" class="w-full sm:w-72" :label="t('common.search')" />
      <slot name="filters" />
      <div class="ml-auto flex flex-wrap gap-2"><slot name="toolbar" /></div>
    </div>
    <DataTable
      :columns="columns"
      :rows="filtered"
      :caption="t('table.caption', { title })"
      :loading="list.loading.value"
      :error="list.error.value"
      :has-more="list.hasMore.value"
      :loading-more="list.loadingMore.value"
      :empty-title="search ? t('states.emptyFiltered') : emptyTitle"
      :empty-hint="search ? ' ' : emptyHint"
      clickable
      @retry="list.reload()"
      @load-more="list.loadMore()"
      @row-click="onRowClick"
    >
      <template v-for="name in cellSlots" :key="name" #[name]="sp">
        <slot :name="name" v-bind="sp" />
      </template>
      <template #actions="{ row }">
        <ActionMenu :actions="actionsFor(row as T)" :label="t('table.rowActions', { name: itemName(row as T) })" />
      </template>
      <template v-if="allowCreate && !search" #emptyAction>
        <Button variant="primary" :icon="Plus" @click="openCreate()">{{ createLabel }}</Button>
      </template>
    </DataTable>
    <FormDialog
      v-model:open="dialogOpen"
      :title="mode === 'create' ? createLabel : current ? itemName(current) : ''"
      :fields="fieldList"
      :initial="initial"
      :mode="mode"
      :readonly="!canWrite"
      :size="dialogSize"
      :submit="submit"
      @saved="onSaved"
    >
      <template #default="sp">
        <slot name="form-extra" v-bind="sp" :mode="mode" :item="current" />
      </template>
    </FormDialog>
  </div>
</template>
