import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { backoffDelay, TrackingSocket, type DeltaMessage, type SnapshotMessage, type SocketStatus, type WebSocketLike } from './trackingSocket'

class FakeSocket implements WebSocketLike {
  readyState = 0
  sent: string[] = []
  closed: { code?: number } | null = null
  onopen: ((ev: unknown) => void) | null = null
  onclose: ((ev: { code: number; reason?: string }) => void) | null = null
  onmessage: ((ev: { data: unknown }) => void) | null = null
  onerror: ((ev: unknown) => void) | null = null
  send(d: string) {
    this.sent.push(d)
  }
  close(code?: number) {
    this.closed = { code }
    this.readyState = 3
  }
  open() {
    this.readyState = 1
    this.onopen?.({})
  }
  msg(m: unknown) {
    this.onmessage?.({ data: JSON.stringify(m) })
  }
  drop(code = 1006) {
    this.readyState = 3
    this.onclose?.({ code })
  }
}

function make() {
  const sockets: FakeSocket[] = []
  const snapshots: SnapshotMessage[] = []
  const deltas: DeltaMessage[] = []
  const statuses: SocketStatus[] = []
  const gaps: [number, number][] = []
  const onUnauthorized = vi.fn()
  const ts = new TrackingSocket({
    url: 'ws://test/ws/v1/tracking',
    createSocket: () => {
      const s = new FakeSocket()
      sockets.push(s)
      return s
    },
    onSnapshot: (m) => snapshots.push(m),
    onDelta: (m) => deltas.push(m),
    onStatus: (s) => statuses.push(s),
    onGap: (a, b) => gaps.push([a, b]),
    onUnauthorized,
    backoff: { initialMs: 1000, maxMs: 8000, factor: 2, jitter: 0 },
  })
  return { ts, sockets, snapshots, deltas, statuses, gaps, onUnauthorized }
}

const snap = (seq: number) => ({ type: 'snapshot', seq, devices: [{ id: 'd1' }], positions: [] })
const delta = (seq: number) => ({ type: 'delta', seq, positions: [{ deviceId: 'd1', id: seq }] })

