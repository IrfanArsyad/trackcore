<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, itemsOf } from '@/shared/api/client'
import type { PermissionLink } from '@/shared/api/types'
import type { PropertyType } from './types'
import { useLookups, type LookupKind } from '@/shared/session/lookups'
import { toast } from '@/shared/composables/toast'
import Dialog from '@/shared/ui/Dialog.vue'
import Tabs from '@/shared/ui/Tabs.vue'
import States from '@/shared/ui/States.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'

/**
 * Generic owner → property permission linking (`GET/POST/DELETE
 * /permissions`), e.g. device → geofences/notifications/drivers, user →
 * devices/groups. Each checkbox toggles one link immediately.
 */

const KIND: Record<PropertyType, LookupKind> = {
  device: 'devices',
  group: 'groups',
  geofence: 'geofences',
  notification: 'notifications',
  calendar: 'calendars',
  attribute: 'computed',
  driver: 'drivers',
  command: 'savedCommands',
  maintenance: 'maintenance',
  user: 'users',
  order: 'orders',
  poi: 'poi',
  forwarder: 'forwarders',
}

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ ownerType: string; ownerId: string; ownerName: string; properties: PropertyType[]; readonly?: boolean }>()
const { t } = useI18n()
const lookups = useLookups()

const tab = ref<string>(props.properties[0])
const links = ref<PermissionLink[]>([])
const loading = ref(false)
const error = ref<unknown>(null)
const busy = ref<Set<string>>(new Set())
const search = ref('')

async function load() {
  loading.value = true
  error.value = null
  try {
    const [res] = await Promise.all([
      api.get<PermissionLink[] | { items: PermissionLink[] }>('/permissions', { ownerType: props.ownerType, ownerId: props.ownerId }),
      ...props.properties.map((p) => lookups.ensure(KIND[p]).catch(() => [])),
    ])
    links.value = itemsOf(res)
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}

watch(
  open,
  (o) => {
    if (o) {
      tab.value = props.properties[0]
      search.value = ''
      void load()
    }
  },
  { immediate: true },
)

const tabs = computed(() =>
  props.properties.map((p) => ({ value: p, label: t(`links.${p}`), count: links.value.filter((l) => l.propertyType === p).length })),
)

function itemsFor(p: PropertyType) {
  const q = search.value.trim().toLowerCase()
  return lookups
    .list<{ id: string; name?: string; description?: string; uniqueId?: string }>(KIND[p])
    .filter((x) => x.id !== props.ownerId)
    // orders carry a uniqueId and an optional description instead of a name
    .map((x) => ({ id: x.id, label: x.name || x.description || x.uniqueId || x.id }))
    .filter((x) => !q || x.label.toLowerCase().includes(q))
    .sort((a, b) => a.label.localeCompare(b.label))
}

function linked(p: PropertyType, id: string) {
  return links.value.some((l) => l.propertyType === p && l.propertyId === id)
}

async function toggle(p: PropertyType, id: string, on: boolean) {
  const body: PermissionLink = { ownerType: props.ownerType, ownerId: props.ownerId, propertyType: p, propertyId: id }
  const key = `${p}:${id}`
  busy.value = new Set(busy.value).add(key)
  try {
    if (on) {
      await api.post('/permissions', body)
      links.value = [...links.value, body]
    } else {
      await api.delete('/permissions', { body })
      links.value = links.value.filter((l) => !(l.propertyType === p && l.propertyId === id))
    }
  } catch (e) {
    toast.fromError(e)
  } finally {
    const next = new Set(busy.value)
    next.delete(key)
    busy.value = next
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('links.title', { name: ownerName })" :description="t('links.description')" size="lg">
    <States :loading="loading" :error="error" @retry="load">
      <Tabs v-model="tab" :tabs="tabs" :label="t('common.links')">
        <template v-for="p in properties" :key="p" #[p]>
          <SearchInput v-model="search" class="mb-3" :label="t('common.search')" />
          <States :empty="!itemsFor(p).length" :empty-title="t('states.empty')" :empty-hint="' '" compact>
            <ul class="max-h-[50vh] divide-y divide-border overflow-y-auto rounded-lg border border-border tc-scroll" :aria-label="t(`links.${p}`)">
              <li v-for="it in itemsFor(p)" :key="it.id" class="flex items-center gap-2 px-3 py-2">
                <input
                  :id="`lnk-${p}-${it.id}`"
                  type="checkbox"
                  class="size-4 accent-[var(--tc-primary)]"
                  :checked="linked(p, it.id)"
                  :disabled="readonly || busy.has(`${p}:${it.id}`)"
                  @change="toggle(p, it.id, ($event.target as HTMLInputElement).checked)"
                />
                <label :for="`lnk-${p}-${it.id}`" class="min-w-0 flex-1 truncate text-[13px]">{{ it.label }}</label>
              </li>
            </ul>
          </States>
        </template>
      </Tabs>
    </States>
  </Dialog>
</template>
