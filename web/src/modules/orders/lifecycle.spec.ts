import { describe, expect, it } from 'vitest'
import { isTerminal, nextStatuses, normalizeStatus, ORDER_STATUSES, statusKey, statusTone } from './lifecycle'

describe('order lifecycle (backend states)', () => {
  it('allows forward transitions, unassign and cancellation', () => {
    expect(nextStatuses('pending')).toEqual(['assigned', 'cancelled'])
    expect(nextStatuses('assigned')).toEqual(['in_progress', 'pending', 'cancelled'])
    expect(nextStatuses('in_progress')).toEqual(['completed', 'cancelled'])
  })
  it('hides device-requiring states for orders without a device', () => {
    expect(nextStatuses('pending', false)).toEqual(['cancelled'])
  })
  it('treats completed and cancelled as terminal', () => {
    expect(isTerminal('completed')).toBe(true)
    expect(isTerminal('cancelled')).toBe(true)
    expect(isTerminal('pending')).toBe(false)
  })
  it('normalises unknown values to pending and maps i18n keys', () => {
    expect(normalizeStatus(undefined)).toBe('pending')
    expect(normalizeStatus('bogus')).toBe('pending')
    expect(statusKey('in_progress')).toBe('inProgress')
    expect(statusKey('completed')).toBe('completed')
  })
  it('has a tone for every status and no self-transitions', () => {
    for (const s of ORDER_STATUSES) {
      expect(statusTone(s)).toBeTruthy()
      expect(nextStatuses(s)).not.toContain(s)
    }
  })
})
