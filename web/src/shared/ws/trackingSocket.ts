import type { CommandUpdate, Device, Event, Position, WebNotification } from '@/shared/api/types'

/**
 * Client for `WS /ws/v1/tracking` (TC-07-002 / TC-28-014).
 *
 * Protocol (internal/modules/tracking/WIRING.md): the server sends
 * `{"type":"snapshot","seq",devices,positions}` and then sequenced frames —
 * `delta`, and control frames `pong` (reply to a client `ping`) and
 * `resync-required` — every one of them consumes the next `seq`. When a gap
 * is detected, or the server sends `resync-required`, the client sends
 * `{"type":"resync"}` and drops frames until the next snapshot. Closed
 * sockets reconnect with exponential backoff + jitter; every new connection
 * starts with a fresh snapshot.
 */

export interface SnapshotMessage {
  type: 'snapshot'
  seq: number
  devices: Device[]
  positions: Position[]
  serverTime?: string
  /** Seconds after which a fix is stale (tracking.offlineTimeout). */
  staleAfter?: number
}

export interface DeltaMessage {
  type: 'delta'
  seq: number
  positions?: Position[]
  devices?: Device[]
  /** Device ids removed from the caller's visible set (permission change / delete). */
  removedDevices?: string[]
  /** @deprecated older name of `removedDevices`. */
  removedDeviceIds?: string[]
  /** Trip window updates (`trips.updated`). */
  trips?: unknown[]
  events?: Event[]
  commands?: CommandUpdate[]
  notifications?: WebNotification[]
}

export type SocketStatus = 'idle' | 'connecting' | 'syncing' | 'live' | 'reconnecting' | 'closed' | 'unauthorized'

/** Minimal WebSocket surface so tests can inject a fake. */
export interface WebSocketLike {
  readyState: number
  send(data: string): void
  close(code?: number, reason?: string): void
  onopen: ((ev: unknown) => void) | null
  onclose: ((ev: { code: number; reason?: string; wasClean?: boolean }) => void) | null
  onmessage: ((ev: { data: unknown }) => void) | null
  onerror: ((ev: unknown) => void) | null
}

export interface BackoffOptions {
  initialMs: number
  maxMs: number
  factor: number
  /** 0..1 proportional jitter. */
  jitter: number
}

export interface TrackingSocketOptions {
  url?: string
  createSocket?: (url: string) => WebSocketLike
  onSnapshot: (msg: SnapshotMessage) => void
  onDelta: (msg: DeltaMessage) => void
  onStatus?: (status: SocketStatus) => void
  onGap?: (expected: number, got: number) => void
  onUnauthorized?: () => void
  backoff?: Partial<BackoffOptions>
  random?: () => number
}

/** Close codes after which reconnecting is pointless (auth/permission). */
export const AUTH_CLOSE_CODES = new Set([1008, 4001, 4401, 4403])

const OPEN = 1

