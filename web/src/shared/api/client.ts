import type { FieldError } from './types'

/**
 * Typed fetch wrapper for the native API (`/api/v1`).
 *
 * Contract (docs/API-ROUTES.md):
 *  - cookie session, `X-CSRF-Token` on POST/PUT/PATCH/DELETE
 *  - errors are `{"error":{"code","message","requestId","details"}}`
 *  - lists are `{"items":[],"nextCursor"}`
 */

export const API_BASE = '/api/v1'

const UNSAFE = new Set(['POST', 'PUT', 'PATCH', 'DELETE'])

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly requestId?: string
  readonly details?: unknown

  constructor(status: number, code: string, message: string, requestId?: string, details?: unknown) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.requestId = requestId
    this.details = details
  }

  /**
   * Field validation problems (`validation_failed` details), keyed by field.
   * Messages pass through the installed field-message translator
   * (`setFieldMessageTranslator`, installed by `shared/composables/errors.ts`),
   * so known server texts appear in the UI language.
   */
  get fieldErrors(): Record<string, string> {
    const out: Record<string, string> = {}
    if (Array.isArray(this.details)) {
      for (const d of this.details as Partial<FieldError>[]) {
        if (d && typeof d.field === 'string') out[d.field] = fieldMessageTranslator(String(d.message ?? ''), d.field)
      }
    }
    return out
  }

  /** Raw (untranslated) field messages as sent by the server. */
  get rawFieldErrors(): Record<string, string> {
    const out: Record<string, string> = {}
    if (Array.isArray(this.details)) {
      for (const d of this.details as Partial<FieldError>[]) {
        if (d && typeof d.field === 'string') out[d.field] = String(d.message ?? '')
      }
    }
    return out
  }

  get isNetwork(): boolean {
    return this.status === 0
  }
  get isForbidden(): boolean {
    return this.status === 403
  }
  get isNotFound(): boolean {
    return this.status === 404
  }
  get isUnauthenticated(): boolean {
    return this.status === 401
  }
}

export type FieldMessageTranslator = (message: string, field: string) => string

let fieldMessageTranslator: FieldMessageTranslator = (m) => m

/** Installs the translator applied to `ApiError.fieldErrors` messages. */
export function setFieldMessageTranslator(fn: FieldMessageTranslator | null): void {
  fieldMessageTranslator = fn ?? ((m) => m)
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError
}

export type QueryValue = string | number | boolean | null | undefined | (string | number)[]
export type Query = Record<string, QueryValue>

export interface RequestOptions {
  query?: Query
  /** JSON body (object) or raw body (string/Blob/FormData). */
  body?: unknown
  headers?: Record<string, string>
  signal?: AbortSignal
  /** Sends the `Idempotency-Key` header (commands module). */
  idempotencyKey?: string
  /** Overrides Content-Type for raw string bodies (e.g. text/csv). */
  contentType?: string
  /** Return the raw Response instead of parsed JSON. */
  raw?: boolean
  /** Do not trigger the global unauthenticated handler (login, session probe). */
  skipAuthRedirect?: boolean
}

export interface ApiClientOptions {
  baseUrl?: string
  fetch?: typeof fetch
  getCsrfToken?: () => string | null | undefined
  onUnauthenticated?: (err: ApiError) => void
  /** Called for 403 `totp_setup_required` (security.totpEnforce, restricted session). */
  onTotpSetupRequired?: (err: ApiError) => void
}

export function buildQuery(query?: Query): string {
  if (!query) return ''
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === null || v === '') continue
    if (Array.isArray(v)) {
      if (v.length) params.set(k, v.join(','))
    } else {
      params.set(k, String(v))
    }
  }
  const s = params.toString()
  return s ? `?${s}` : ''
}

function isRawBody(b: unknown): boolean {
  return (
    typeof b === 'string' ||
    (typeof Blob !== 'undefined' && b instanceof Blob) ||
    (typeof FormData !== 'undefined' && b instanceof FormData) ||
    (typeof URLSearchParams !== 'undefined' && b instanceof URLSearchParams)
  )
}

export async function parseError(res: Response): Promise<ApiError> {
  let body: unknown = null
  try {
    const text = await res.text()
    body = text ? JSON.parse(text) : null
  } catch {
    body = null
  }
  const env = body as { error?: { code?: string; message?: string; requestId?: string; details?: unknown } } | null
  const headerRid = res.headers.get('X-Request-Id') ?? undefined
  if (env && typeof env === 'object' && env.error && typeof env.error === 'object') {
    return new ApiError(
      res.status,
      env.error.code || `http_${res.status}`,
      env.error.message || res.statusText || 'Request failed',
      env.error.requestId || headerRid,
      env.error.details,
    )
  }
  return new ApiError(res.status, `http_${res.status}`, res.statusText || 'Request failed', headerRid)
}

