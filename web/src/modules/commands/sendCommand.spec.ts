import { describe, expect, it } from 'vitest'
import { ApiError } from '@/shared/api/client'
import { CANCELLABLE_STATES, classifySendError, fingerprint, IdempotencyKeys, isAwaitingApproval, normalizeTypes, paramAttributes, stateTone, unsafeReasons, type SendCommandBody } from './sendCommand'

const body = (over: Partial<SendCommandBody> = {}): SendCommandBody => ({ deviceId: 'd1', type: 'engineStop', attributes: {}, channel: 'auto', ...over })

describe('IdempotencyKeys', () => {
  it('reuses the same key for retries of an identical payload', () => {
    let n = 0
    const keys = new IdempotencyKeys(() => `k${++n}`)
    const first = keys.keyFor(body())
    expect(keys.keyFor(body())).toBe(first)
    expect(keys.keyFor(body({ attributes: {} }))).toBe(first)
    expect(first).toBe('k1')
  })
  it('creates a new key when the payload changes after an attempt', () => {
    let n = 0
    const keys = new IdempotencyKeys(() => `k${++n}`)
    const a = keys.keyFor(body())
    const b = keys.keyFor(body({ type: 'engineResume' }))
    expect(b).not.toBe(a)
    expect(keys.keyFor(body({ type: 'engineResume' }))).toBe(b)
  })
  it('creates a new key after reset (successful send)', () => {
    let n = 0
    const keys = new IdempotencyKeys(() => `k${++n}`)
    const a = keys.keyFor(body())
    keys.reset()
    expect(keys.keyFor(body())).not.toBe(a)
  })
  it('fingerprints independently of key order', () => {
    expect(fingerprint(body({ attributes: { a: 1, b: 2 } }))).toBe(fingerprint(body({ attributes: { b: 2, a: 1 } })))
  })
})

describe('classifySendError', () => {
  it('detects safe-state failures (409 unsafe_state with details.reasons)', () => {
    const e = new ApiError(409, 'unsafe_state', 'command rejected: device is not in a verified safe state', 'r', { commandId: 'c1', reasons: ['speed 12.0 m/s exceeds 1.0 m/s'] })
    expect(classifySendError(e)).toBe('unsafe')
    expect(unsafeReasons(e)).toEqual(['speed 12.0 m/s exceeds 1.0 m/s'])
    expect(classifySendError(new ApiError(409, 'conflict', 'Idempotency-Key was already used for a different request'))).toBe('other')
  })
  it('detects retryable, forbidden, validation and other errors', () => {
    expect(classifySendError(new ApiError(503, 'unavailable', 'x'))).toBe('retryable')
    expect(classifySendError(new ApiError(0, 'network', 'x'))).toBe('retryable')
    expect(classifySendError(new ApiError(403, 'forbidden', 'x'))).toBe('forbidden')
    expect(classifySendError(new ApiError(422, 'validation_failed', 'x'))).toBe('validation')
    expect(classifySendError(new Error('boom'))).toBe('other')
  })
})

describe('helpers', () => {
  it('normalizes real command types (attribute specs become parameters)', () => {
    expect(
      normalizeTypes({
        items: [
          { type: 'custom', attributes: [{ key: 'data', type: 'string', required: true, maxLength: 512 }], risky: true, retryable: false },
          { type: 'engineStop', attributes: [], risky: true, retryable: false },
          3,
        ],
      }),
    ).toEqual([
      { type: 'custom', risky: true, parameters: [{ key: 'data', type: 'string', required: true, maxLength: 512 }] },
      { type: 'engineStop', risky: true, parameters: [] },
    ])
    expect(normalizeTypes(null)).toEqual([])
  })
  it('builds typed parameter attributes', () => {
    expect(
      paramAttributes(
        [
          { key: 'frequency', type: 'number' },
          { key: 'enable', type: 'boolean' },
          { key: 'phone' },
          { key: 'unused' },
        ],
        { frequency: '30', enable: 'true', phone: '+62', unused: '' },
      ),
    ).toEqual({ frequency: 30, enable: true, phone: '+62' })
  })
  it('maps lifecycle states to tones, approval and cancellability', () => {
    expect(stateTone('acknowledged')).toBe('success')
    expect(stateTone('result')).toBe('success')
    expect(stateTone('timeout')).toBe('danger')
    expect(stateTone('pending_approval')).toBe('warning')
    expect(stateTone('dispatched')).toBe('info')
    expect(isAwaitingApproval({ state: 'pending_approval' })).toBe(true)
    expect(isAwaitingApproval({ state: 'authorized' })).toBe(false)
    expect([...CANCELLABLE_STATES].sort()).toEqual(['authorized', 'pending_approval', 'queued'])
  })
  it('truncates integer parameters', () => {
    expect(paramAttributes([{ key: 'n', type: 'number', integer: true }], { n: '7.9' })).toEqual({ n: 7 })
  })
})
