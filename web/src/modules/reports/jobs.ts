/** Maps job statuses (`queued | running | done | failed`) to three UI states. */
export function jobState(status: string | null | undefined): 'pending' | 'done' | 'failed' {
  const s = (status ?? '').toLowerCase()
  if (['done', 'completed', 'complete', 'succeeded', 'success', 'finished', 'ready'].includes(s)) return 'done'
  if (['failed', 'error', 'cancelled', 'canceled', 'expired'].includes(s)) return 'failed'
  return 'pending'
}

/** Parses a comma/semicolon/whitespace separated recipient list. */
export function parseRecipients(v: unknown): string[] {
  if (Array.isArray(v)) return v.map(String).map((s) => s.trim()).filter(Boolean)
  return String(v ?? '')
    .split(/[,;\s]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

export function invalidRecipients(list: string[]): string[] {
  return list.filter((e) => !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(e))
}
