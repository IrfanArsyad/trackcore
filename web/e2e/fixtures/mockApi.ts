import { test as base, expect, type Page, type Request, type Route, type WebSocketRoute } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import * as data from './data'

/**
 * In-browser mock of the TrackCore API (`/api/v1/**`) and the tracking
 * WebSocket (`/ws/v1/tracking`), driven by Playwright route interception.
 *
 * - Generic in-memory CRUD for every collection (`GET/POST /x`,
 *   `GET/PUT/PATCH/DELETE /x/{id}`) with the `{items,nextCursor}` list shape.
 * - Session with CSRF token; unsafe requests without `X-CSRF-Token` get 403.
 * - `mock.on(method, pathRegex, handler)` overrides any route for a test.
 * - `mock.ws.send(...)` pushes snapshot/delta frames to the page.
 */

export interface Recorded {
  method: string
  path: string
  query: URLSearchParams
  body: unknown
  headers: Record<string, string>
}

type Handler = (req: { method: string; path: string; query: URLSearchParams; body: unknown; request: Request }) =>
  | { status?: number; body?: unknown; contentType?: string; headers?: Record<string, string> }
  | undefined
  | Promise<{ status?: number; body?: unknown; contentType?: string; headers?: Record<string, string> } | undefined>

const CSRF = 'test-csrf-token'
const PNG_1PX = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII=', 'base64')

export class MockApi {
  principal: Record<string, unknown> | null
  serverInfo = data.serverInfo()
  collections: Record<string, Record<string, unknown>[]> = {}
  requests: Recorded[] = []
  overrides: { method: string; re: RegExp; fn: Handler }[] = []
  wsRoute: WebSocketRoute | null = null
  wsMessages: unknown[] = []
  seq = 1
  autoSnapshot = true
  /** Permission links (`/permissions`, owner → property). */
  links: { ownerType: string; ownerId: string; propertyType: string; propertyId: string }[] = []

  constructor(opts: { loggedIn?: boolean; principal?: Record<string, unknown> } = {}) {
    this.principal = opts.loggedIn === false ? null : data.principal(opts.principal)
    this.collections = {
      devices: data.devices(),
      groups: data.groups(),
      geofences: data.geofences(),
      drivers: [{ id: 'drv-1', name: 'Budi Santoso', uniqueId: 'RFID-001', attributes: {} }],
      calendars: [],
      notifications: [],
      users: [{ id: data.USER_ID, email: 'admin@example.test', name: 'Ayu Admin', role: 'admin', readonly: false, deviceReadonly: false, limitCommands: false, disabled: false, deviceLimit: -1, userLimit: -1, attributes: {} }],
      maintenance: [],
      orders: [],
      poi: [],
      'attributes/computed': [],
      'commands/saved': [],
      'reports/schedules': [],
      'reports/jobs': [],
      shares: [],
      forwarders: [],
      tokens: [],
      tenants: [{ id: data.TENANT, name: 'Demo Logistics' }],
      events: [],
      trips: [],
      stops: [],
      media: [],
      commands: [],
    }
  }

  on(method: string, re: RegExp | string, fn: Handler): this {
    const r = typeof re === 'string' ? new RegExp(`^${re.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`) : re
    this.overrides.unshift({ method: method.toUpperCase(), re: r, fn })
    return this
  }

  last(method: string, path: string | RegExp): Recorded | undefined {
    return [...this.requests].reverse().find((r) => r.method === method && (typeof path === 'string' ? r.path === path : path.test(r.path)))
  }

  snapshot() {
    return { type: 'snapshot', seq: this.seq, devices: this.trackedDevices(), positions: data.positions(), serverTime: new Date().toISOString(), staleAfter: 600 }
  }

  /** Current devices in TrackedDevice shape (snapshot / WebSocket). */
  trackedDevices() {
    const live = data.trackedDevices()
    return this.collections.devices.map((d) => ({ ...(live.find((x) => x.id === d.id) ?? {}), ...d }))
  }

  /** Pushes a delta frame with the next sequence number. */
  delta(payload: Record<string, unknown>, seq?: number) {
    this.seq = seq ?? this.seq + 1
    this.wsRoute?.send(JSON.stringify({ type: 'delta', seq: this.seq, ...payload }))
  }

  private json(route: Route, status: number, body: unknown, headers: Record<string, string> = {}) {
    return route.fulfill({ status, contentType: 'application/json', headers, body: body === undefined ? '' : JSON.stringify(body) })
  }

  private err(route: Route, status: number, code: string, message: string, details?: unknown) {
    return this.json(route, status, { error: { code, message, requestId: `req-${code}-${status}`, details } })
  }

