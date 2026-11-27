import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { Device, Position } from '@/shared/api/types'
import { isNewer, useTracking } from './store'

const dev = (id: string): Device => ({ id, name: id, uniqueId: id, status: 'online', disabled: false, attributes: {} })
const pos = (deviceId: string, id: number, fix: string, speed = 0): Position => ({
  id,
  deviceId,
  serverTime: fix,
  deviceTime: fix,
  fixTime: fix,
  valid: true,
  latitude: 0,
  longitude: 0,
  altitude: 0,
  speed,
  course: 0,
  accuracy: 0,
  attributes: {},
})

beforeEach(() => setActivePinia(createPinia()))

describe('isNewer', () => {
  it('orders by fix time then id', () => {
    expect(isNewer(pos('a', 2, '2026-01-01T00:00:01Z'), pos('a', 1, '2026-01-01T00:00:00Z'))).toBe(true)
    expect(isNewer(pos('a', 1, '2026-01-01T00:00:00Z'), pos('a', 2, '2026-01-01T00:00:01Z'))).toBe(false)
    expect(isNewer(pos('a', 3, '2026-01-01T00:00:00Z'), pos('a', 2, '2026-01-01T00:00:00Z'))).toBe(true)
    expect(isNewer(pos('a', 1, 'x'), undefined)).toBe(true)
  })
})

describe('tracking store', () => {
  function setup() {
    const s = useTracking()
    const frames: (() => void)[] = []
    s._setScheduler((cb) => frames.push(cb))
    // serverTime aligns the staleness clock with the fixture fixes
    s.applySnapshot([dev('a'), dev('b')], [pos('a', 1, '2026-01-01T00:00:00Z'), pos('zzz', 9, '2026-01-01T00:00:00Z')], '2026-01-01T00:00:30Z')
    return { s, frames, run: () => frames.splice(0).forEach((f) => f()) }
  }

  it('ignores positions of unknown devices in snapshots', () => {
    const { s } = setup()
    expect(s.positions.size).toBe(1)
    expect(s.counts.total).toBe(2)
  })

  it('batches deltas into one flush per frame and bumps version once', () => {
    const { s, frames, run } = setup()
    const v0 = s.version
    s.applyDelta({ type: 'delta', seq: 2, positions: [pos('a', 2, '2026-01-01T00:00:05Z', 10)] })
    s.applyDelta({ type: 'delta', seq: 3, positions: [pos('b', 3, '2026-01-01T00:00:05Z', 1)] })
    expect(s.version).toBe(v0)
    expect(frames.length).toBe(2)
    run()
    expect(s.position('a')?.speed).toBe(10)
    expect(s.position('b')?.speed).toBe(1)
    expect(s.version).toBe(v0 + 1)
    expect(s.counts.moving).toBe(2)
  })

  it('never rewinds live state with late positions', () => {
    const { s, run } = setup()
    s.applyDelta({ type: 'delta', seq: 2, positions: [pos('a', 5, '2026-01-01T00:10:00Z', 5)] })
    run()
    s.applyDelta({ type: 'delta', seq: 3, positions: [pos('a', 4, '2026-01-01T00:05:00Z', 99)] })
    run()
    expect(s.position('a')?.id).toBe(5)
  })

  it('never counts offline or outdated positions as moving; staleAfter comes from the snapshot', () => {
    const s = useTracking()
    const fix = '2026-01-01T00:00:00Z'
    s.applySnapshot(
      [dev('a'), dev('b'), { ...dev('c'), status: 'offline' }, dev('d')],
      [pos('a', 1, fix, 20), pos('b', 2, '2025-12-31T21:00:00Z', 20), pos('c', 3, fix, 20)],
      '2026-01-01T00:01:00Z',
      300,
    )
    expect(s.staleAfterMs).toBe(300_000)
    // a: current and moving; b: online but 3 h old → stale; c: offline at speed; d: no position
    expect(s.counts).toMatchObject({ moving: 1, stale: 1, offline: 1, noPosition: 1, idle: 0, stationary: 0 })
  })

  it('applies device upserts and removals and notifies listeners', () => {
    const { s, run } = setup()
    const events: string[] = []
    const notes: string[] = []
    s.onEvent((e) => events.push(e.type))
    s.onNotification((n) => notes.push(n.title))
    s.applyDelta({
      type: 'delta',
      seq: 2,
      devices: [{ ...dev('c'), name: 'Charlie' }],
      removedDeviceIds: ['b'],
      events: [{ id: 'e', deviceId: 'a', type: 'alarm', eventTime: '2026-01-01T00:00:00Z', attributes: {} }],
      notifications: [{ type: 'alarm', title: 'SOS', message: 'm' }],
    })
    run()
    expect(s.device('c')?.name).toBe('Charlie')
    expect(s.device('b')).toBeUndefined()
    expect(events).toEqual(['alarm'])
    expect(notes).toEqual(['SOS'])
    expect(s.recentEvents).toHaveLength(1)
  })
})
