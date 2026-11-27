import { expect, type APIRequestContext, type Page } from '@playwright/test'

/** Helpers for journeys against a real TrackCore server (opt-in `live` project). */

export const EMAIL = process.env.E2E_LIVE_EMAIL ?? 'admin@demo.trackcore.local'
export const PASSWORD = process.env.E2E_LIVE_PASSWORD ?? 'Admin-Dev-Pass-2026'

/** Keep journeys independent of internet access: external map tiles are not needed. */
export async function blockExternal(page: Page): Promise<void> {
  const base = new URL(process.env.E2E_LIVE_URL ?? 'http://127.0.0.1:8082')
  await page.route(
    (url) => url.host !== base.host,
    (r) => r.fulfill({ status: 204, body: '' }),
  )
}

/** Signs in through the login form (exercises the real session + CSRF flow). */
export async function loginUi(page: Page, redirect = '/fleet'): Promise<void> {
  await blockExternal(page)
  await page.goto(`/login?redirect=${encodeURIComponent(redirect)}`)
  await page.getByLabel('Email').fill(EMAIL)
  await page.getByLabel('Password').fill(PASSWORD)
  await page.getByTestId('login-submit').click()
  const path = new URL(redirect, 'http://local').pathname
  await page.waitForURL((u) => u.pathname === path)
}

/** Authenticated API calls sharing the page's cookie jar; returns parsed JSON. */
export class LiveApi {
  constructor(
    private readonly req: APIRequestContext,
    private csrf = '',
  ) {}

  async login(): Promise<void> {
    const res = await this.req.post('/api/v1/session', { data: { email: EMAIL, password: PASSWORD } })
    expect(res.ok(), await res.text()).toBe(true)
    this.csrf = ((await res.json()) as { csrfToken: string }).csrfToken
  }

  async get<T>(path: string): Promise<T> {
    const res = await this.req.get(`/api/v1${path}`)
    expect(res.ok(), `${path}: ${res.status()} ${await res.text()}`).toBe(true)
    return (await res.json()) as T
  }

  async put<T>(path: string, data: unknown): Promise<T> {
    const res = await this.req.put(`/api/v1${path}`, { data, headers: { 'X-CSRF-Token': this.csrf } })
    expect(res.ok(), `${path}: ${res.status()} ${await res.text()}`).toBe(true)
    return (await res.json()) as T
  }

  async delete(path: string): Promise<number> {
    const res = await this.req.delete(`/api/v1${path}`, { headers: { 'X-CSRF-Token': this.csrf } })
    return res.status()
  }
}

export interface LiveDevice {
  id: string
  name: string
  uniqueId: string
  fixTime?: string
  positionId?: number
}