describe('TrackingSocket', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('applies the snapshot then sequenced deltas', () => {
    const h = make()
    h.ts.start()
    const s = h.sockets[0]
    s.open()
    expect(h.ts.status).toBe('syncing')
    s.msg(snap(10))
    s.msg(delta(11))
    s.msg(delta(12))
    expect(h.snapshots).toHaveLength(1)
    expect(h.deltas.map((d) => d.seq)).toEqual([11, 12])
    expect(h.ts.status).toBe('live')
    expect(h.ts.seq).toBe(12)
  })

  it('ignores deltas before the first snapshot and duplicates', () => {
    const h = make()
    h.ts.start()
    const s = h.sockets[0]
    s.open()
    s.msg(delta(1))
    s.msg(snap(5))
    s.msg(delta(6))
    s.msg(delta(6))
    s.msg(delta(4))
    expect(h.deltas.map((d) => d.seq)).toEqual([6])
  })

  it('requests a resync on a sequence gap and drops deltas until the next snapshot', () => {
    const h = make()
    h.ts.start()
    const s = h.sockets[0]
    s.open()
    s.msg(snap(1))
    s.msg(delta(2))
    s.msg(delta(4)) // gap: 3 missing
    expect(h.gaps).toEqual([[3, 4]])
    expect(s.sent.map((x) => JSON.parse(x))).toEqual([{ type: 'resync' }])
    expect(h.ts.status).toBe('syncing')
    s.msg(delta(5))
    expect(h.deltas.map((d) => d.seq)).toEqual([2])
    s.msg(snap(20))
    s.msg(delta(21))
    expect(h.deltas.map((d) => d.seq)).toEqual([2, 21])
    expect(h.snapshots).toHaveLength(2)
  })

  it('reconnects with exponential backoff and starts from a fresh snapshot', () => {
    const h = make()
    h.ts.start()
    h.sockets[0].open()
    h.sockets[0].msg(snap(1))
    h.sockets[0].drop()
    expect(h.ts.status).toBe('reconnecting')
    vi.advanceTimersByTime(999)
    expect(h.sockets).toHaveLength(1)
    vi.advanceTimersByTime(1)
    expect(h.sockets).toHaveLength(2)
    // fails again before opening → next delay doubles
    h.sockets[1].drop()
    vi.advanceTimersByTime(1999)
    expect(h.sockets).toHaveLength(2)
    vi.advanceTimersByTime(1)
    expect(h.sockets).toHaveLength(3)
    h.sockets[2].open()
    h.sockets[2].msg(delta(2)) // no snapshot yet on the new connection → ignored
    expect(h.deltas).toHaveLength(0)
    h.sockets[2].msg(snap(50))
    expect(h.ts.status).toBe('live')
    // after a successful snapshot the backoff resets
    h.sockets[2].drop()
    vi.advanceTimersByTime(1000)
    expect(h.sockets).toHaveLength(4)
  })

  it('stops reconnecting on authentication close codes', () => {
    const h = make()
    h.ts.start()
    h.sockets[0].open()
    h.sockets[0].drop(4401)
    expect(h.ts.status).toBe('unauthorized')
    expect(h.onUnauthorized).toHaveBeenCalled()
    vi.advanceTimersByTime(60_000)
    expect(h.sockets).toHaveLength(1)
  })

  it('stop() closes the socket and cancels pending reconnects', () => {
    const h = make()
    h.ts.start()
    h.sockets[0].drop()
    h.ts.stop()
    vi.advanceTimersByTime(60_000)
    expect(h.sockets).toHaveLength(1)
    expect(h.ts.status).toBe('closed')
  })

  it('treats pong and other control frames as consuming a sequence number', () => {
    const h = make()
    h.ts.start()
    const s = h.sockets[0]
    s.open()
    s.msg(snap(1))
    h.ts.ping()
    s.msg({ type: 'pong', seq: 2 })
    s.msg(delta(3))
    expect(h.gaps).toEqual([])
    expect(h.deltas.map((d) => d.seq)).toEqual([3])
    expect(s.sent.map((x) => JSON.parse(x))).toEqual([{ type: 'ping' }])
  })

  it('resyncs when the server reports resync-required (queue overflow)', () => {
    const h = make()
    h.ts.start()
    const s = h.sockets[0]
    s.open()
    s.msg(snap(1))
    s.msg({ type: 'resync-required', seq: 2, reason: 'overflow' })
    expect(s.sent.map((x) => JSON.parse(x))).toEqual([{ type: 'resync' }])
    s.msg(delta(3))
    expect(h.deltas).toHaveLength(0)
    s.msg(snap(4))
    s.msg(delta(5))
    expect(h.deltas.map((d) => d.seq)).toEqual([5])
  })

  it('answers a server ping with an unsequenced pong', () => {
    const h = make()
    h.ts.start()
    const s = h.sockets[0]
    s.open()
    s.msg(snap(1))
    s.msg({ type: 'ping' })
    expect(s.sent.map((x) => JSON.parse(x))).toEqual([{ type: 'pong' }])
    s.msg(delta(2))
    expect(h.deltas.map((d) => d.seq)).toEqual([2])
  })

  it('ignores malformed frames', () => {
    const h = make()
    h.ts.start()
    h.sockets[0].open()
    h.sockets[0].onmessage?.({ data: '{not json' })
    h.sockets[0].msg({ type: 'unknown' })
    expect(h.snapshots).toHaveLength(0)
    expect(h.deltas).toHaveLength(0)
  })
})

describe('backoffDelay', () => {
  it('grows exponentially, caps at max and applies jitter', () => {
    const o = { initialMs: 1000, maxMs: 30000, factor: 2, jitter: 0.25 }
    expect(backoffDelay(0, o, () => 0.5)).toBe(1000)
    expect(backoffDelay(3, o, () => 0.5)).toBe(8000)
    expect(backoffDelay(10, o, () => 0.5)).toBe(30000)
    expect(backoffDelay(0, o, () => 0)).toBe(750)
    expect(backoffDelay(0, o, () => 1)).toBe(1250)
  })
})
