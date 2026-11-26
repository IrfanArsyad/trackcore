import { describe, expect, it, vi } from 'vitest'
import { ApiClient, ApiError, buildQuery, itemsOf, parseError } from './client'

function jsonResponse(status: number, body: unknown, headers: Record<string, string> = {}) {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

function setup(res: Response | (() => Response | Promise<Response>), csrf: string | null = 'tok') {
  const fetchMock = vi.fn(async () => (typeof res === 'function' ? res() : res.clone()))
  const onUnauth = vi.fn()
  const client = new ApiClient({ fetch: fetchMock as unknown as typeof fetch, getCsrfToken: () => csrf, onUnauthenticated: onUnauth })
  const lastInit = () => (fetchMock.mock.calls.at(-1) as unknown as [string, RequestInit])[1]
  const lastUrl = () => (fetchMock.mock.calls.at(-1) as unknown as [string, RequestInit])[0]
  return { client, fetchMock, onUnauth, lastInit, lastUrl }
}

describe('ApiClient', () => {
  it('sends X-CSRF-Token only on unsafe methods', async () => {
    const { client, lastInit } = setup(jsonResponse(200, { ok: true }))
    await client.get('/devices')
    expect((lastInit().headers as Record<string, string>)['X-CSRF-Token']).toBeUndefined()
    for (const m of ['post', 'put', 'patch'] as const) {
      await client[m]('/devices', { name: 'x' })
      expect((lastInit().headers as Record<string, string>)['X-CSRF-Token']).toBe('tok')
    }
    await client.delete('/devices/1')
    expect((lastInit().headers as Record<string, string>)['X-CSRF-Token']).toBe('tok')
  })

  it('omits the CSRF header when no token is known', async () => {
    const { client, lastInit } = setup(jsonResponse(200, {}), null)
    await client.post('/session', { email: 'a' })
    expect((lastInit().headers as Record<string, string>)['X-CSRF-Token']).toBeUndefined()
  })

  it('serialises JSON bodies and passes raw string bodies with their content type', async () => {
    const { client, lastInit } = setup(jsonResponse(200, {}))
    await client.post('/devices', { a: 1 })
    expect(lastInit().body).toBe('{"a":1}')
    expect((lastInit().headers as Record<string, string>)['Content-Type']).toBe('application/json')
    await client.post('/devices/import', 'uniqueId\n1', { contentType: 'text/csv', query: { dryRun: true } })
    expect(lastInit().body).toBe('uniqueId\n1')
    expect((lastInit().headers as Record<string, string>)['Content-Type']).toBe('text/csv')
  })

  it('adds the Idempotency-Key header and builds query strings', async () => {
    const { client, lastInit, lastUrl } = setup(jsonResponse(200, {}))
    await client.post('/commands/send', { deviceId: 'd' }, { idempotencyKey: 'k-1' })
    expect((lastInit().headers as Record<string, string>)['Idempotency-Key']).toBe('k-1')
    await client.get('/events', { deviceId: ['a', 'b'], type: '', from: undefined, limit: 10, flag: false })
    expect(lastUrl()).toBe('/api/v1/events?deviceId=a%2Cb&limit=10&flag=false')
  })

  it('parses the error envelope with request id and field details', async () => {
    const { client } = setup(
      jsonResponse(422, { error: { code: 'validation_failed', message: 'validation failed', requestId: 'r-42', details: [{ field: 'name', message: 'required' }] } }),
    )
    const err = (await client.post('/devices', {}).catch((e) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(422)
    expect(err.code).toBe('validation_failed')
    expect(err.requestId).toBe('r-42')
    expect(err.fieldErrors).toEqual({ name: 'required' })
  })

  it('maps non-JSON errors and network failures', async () => {
    const r = await parseError(new Response('<html>bad gateway</html>', { status: 502, statusText: 'Bad Gateway', headers: { 'X-Request-Id': 'hdr-1' } }))
    expect(r.code).toBe('http_502')
    expect(r.requestId).toBe('hdr-1')
    const { client } = setup(() => {
      throw new TypeError('Failed to fetch')
    })
    const err = (await client.get('/x').catch((e) => e)) as ApiError
    expect(err.isNetwork).toBe(true)
    expect(err.code).toBe('network')
  })

  it('calls the unauthenticated handler on 401 unless skipped', async () => {
    const { client, onUnauth } = setup(jsonResponse(401, { error: { code: 'unauthenticated', message: 'x', requestId: 'r' } }))
    await client.get('/devices').catch(() => undefined)
    expect(onUnauth).toHaveBeenCalledTimes(1)
    await client.get('/session', undefined, { skipAuthRedirect: true }).catch(() => undefined)
    expect(onUnauth).toHaveBeenCalledTimes(1)
  })

  it('returns undefined for 204 and text for non-JSON bodies', async () => {
    const { client } = setup(new Response(null, { status: 204 }))
    expect(await client.delete('/devices/1')).toBeUndefined()
    const t = setup(new Response('a,b', { status: 200, headers: { 'Content-Type': 'text/csv' } }))
    expect(await t.client.get('/devices/export')).toBe('a,b')
  })

  it('follows cursors in listAll', async () => {
    let n = 0
    const { client, fetchMock } = setup(() => jsonResponse(200, n++ === 0 ? { items: [1, 2], nextCursor: 'c2' } : { items: [3] }))
    expect(await client.listAll<number>('/devices')).toEqual([1, 2, 3])
    expect((fetchMock.mock.calls[1] as unknown as [string])[0]).toContain('cursor=c2')
  })
})

describe('helpers', () => {
  it('itemsOf accepts arrays, lists and nullish values', () => {
    expect(itemsOf([1])).toEqual([1])
    expect(itemsOf({ items: [2] })).toEqual([2])
    expect(itemsOf(null)).toEqual([])
  })
  it('buildQuery skips empty values', () => {
    expect(buildQuery({ a: '', b: null, c: undefined, d: [] })).toBe('')
    expect(buildQuery({ q: 'a b' })).toBe('?q=a+b')
  })
})
