<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { FolderPlus, Link2, Pencil, Plus, Trash2 } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import type { Device, Group } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { confirm } from '@/shared/composables/confirm'
import { toast } from '@/shared/composables/toast'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import Button from '@/shared/ui/Button.vue'
import States from '@/shared/ui/States.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'
import FormDialog from '@/shared/crud/FormDialog.vue'
import LinksDialog from '@/shared/crud/LinksDialog.vue'
import type { FieldDef, FormModel, PropertyType } from '@/shared/crud/types'
import GroupTree from '../components/GroupTree.vue'
import { toPlain } from '../deviceForm'
import { buildGroupTree, countDevicesByGroup, groupPath, parentCandidates, type GroupNode } from '../groupTree'

/** Nested device groups (TC-05) with an accessible tree and detail panel. */
const { t } = useI18n()
const session = useSession()
const lookups = useLookups()
const route = useRoute()
const router = useRouter()
const canWrite = computed(() => session.can('writeDevices'))

const groupsQ = useQuery(async () => itemsOf(await api.get<{ items: Group[] }>('/groups')), { initial: [] as Group[] })
const devices = ref<Device[]>([])
onMounted(async () => {
  try {
    devices.value = await lookups.ensure<Device>('devices')
  } catch {
    devices.value = []
  }
})

const groups = computed(() => groupsQ.data.value ?? [])
const search = ref('')
const roots = computed(() => {
  const all = buildGroupTree(groups.value, countDevicesByGroup(devices.value))
  const q = search.value.trim().toLowerCase()
  if (!q) return all
  const keep = (n: GroupNode): GroupNode | null => {
    const kids = n.children.map(keep).filter((x): x is GroupNode => !!x)
    return n.group.name.toLowerCase().includes(q) || kids.length ? { ...n, children: kids } : null
  }
  return all.map(keep).filter((x): x is GroupNode => !!x)
})

const selectedId = ref<string | null>(null)
const selected = computed(() => groups.value.find((g) => g.id === selectedId.value) ?? null)
const selectedNode = computed(() => {
  const find = (ns: GroupNode[]): GroupNode | null => {
    for (const n of ns) {
      if (n.group.id === selectedId.value) return n
      const c = find(n.children)
      if (c) return c
    }
    return null
  }
  return find(buildGroupTree(groups.value, countDevicesByGroup(devices.value)))
})

// ---- form
const dialogOpen = ref(false)
const mode = ref<'create' | 'edit'>('create')
const editing = ref<Group | null>(null)
const initial = shallowRef<FormModel>({ name: '', parentId: null, attributes: {} })

