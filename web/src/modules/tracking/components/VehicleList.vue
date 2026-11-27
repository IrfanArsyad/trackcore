<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import { useVirtualList } from '@/shared/composables/useVirtualList'
import { useNow, uid } from '@/shared/composables/dom'
import SearchInput from '@/shared/ui/SearchInput.vue'
import Button from '@/shared/ui/Button.vue'
import VehicleRow from './VehicleRow.vue'
import { useTracking } from '../store'
import { SORT_KEYS, STATUS_FILTERS, type FleetRow, type SortKey, type StatusFilter } from '../fleet'

/**
 * Virtualized, keyboard-operable fleet list (TC-28-005/013/014).
 * Listbox pattern with aria-activedescendant: ↑/↓/Home/End/PageUp/PageDown
 * move, Enter selects, F toggles favourite, "/" focuses the search box.
 */
const ROW_HEIGHT = 80

const search = defineModel<string>('search', { default: '' })
const status = defineModel<StatusFilter>('status', { default: 'all' })
const sort = defineModel<SortKey>('sort', { default: 'name' })
const props = defineProps<{ rows: FleetRow[]; total: number; selectedId: string | null; favorites: Set<string>; hideHeader?: boolean }>()
const emit = defineEmits<{ select: [id: string]; toggleFavorite: [id: string] }>()

const { t } = useI18n()
const tracking = useTracking()
const now = useNow(15000)
const listId = uid('fleet-list')
const scroller = ref<HTMLElement | null>(null)
const listbox = ref<HTMLElement | null>(null)
const searchWrap = ref<HTMLElement | null>(null)
const activeIndex = ref(-1)
const focused = ref(false)

const count = computed(() => props.rows.length)
const virt = useVirtualList({ count, itemHeight: ROW_HEIGHT, container: scroller, overscan: 6 })
const visible = computed(() => props.rows.slice(virt.range.value.start, virt.range.value.end))
const optionId = (id: string) => `${listId}-opt-${id}`
const activeId = computed(() => (activeIndex.value >= 0 && props.rows[activeIndex.value] ? optionId(props.rows[activeIndex.value].id) : undefined))

watch(
  () => [props.selectedId, props.rows] as const,
  ([sel]) => {
    if (!sel) return
    const i = props.rows.findIndex((r) => r.id === sel)
    if (i >= 0) {
      activeIndex.value = i
      virt.scrollToIndex(i)
    }
  },
)
watch(count, (n) => {
  if (activeIndex.value >= n) activeIndex.value = n - 1
})

function moveTo(i: number) {
  if (!count.value) return
  activeIndex.value = Math.max(0, Math.min(count.value - 1, i))
  virt.scrollToIndex(activeIndex.value)
}

function onKey(e: KeyboardEvent) {
  const i = activeIndex.value
  const page = virt.pageSize.value
  switch (e.key) {
    case 'ArrowDown':
      moveTo(i < 0 ? 0 : i + 1)
      break
    case 'ArrowUp':
      moveTo(i < 0 ? 0 : i - 1)
      break
    case 'Home':
      moveTo(0)
      break
    case 'End':
      moveTo(count.value - 1)
      break
    case 'PageDown':
      moveTo(i + page)
      break
    case 'PageUp':
      moveTo(i - page)
      break
    case 'Enter':
    case ' ':
      if (i >= 0 && props.rows[i]) emit('select', props.rows[i].id)
      break
    case 'f':
    case 'F':
      if (i >= 0 && props.rows[i]) emit('toggleFavorite', props.rows[i].id)
      break
    default:
      return
  }
  e.preventDefault()
}

function onFocus() {
  focused.value = true
  if (activeIndex.value < 0 && count.value) {
    const sel = props.rows.findIndex((r) => r.id === props.selectedId)
    moveTo(sel >= 0 ? sel : 0)
  }
}

function onRowSelect(id: string) {
  activeIndex.value = props.rows.findIndex((r) => r.id === id)
  emit('select', id)
}

function focusSearch() {
  searchWrap.value?.querySelector('input')?.focus()
}

function onGlobalKey(e: KeyboardEvent) {
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey) return
  const el = e.target as HTMLElement | null
  if (el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName))) return
  if (document.querySelector('[role="dialog"]')) return
  e.preventDefault()
  focusSearch()
}
onMounted(() => window.addEventListener('keydown', onGlobalKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onGlobalKey))

const filtered = computed(() => !!search.value.trim() || status.value !== 'all')
const stateTone = computed(() =>
  tracking.status === 'live' ? 'bg-moving' : tracking.status === 'unauthorized' || tracking.status === 'closed' ? 'bg-alarm' : 'bg-idle',
)

