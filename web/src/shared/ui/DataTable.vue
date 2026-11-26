<script setup lang="ts" generic="Row extends object">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowUp, ArrowUpDown } from '@lucide/vue'
import type { Column } from './types'
import States from './States.vue'
import Button from './Button.vue'

/**
 * Accessible data table: semantic <table>, sortable headers with
 * aria-sort, horizontal scroll container on narrow screens, integrated
 * loading / empty / error states and cursor "load more".
 */
const props = withDefaults(
  defineProps<{
    columns: Column<Row>[]
    rows: Row[]
    rowKey?: keyof Row | ((r: Row) => string | number)
    caption: string
    loading?: boolean
    error?: unknown
    emptyTitle?: string
    emptyHint?: string
    hasMore?: boolean
    loadingMore?: boolean
    /** Highlights the row and makes it activatable with Enter. */
    selectedKey?: string | number | null
    clickable?: boolean
    dense?: boolean
  }>(),
  { rowKey: 'id' as never, loading: false, error: undefined, hasMore: false, loadingMore: false, selectedKey: null },
)
const emit = defineEmits<{ retry: []; loadMore: []; rowClick: [row: Row] }>()
defineSlots<
  {
    [K in `cell-${string}`]?: (p: { row: Row; value: unknown }) => unknown
  } & {
    actions?: (p: { row: Row }) => unknown
    emptyAction?: () => unknown
  }
>()
const { t } = useI18n()

const sortKey = ref<string | null>(null)
const sortDir = ref<1 | -1>(1)

function keyOf(r: Row): string | number {
  if (typeof props.rowKey === 'function') return props.rowKey(r)
  return (r as Record<string, unknown>)[props.rowKey as string] as string | number
}

function valueOf(row: Row, col: Column<Row>): unknown {
  return (row as Record<string, unknown>)[col.key]
}

function cellText(row: Row, col: Column<Row>): string {
  if (col.format) return col.format(row)
  const v = valueOf(row, col)
  if (v === null || v === undefined || v === '') return '–'
  if (typeof v === 'boolean') return v ? t('common.yes') : t('common.no')
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

const sorted = computed(() => {
  if (!sortKey.value) return props.rows
  const col = props.columns.find((c) => c.key === sortKey.value)
  if (!col) return props.rows
  const acc = col.sortValue ?? ((r: Row) => valueOf(r, col) as string | number | null | undefined)
  return [...props.rows].sort((a, b) => {
    const va = acc(a)
    const vb = acc(b)
    if (va === vb) return 0
    if (va === null || va === undefined) return 1
    if (vb === null || vb === undefined) return -1
    if (typeof va === 'number' && typeof vb === 'number') return (va - vb) * sortDir.value
    return String(va).localeCompare(String(vb), undefined, { numeric: true, sensitivity: 'base' }) * sortDir.value
  })
})

function toggleSort(col: Column<Row>) {
  if (sortKey.value === col.key) {
    if (sortDir.value === 1) sortDir.value = -1
    else sortKey.value = null
  } else {
    sortKey.value = col.key
    sortDir.value = 1
  }
}

function ariaSort(col: Column<Row>): 'ascending' | 'descending' | 'none' | undefined {
  if (!col.sortable) return undefined
  if (sortKey.value !== col.key) return 'none'
  return sortDir.value === 1 ? 'ascending' : 'descending'
}

function onRowKey(e: KeyboardEvent, row: Row) {
  if (!props.clickable) return
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    emit('rowClick', row)
  }
}
</script>

<template>
  <div class="min-w-0">
  <States :loading="loading && !rows.length" :error="!rows.length ? error : null" :empty="!loading && !error && !rows.length" :empty-title="emptyTitle" :empty-hint="emptyHint" @retry="emit('retry')">
    <template v-if="$slots.emptyAction" #action><slot name="emptyAction" /></template>
    <div class="tc-scroll overflow-x-auto rounded-lg border border-border" data-testid="data-table">
      <table class="w-full border-collapse text-[13px]">
        <caption class="sr-only">{{ caption }}</caption>
        <thead class="bg-surface-muted text-left text-xs text-muted">
          <tr>
            <th
              v-for="col in columns"
              :key="col.key"
              scope="col"
              :aria-sort="ariaSort(col)"
              class="border-b border-border px-3 py-2 font-medium whitespace-nowrap"
              :class="[col.align === 'right' ? 'text-right' : col.align === 'center' ? 'text-center' : '', col.hideOnMobile ? 'max-md:hidden' : '']"
              :style="col.width ? { width: col.width } : undefined"
            >
              <button
                v-if="col.sortable"
                type="button"
                class="inline-flex items-center gap-1 rounded hover:text-fg"
                :aria-label="t('table.sortBy', { column: col.label })"
                @click="toggleSort(col)"
              >
                {{ col.label }}
                <ArrowUp v-if="sortKey === col.key && sortDir === 1" class="size-3" aria-hidden="true" />
                <ArrowDown v-else-if="sortKey === col.key" class="size-3" aria-hidden="true" />
                <ArrowUpDown v-else class="size-3 opacity-50" aria-hidden="true" />
              </button>
              <template v-else>{{ col.label }}</template>
            </th>
            <th v-if="$slots.actions" scope="col" class="border-b border-border px-3 py-2 text-right font-medium">
              <span class="sr-only">{{ t('common.actions') }}</span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="row in sorted"
            :key="keyOf(row)"
            class="border-b border-border last:border-b-0"
            :class="[
              clickable ? 'cursor-pointer hover:bg-bg-hover focus-visible:bg-bg-hover' : '',
              selectedKey !== null && keyOf(row) === selectedKey ? 'bg-primary-soft' : '',
            ]"
            :tabindex="clickable ? 0 : undefined"
            :aria-selected="clickable ? keyOf(row) === selectedKey : undefined"
            @click="clickable && emit('rowClick', row)"
            @keydown="onRowKey($event, row)"
          >
            <td
              v-for="col in columns"
              :key="col.key"
              class="px-3 align-middle"
              :class="[dense ? 'py-1.5' : 'py-2.5', col.align === 'right' ? 'text-right tabular-nums' : col.align === 'center' ? 'text-center' : '', col.hideOnMobile ? 'max-md:hidden' : '']"
            >
              <slot :name="`cell-${col.key}`" :row="row" :value="valueOf(row, col)">{{ cellText(row, col) }}</slot>
            </td>
            <td v-if="$slots.actions" class="px-2 py-1 text-right whitespace-nowrap" @click.stop @keydown.stop>
              <slot name="actions" :row="row" />
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="error && rows.length" class="mt-2 text-[13px] text-danger" role="alert">{{ t('states.error') }}</div>
    <div v-if="hasMore" class="mt-3 flex justify-center">
      <Button size="sm" :loading="loadingMore" @click="emit('loadMore')">{{ t('common.loadMore') }}</Button>
    </div>
  </States>
  </div>
</template>
