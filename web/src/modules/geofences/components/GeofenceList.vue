<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Circle, Hexagon, Route, Spline, Pencil, Eye, Trash2, Link2, CalendarClock, Maximize2 } from '@lucide/vue'
import type { Geofence } from '@/shared/api/types'
import States from '@/shared/ui/States.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'
import Button from '@/shared/ui/Button.vue'
import type { MenuAction } from '@/shared/ui/types'

const props = defineProps<{ geofences: Geofence[]; selectedId: string | null; loading: boolean; error: unknown; canWrite: boolean }>()
const emit = defineEmits<{ select: [id: string]; edit: [g: Geofence]; assign: [g: Geofence]; visits: [g: Geofence]; remove: [g: Geofence]; fit: [g: Geofence]; retry: []; create: [] }>()
const { t } = useI18n()
const search = ref('')
const icons = { circle: Circle, polygon: Hexagon, polyline: Spline, corridor: Route }

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return [...props.geofences]
    .filter((g) => !q || g.name.toLowerCase().includes(q) || (g.description ?? '').toLowerCase().includes(q))
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
})

function actions(g: Geofence): MenuAction[] {
  return [
    props.canWrite ? { label: t('common.edit'), icon: Pencil, onSelect: () => emit('edit', g) } : { label: t('common.view'), icon: Eye, onSelect: () => emit('edit', g) },
    { label: t('geofences.fit'), icon: Maximize2, onSelect: () => emit('fit', g) },
    { label: t('geofences.assign'), icon: Link2, onSelect: () => emit('assign', g) },
    { label: t('geofences.visits'), icon: CalendarClock, onSelect: () => emit('visits', g) },
    { label: t('common.delete'), icon: Trash2, danger: true, hidden: !props.canWrite, onSelect: () => emit('remove', g) },
  ]
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-3">
    <ReadonlyNotice v-if="!canWrite" />
    <SearchInput v-model="search" :label="t('geofences.searchLabel')" :placeholder="t('common.search')" />
    <States
      :loading="loading && !geofences.length"
      :error="geofences.length ? null : error"
      :empty="!loading && !error && !geofences.length"
      :empty-title="t('geofences.emptyTitle')"
      :empty-hint="t('geofences.emptyHint')"
      compact
      @retry="emit('retry')"
    >
      <template v-if="canWrite" #action>
        <Button variant="primary" @click="emit('create')">{{ t('geofences.add') }}</Button>
      </template>
      <p v-if="!filtered.length" class="py-6 text-center text-[13px] text-muted">{{ t('states.emptyFiltered') }}</p>
      <ul class="-mx-1 space-y-0.5" :aria-label="t('geofences.list')" data-testid="geofence-list">
        <li v-for="g in filtered" :key="g.id" class="group flex items-center gap-1 rounded-lg px-1" :class="g.id === selectedId ? 'bg-primary-soft' : 'hover:bg-bg-hover'">
          <button
            type="button"
            class="flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-2 text-left"
            :aria-current="g.id === selectedId ? 'true' : undefined"
            @click="emit('select', g.id)"
            @dblclick="emit('edit', g)"
          >
            <component :is="icons[g.type] ?? Hexagon" class="size-4 shrink-0 text-muted" aria-hidden="true" />
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[13px] font-medium">{{ g.name }}</span>
              <span class="block truncate text-xs text-muted">{{ t(`geofences.types.${g.type}`) }}<template v-if="g.description"> · {{ g.description }}</template></span>
            </span>
          </button>
          <ActionMenu :actions="actions(g)" :label="t('table.rowActions', { name: g.name })" />
        </li>
      </ul>
    </States>
  </div>
</template>