function clearFilters() {
  search.value = ''
  status.value = 'all'
}

defineExpose({ focusSearch, focusList: () => listbox.value?.focus() })
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div class="shrink-0 space-y-2 px-3 pt-3 pb-2 md:px-4">
      <div v-if="!hideHeader" class="flex items-center gap-2">
        <h2 class="text-[15px] font-semibold">{{ t('tracking.allVehicles') }}</h2>
        <span class="rounded bg-bg-active px-1.5 text-[11px] font-medium text-muted" data-testid="vehicle-count">{{ total }}</span>
        <span
          class="ml-auto inline-flex items-center gap-1.5 text-xs text-muted"
          role="status"
          :aria-label="t('tracking.liveConnection', { state: t(`connectionState.${tracking.status}`) })"
          data-testid="ws-status"
          :data-status="tracking.status"
        >
          <span class="size-2 rounded-full" :class="stateTone" aria-hidden="true" />
          <span aria-hidden="true">{{ t(`connectionState.${tracking.status}`) }}</span>
        </span>
        <button
          type="button"
          class="inline-flex size-7 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
          :aria-label="t('tracking.resync')"
          :title="t('tracking.resync')"
          @click="tracking.resync()"
        >
          <RefreshCw class="size-3.5" aria-hidden="true" />
        </button>
      </div>
      <div ref="searchWrap">
        <SearchInput v-model="search" :label="t('tracking.search')" :placeholder="`${t('tracking.search')}…`" data-testid="fleet-search" />
      </div>
      <div class="flex gap-2">
        <label class="sr-only" :for="`${listId}-status`">{{ t('tracking.filterLabel') }}</label>
        <select :id="`${listId}-status`" v-model="status" class="tc-input !min-h-8 !py-1 text-xs" data-testid="fleet-status-filter">
          <option v-for="f in STATUS_FILTERS" :key="f" :value="f">{{ t(`tracking.filters.${f}`) }}</option>
        </select>
        <label class="sr-only" :for="`${listId}-sort`">{{ t('tracking.sortLabel') }}</label>
        <select :id="`${listId}-sort`" v-model="sort" class="tc-input !min-h-8 !py-1 text-xs" data-testid="fleet-sort">
          <option v-for="s in SORT_KEYS" :key="s" :value="s">{{ t('tracking.sortLabel') }}: {{ t(`tracking.sorts.${s}`) }}</option>
        </select>
      </div>
    </div>
    <p :id="`${listId}-hint`" class="sr-only">{{ t('tracking.listHint') }} {{ t('tracking.searchShortcut') }}</p>
    <div v-if="!rows.length" class="flex flex-1 flex-col items-center justify-center px-6 py-10 text-center" data-testid="fleet-empty">
      <p class="font-semibold">{{ filtered ? t('tracking.emptyFiltered') : t('tracking.empty') }}</p>
      <p class="mt-1 text-[13px] text-muted">{{ filtered ? t('tracking.emptyFilteredHint') : t('tracking.emptyHint') }}</p>
      <Button v-if="filtered" size="sm" class="mt-3" @click="clearFilters">{{ t('tracking.clearFilters') }}</Button>
      <slot v-else name="empty-action" />
    </div>
    <div v-else ref="scroller" class="tc-scroll min-h-0 flex-1 overflow-y-auto border-t border-border">
      <div
        ref="listbox"
        role="listbox"
        tabindex="0"
        :aria-label="t('tracking.listLabel')"
        :aria-describedby="`${listId}-hint`"
        :aria-activedescendant="activeId"
        class="relative focus-visible:outline-none"
        :style="{ height: `${virt.totalHeight.value}px` }"
        data-testid="vehicle-list"
        @keydown="onKey"
        @focus="onFocus"
        @blur="focused = false"
      >
        <div class="absolute inset-x-0" :style="{ transform: `translateY(${virt.offsetTop.value}px)` }">
          <VehicleRow
            v-for="(row, i) in visible"
            :key="row.id"
            :row="row"
            :dom-id="optionId(row.id)"
            :selected="row.id === selectedId"
            :active="focused && virt.range.value.start + i === activeIndex"
            :favorite="favorites.has(row.id)"
            :now="now"
            :posinset="virt.range.value.start + i + 1"
            :setsize="rows.length"
            @select="onRowSelect"
            @toggle-favorite="emit('toggleFavorite', $event)"
          />
        </div>
      </div>
    </div>
  </div>
</template>