export class ApiClient {
  private readonly base: string
  private readonly fetchImpl: typeof fetch
  private readonly getCsrf: () => string | null | undefined
  onUnauthenticated?: (err: ApiError) => void
  onTotpSetupRequired?: (err: ApiError) => void

  constructor(opts: ApiClientOptions = {}) {
    this.base = opts.baseUrl ?? API_BASE
    this.fetchImpl = opts.fetch ?? ((...a) => globalThis.fetch(...a))
    this.getCsrf = opts.getCsrfToken ?? (() => null)
    this.onUnauthenticated = opts.onUnauthenticated
    this.onTotpSetupRequired = opts.onTotpSetupRequired
  }

  url(path: string, query?: Query): string {
    return `${this.base}${path}${buildQuery(query)}`
  }

  async request<T>(method: string, path: string, opts: RequestOptions = {}): Promise<T> {
    const m = method.toUpperCase()
    const headers: Record<string, string> = { Accept: 'application/json', ...opts.headers }
    let body: BodyInit | undefined
    if (opts.body !== undefined) {
      if (isRawBody(opts.body)) {
        body = opts.body as BodyInit
        if (typeof opts.body === 'string') headers['Content-Type'] = opts.contentType ?? 'text/plain; charset=utf-8'
        else if (opts.contentType) headers['Content-Type'] = opts.contentType
      } else {
        body = JSON.stringify(opts.body)
        headers['Content-Type'] = 'application/json'
      }
    }
    if (UNSAFE.has(m)) {
      const csrf = this.getCsrf()
      if (csrf) headers['X-CSRF-Token'] = csrf
    }
    if (opts.idempotencyKey) headers['Idempotency-Key'] = opts.idempotencyKey

    let res: Response
    try {
      res = await this.fetchImpl(this.url(path, opts.query), {
        method: m,
        headers,
        body,
        credentials: 'same-origin',
        signal: opts.signal,
      })
    } catch (e) {
      if (e instanceof DOMException && e.name === 'AbortError') throw e
      throw new ApiError(0, 'network', e instanceof Error ? e.message : 'Network error')
    }

    if (!res.ok) {
      const err = await parseError(res)
      if (err.status === 401 && !opts.skipAuthRedirect) this.onUnauthenticated?.(err)
      if (err.code === 'totp_setup_required' && !opts.skipAuthRedirect) this.onTotpSetupRequired?.(err)
      throw err
    }
    if (opts.raw) return res as unknown as T
    if (res.status === 204) return undefined as T
    const ct = res.headers.get('Content-Type') ?? ''
    if (ct.includes('application/json')) {
      const text = await res.text()
      return (text ? JSON.parse(text) : undefined) as T
    }
    return (await res.text()) as unknown as T
  }

  get<T>(path: string, query?: Query, opts: Omit<RequestOptions, 'query' | 'body'> = {}): Promise<T> {
    return this.request<T>('GET', path, { ...opts, query })
  }
  post<T>(path: string, body?: unknown, opts: Omit<RequestOptions, 'body'> = {}): Promise<T> {
    return this.request<T>('POST', path, { ...opts, body })
  }
  put<T>(path: string, body?: unknown, opts: Omit<RequestOptions, 'body'> = {}): Promise<T> {
    return this.request<T>('PUT', path, { ...opts, body })
  }
  patch<T>(path: string, body?: unknown, opts: Omit<RequestOptions, 'body'> = {}): Promise<T> {
    return this.request<T>('PATCH', path, { ...opts, body })
  }
  delete<T = void>(path: string, opts: RequestOptions = {}): Promise<T> {
    return this.request<T>('DELETE', path, opts)
  }

  /** Fetches every page of a cursor list (bounded by maxPages). */
  async listAll<T>(path: string, query: Query = {}, maxPages = 50): Promise<T[]> {
    const out: T[] = []
    let cursor: string | undefined
    for (let i = 0; i < maxPages; i++) {
      const page = await this.get<{ items: T[]; nextCursor?: string } | T[]>(path, { ...query, cursor })
      if (Array.isArray(page)) return page
      out.push(...(page.items ?? []))
      if (!page.nextCursor) break
      cursor = page.nextCursor
    }
    return out
  }
}

/** Normalises list payloads (`{items}` or bare arrays) into an array. */
export function itemsOf<T>(v: { items?: T[] } | T[] | null | undefined): T[] {
  if (!v) return []
  if (Array.isArray(v)) return v
  return v.items ?? []
}

/** Random idempotency key for command dispatch. */
export function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) return crypto.randomUUID()
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
}

let csrfToken: string | null = null
export function setCsrfToken(t: string | null): void {
  csrfToken = t
}
export function getCsrfToken(): string | null {
  return csrfToken
}

/** Application-wide client; the session store installs the 401 handler. */
export const api = new ApiClient({ getCsrfToken })
