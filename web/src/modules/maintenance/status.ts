import type { Maintenance } from '@/shared/api/types'
import { kindOf } from './units'

/**
 * One row of `GET /maintenance/status?deviceId=` →
 * `{deviceId, items:[{maintenanceId, name, type, start, period, currentValue, lastDue, nextDue, remaining, overdue, lastCompletion}]}`.
 */
export interface MaintenanceStatusRow {
  id: string
  maintenanceId: string
  name: string
  type: string
  current: number | null
  next: number | null
  remaining: number | null
  lastCompletedAt: string | null
  state: 'ok' | 'due' | 'overdue' | 'unknown'
}

function n(v: unknown): number | null {
  const x = typeof v === 'number' ? v : typeof v === 'string' && v.trim() ? Number(v) : NaN
  return Number.isFinite(x) ? x : null
}

/**
 * Overdue comes from the server; "due soon" = remaining within 10 % of the
 * period (same rule as the maintenance report's `dueSoon`). Without an
 * observed value the state is unknown.
 */
export function stateOf(raw: Record<string, unknown>, period?: number | null): MaintenanceStatusRow['state'] {
  if (raw.overdue === true) return 'overdue'
  if (raw.dueSoon === true) return 'due'
  const remaining = n(raw.remaining)
  if (remaining === null) return n(raw.currentValue ?? raw.current) === null ? 'unknown' : 'ok'
  if (remaining <= 0) return 'overdue'
  if (period && remaining <= period * 0.1) return 'due'
  return 'ok'
}

export function normalizeStatus(raw: unknown, items: Pick<Maintenance, 'id' | 'name' | 'type' | 'period'>[] = []): MaintenanceStatusRow[] {
  const list: Record<string, unknown>[] = Array.isArray(raw)
    ? raw
    : raw && typeof raw === 'object' && Array.isArray((raw as { items?: unknown }).items)
      ? (raw as { items: Record<string, unknown>[] }).items
      : []
  return list.map((r, i) => {
    const mid = String(r.maintenanceId ?? r.id ?? i)
    const item = items.find((x) => x.id === mid)
    const current = n(r.currentValue ?? r.current)
    // Without an observed value the server reports nextDue = start; hide it rather than show a misleading threshold.
    const next = current === null ? null : n(r.nextDue)
    const remaining = n(r.remaining) ?? (current !== null && next !== null ? next - current : null)
    const completion = r.lastCompletion as { completedAt?: string } | null | undefined
    return {
      id: `${mid}:${i}`,
      maintenanceId: mid,
      name: String(r.name ?? item?.name ?? mid),
      type: String(r.type ?? item?.type ?? ''),
      current,
      next,
      remaining,
      lastCompletedAt: completion?.completedAt ?? null,
      state: stateOf({ ...r, remaining }, n(r.period) ?? item?.period),
    }
  })
}

export const STATE_ORDER = { overdue: 0, due: 1, ok: 2, unknown: 3 } as const

export { kindOf }
