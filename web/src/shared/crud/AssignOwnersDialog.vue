<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Device, Group } from '@/shared/api/types'
import { useLookups } from '@/shared/session/lookups'
import { toast } from '@/shared/composables/toast'
import Dialog from '@/shared/ui/Dialog.vue'
import Tabs from '@/shared/ui/Tabs.vue'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import type { PropertyType } from './types'
import { diffOwners, loadOwners, saveOwners, type OwnerKey } from './assign'

/**
 * Property-side assignment (geofence, computed attribute, notification,
 * driver, maintenance, saved command → devices / groups). Current owners
 * come from `GET /permissions?propertyType=&propertyId=`; changes are saved
 * with `POST|DELETE /permissions/bulk`.
 */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ propertyType: PropertyType; propertyId: string; title: string; description?: string; readonly?: boolean }>()
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const lookups = useLookups()

type Kind = 'device' | 'group'
const KINDS: Kind[] = ['device', 'group']
const tab = ref<string>('device')
const loading = ref(false)
const error = ref<unknown>(null)
const saving = ref(false)
const search = ref('')
const initial = ref<Set<OwnerKey>>(new Set())
const checked = ref<Set<OwnerKey>>(new Set())

async function load() {
  loading.value = true
  error.value = null
  try {
    const [owners] = await Promise.all([loadOwners(props.propertyType, props.propertyId, KINDS), lookups.ensure('devices'), lookups.ensure('groups')])
    initial.value = owners
    checked.value = new Set(owners)
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}
// immediate: pages may mount this dialog already open
watch(
  open,
  (o) => {
    if (o) {
      search.value = ''
      tab.value = 'device'
      void load()
    }
  },
  { immediate: true },
)

function items(kind: Kind) {
  const q = search.value.trim().toLowerCase()
  const list = kind === 'device' ? lookups.list<Device>('devices') : lookups.list<Group>('groups')
  return list
    .map((x) => ({ id: x.id, name: x.name }))
    .filter((x) => !q || x.name.toLowerCase().includes(q))
    .sort((a, b) => a.name.localeCompare(b.name))
}

function toggle(key: OwnerKey, on: boolean) {
  const next = new Set(checked.value)
  if (on) next.add(key)
  else next.delete(key)
  checked.value = next
}

const tabs = computed(() => [
  { value: 'device', label: t('common.devices'), count: [...checked.value].filter((k) => k.startsWith('device:')).length },
  { value: 'group', label: t('common.groups'), count: [...checked.value].filter((k) => k.startsWith('group:')).length },
])

async function save() {
  const { add, remove } = diffOwners(initial.value, checked.value, props.propertyType, props.propertyId)
  saving.value = true
  try {
    await saveOwners(add, remove)
    toast.success(t('assign.saved'))
    emit('saved')
    open.value = false
  } catch (e) {
    toast.fromError(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="title" :description="description ?? t('assign.description')" size="lg">
    <States :loading="loading" :error="error" @retry="load">
      <Tabs v-model="tab" :tabs="tabs" :label="t('assign.label')">
        <template v-for="kind in KINDS" :key="kind" #[kind]>
          <SearchInput v-model="search" class="mb-3" :label="t('common.search')" />
          <States :empty="!items(kind).length" :empty-hint="' '" compact>
            <ul class="tc-scroll max-h-[45vh] divide-y divide-border overflow-y-auto rounded-lg border border-border" :aria-label="kind === 'device' ? t('common.devices') : t('common.groups')">
              <li v-for="it in items(kind)" :key="it.id" class="flex items-center gap-2 px-3 py-2">
                <input
                  :id="`asg-${kind}-${it.id}`"
                  type="checkbox"
                  class="size-4 accent-[var(--tc-primary)]"
                  :checked="checked.has(`${kind}:${it.id}`)"
                  :disabled="readonly"
                  @change="toggle(`${kind}:${it.id}`, ($event.target as HTMLInputElement).checked)"
                />
                <label :for="`asg-${kind}-${it.id}`" class="min-w-0 flex-1 truncate text-[13px]">{{ it.name }}</label>
              </li>
            </ul>
          </States>
        </template>
      </Tabs>
    </States>
    <template #footer>
      <Button @click="open = false">{{ t('common.cancel') }}</Button>
      <Button v-if="!readonly" variant="primary" :loading="saving" :disabled="loading || !!error" data-testid="assign-save" @click="save">{{ t('common.save') }}</Button>
    </template>
  </Dialog>
</template>
