import type { Component } from 'vue'

export interface SelectOption<T = string> {
  value: T
  label: string
  disabled?: boolean
}

export interface Column<Row = Record<string, unknown>> {
  key: string
  label: string
  /** Sorts client-side by this accessor (or by `row[key]`). */
  sortable?: boolean
  sortValue?: (row: Row) => string | number | null | undefined
  /** Plain-text cell value; use the `cell-<key>` slot for rich content. */
  format?: (row: Row) => string
  align?: 'left' | 'right' | 'center'
  /** Hide below the md breakpoint. */
  hideOnMobile?: boolean
  width?: string
  /** Keeps the cell on one line (dates, names, codes); right-aligned columns never wrap. */
  nowrap?: boolean
}

export interface MenuAction {
  label: string
  icon?: Component
  onSelect: () => void
  danger?: boolean
  disabled?: boolean
  hidden?: boolean
}
