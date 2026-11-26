import type { Column } from '@/shared/ui/types'

/** RFC 4180 field escaping; neutralises spreadsheet formula injection. */
export function csvField(v: unknown): string {
  let s = v === null || v === undefined ? '' : String(v)
  if (/^[=+\-@\t\r]/.test(s)) s = `'${s}`
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

/**
 * Builds CSV text from table rows using the same column labels/formatters
 * as the on-screen table (what you see is what you export).
 */
export function toCsv<Row>(rows: Row[], columns: Column<Row>[]): string {
  const head = columns.map((c) => csvField(c.label)).join(',')
  const body = rows.map((r) =>
    columns
      .map((c) => {
        if (c.format) return csvField(c.format(r))
        const v = (r as Record<string, unknown>)[c.key]
        return csvField(typeof v === 'object' && v !== null ? JSON.stringify(v) : v)
      })
      .join(','),
  )
  return '﻿' + [head, ...body].join('\r\n') + '\r\n'
}