  async install(page: Page): Promise<void> {
    await page.route('**/test-tiles/**', (r) => r.fulfill({ status: 200, contentType: 'image/png', body: PNG_1PX }))
    await page.route(/^https?:\/\/(?!127\.0\.0\.1|localhost).*/, (r) => r.abort())
    await page.routeWebSocket(/\/ws\/v1\/tracking/, (ws) => {
      this.wsRoute = ws
      ws.onMessage((m) => {
        const msg = JSON.parse(String(m))
        this.wsMessages.push(msg)
        if (msg.type === 'resync') {
          this.seq++
          ws.send(JSON.stringify(this.snapshot()))
        }
        // like the server, a pong consumes the next sequence number
        if (msg.type === 'ping') ws.send(JSON.stringify({ type: 'pong', seq: ++this.seq }))
      })
      if (!this.principal) {
        ws.close({ code: 4401, reason: 'unauthenticated' })
        return
      }
      if (this.autoSnapshot) ws.send(JSON.stringify(this.snapshot()))
    })
    await page.route('**/api/v1/**', (route) => this.handle(route))
  }

  private async handle(route: Route) {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname.replace(/^\/api\/v1/, '') || '/'
    const method = req.method()
    let body: unknown = undefined
    const raw = req.postData()
    if (raw) {
      try {
        body = JSON.parse(raw)
      } catch {
        body = raw
      }
    }
    const headers = await req.allHeaders()
    this.requests.push({ method, path, query: url.searchParams, body, headers })

    for (const o of this.overrides) {
      if (o.method === method && o.re.test(path)) {
        const res = await o.fn({ method, path, query: url.searchParams, body, request: req })
        if (res) {
          if (res.contentType && res.contentType !== 'application/json')
            return route.fulfill({ status: res.status ?? 200, contentType: res.contentType, body: String(res.body ?? ''), headers: res.headers })
          return this.json(route, res.status ?? 200, res.body, res.headers)
        }
      }
    }

    // ---- public
    if (path === '/server/info') return this.json(route, 200, this.serverInfo)
    if (path === '/session' && method === 'GET') {
      return this.principal ? this.json(route, 200, data.sessionBody(this.principal, CSRF)) : this.err(route, 401, 'unauthenticated', 'authentication required')
    }
    if (path === '/session' && method === 'POST') {
      const b = body as { email?: string; password?: string }
      if (b?.password !== 'secret123') return this.err(route, 401, 'unauthenticated', 'invalid credentials')
      this.principal = data.principal({ email: b.email })
      return this.json(route, 200, data.sessionBody(this.principal, CSRF))
    }
    if (path === '/session' && method === 'DELETE') {
      this.principal = null
      return route.fulfill({ status: 204 })
    }
    if (path.startsWith('/public/')) return this.json(route, 200, [])
    if (!this.principal) return this.err(route, 401, 'unauthenticated', 'authentication required')

    if (['POST', 'PUT', 'PATCH', 'DELETE'].includes(method) && headers['x-csrf-token'] !== CSRF) {
      return this.err(route, 403, 'csrf_failed', 'missing or invalid CSRF token')
    }

    // ---- specific
    if (path === '/account' && method === 'GET') return this.json(route, 200, data.sessionBody(this.principal, CSRF).user)
    if (path === '/account' && method === 'PUT') return this.json(route, 200, { ...data.sessionBody(this.principal, CSRF).user, ...(body as object) })
    if (path === '/tracking/snapshot') return this.json(route, 200, { devices: this.trackedDevices(), positions: data.positions(), serverTime: new Date().toISOString(), staleAfter: 600 })
    if (path === '/tracking/favorites') return this.json(route, 200, method === 'GET' ? { deviceIds: [] } : body)
    if (path === '/tracking/map-config') return this.json(route, 200, data.mapConfig())
    if (path === '/map/layers') return this.json(route, 200, { layers: [] })
    if (path === '/history/route') return this.json(route, 200, data.historyRoute())
    if (path === '/permissions' && method === 'GET') {
      // two modes: by owner (ownerType+ownerId[,propertyType]) or by property (propertyType+propertyId[,ownerType])
      const q = url.searchParams
      const has = (k: string) => !!q.get(k)
      if (!has('ownerId') && !has('propertyId')) return this.err(route, 422, 'validation_failed', 'validation failed', [{ field: 'ownerId', message: 'ownerId or propertyId required' }])
      const items = this.links.filter(
        (l) =>
          (!has('ownerType') || l.ownerType === q.get('ownerType')) &&
          (!has('ownerId') || l.ownerId === q.get('ownerId')) &&
          (!has('propertyType') || l.propertyType === q.get('propertyType')) &&
          (!has('propertyId') || l.propertyId === q.get('propertyId')),
      )
      return this.json(route, 200, { items })
    }
    if (path === '/permissions' || path === '/permissions/bulk') {
      const list = (Array.isArray(body) ? body : [body]) as MockApi['links']
      const same = (a: MockApi['links'][number], b: MockApi['links'][number]) =>
        a.ownerType === b.ownerType && a.ownerId === b.ownerId && a.propertyType === b.propertyType && a.propertyId === b.propertyId
      if (method === 'POST') for (const l of list) if (!this.links.some((x) => same(x, l))) this.links.push(l)
      if (method === 'DELETE') this.links = this.links.filter((x) => !list.some((l) => same(x, l)))
      return route.fulfill({ status: 204 })
    }
    if (path === '/media/limits') return this.json(route, 200, data.mediaLimits())
    // quota defaults of new accounts (identity UserDefaults: limits.deviceLimit / limits.userLimit)
    if (path === '/users/defaults' && method === 'GET') return this.json(route, 200, { deviceLimit: 5, userLimit: 2 })
    // GET /positions/{id} (event detail): the first fixture position under the requested id
    const posMatch = path.match(/^\/positions\/(\d+)$/)
    if (posMatch && method === 'GET') return this.json(route, 200, { ...data.positions()[0], id: Number(posMatch[1]), address: 'Jl. Jend. Sudirman 1, Jakarta' })
    if (path === '/devices/import') {
      return this.json(route, 200, { dryRun: url.searchParams.get('dryRun') === 'true', created: 1, updated: 0, unchanged: 1, errors: 1, rows: [
        { row: 2, uniqueId: '123', status: 'created' },
        { row: 4, uniqueId: '860000000000001', status: 'unchanged', deviceId: data.ids.dev1 },
        { row: 3, uniqueId: '', status: 'error', message: 'uniqueId: required', code: 'validation_failed', fields: [{ field: 'uniqueId', message: 'required' }] },
      ] })
    }
    if (path === '/commands/types')
      return this.json(route, 200, {
        items: [
          { type: 'custom', attributes: [{ key: 'data', type: 'string', required: true, maxLength: 512 }], risky: true, retryable: false },
          { type: 'engineStop', attributes: [], risky: true, retryable: false },
          { type: 'positionSingle', attributes: [], risky: false, retryable: true },
        ],
      })
    if (path === '/notifications/types')
      return this.json(route, 200, { items: [{ type: 'alarm', alarms: ['general', 'sos', 'overspeed'] }, { type: 'deviceOnline' }, { type: 'geofenceEnter' }] })
    if (path === '/notifications/channels')
      return this.json(route, 200, {
        items: [
          { channel: 'web', enabled: true, configured: true, implemented: true },
          { channel: 'mail', enabled: true, configured: false, implemented: true },
          { channel: 'webhook', enabled: true, configured: false, implemented: true },
        ],
      })
    if (path === '/admin/settings/schema') return this.json(route, 200, { items: [] })
    if (path === '/admin/settings') return this.json(route, 200, { values: {}, overrides: {} })

    // ---- generic collections
    const m = path.match(/^\/(.+?)(?:\/([0-9a-f-]{8,}|[\w-]+-\d+))?$/)
    const coll = m ? m[1] : ''
    const id = m?.[2]
    const items = this.collections[coll]
    if (items) {
      if (!id && method === 'GET') return this.json(route, 200, { items })
      if (!id && method === 'POST') {
        const item = { id: crypto.randomUUID(), attributes: {}, ...(body as object) }
        items.unshift(item)
        return this.json(route, 201, item)
      }
      const idx = items.findIndex((x) => x.id === id)
      if (idx < 0) return this.err(route, 404, 'not_found', 'resource not found')
      if (method === 'GET') return this.json(route, 200, items[idx])
      if (method === 'PUT' || method === 'PATCH') {
        items[idx] = { ...items[idx], ...(body as object) }
        return this.json(route, 200, items[idx])
      }
      if (method === 'DELETE') {
        items.splice(idx, 1)
        return route.fulfill({ status: 204 })
      }
    }
    if (method === 'GET') return this.json(route, 200, { items: [] })
    return this.err(route, 404, 'not_found', 'resource not found')
  }
}

export const test = base.extend<{ mock: MockApi }>({
  mock: [
    async ({ page }, use) => {
      const m = new MockApi()
      await m.install(page)
      await use(m)
    },
    { auto: true },
  ],
})

export { expect, data }

/** Runs an axe scan (WCAG 2.1 A/AA) and asserts no violations. */
export async function expectNoA11yViolations(page: Page, opts: { exclude?: string[] } = {}) {
  let builder = new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
  for (const sel of opts.exclude ?? []) builder = builder.exclude(sel)
  const res = await builder.analyze()
  const summary = res.violations.map((v) => `${v.id} (${v.impact}): ${v.nodes.map((n) => n.target.join(' ')).slice(0, 3).join(' | ')}`)
  expect(summary, summary.join('\n')).toEqual([])
}
