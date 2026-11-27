<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, itemsOf } from '@/shared/api/client'
import type { PermissionLink } from '@/shared/api/types'
import type { PropertyType } from '@/shared/crud/types'
import { useLookups, type LookupKind } from '@/shared/session/lookups'
import { useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import SelectField from '@/shared/ui/SelectField.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'

/**
 * Generic owner → property permission linking (`GET/POST/DELETE
 * /permissions`, `POST/DELETE /permissions/bulk`).
 */
type OwnerType = 'user' | 'device' | 'group'

const KIND: Record<PropertyType | OwnerType, LookupKind> = {
  user: 'users',
  device: 'devices',
  group: 'groups',
  geofence: 'geofences',
  notification: 'notifications',
  calendar: 'calendars',
  attribute: 'computed',
  driver: 'drivers',
  command: 'savedCommands',
  maintenance: 'maintenance',
  order: 'orders',
  poi: 'poi',
  forwarder: 'forwarders',
}
const PROPS_FOR: Record<OwnerType, PropertyType[]> = {
  user: ['device', 'group', 'geofence', 'notification', 'calendar', 'attribute', 'driver', 'command', 'maintenance', 'user', 'order', 'poi', 'forwarder'],
  device: ['geofence', 'notification', 'attribute', 'driver', 'command', 'maintenance'],
  group: ['geofence', 'notification', 'attribute', 'driver', 'command', 'maintenance'],
}

const { t } = useI18n()
const session = useSession()
const lookups = useLookups()
const canWrite = computed(() => session.can('manager') && session.can('write'))

const ownerType = ref<OwnerType>('user')
const ownerId = ref<string | null>(null)
const propertyType = ref<PropertyType>('device')
const links = ref<PermissionLink[]>([])
const loading = ref(false)
const error = ref<unknown>(null)
const busy = ref(false)
const search = ref('')

const ownerTypeOptions = computed(() => (['user', 'device', 'group'] as const).map((o) => ({ value: o, label: t(`users.ownerTypes.${o}`) })))
const propertyOptions = computed(() => PROPS_FOR[ownerType.value].map((p) => ({ value: p, label: t(`links.${p}`) })))

watch(ownerType, (o) => {
  ownerId.value = null
  if (!PROPS_FOR[o].includes(propertyType.value)) propertyType.value = PROPS_FOR[o][0]
})

async function load() {
  links.value = []
  if (!ownerId.value) return
  loading.value = true
  error.value = null
  try {
    const [res] = await Promise.all([
      api.get<PermissionLink[] | { items: PermissionLink[] }>('/permissions', { ownerType: ownerType.value, ownerId: ownerId.value }),
      lookups.ensure(KIND[propertyType.value]),
    ])
    links.value = itemsOf(res)
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}
watch([ownerId, propertyType], () => void load())

const items = computed(() => {
  const q = search.value.trim().toLowerCase()
  return lookups
    .list<{ id: string; name?: string; description?: string; email?: string; uniqueId?: string }>(KIND[propertyType.value])
    .filter((x) => !(propertyType.value === ownerType.value && x.id === ownerId.value))
    .map((x) => ({ id: x.id, label: x.name || x.description || x.email || x.uniqueId || x.id }))
    .filter((x) => !q || x.label.toLowerCase().includes(q))
    .sort((a, b) => a.label.localeCompare(b.label))
})
const linkedSet = computed(() => new Set(links.value.filter((l) => l.propertyType === propertyType.value).map((l) => l.propertyId)))
const linkedShown = computed(() => items.value.filter((i) => linkedSet.value.has(i.id)).length)

function link(id: string): PermissionLink {
  return { ownerType: ownerType.value, ownerId: ownerId.value!, propertyType: propertyType.value, propertyId: id }
}

async function toggle(id: string, on: boolean) {
  busy.value = true
  try {
    if (on) {
      await api.post('/permissions', link(id))
      links.value = [...links.value, link(id)]
    } else {
      await api.delete('/permissions', { body: link(id) })
      links.value = links.value.filter((l) => !(l.propertyType === propertyType.value && l.propertyId === id))
    }
  } catch (e) {
    toast.fromError(e)
  } finally {
    busy.value = false
  }
}

async function bulk(on: boolean) {
  const target = items.value.filter((i) => linkedSet.value.has(i.id) !== on).map((i) => link(i.id))
  if (!target.length) return
  if (!on) {
    const ok = await confirm({ title: t('users.unlinkAll'), message: t('users.linkedCount', { linked: target.length, total: items.value.length }), danger: true, confirmLabel: t('users.unlinkAll') })
    if (!ok) return
  }
  busy.value = true
  try {
    if (on) await api.post('/permissions/bulk', target)
    else await api.delete('/permissions/bulk', { body: target })
    const ids = new Set(target.map((x) => x.propertyId))
    links.value = on ? [...links.value, ...target] : links.value.filter((l) => !(l.propertyType === propertyType.value && ids.has(l.propertyId)))
    toast.success(t('users.bulkDone'))
  } catch (e) {
    toast.fromError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <p class="text-[13px] text-muted">{{ t('users.permissionsIntro') }}</p>
    <ReadonlyNotice v-if="!canWrite" />
    <div class="grid gap-3 md:grid-cols-3">
      <SelectField v-model="ownerType" :label="t('users.ownerType')" :options="ownerTypeOptions" />
      <EntitySelect :key="ownerType" v-model="ownerId" :kind="KIND[ownerType]" :label="t('users.owner')" :placeholder="t('common.select')" />
      <SelectField v-model="propertyType" :label="t('users.propertyType')" :options="propertyOptions" />
    </div>
    <p v-if="!ownerId" class="rounded-lg border border-dashed border-border px-4 py-8 text-center text-[13px] text-muted">{{ t('users.selectOwner') }}</p>
    <States v-else :loading="loading" :error="error" @retry="load">
      <div class="flex flex-wrap items-end gap-2">
        <SearchInput v-model="search" class="w-full sm:w-72" :label="t('common.search')" />
        <p class="text-[13px] text-muted" aria-live="polite">{{ t('users.linkedCount', { linked: linkedShown, total: items.length }) }}</p>
        <div v-if="canWrite" class="ml-auto flex gap-2">
          <Button size="sm" :disabled="busy || linkedShown === items.length" @click="bulk(true)">{{ t('users.linkAll') }}</Button>
          <Button size="sm" variant="ghost" :disabled="busy || !linkedShown" @click="bulk(false)">{{ t('users.unlinkAll') }}</Button>
        </div>
      </div>
      <States :empty="!items.length" :empty-hint="' '" compact>
        <ul class="mt-3 max-h-[60vh] divide-y divide-border overflow-y-auto rounded-lg border border-border tc-scroll" :aria-label="t(`links.${propertyType}`)" data-testid="permission-list">
          <li v-for="it in items" :key="it.id" class="flex items-center gap-2 px-3 py-2">
            <input
              :id="`perm-${it.id}`"
              type="checkbox"
              class="size-4 accent-[var(--tc-primary)]"
              :checked="linkedSet.has(it.id)"
              :disabled="!canWrite || busy"
              @change="toggle(it.id, ($event.target as HTMLInputElement).checked)"
            />
            <label :for="`perm-${it.id}`" class="min-w-0 flex-1 truncate text-[13px]">{{ it.label }}</label>
          </li>
        </ul>
      </States>
    </States>
  </div>
</template>
