import { ApiError } from '@/shared/api/client'
import type { ImportReport, ImportRow } from '@/shared/api/types'
import { errorMessage, localizeFieldMessage } from '@/shared/composables/errors'

/** CSV columns accepted by `POST /devices/import` (internal/modules/devices/import.go). */
export const DEVICE_CSV_HEADER = ['uniqueId', 'name', 'groupId', 'phone', 'model', 'contact', 'category', 'disabled', 'expirationTime', 'attributes'] as const

export interface ImportSummary {
  total: number
  created: number
  updated: number
  unchanged: number
  errors: number
  /** True when at least one row would be written. */
  hasChanges: boolean
}

export function summarizeImport(r: ImportReport | null | undefined): ImportSummary {
  const rows = r?.rows ?? []
  const count = (s: ImportRow['status']) => rows.filter((x) => x.status === s).length
  const created = r?.created ?? count('created')
  const updated = r?.updated ?? count('updated')
  const errors = r?.errors ?? count('error')
  const unchanged = r?.unchanged ?? count('unchanged')
  return { total: rows.length, created, updated, unchanged, errors, hasChanges: created + updated > 0 }
}

/**
 * Localised diagnostic of an import row. Field errors keep the CSV column
 * name (it is the header the user typed) and localise the message through
 * the field rules; other failures go through the API error rules by code
 * (e.g. `conflict` duplicate identifier, `quota_exceeded` device limit).
 * Older servers without `code` fall back to the English message.
 */
export function importRowMessage(r: ImportRow): string {
  if (r.status !== 'error') return r.message ?? ''
  if (r.fields?.length) return r.fields.map((f) => `${f.field}: ${localizeFieldMessage(f.message, f.field)}`).join('; ')
  if (r.code) return errorMessage(new ApiError(0, r.code, r.message ?? '', undefined, r.details))
  return r.message ?? ''
}

/** Error rows first, then by row number. */
export function sortImportRows(rows: ImportRow[]): ImportRow[] {
  return [...rows].sort((a, b) => Number(b.status === 'error') - Number(a.status === 'error') || a.row - b.row)
}

/** Client-side pre-check: header present and contains `uniqueId`. */
export function checkCsvHeader(text: string): { ok: boolean; columns: string[]; unknown: string[] } {
  const first = text.replace(/^﻿/, '').split(/\r?\n/, 1)[0] ?? ''
  const columns = first
    .split(',')
    .map((c) => c.trim().replace(/^"|"$/g, ''))
    .filter(Boolean)
  const known = new Set<string>(DEVICE_CSV_HEADER)
  return { ok: columns.includes('uniqueId'), columns, unknown: columns.filter((c) => !known.has(c)) }
}

export function csvTemplate(): string {
  return `${DEVICE_CSV_HEADER.join(',')}\n860000000000001,Vehicle 1,,,,,car,false,,{}\n`
}
