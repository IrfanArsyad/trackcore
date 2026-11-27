<script setup lang="ts" generic="Row extends object">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowUp, ArrowUpDown, Rows3, Rows4 } from '@lucide/vue'
import type { Column } from './types'
import States from './States.vue'
import Button from './Button.vue'

/**
 * Accessible data table: semantic <table>, sortable headers with aria-sort,
 * sticky header inside a bounded scroll area (md+), row hover, optional zebra
 * striping, skeleton loading, integrated empty / error states, cursor
 * "load more" and an optional, remembered density toggle for large tables.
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
    striped?: boolean
    /** Bounded height with a sticky header on md+ screens (default on). */
    sticky?: boolean
    /** Shows a footer with the row count and a comfortable/compact toggle; the value is kept per `densityKey`. */
    densityToggle?: boolean
    densityKey?: string
  }>(),
  {
    rowKey: 'id' as never,
    loading: false,
    error: undefined,
    hasMore: false,
    loadingMore: false,
    selectedKey: null,
    sticky: true,
    densityKey: undefined,
  },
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

// ---- density (persisted per table when a key is given)
const storageKey = computed(() => (props.densityKey ? `tc.table.density.${props.densityKey}` : null))
function readDensity(): boolean | null {
  if (!storageKey.value) return null
  try {
    const v = localStorage.getItem(storageKey.value)
    return v === 'compact' ? true : v === 'comfortable' ? false : null
  } catch {
    return null
  }
}
const compactPref = ref<boolean | null>(readDensity())
const compact = computed(() => compactPref.value ?? !!props.dense)
watch(compactPref, (v) => {
  if (!storageKey.value || v === null) return
  try {
    localStorage.setItem(storageKey.value, v ? 'compact' : 'comfortable')
  } catch {
    /* storage unavailable */
  }
})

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
    return (
      String(va).localeCompare(String(vb), undefined, {
        numeric: true,
        sensitivity: 'base',
      }) * sortDir.value
    )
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

const alignCls = (col: Column<Row>) => (col.align === 'right' ? 'text-right' : col.align === 'center' ? 'text-center' : 'text-left')
const skeletonRows = [0, 1, 2, 3, 4]
const skeletonWidths = ['w-3/5', 'w-4/5', 'w-2/5', 'w-3/4', 'w-1/2']
const showSkeleton = computed(() => props.loading && !props.rows.length && !props.error)
</script>