const fields = computed<FieldDef[]>(() => [
  { key: 'name', label: t('devices.groups.name'), type: 'text', required: true, autocomplete: 'off' },
  {
    key: 'parentId',
    label: t('devices.groups.parent'),
    type: 'select',
    placeholder: t('devices.groups.noParent'),
    hint: t('devices.groups.parentHint'),
    options: () =>
      parentCandidates(groups.value, editing.value?.id)
        .map((g) => ({ value: g.id, label: groupPath(groups.value, g.id) }))
        .sort((a, b) => a.label.localeCompare(b.label)),
  },
  { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
])

function openCreate(parentId: string | null = null) {
  mode.value = 'create'
  editing.value = null
  initial.value = { name: '', parentId, attributes: {} }
  dialogOpen.value = true
}
function openEdit(g: Group) {
  mode.value = 'edit'
  editing.value = g
  initial.value = toPlain({ name: g.name, parentId: g.parentId ?? null, attributes: g.attributes ?? {} })
  dialogOpen.value = true
}

async function submit(f: FormModel) {
  const body = { name: String(f.name ?? '').trim(), parentId: (f.parentId as string) || null, attributes: f.attributes ?? {} }
  return mode.value === 'create' ? api.post<Group>('/groups', body) : api.put<Group>(`/groups/${editing.value!.id}`, body)
}

async function onSaved(res: unknown) {
  toast.success(mode.value === 'create' ? t('common.created') : t('common.saved'))
  lookups.invalidate('groups')
  await groupsQ.reload()
  if (res && typeof res === 'object' && 'id' in res) selectedId.value = (res as Group).id
}

async function remove(g: Group) {
  const ok = await confirm({ title: t('confirm.deleteTitle'), message: t('confirm.deleteMessage', { name: g.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.delete(`/groups/${g.id}`)
    toast.success(t('common.deleted'))
    selectedId.value = null
    lookups.invalidate('groups')
    lookups.invalidate('devices')
    await groupsQ.reload()
  } catch (e) {
    toast.fromError(e)
  }
}

function activate(id: string) {
  const g = groups.value.find((x) => x.id === id)
  if (g) openEdit(g)
}

const linksOpen = ref(false)
const linkProps: PropertyType[] = ['geofence', 'notification', 'driver', 'attribute', 'command', 'maintenance']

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
      <Button v-if="canWrite" variant="primary" :icon="Plus" data-testid="create-button" @click="openCreate()">
        <span class="max-sm:sr-only">{{ t('devices.groups.add') }}</span>
      </Button>
    </Teleport>
    <ReadonlyNotice v-if="!canWrite" />
    <SearchInput v-model="search" class="w-full sm:w-72" :label="t('common.search')" />

    <States
      :loading="groupsQ.loading.value && !groups.length"
      :error="groupsQ.error.value"
      :empty="!groupsQ.loading.value && !groups.length"
      :empty-title="t('devices.groups.emptyTitle')"
      :empty-hint="t('devices.groups.emptyHint')"
      @retry="groupsQ.reload()"
    >
      <template v-if="canWrite" #action>
        <Button variant="primary" :icon="Plus" @click="openCreate()">{{ t('devices.groups.add') }}</Button>
      </template>
      <div class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div class="tc-card p-2">
          <p id="group-tree-hint" class="sr-only">{{ t('devices.groups.keyboardHint') }}</p>
          <p v-if="!roots.length" class="p-4 text-[13px] text-muted">{{ t('states.emptyFiltered') }}</p>
          <GroupTree
            v-else
            :roots="roots"
            :selected-id="selectedId"
            :label="t('devices.groups.tree')"
            aria-describedby="group-tree-hint"
            @select="selectedId = $event"
            @activate="activate"
          />
        </div>
        <aside class="tc-card p-4 text-[13px]" :aria-label="t('devices.groups.details')" aria-live="polite" data-testid="group-details">
          <p v-if="!selected" class="text-muted">{{ t('devices.groups.selectHint') }}</p>
          <template v-else>
            <h2 class="text-base font-semibold break-words">{{ selected.name }}</h2>
            <dl class="mt-3 space-y-2">
              <div>
                <dt class="text-xs text-muted">{{ t('devices.groups.path') }}</dt>
                <dd>{{ groupPath(groups, selected.id) }}</dd>
              </div>
              <div v-if="selectedNode">
                <dt class="text-xs text-muted">{{ t('common.devices') }}</dt>
                <dd>{{ t('devices.groups.devicesTotal', { direct: selectedNode.deviceCount, total: selectedNode.totalDevices }) }}</dd>
              </div>
              <div v-if="selectedNode">
                <dt class="text-xs text-muted">{{ t('devices.groups.subgroups') }}</dt>
                <dd>{{ selectedNode.children.length }}</dd>
              </div>
              <div v-if="Object.keys(selected.attributes ?? {}).length">
                <dt class="text-xs text-muted">{{ t('common.attributes') }}</dt>
                <dd class="font-mono text-xs break-words">{{ JSON.stringify(selected.attributes) }}</dd>
              </div>
            </dl>
            <div class="mt-4 flex flex-wrap gap-2">
              <Button size="sm" :icon="Pencil" @click="openEdit(selected)">{{ canWrite ? t('common.edit') : t('common.view') }}</Button>
              <Button v-if="canWrite" size="sm" :icon="FolderPlus" @click="openCreate(selected.id)">{{ t('devices.groups.addChild') }}</Button>
              <Button size="sm" :icon="Link2" @click="linksOpen = true">{{ t('devices.connections') }}</Button>
              <Button v-if="canWrite" size="sm" variant="ghost" class="text-danger" :icon="Trash2" @click="remove(selected)">{{ t('common.delete') }}</Button>
            </div>
          </template>
        </aside>
      </div>
    </States>

    <FormDialog
      v-model:open="dialogOpen"
      :title="mode === 'create' ? t('devices.groups.add') : (editing?.name ?? t('devices.groups.edit'))"
      :fields="fields"
      :initial="initial"
      :mode="mode"
      :readonly="!canWrite"
      size="md"
      :submit="submit"
      @saved="onSaved"
    />
    <LinksDialog
      v-if="selected"
      v-model:open="linksOpen"
      owner-type="group"
      :owner-id="selected.id"
      :owner-name="selected.name"
      :properties="linkProps"
      :readonly="!session.can('write')"
    />
  </div>
</template>
