<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Download, MapPin, Upload } from '@lucide/vue'
import type { Poi } from '@/shared/api/types'
import { useFormat } from '@/shared/composables/useFormat'
import States from '@/shared/ui/States.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'
import Button from '@/shared/ui/Button.vue'
import type { MenuAction } from '@/shared/ui/types'

const search = defineModel<string>('search', { default: '' })
defineProps<{
  pois: Poi[]
  total: number
  selectedId: string | null
  loading: boolean
  error: unknown
  canWrite: boolean
  searching?: boolean
  searchFailed?: boolean
  actions: (p: Poi) => MenuAction[]
}>()
const emit = defineEmits<{ select: [id: string]; edit: [p: Poi]; retry: []; create: []; import: []; export: [] }>()
const { t } = useI18n()
const fmt = useFormat()
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col gap-3">
    <ReadonlyNotice v-if="!canWrite" />
    <SearchInput v-model="search" :label="t('poi.searchLabel')" :placeholder="t('common.search')" />
    <p v-if="searchFailed" class="text-xs text-warning" role="status">{{ t('poi.searchFailed') }}</p>
    <p v-else-if="searching" class="text-xs text-muted" role="status">{{ t('poi.searchHint') }}</p>
    <div class="flex flex-wrap gap-2">
      <Button v-if="canWrite" size="sm" :icon="Upload" data-testid="poi-import-button" @click="emit('import')">{{ t('poi.import') }}</Button>
      <Button size="sm" :icon="Download" @click="emit('export')">{{ t('poi.export') }}</Button>
    </div>
    <States
      :loading="loading && !total"
      :error="total ? null : error"
      :empty="!loading && !error && !total"
      :empty-title="t('poi.emptyTitle')"
      :empty-hint="t('poi.emptyHint')"
      compact
      @retry="emit('retry')"
    >
      <template v-if="canWrite" #action>
        <Button variant="primary" @click="emit('create')">{{ t('poi.add') }}</Button>
      </template>
      <p v-if="!pois.length" class="py-6 text-center text-[13px] text-muted">{{ t('states.emptyFiltered') }}</p>
      <ul class="-mx-1 space-y-0.5" :aria-label="t('poi.list')" data-testid="poi-list">
        <li v-for="p in pois" :key="p.id" class="flex items-center gap-1 rounded-lg px-1" :class="p.id === selectedId ? 'bg-primary-soft' : 'hover:bg-bg-hover'">
          <button type="button" class="flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-2 text-left" :aria-current="p.id === selectedId ? 'true' : undefined" @click="emit('select', p.id)" @dblclick="emit('edit', p)">
            <MapPin class="size-4 shrink-0 text-muted" aria-hidden="true" />
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[13px] font-medium">{{ p.name }}</span>
              <span class="block truncate text-xs text-muted">{{ p.category ? `${p.category} · ` : '' }}{{ fmt.coords(p.latitude, p.longitude) }}</span>
            </span>
          </button>
          <ActionMenu :actions="actions(p)" :label="t('table.rowActions', { name: p.name })" />
        </li>
      </ul>
    </States>
  </div>
</template>