<template>
  <div class="min-w-0">
    <States :loading="false" :error="!rows.length ? error : null" :empty="!loading && !error && !rows.length" :empty-title="emptyTitle" :empty-hint="emptyHint" @retry="emit('retry')">
      <template v-if="$slots.emptyAction" #action><slot name="emptyAction" /></template>
      <div class="overflow-hidden rounded-lg border border-border bg-surface shadow-xs" data-testid="data-table">
        <div class="tc-scroll overflow-auto" :class="sticky ? 'md:max-h-[max(24rem,calc(100dvh-12rem))]' : ''">
          <table class="w-full border-separate border-spacing-0 text-[13px]" :aria-busy="showSkeleton || undefined">
            <caption class="sr-only">{{ caption }}</caption>
            <thead class="text-xs text-muted">
              <tr>
                <th
                  v-for="col in columns"
                  :key="col.key"
                  scope="col"
                  :aria-sort="ariaSort(col)"
                  class="border-b border-border bg-surface-muted px-3 font-medium whitespace-nowrap"
                  :class="[alignCls(col), compact ? 'h-8' : 'h-9', col.hideOnMobile ? 'max-md:hidden' : '', sticky ? 'md:sticky md:top-0 md:z-[1]' : '', sortKey === col.key ? 'text-fg' : '']"
                  :style="col.width ? { width: col.width } : undefined"
                >
                  <button
                    v-if="col.sortable"
                    type="button"
                    class="group -mx-1 inline-flex items-center gap-1 rounded px-1 py-0.5 hover:bg-bg-hover hover:text-fg"
                    :class="col.align === 'right' ? 'flex-row-reverse' : ''"
                    :aria-label="t('table.sortBy', { column: col.label })"
                    @click="toggleSort(col)"
                  >
                    {{ col.label }}
                    <ArrowUp v-if="sortKey === col.key && sortDir === 1" class="size-3 text-primary-text" aria-hidden="true" />
                    <ArrowDown v-else-if="sortKey === col.key" class="size-3 text-primary-text" aria-hidden="true" />
                    <ArrowUpDown v-else class="size-3 opacity-40 group-hover:opacity-80" aria-hidden="true" />
                  </button>
                  <template v-else>{{ col.label }}</template>
                </th>
                <th v-if="$slots.actions" scope="col" class="border-b border-border bg-surface-muted px-3 text-right font-medium" :class="sticky ? 'md:sticky md:top-0 md:z-[1]' : ''">
                  <span class="sr-only">{{ t('common.actions') }}</span>
                </th>
              </tr>
            </thead>
            <tbody v-if="showSkeleton">
              <tr v-for="i in skeletonRows" :key="`sk-${i}`" aria-hidden="true">
                <td v-for="(col, ci) in columns" :key="col.key" class="border-b border-border px-3" :class="[compact ? 'h-9' : 'h-11', col.hideOnMobile ? 'max-md:hidden' : '']">
                  <span class="tc-skeleton block h-3" :class="[skeletonWidths[(i + ci) % skeletonWidths.length], col.align === 'right' ? 'ml-auto' : '']" />
                </td>
                <td v-if="$slots.actions" class="border-b border-border px-3" />
              </tr>
            </tbody>
            <tbody v-else>
              <tr
                v-for="(row, ri) in sorted"
                :key="keyOf(row)"
                class="group/row transition-colors duration-100"
                :class="[
                  selectedKey !== null && keyOf(row) === selectedKey ? 'bg-primary-soft' : [striped && ri % 2 === 1 ? 'bg-surface-muted' : '', 'hover:bg-neutral-soft focus-visible:bg-neutral-soft'],
                  clickable ? 'cursor-pointer' : '',
                ]"
                :tabindex="clickable ? 0 : undefined"
                :aria-selected="clickable ? keyOf(row) === selectedKey : undefined"
                @click="clickable && emit('rowClick', row)"
                @keydown="onRowKey($event, row)"
              >
                <td
                  v-for="col in columns"
                  :key="col.key"
                  class="border-b border-border px-3 align-middle [tr:last-child>&]:border-b-0"
                  :class="[
                    compact ? 'py-1.5' : 'py-2.5',
                    alignCls(col),
                    col.align === 'right' ? 'tabular-nums whitespace-nowrap' : col.nowrap ? 'whitespace-nowrap' : '',
                    col.hideOnMobile ? 'max-md:hidden' : '',
                  ]"
                >
                  <slot :name="`cell-${col.key}`" :row="row" :value="valueOf(row, col)">{{ cellText(row, col) }}</slot>
                </td>
                <td v-if="$slots.actions" class="border-b border-border px-2 py-1 text-right whitespace-nowrap [tr:last-child>&]:border-b-0" @click.stop @keydown.stop>
                  <slot name="actions" :row="row" />
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="densityToggle && !showSkeleton" class="flex items-center justify-between gap-3 border-t border-border bg-surface-muted px-3 py-1.5 text-xs text-muted">
          <span class="tabular-nums" data-testid="table-row-count">{{ t('table.rowCount', { count: rows.length }, rows.length) }}</span>
          <div class="inline-flex rounded-md border border-border bg-surface p-0.5" role="group" :aria-label="t('table.density')">
            <button
              type="button"
              class="inline-flex size-6 items-center justify-center rounded"
              :class="!compact ? 'bg-neutral-soft text-fg' : 'text-muted hover:text-fg'"
              :aria-pressed="!compact"
              :aria-label="t('table.comfortable')"
              :title="t('table.comfortable')"
              data-testid="density-comfortable"
              @click="compactPref = false"
            >
              <Rows3 class="size-3.5" aria-hidden="true" />
            </button>
            <button
              type="button"
              class="inline-flex size-6 items-center justify-center rounded"
              :class="compact ? 'bg-neutral-soft text-fg' : 'text-muted hover:text-fg'"
              :aria-pressed="compact"
              :aria-label="t('table.compact')"
              :title="t('table.compact')"
              data-testid="density-compact"
              @click="compactPref = true"
            >
              <Rows4 class="size-3.5" aria-hidden="true" />
            </button>
          </div>
        </div>
      </div>
      <div v-if="showSkeleton" class="sr-only" role="status" aria-live="polite">
        {{ t('states.loading') }}
      </div>
      <div v-if="error && rows.length" class="mt-2 text-[13px] text-danger" role="alert">
        {{ t('states.error') }}
      </div>
      <div v-if="hasMore" class="mt-3 flex justify-center">
        <Button size="sm" :loading="loadingMore" @click="emit('loadMore')">{{ t('common.loadMore') }}</Button>
      </div>
    </States>
  </div>
</template>
