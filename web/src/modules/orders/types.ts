/** One `GET /orders/{id}/history` entry (internal/modules/orders). */
export interface OrderHistoryEntry {
  id: number
  orderId: string
  occurredAt: string
  actorId?: string | null
  /** create | update | assign | unassign | transition */
  action: string
  fromStatus?: string | null
  toStatus?: string | null
  deviceId?: string | null
  note?: string
}