export function defaultTrackingUrl(loc: { protocol: string; host: string } = window.location): string {
  const proto = loc.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${loc.host}/ws/v1/tracking`
}

export function backoffDelay(attempt: number, o: BackoffOptions, random: () => number = Math.random): number {
  const base = Math.min(o.maxMs, o.initialMs * Math.pow(o.factor, Math.max(0, attempt)))
  const spread = base * o.jitter
  return Math.max(0, Math.round(base - spread + random() * spread * 2))
}

export class TrackingSocket {
  private ws: WebSocketLike | null = null
  private readonly opts: TrackingSocketOptions
  private readonly backoff: BackoffOptions
  private attempt = 0
  private timer: ReturnType<typeof setTimeout> | null = null
  private stopped = true
  private lastSeq: number | null = null
  private awaitingSnapshot = true
  private _status: SocketStatus = 'idle'

  constructor(opts: TrackingSocketOptions) {
    this.opts = opts
    this.backoff = { initialMs: 1000, maxMs: 30000, factor: 2, jitter: 0.25, ...opts.backoff }
  }

  get status(): SocketStatus {
    return this._status
  }
  get seq(): number | null {
    return this.lastSeq
  }

  start(): void {
    if (!this.stopped) return
    this.stopped = false
    this.attempt = 0
    this.connect()
  }

  stop(): void {
    this.stopped = true
    this.clearTimer()
    const ws = this.ws
    this.ws = null
    if (ws) {
      ws.onclose = null
      ws.onmessage = null
      ws.onerror = null
      ws.onopen = null
      try {
        ws.close(1000, 'client closed')
      } catch {
        /* ignore */
      }
    }
    this.setStatus('closed')
  }

  /** Asks the server for a fresh snapshot (used after gaps or manual refresh). */
  resync(): void {
    this.awaitingSnapshot = true
    if (this.ws && this.ws.readyState === OPEN) {
      this.ws.send(JSON.stringify({ type: 'resync' }))
      this.setStatus('syncing')
    }
  }

  /** Reconnects immediately (e.g. browser came back online). */
  reconnectNow(): void {
    if (this.stopped) return
    if (this.ws && this.ws.readyState === OPEN) return
    this.clearTimer()
    this.connect()
  }

  private setStatus(s: SocketStatus): void {
    if (this._status === s) return
    this._status = s
    this.opts.onStatus?.(s)
  }

  private clearTimer(): void {
    if (this.timer) {
      clearTimeout(this.timer)
      this.timer = null
    }
  }

  private connect(): void {
    if (this.stopped) return
    const url = this.opts.url ?? defaultTrackingUrl()
    const factory = this.opts.createSocket ?? ((u: string) => new WebSocket(u) as unknown as WebSocketLike)
    this.awaitingSnapshot = true
    this.setStatus(this.attempt === 0 ? 'connecting' : 'reconnecting')
    let ws: WebSocketLike
    try {
      ws = factory(url)
    } catch {
      this.scheduleReconnect()
      return
    }
    this.ws = ws
    ws.onopen = () => {
      if (this.ws !== ws) return
      this.setStatus('syncing')
    }
    ws.onmessage = (ev) => {
      if (this.ws !== ws) return
      this.handleMessage(ev.data)
    }
    ws.onerror = () => {
      /* close follows */
    }
    ws.onclose = (ev) => {
      if (this.ws !== ws) return
      this.ws = null
      if (this.stopped) return
      if (AUTH_CLOSE_CODES.has(ev.code)) {
        this.stopped = true
        this.setStatus('unauthorized')
        this.opts.onUnauthorized?.()
        return
      }
      this.scheduleReconnect()
    }
  }

  private scheduleReconnect(): void {
    if (this.stopped) return
    this.clearTimer()
    const delay = backoffDelay(this.attempt, this.backoff, this.opts.random)
    this.attempt++
    this.setStatus('reconnecting')
    this.timer = setTimeout(() => {
      this.timer = null
      this.connect()
    }, delay)
  }

  private handleMessage(data: unknown): void {
    let msg: { type?: string; seq?: number } & Record<string, unknown>
    try {
      msg = typeof data === 'string' ? JSON.parse(data) : (data as typeof msg)
    } catch {
      return
    }
    if (!msg || typeof msg !== 'object') return
    if (msg.type === 'snapshot') {
      this.lastSeq = typeof msg.seq === 'number' ? msg.seq : null
      this.awaitingSnapshot = false
      this.attempt = 0
      this.opts.onSnapshot({
        type: 'snapshot',
        seq: msg.seq ?? 0,
        devices: (msg.devices as Device[]) ?? [],
        positions: (msg.positions as Position[]) ?? [],
        serverTime: msg.serverTime as string | undefined,
        staleAfter: typeof msg.staleAfter === 'number' ? msg.staleAfter : undefined,
      })
      this.setStatus('live')
      return
    }
    if (msg.type === 'ping') {
      // keep-alive from the server; replies are not sequenced
      if (this.ws && this.ws.readyState === OPEN) this.ws.send(JSON.stringify({ type: 'pong' }))
    }
    if (this.awaitingSnapshot) return
    // Every sequenced frame (delta, pong, resync-required, …) consumes a seq.
    const seq = msg.seq
    if (typeof seq === 'number' && this.lastSeq !== null) {
      if (seq <= this.lastSeq) return // duplicate / replay
      if (seq !== this.lastSeq + 1) {
        this.opts.onGap?.(this.lastSeq + 1, seq)
        this.resync()
        return
      }
    }
    if (typeof seq === 'number') this.lastSeq = seq
    if (msg.type === 'resync-required') {
      this.resync()
      return
    }
    if (msg.type === 'delta') this.opts.onDelta(msg as unknown as DeltaMessage)
  }

  /** Sends an application-level ping (the server answers with a sequenced `pong`). */
  ping(): void {
    if (this.ws && this.ws.readyState === OPEN) this.ws.send(JSON.stringify({ type: 'ping' }))
  }
}
