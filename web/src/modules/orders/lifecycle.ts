/**
 * Order lifecycle of the orders module (internal/modules/orders/WIRING.md):
 *
 *   pending → assigned → in_progress → completed
 *     ↘ cancelled (from any non-terminal state); assigned → pending (unassign)
 *
 * `assigned` / `in_progress` require an assigned device; setting a device on a
 * pending order assigns it. Terminal orders (completed, cancelled) are
 * immutable. The server stays the authority (409 with `details.allowed`).
 */
export const ORDER_STATUSES = ['pending', 'assigned', 'in_progress', 'completed', 'cancelled'] as const
export type OrderStatus = (typeof ORDER_STATUSES)[number]

const NEXT: Record<OrderStatus, OrderStatus[]> = {
  pending: ['assigned', 'cancelled'],
  assigned: ['in_progress', 'pending', 'cancelled'],
  in_progress: ['completed', 'cancelled'],
  completed: [],
  cancelled: [],
}

export function normalizeStatus(s: string | null | undefined): OrderStatus {
  const v = (s ?? '').trim()
  return (ORDER_STATUSES as readonly string[]).includes(v) ? (v as OrderStatus) : 'pending'
}

/** i18n key segment for a status (`orders.statuses.<key>`). */
export function statusKey(s: string | null | undefined): string {
  return normalizeStatus(s) === 'in_progress' ? 'inProgress' : normalizeStatus(s)
}

/** Next statuses; `assigned`/`in_progress` need a device on the order. */
export function nextStatuses(current: string | null | undefined, hasDevice = true): OrderStatus[] {
  return NEXT[normalizeStatus(current)].filter((s) => hasDevice || (s !== 'assigned' && s !== 'in_progress'))
}

export function isTerminal(s: string | null | undefined): boolean {
  return NEXT[normalizeStatus(s)].length === 0
}

export function statusTone(s: string | null | undefined): 'neutral' | 'info' | 'warning' | 'success' | 'danger' {
  switch (normalizeStatus(s)) {
    case 'assigned':
      return 'info'
    case 'in_progress':
      return 'warning'
    case 'completed':
      return 'success'
    case 'cancelled':
      return 'danger'
    default:
      return 'neutral'
  }
}
