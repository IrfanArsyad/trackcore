import { test, type APIRequestContext, type Browser, type Locator, type Page } from '@playwright/test'
import { mkdirSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { optimizePng } from './png'

/**
 * Screenshots for the Indonesian user manual (docs/manual/img).
 *
 *   npm run manual:screenshots            # against http://127.0.0.1:8082
 *   MANUAL_URL=… MANUAL_EMAIL=… MANUAL_PASSWORD=… npm run manual:screenshots
 *   MANUAL_ONLY=05-,06- npm run manual:screenshots   # only shots whose name starts with a prefix
 *   MANUAL_SETUP_URL=http://127.0.0.1:8093 …   # also shoot the setup form on a fresh, not yet set up server
 *
 * Needs a seeded server (make seed) and internet access for map tiles.
 * Every record created here is named "Contoh Manual …" and deleted in
 * afterAll; the account preferences are restored afterwards.
 */

const here = dirname(fileURLToPath(import.meta.url))
const OUT = resolve(here, '../../../docs/manual/img')
const EMAIL = process.env.MANUAL_EMAIL ?? 'admin@demo.trackcore.local'
const PASSWORD = process.env.MANUAL_PASSWORD ?? 'Admin-Dev-Pass-2026'
const SETUP_URL = process.env.MANUAL_SETUP_URL ?? ''
const ONLY = (process.env.MANUAL_ONLY ?? '').split(',').map((s) => s.trim()).filter(Boolean)
const PREFIX = 'Contoh Manual'
const TEMP_USER_EMAIL = 'contoh.manual.operator@demo.trackcore.local'
const TEMP_USER_PASSWORD = 'Contoh-Manual-2026!'

interface Dev { id: string; name: string; category?: string; fixTime?: string; latitude?: number; longitude?: number; groupId?: string; motion?: string; speed?: number }
interface Account { name: string; phone?: string; preferences?: Record<string, unknown> }
type Json = Record<string, unknown>

/** API client with its own cookie jar (never rotates the browser session). */
class Api {
  csrf = ''
  constructor(readonly req: APIRequestContext) {}
  async login() {
    const r = await this.req.post('/api/v1/session', { data: { email: EMAIL, password: PASSWORD } })
    if (!r.ok()) throw new Error(`login: ${r.status()} ${await r.text()}`)
    this.csrf = ((await r.json()) as { csrfToken: string }).csrfToken
  }
  private h() { return { 'X-CSRF-Token': this.csrf } }
  async get<T = Json>(p: string): Promise<T> {
    const r = await this.req.get(`/api/v1${p}`)
    if (!r.ok()) throw new Error(`GET ${p}: ${r.status()} ${await r.text()}`)
    return (await r.json()) as T
  }
  async send<T = Json>(method: 'POST' | 'PUT' | 'DELETE', p: string, data?: unknown): Promise<T> {
    const r = await this.req.fetch(`/api/v1${p}`, { method, data, headers: this.h() })
    if (!r.ok()) throw new Error(`${method} ${p}: ${r.status()} ${await r.text()}`)
    const txt = await r.text()
    return (txt ? JSON.parse(txt) : {}) as T
  }
}

let ctx: APIRequestContext
let api: Api
let original: Account | null = null
let devices: Dev[] = []
const created: { path: string; label: string }[] = []
const failures: string[] = []
const notCleaned: string[] = []
const temp: Record<string, string> = {}

const wanted = (name: string) => !ONLY.length || ONLY.some((p) => name.startsWith(p))

async function setPrefs(p: Record<string, unknown>) {
  const acc = await api.get<Account>('/account')
  await api.send('PUT', '/account', { name: acc.name, phone: acc.phone ?? '', preferences: { ...(acc.preferences ?? {}), ...p } })
}

/** Preferences of the account signed in on `page` (used for the temporary user). */
async function setPrefsFor(page: Page, p: Record<string, unknown>) {
  const s = (await (await page.request.get('/api/v1/session')).json()) as { csrfToken: string }
  const acc = (await (await page.request.get('/api/v1/account')).json()) as Account
  await page.request.put('/api/v1/account', {
    data: { name: acc.name, phone: acc.phone ?? '', preferences: { ...(acc.preferences ?? {}), ...p } },
    headers: { 'X-CSRF-Token': s.csrfToken },
  })
}

/** Creates a temporary record and remembers it for deletion. */
async function make(path: string, body: Json, label: string, key: string): Promise<string | null> {
  try {
    const r = await api.send<{ id: string }>('POST', path, body)
    created.push({ path: `${path}/${r.id}`, label })
    temp[key] = r.id
    return r.id
  } catch (e) {
    failures.push(`create ${label}: ${(e as Error).message.slice(0, 300)}`)
    return null
  }
}

async function settle(page: Page, ms = 1200) {
  await page.waitForLoadState('networkidle', { timeout: 8_000 }).catch(() => {})
  await page.waitForTimeout(ms)
}

/** Waits until the MapLibre map has loaded and rendered its tiles. */
async function mapIdle(page: Page, extra = 1500) {
  await page.locator('.maplibregl-canvas').first().waitFor({ state: 'visible', timeout: 20_000 }).catch(() => {})
  await settle(page, extra)
}

async function go(page: Page, path: string, map = false) {
  await page.goto(path)
  if (map) await mapIdle(page, 2500)
  else await settle(page)
}

/**
 * Saves a screenshot. `tall` captures a page whose content scrolls inside the
 * app shell (where Playwright's fullPage has no effect) by temporarily
 * enlarging the viewport. Secrets (API tokens, share links) are masked.
 */
async function shot(target: Page | Locator, name: string, opts: { tall?: number } = {}) {
  if (!wanted(name)) return
  const file = join(OUT, `${name}.png`)
  const page = 'goto' in target ? target : target.page()
  const mask = [page.locator('[data-testid="token-value"], [data-testid="share-link"]')]
  const size = page.viewportSize()
  try {
    if (opts.tall && size) {
      await page.setViewportSize({ width: size.width, height: opts.tall })
      await page.waitForTimeout(800)
    }
    const buf = 'goto' in target
      ? await target.screenshot({ animations: 'disabled', caret: 'hide', mask })
      : await target.screenshot({ animations: 'disabled', caret: 'hide', mask })
    writeFileSync(file, optimizePng(buf))
  } catch (e) {
    failures.push(`${name}: ${(e as Error).message.split('\n')[0]}`)
  } finally {
    if (opts.tall && size) await page.setViewportSize(size)
  }
}

/** Runs one capture step; a failing step is reported but never stops the run. */
async function step(name: string, fn: () => Promise<void>) {
  if (ONLY.length && !ONLY.some((p) => name.startsWith(p) || p.startsWith(name))) return
  try {
    await fn()
  } catch (e) {
    failures.push(`step ${name}: ${(e as Error).message.split('\n')[0]}`)
  }
}

async function newPage(browser: Browser, mobile = false): Promise<Page> {
  const context = await browser.newContext({
    baseURL: test.info().project.use.baseURL,
    viewport: mobile ? { width: 390, height: 844 } : { width: 1440, height: 900 },
    deviceScaleFactor: mobile ? 2 : 1,
    isMobile: mobile,
    hasTouch: mobile,
    locale: 'id-ID',
    timezoneId: 'Asia/Jakarta',
  })
  context.setDefaultTimeout(15_000)
  const page = await context.newPage()
  const r = await page.request.post('/api/v1/session', { data: { email: EMAIL, password: PASSWORD } })
  if (!r.ok()) throw new Error(`browser login: ${r.status()}`)
  return page
}

async function closeOverlays(page: Page) {
  await page.keyboard.press('Escape').catch(() => {})
  await page.waitForTimeout(300)
}

const dialog = (page: Page) => page.getByRole('dialog').last()

async function openCreate(page: Page, path: string) {
  await go(page, path)
  await page.getByTestId('create-button').first().click()
  await dialog(page).waitFor({ state: 'visible' })
  await page.waitForTimeout(600)
}

async function rowMenu(page: Page, text: string): Promise<boolean> {
  const row = page.locator('tr, li, [role="row"]', { hasText: text }).first()
  const btn = row.getByRole('button', { name: /Tindakan untuk/ }).first()
  if (!(await btn.count())) return false
  await btn.click()
  await page.waitForTimeout(400)
  return true
}

function isoDay(fix: string | undefined, hoursBack = 24) {
  const to = new Date(Date.parse(fix ?? new Date().toISOString()) + 5 * 60_000)
  const from = new Date(to.getTime() - hoursBack * 3600_000)
  return { from: from.toISOString(), to: to.toISOString() }
}

test.beforeAll(async ({ playwright, baseURL }) => {
  mkdirSync(OUT, { recursive: true })
  ctx = await playwright.request.newContext({ baseURL })
  api = new Api(ctx)
  await api.login()
  original = await api.get<Account>('/account')
  devices = (await api.get<{ devices: Dev[] }>('/tracking/snapshot')).devices
  if (!devices.length) throw new Error('the server needs seeded devices (make seed)')
  await setPrefs({ language: 'id', theme: 'light', mapLayer: 'osm', markerStyle: 'arrow', mapGrayscale: true, timezone: 'Asia/Jakarta', speedUnit: 'kmh', distanceUnit: 'km' })

  // stale temporary records from an interrupted earlier run
  for (const p of ['/drivers', '/maintenance', '/calendars', '/poi', '/notifications', '/attributes/computed', '/commands/saved', '/geofences', '/forwarders', '/reports/schedules', '/orders', '/users']) {
    try {
      const list = await api.get<{ items: Json[] }>(p)
      for (const it of list.items ?? []) {
        const label = String(it.name ?? it.description ?? it.email ?? '')
        if (label.startsWith(PREFIX) || label.startsWith('contoh.manual')) await api.send('DELETE', `${p}/${String(it.id)}`).catch(() => {})
      }
    } catch { /* module disabled or not permitted */ }
  }

  const d0 = devices.find((d) => d.fixTime) ?? devices[0]
  await make('/drivers', { name: `${PREFIX} – Budi Santoso`, uniqueId: 'CM00A1B2C3', attributes: { phone: '+62 812 0000 0000' } }, 'driver', 'driver')
  await make('/maintenance', { name: `${PREFIX} – Ganti oli mesin`, type: 'totalDistance', start: 0, period: 5_000_000, attributes: {} }, 'maintenance', 'maintenance')
  await make('/maintenance', { name: `${PREFIX} – Servis berkala`, type: 'hours', start: 0, period: 250 * 3600_000, attributes: {} }, 'maintenance hours', 'maintenance2')
  const ics = [
    'BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//TrackCore//Contoh Manual//ID', 'BEGIN:VEVENT', 'UID:contoh-manual-jam-kerja',
    'DTSTART;TZID=Asia/Jakarta:20260105T080000', 'DTEND;TZID=Asia/Jakarta:20260105T170000', 'RRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR',
    'SUMMARY:Jam kerja', 'END:VEVENT', 'END:VCALENDAR', '',
  ].join('\r\n')
  await make('/calendars', { name: `${PREFIX} – Jam kerja`, data: ics, attributes: {} }, 'calendar', 'calendar')
  await make('/poi', { name: `${PREFIX} – Gudang Serpong`, description: 'Gudang utama', category: 'warehouse', latitude: -6.3127, longitude: 106.6731, attributes: {} }, 'poi', 'poi')
  await make('/poi', { name: `${PREFIX} – SPBU Pamulang`, description: 'Pengisian BBM', category: 'fuel', latitude: -6.3405, longitude: 106.7301, attributes: {} }, 'poi 2', 'poi2')
  await make('/notifications', { type: 'alarm', description: `${PREFIX} – Alarm SOS`, always: true, channels: ['web'], attributes: { alarms: 'sos' } }, 'notification', 'notification')
  await make('/notifications', { type: 'geofenceExit', description: `${PREFIX} – Keluar area`, always: false, channels: ['web'], attributes: {} }, 'notification 2', 'notification2')
  await make('/attributes/computed', { description: `${PREFIX} – Kecepatan km/j`, attribute: 'speedKmh', expression: 'speed * 3.6', type: 'number', priority: 0 }, 'computed attribute', 'attribute')
  await make('/commands/saved', { description: `${PREFIX} – Matikan mesin`, type: 'engineStop', textChannel: false, attributes: {} }, 'saved command', 'command')
  await make('/geofences', {
    name: `${PREFIX} – Area Pamulang`, description: 'Contoh poligon', type: 'polygon', speedLimit: 13.89,
    geometry: { type: 'Polygon', coordinates: [[[106.70, -6.33], [106.75, -6.33], [106.75, -6.36], [106.70, -6.36], [106.70, -6.33]]] }, attributes: {},
  }, 'geofence', 'geofence')
  await make('/orders', { uniqueId: 'CM-0001', description: `${PREFIX} – Antar paket ke BSD`, fromAddress: 'Gudang Serpong, Tangerang Selatan', toAddress: 'BSD City, Tangerang Selatan', deviceId: d0.id, attributes: {} }, 'order', 'order')
  await make('/forwarders', { name: `${PREFIX} – Webhook ERP`, type: 'json', data: 'events', url: 'https://erp.example.com/trackcore/events', enabled: false, authType: 'none', attributes: {} }, 'forwarder', 'forwarder')
  await make('/reports/schedules', { name: `${PREFIX} – Ringkasan harian`, kind: 'summary', filters: { deviceIds: [d0.id], groupIds: [] }, format: 'xlsx', every: 'daily', recipients: ['operasional@example.com'] }, 'report schedule', 'schedule')
  await make('/users', { email: TEMP_USER_EMAIL, name: `${PREFIX} Operator`, password: TEMP_USER_PASSWORD, role: 'operator', readonly: false, deviceReadonly: false, limitCommands: true, disabled: false, deviceLimit: -1, userLimit: 0, attributes: {} }, 'user', 'user')
})

test.afterAll(async () => {
  for (const c of [...created].reverse()) {
    try {
      await api.send('DELETE', c.path)
    } catch (e) {
      notCleaned.push(`${c.label} (${c.path}): ${(e as Error).message.slice(0, 160)}`)
    }
  }
  // API tokens created through the UI
  try {
    const toks = await api.get<{ items: { id: string; name: string }[] }>('/tokens')
    for (const t of toks.items ?? []) if (t.name.startsWith(PREFIX)) await api.send('DELETE', `/tokens/${t.id}`)
  } catch (e) { notCleaned.push(`tokens: ${(e as Error).message.slice(0, 160)}`) }
  if (original) {
    // PUT replaces the preferences object; verify, since a late UI save could race the restore
    const want = JSON.stringify(original.preferences ?? {})
    for (let i = 0; i < 3; i++) {
      await api.send('PUT', '/account', { name: original.name, phone: original.phone ?? '', preferences: original.preferences ?? {} }).catch(() => {})
      await new Promise((r) => setTimeout(r, 1500))
      const now = await api.get<Account>('/account').catch(() => null)
      if (now && JSON.stringify(now.preferences ?? {}) === want) break
      if (i === 2) notCleaned.push(`account preferences differ after restore: ${JSON.stringify(now?.preferences)} (wanted ${want})`)
    }
  }
  const files = readdirSync(OUT).filter((f) => f.endsWith('.png'))
  const bytes = files.reduce((n, f) => n + statSync(join(OUT, f)).size, 0)
  const report = [
    `screenshots: ${files.length} files, ${(bytes / 1048576).toFixed(1)} MB in ${OUT}`,
    `failures (${failures.length}):`, ...failures.map((f) => `  - ${f}`),
    `not cleaned (${notCleaned.length}):`, ...notCleaned.map((f) => `  - ${f}`),
  ].join('\n')
  console.warn(report)
  const reportDir = resolve(here, '../../test-results')
  mkdirSync(reportDir, { recursive: true })
  writeFileSync(join(reportDir, 'manual-screenshots-report.txt'), report + '\n')
  await ctx?.dispose()
})

test('manual screenshots', async ({ browser }) => {
  const d0 = devices.find((d) => d.fixTime) ?? devices[0]
  const moving = devices.find((d) => d.category === 'car') ?? d0
  const range = isoDay(moving.fixTime)

  // ---------- 01/02: login & account ----------
  await step('01-login', async () => {
    const ctxAnon = await browser.newContext({ baseURL: test.info().project.use.baseURL, viewport: { width: 1440, height: 900 }, locale: 'id-ID', timezoneId: 'Asia/Jakarta' })
    ctxAnon.setDefaultTimeout(15_000)
    const p = await ctxAnon.newPage()
    await p.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ language: 'id' })))
    await go(p, '/login')
    await shot(p, '02-login')
    await go(p, '/reset-password')
    await shot(p, '02-reset-password')
    await go(p, '/setup')
    await shot(p, '01-setup')
    await ctxAnon.close()
  })

  // The setup form only exists on a server without an administrator: give a
  // second, fresh server as MANUAL_SETUP_URL. Nothing is submitted.
  if (SETUP_URL) await step('01-setup-form', async () => {
    const ctxSetup = await browser.newContext({ baseURL: SETUP_URL, viewport: { width: 1440, height: 900 }, locale: 'id-ID', timezoneId: 'Asia/Jakarta' })
    ctxSetup.setDefaultTimeout(15_000)
    const p = await ctxSetup.newPage()
    await p.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ language: 'id' })))
    await go(p, '/setup')
    const inputs = p.getByTestId('setup-form').locator('input')
    const values = ['contoh-token-dari-env', 'PT Armada Serpong', 'Budi Santoso', 'admin@armada-serpong.co.id', 'Contoh-Sandi-2026', 'Contoh-Sandi-2026']
    for (const [i, v] of values.entries()) await inputs.nth(i).fill(v)
    await p.locator('body').click({ position: { x: 5, y: 5 } })
    await shot(p, '01-setup-form', { tall: 1000 })
    await ctxSetup.close()
  })

  const page = await newPage(browser)

  // ---------- 00/04: shell and fleet ----------
  await step('04-fleet', async () => {
    await go(page, '/fleet', true)
    await page.getByTestId('fit-all').click().catch(() => {})
    await mapIdle(page, 2500)
    await shot(page, '04-fleet')
    await shot(page, '00-tampilan-utama')
    await page.getByTestId('quick-add').click()
    await page.waitForTimeout(500)
    await shot(page, '00-tombol-tambah')
    await closeOverlays(page)
    await page.getByTestId('user-menu').click()
    await page.waitForTimeout(500)
    await shot(page, '02-menu-akun')
    await closeOverlays(page)
    await page.getByTestId('fleet-status-filter').scrollIntoViewIfNeeded()
    await shot(page.getByTestId('vehicle-list').first(), '04-daftar-kendaraan')
    await shot(page.getByTestId('map-legend'), '04-legenda')
    await page.getByTestId('fleet-search').locator('input').first().fill('Bus').catch(async () => page.getByTestId('fleet-search').fill('Bus'))
    await settle(page, 800)
    await shot(page, '04-cari-kendaraan')
    await page.getByTestId('fleet-search').locator('input').first().fill('').catch(async () => page.getByTestId('fleet-search').fill(''))
    await settle(page, 500)
  })

  await step('04-detail', async () => {
    await go(page, `/fleet?device=${moving.id}`, true)
    await mapIdle(page, 3000)
    await shot(page, '04-detail-kendaraan')
    await shot(page.getByTestId('vehicle-detail'), '04-kartu-detail')
    await page.getByTestId('action-follow').click()
    await mapIdle(page, 1500)
    await shot(page, '04-ikuti-kendaraan')
    await page.getByTestId('action-follow').click()
  })

  // ---------- 05: basemaps and markers ----------
  await step('05-basemaps', async () => {
    await go(page, '/fleet', true)
    await page.getByTestId('fit-all').click().catch(() => {})
    await mapIdle(page, 2000)
    await page.getByTestId('layers-button').click()
    const pop = page.getByTestId('layers-popover')
    await pop.waitFor({ state: 'visible' })
    await page.waitForTimeout(500)
    await shot(page, '05-kontrol-lapisan')
    await shot(pop, '05-popover-lapisan')
    // grayscale off so every basemap shows its real colours
    const sw = pop.getByTestId('grayscale-switch')
    if (await sw.count()) {
      const on = await sw.getByRole('switch').first().getAttribute('aria-checked').catch(() => null)
      if (on === 'true') await sw.getByRole('switch').first().click()
    }
    const ids = ['osm', 'voyager', 'positron', 'dark', 'liberty', 'bright', 'vivid', 'satellite', 'topo']
    for (const id of ids) {
      if (!(await pop.isVisible())) await page.getByTestId('layers-button').click()
      await pop.locator(`[role="radio"][data-basemap="${id}"]`).click()
      await page.waitForTimeout(400)
      await closeOverlays(page)
      await mapIdle(page, 3500)
      await shot(page, `05-peta-${id}`)
    }
    // grayscale on (default) for the standard raster map
    await page.getByTestId('layers-button').click()
    await pop.locator('[role="radio"][data-basemap="osm"]').click()
    await page.waitForTimeout(300)
    const sw2 = pop.getByRole('switch').first()
    if ((await sw2.getAttribute('aria-checked')) !== 'true') await sw2.click()
    await closeOverlays(page)
    await mapIdle(page, 3000)
    await shot(page, '05-peta-osm-abu')
    // marker styles
    await page.getByTestId('layers-button').click()
    const sw3 = pop.getByRole('switch').first()
    if ((await sw3.getAttribute('aria-checked')) === 'true') await sw3.click()
    await pop.locator('[role="radio"][data-basemap="voyager"]').click()
    await pop.getByTestId('marker-style').getByLabel('Ikon kendaraan').check()
    await page.waitForTimeout(600)
    await shot(pop, '05-popover-ikon')
    await closeOverlays(page)
    await mapIdle(page, 2500)
    await shot(page, '05-marker-ikon')
    await shot(page.getByTestId('vehicle-list').first(), '05-daftar-ikon')
    await page.getByTestId('layers-button').click()
    await pop.getByTestId('marker-style').getByLabel('Panah arah').check()
    await closeOverlays(page)
    await mapIdle(page, 2500)
    await shot(page, '05-marker-panah')
    // close-up: Liberty 3D and vivid navigation around a vehicle
    for (const id of ['liberty', 'vivid']) {
      await setPrefs({ mapLayer: id })
      await go(page, `/fleet?device=${moving.id}`, true)
      await mapIdle(page, 4000)
      await shot(page, `05-peta-${id}-dekat`)
    }
    await setPrefs({ mapLayer: 'osm', markerStyle: 'arrow', mapGrayscale: true })
  })

  await step('05-dark', async () => {
    await setPrefs({ theme: 'dark', mapLayer: 'dark' })
    await go(page, '/fleet', true)
    await page.getByTestId('fit-all').click().catch(() => {})
    await mapIdle(page, 3500)
    await shot(page, '05-tema-gelap')
    await setPrefs({ theme: 'light', mapLayer: 'osm' })
  })

  // ---------- 02: account ----------
  await step('02-account', async () => {
    await go(page, '/settings/account')
    await shot(page, '02-akun')
    await go(page, '/settings/account?tab=security')
    await shot(page, '02-akun-keamanan')
    await go(page, '/settings/account?tab=preferences')
    const prefs = page.getByTestId('preferences-form')
    await prefs.waitFor()
    await shot(prefs, '02-preferensi')
    await shot(page.getByTestId('map-preferences'), '05-preferensi-peta')
    await go(page, '/settings/account?tab=tokens')
    await page.getByTestId('token-create').click()
    await dialog(page).waitFor()
    await dialog(page).getByRole('textbox').first().fill(`${PREFIX} – Integrasi ERP`)
    await page.waitForTimeout(300)
    await shot(dialog(page), '02-token-buat')
    await page.getByTestId('token-submit').click()
    await page.getByTestId('token-created').waitFor()
    await page.waitForTimeout(400)
    await shot(dialog(page), '02-token-dibuat')
    await closeOverlays(page)
  })

  // ---------- 03: devices & groups ----------
  await step('03-devices', async () => {
    await go(page, '/devices')
    await shot(page, '03-perangkat')
    await openCreate(page, '/devices')
    await shot(dialog(page), '03-form-perangkat')
    await dialog(page).getByTestId('category-toggle').click()
    const picker = dialog(page).getByTestId('category-picker')
    if (await picker.count()) {
      await picker.scrollIntoViewIfNeeded()
      await shot(picker, '03-pilih-ikon')
      await shot(dialog(page), '03-form-perangkat-ikon')
    }
    await closeOverlays(page)
    await go(page, '/devices')
    const importBtn = page.getByTestId('import-button')
    if (await importBtn.count()) {
      await importBtn.click()
      await page.waitForTimeout(600)
      await shot(dialog(page), '03-impor-csv')
      await closeOverlays(page)
    }
    if (await rowMenu(page, d0.name)) {
      await shot(page, '03-menu-perangkat')
      const eff = page.getByRole('menuitem', { name: /atribut efektif/i })
      if (await eff.count()) {
        await eff.click()
        await page.waitForTimeout(800)
        await shot(dialog(page), '03-atribut-efektif')
      }
      await closeOverlays(page)
    }
    await go(page, '/groups')
    await shot(page, '03-grup')
    await openCreate(page, '/groups')
    await shot(dialog(page), '03-form-grup')
    await closeOverlays(page)
  })

  // ---------- 06: history ----------
  await step('06-history', async () => {
    await go(page, `/history?deviceId=${moving.id}&from=${encodeURIComponent(range.from)}&to=${encodeURIComponent(range.to)}`, true)
    await page.getByTestId('history-stats').waitFor({ timeout: 25_000 }).catch(() => {})
    await mapIdle(page, 3000)
    await shot(page, '06-riwayat')
    const rate = page.getByTestId('rate')
    if (await rate.count()) await rate.selectOption('32').catch(() => {})
    await page.getByTestId('play-toggle').click().catch(() => {})
    await page.waitForTimeout(3500)
    await page.getByTestId('play-toggle').click().catch(() => {})
    await mapIdle(page, 800)
    await shot(page, '06-putar-ulang')
    await shot(page.getByTestId('playback'), '06-timeline')
    await page.getByTestId('history-export').click().catch(() => {})
    await page.waitForTimeout(500)
    await shot(page, '06-ekspor')
    await closeOverlays(page)
    const stops = page.getByTestId('history-stops')
    if (await stops.count()) await shot(stops.first(), '06-titik-berhenti')
  })

  // ---------- 07: trips ----------
  await step('07-trips', async () => {
    await go(page, `/trips?deviceId=${moving.id}&from=${encodeURIComponent(range.from)}&to=${encodeURIComponent(range.to)}`)
    await settle(page, 2000)
    await shot(page, '07-perjalanan')
    for (const [tab, name] of [['Pemberhentian', '07-pemberhentian'], ['Ringkasan', '07-ringkasan']] as const) {
      const tb = page.getByRole('tab', { name: new RegExp(`^${tab}`) })
      if (await tb.count()) {
        await tb.first().click()
        await settle(page, 1500)
        await shot(page, name)
      }
    }
  })

  // ---------- 08: activity ----------
  await step('08-activity', async () => {
    await go(page, '/activity')
    const preset = page.getByLabel('Rentang waktu')
    if (await preset.count()) await preset.first().selectOption('last7d').catch(() => {})
    await settle(page, 1500)
    await shot(page, '08-aktivitas')
    const filter = page.getByTestId('event-type-filter')
    if (await filter.count()) await shot(filter.first(), '08-filter-jenis')
    const first = page.getByTestId('data-table').locator('tbody tr').first()
    if (await first.count()) {
      await first.click()
      await page.waitForTimeout(800)
      if (await page.getByTestId('event-detail').count()) await shot(page.getByTestId('event-detail').first(), '08-detail-peristiwa')
      await closeOverlays(page)
    }
  })

  // ---------- 09: geofences, POI, map layers ----------
  await step('09-geofences', async () => {
    await go(page, '/geofences', true)
    await mapIdle(page, 2500)
    await shot(page, '09-geofence')
    await page.getByTestId('create-button').first().click()
    const editor = page.getByTestId('geofence-editor').first()
    await editor.waitFor()
    await page.waitForTimeout(600)
    await shot(page, '09-geofence-baru')
    await editor.getByText('Poligon', { exact: true }).click().catch(() => {})
    await page.waitForTimeout(400)
    const draw = editor.getByRole('button', { name: 'Gambar di peta' })
    if (await draw.count()) {
      await draw.click()
      const map = page.locator('.maplibregl-canvas').first()
      const box = await map.boundingBox()
      if (box) {
        const pts = [[0.55, 0.35], [0.75, 0.38], [0.72, 0.62], [0.52, 0.6]]
        for (const [x, y] of pts) { await page.mouse.click(box.x + box.width * x, box.y + box.height * y); await page.waitForTimeout(250) }
        await page.waitForTimeout(400)
        await shot(page, '09-gambar-poligon')
        await page.keyboard.press('Enter')
        await page.waitForTimeout(600)
        await shot(page, '09-poligon-selesai')
      }
    }
    await page.getByRole('button', { name: 'Batal' }).first().click().catch(() => {})
    await page.waitForTimeout(400)
    await closeOverlays(page)
    const confirm = page.getByTestId('confirm-ok')
    if (await confirm.count()) await confirm.click()
    await go(page, '/geofences', true)
    await editorOf(page, `${PREFIX} – Area Pamulang`)
  })

  async function editorOf(p: Page, name: string) {
    const list = p.getByTestId('geofence-list')
    await list.getByText(name).first().click().catch(() => {})
    await mapIdle(p, 2000)
    await shot(p, '09-geofence-dipilih')
    if (await rowMenu(p, name)) {
      await shot(p, '09-menu-geofence')
      const assign = p.getByRole('menuitem', { name: /Tetapkan/ })
      if (await assign.count()) {
        await assign.first().click()
        await p.waitForTimeout(700)
        await shot(dialog(p), '09-tetapkan')
        await closeOverlays(p)
      }
    }
    if (await rowMenu(p, name)) {
      const visits = p.getByRole('menuitem', { name: /Kunjungan/ })
      if (await visits.count()) {
        await visits.first().click()
        await p.waitForTimeout(900)
        await shot(dialog(p), '09-kunjungan')
        await closeOverlays(p)
      } else await closeOverlays(p)
    }
    if (await rowMenu(p, name)) {
      const edit = p.getByRole('menuitem', { name: 'Ubah' })
      if (await edit.count()) {
        await edit.first().click()
        await mapIdle(p, 1500)
        await shot(p, '09-ubah-geofence')
        await p.getByRole('button', { name: 'Batal' }).first().click().catch(() => {})
      }
      await closeOverlays(p)
    }
  }

  await step('09-poi', async () => {
    await go(page, '/poi', true)
    await mapIdle(page, 2500)
    await shot(page, '09-poi')
    await page.getByTestId('create-button').first().click().catch(() => {})
    await page.waitForTimeout(800)
    await shot(page, '09-poi-baru')
    await page.getByRole('button', { name: 'Batal' }).first().click().catch(() => {})
    await closeOverlays(page)
    await go(page, '/poi', true)
    const imp = page.getByTestId('poi-import-button')
    if (await imp.count()) {
      await imp.click()
      await page.waitForTimeout(600)
      await shot(dialog(page), '09-poi-impor')
      await closeOverlays(page)
    }
    await go(page, '/settings/map-layers')
    await shot(page, '09-lapisan-peta')
  })

  // ---------- 10: notifications ----------
  await step('10-notifications', async () => {
    await go(page, '/settings/notifications')
    await shot(page, '10-notifikasi')
    await openCreate(page, '/settings/notifications')
    await shot(dialog(page), '10-form-notifikasi')
    await closeOverlays(page)
    await go(page, '/settings/notifications')
    const test1 = page.getByTestId('open-test-notification')
    if (await test1.count()) {
      await test1.click()
      await page.waitForTimeout(600)
      await shot(dialog(page), '10-uji-kirim')
      await closeOverlays(page)
    }
    for (const tab of ['Template', 'Riwayat pengiriman']) {
      const tb = page.getByRole('tab', { name: new RegExp(tab, 'i') })
      if (await tb.count()) {
        await tb.first().click()
        await settle(page, 800)
        await shot(page, tab === 'Template' ? '10-template' : '10-riwayat-pengiriman')
      }
    }
  })

  // ---------- 11: commands ----------
  await step('11-commands', async () => {
    await go(page, '/settings/commands')
    await shot(page, '11-perintah')
    await openCreate(page, '/settings/commands')
    await shot(dialog(page), '11-form-perintah-tersimpan')
    await closeOverlays(page)
    await go(page, `/fleet?device=${d0.id}`, true)
    await page.getByTestId('action-command').click()
    const dlg = dialog(page)
    await dlg.waitFor()
    await page.waitForTimeout(1200)
    await shot(dlg, '11-kirim-perintah')
    const sel = dlg.locator('select[name="commandType"]')
    if (await sel.count()) {
      await sel.selectOption('engineStop')
      await page.waitForTimeout(500)
      await shot(dlg, '11-perintah-berisiko')
      await page.getByTestId('command-submit').click()
      await page.waitForTimeout(600)
      if (await page.getByTestId('risky-warning').count()) await shot(dlg, '11-konfirmasi-berisiko')
    }
    await closeOverlays(page)
  })

  // ---------- 12-14: drivers, maintenance, orders ----------
  await step('12-drivers', async () => {
    await go(page, '/drivers')
    await shot(page, '12-pengemudi')
    await openCreate(page, '/drivers')
    await shot(dialog(page), '12-form-pengemudi')
    await closeOverlays(page)
  })
  await step('13-maintenance', async () => {
    await go(page, '/maintenance')
    await shot(page, '13-perawatan')
    await openCreate(page, '/maintenance')
    await shot(dialog(page), '13-form-perawatan')
    await closeOverlays(page)
    const status = page.getByTestId('maintenance-status')
    if (await status.count()) await shot(status.first(), '13-status-perawatan')
  })
  await step('14-orders', async () => {
    await go(page, '/orders')
    await shot(page, '14-pesanan')
    await openCreate(page, '/orders')
    await shot(dialog(page), '14-form-pesanan')
    await closeOverlays(page)
    if (await rowMenu(page, 'CM-0001')) {
      await shot(page, '14-menu-pesanan')
      const tr = page.getByRole('menuitem', { name: /status|Ubah status|Lanjutkan/i })
      if (await tr.count()) {
        await tr.first().click()
        await page.waitForTimeout(600)
        await shot(dialog(page), '14-ubah-status')
      }
      await closeOverlays(page)
    }
  })

  // ---------- 15: reports ----------
  await step('15-reports', async () => {
    await go(page, '/reports')
    await shot(page, '15-laporan')
    const kinds = ['summary', 'trips', 'route', 'events', 'stops', 'chart', 'combined']
    for (const k of kinds) {
      await page.locator('select[data-testid="report-kind"], [data-testid="report-kind"] select').first().selectOption(k)
      await page.waitForTimeout(300)
      if (k === 'summary') {
        await page.getByTestId('report-devices').click()
        for (const d of devices.slice(0, 6)) await page.getByRole('checkbox', { name: d.name }).check().catch(() => {})
        await page.keyboard.press('Escape')
      }
      const preset = page.getByLabel('Rentang waktu')
      if (await preset.count()) await preset.first().selectOption('last7d').catch(() => {})
      if (k === 'chart') {
        // one vehicle, speed only (keys are a checkbox list when the server knows the sensors)
        await page.getByTestId('report-devices').click()
        await page.getByRole('button', { name: 'Bersihkan' }).click().catch(() => {})
        await page.getByRole('checkbox', { name: moving.name }).check().catch(() => {})
        await page.keyboard.press('Escape')
        await settle(page, 1200) // the sensor keys of the chosen device load asynchronously
        const trigger = page.getByRole('button', { name: /Nilai yang digrafikkan/ })
        if (await trigger.count()) {
          await trigger.first().click()
          await page.getByRole('checkbox', { name: /^(Kecepatan|speed)/ }).first().check().catch(() => {})
          await page.keyboard.press('Escape')
        } else {
          await page.getByRole('textbox', { name: /Nilai yang digrafikkan/ }).fill('speed').catch(() => {})
        }
      }
      const run = page.getByTestId('report-run')
      if (!(await run.isEnabled())) {
        failures.push(`15-laporan-${k}: run button disabled`)
        continue
      }
      await run.click()
      await settle(page, 2500)
      await shot(page, `15-laporan-${k}`)
    }
    for (const tab of ['Tugas latar belakang', 'Jadwal']) {
      const tb = page.getByRole('tab', { name: tab })
      if (await tb.count()) {
        await tb.first().click()
        await settle(page, 800)
        await shot(page, tab === 'Jadwal' ? '15-jadwal' : '15-tugas-latar')
      }
    }
    // still on the "Jadwal" tab: the schedule form
    const sched = page.getByTestId('create-button')
    if (await sched.count()) {
      await sched.first().click().catch(() => {})
      await page.waitForTimeout(700)
      if (await page.getByRole('dialog').count()) await shot(dialog(page), '15-form-jadwal')
      await closeOverlays(page)
    }
  })

  // ---------- 16: attributes, calendars ----------
  await step('16-attributes', async () => {
    await go(page, '/settings/attributes')
    await shot(page, '16-atribut-terhitung')
    await openCreate(page, '/settings/attributes')
    await shot(dialog(page), '16-form-atribut')
    const tools = dialog(page).getByTestId('expression-tools')
    if (await tools.count()) await shot(tools, '16-alat-ekspresi')
    await closeOverlays(page)
    await go(page, '/settings/calendars')
    await shot(page, '16-kalender')
    await openCreate(page, '/settings/calendars')
    await shot(dialog(page), '16-form-kalender')
    await closeOverlays(page)
  })

  // ---------- 17: sharing, forwarding, media ----------
  await step('17-sharing', async () => {
    const share = await api.send<{ id: string; token: string }>('POST', '/shares', { name: `${PREFIX} – Paket pelanggan`, deviceIds: [moving.id], groupIds: [], expiresAt: new Date(Date.now() + 24 * 3600_000).toISOString() })
    created.push({ path: `/shares/${share.id}`, label: 'share (revoked; shares stay listed as revoked)' })
    await go(page, '/settings/shares')
    await shot(page, '17-berbagi')
    const btn = page.getByTestId('create-share')
    if (await btn.count()) {
      await btn.first().click()
      await page.waitForTimeout(600)
      await shot(dialog(page), '17-buat-tautan')
      await closeOverlays(page)
    }
    if (share.token) {
      const ctxAnon = await browser.newContext({ baseURL: test.info().project.use.baseURL, viewport: { width: 1440, height: 900 }, locale: 'id-ID', timezoneId: 'Asia/Jakarta' })
      ctxAnon.setDefaultTimeout(15_000)
      const p = await ctxAnon.newPage()
      await p.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ language: 'id' })))
      await go(p, `/share/${share.token}`, true)
      await mapIdle(p, 3000)
      await shot(p, '17-halaman-publik')
      await ctxAnon.close()
    }
    if (await rowMenu(page, `${PREFIX} – Paket pelanggan`)) {
      const log = page.getByRole('menuitem', { name: /Log akses/i })
      if (await log.count()) {
        await log.first().click()
        await page.waitForTimeout(700)
        await shot(dialog(page), '17-log-akses')
      }
      await closeOverlays(page)
    }
  })
  await step('17-forwarders', async () => {
    await go(page, '/settings/forwarders')
    await shot(page, '17-penerusan')
    await openCreate(page, '/settings/forwarders')
    await shot(dialog(page), '17-form-penerusan')
    await closeOverlays(page)
    await go(page, '/settings/media')
    await shot(page, '17-media')
  })

  // ---------- 18: users & permissions ----------
  await step('18-users', async () => {
    await go(page, '/settings/users')
    await shot(page, '18-pengguna')
    await openCreate(page, '/settings/users')
    await shot(dialog(page), '18-form-pengguna')
    await closeOverlays(page)
    await go(page, '/settings/permissions')
    await shot(page, '18-izin')
    const owner = page.getByRole('combobox').first()
    if (await owner.count()) {
      await owner.click().catch(() => {})
      await page.waitForTimeout(300)
      await closeOverlays(page)
    }
  })

  // ---------- 19: admin ----------
  await step('19-admin', async () => {
    const pages: [string, string][] = [
      ['/admin/server', '19-pengaturan-server'], ['/admin/protocols', '19-protokol'], ['/admin/connections', '19-koneksi'],
      ['/admin/packets', '19-inspeksi-paket'], ['/admin/unknown-devices', '19-perangkat-tak-dikenal'], ['/admin/modules', '19-modul'],
      ['/admin/audit', '19-log-audit'], ['/admin/health', '19-kesehatan'], ['/admin/jobs', '19-tugas-outbox'], ['/admin/backups', '19-cadangan'],
      ['/admin/tenants', '19-tenant'],
    ]
    for (const [path, name] of pages) {
      await go(page, path)
      await settle(page, 1200)
      await shot(page, name)
    }
    await go(page, '/admin/protocols')
    // pencil button of the gt06 row opens the edit dialog (cancelled, nothing saved)
    const editProto = page.getByRole('button', { name: /gt06/i }).first()
    if (await editProto.count()) {
      await editProto.click()
      await page.waitForTimeout(700)
      await shot(dialog(page), '19-ubah-protokol')
      await page.getByRole('button', { name: 'Batal' }).last().click().catch(() => {})
      await closeOverlays(page)
    }
    await go(page, '/admin/packets')
    const replay = page.getByTestId('replay-panel')
    if (await replay.count()) {
      await replay.getByRole('textbox').first().fill('78780d010123456789012345000132ff0d0a').catch(() => {})
      const proto = replay.locator('select').first()
      if (await proto.count()) await proto.selectOption('gt06').catch(() => {})
      await page.getByTestId('replay-submit').click().catch(() => {})
      await settle(page, 1200)
      await shot(page, '19-replay-paket')
    }
    await go(page, '/admin/server?group=map')
    await settle(page, 800)
    await shot(page, '19-pengaturan-server-peta', { tall: 1300 })
  })

  // ---------- credit link, stale badge, notification bell ----------
  await step('00-credit', async () => {
    await go(page, '/fleet', true)
    const credit = page.getByTestId('credit-link').first()
    if (await credit.count()) {
      await credit.scrollIntoViewIfNeeded()
      await shot(credit, '00-kredit')
    }
    await shot(page.getByTestId('vehicle-row').first(), '04-data-lama')
  })

  await step('00-guide', async () => {
    await go(page, '/guide/04-tampilan-armada')
    await page.getByTestId('guide-article').waitFor()
    await shot(page, '00-panduan')
    await go(page, '/guide/10-notifikasi?q=telegram')
    await page.getByTestId('guide-search').locator('input').fill('telegram')
    await page.getByTestId('guide-results').waitFor()
    await page.waitForTimeout(600)
    await shot(page, '00-panduan-cari')
  })

  await step('10-bell', async () => {
    // client-side only: the bell lists the live socket's web notifications kept
    // in sessionStorage per user; seed a few examples, never touch the server
    const userId = (await api.get<{ id: string }>('/account')).id
    const key = `tc.notifications.inbox.${userId}`
    const now = Date.now()
    const at = (min: number) => new Date(now - min * 60_000).toISOString()
    const d1 = devices[0], d2 = devices[1] ?? devices[0], d3 = devices[2] ?? devices[0]
    const items = [
      { id: 'cm-1', type: 'alarm', title: 'Alarm', message: `${d1.name}: SOS`, deviceId: d1.id, receivedAt: at(2), read: false },
      { id: 'cm-2', type: 'geofenceExit', title: 'Keluar geofence', message: `${d2.name} keluar dari BSD Office`, deviceId: d2.id, receivedAt: at(14), read: false },
      { id: 'cm-3', type: 'deviceOverspeed', title: 'Melebihi batas kecepatan', message: `${d3.name}: 92 km/j`, deviceId: d3.id, receivedAt: at(47), read: true },
    ]
    await page.evaluate(([k, v]) => sessionStorage.setItem(k, v), [key, JSON.stringify(items)] as const)
    await go(page, '/fleet', true)
    const bell = page.getByTestId('notifications-open')
    if (await bell.count()) {
      await shot(bell, '10-lonceng-tombol')
      await bell.click()
      await page.waitForTimeout(700)
      await shot(page, '10-lonceng')
      const panel = page.getByTestId('notifications-panel')
      if (await panel.count()) await shot(panel, '10-lonceng-panel')
      await closeOverlays(page)
    }
    await page.evaluate((k) => sessionStorage.removeItem(k), key)
  })

  // ---------- 3D view on a vector basemap ----------
  await step('05-3d', async () => {
    await setPrefs({ mapLayer: 'liberty' })
    await go(page, `/fleet?device=${moving.id}`, true)
    await page.getByTestId('detail-close').click().catch(() => {})
    for (let i = 0; i < 3; i++) await page.getByRole('button', { name: 'Perbesar' }).first().click().catch(() => {})
    await mapIdle(page, 2500)
    const tilt = page.getByTestId('tilt-3d')
    if (await tilt.count()) {
      await tilt.click()
      await mapIdle(page, 4000)
      await shot(page, '05-peta-3d')
      await page.getByTestId('reset-view').click().catch(() => {})
      await page.waitForTimeout(800)
    }
    await setPrefs({ mapLayer: 'osm' })
  })

  // ---------- 2FA enrolment (temporary user; 2FA is never enabled) ----------
  await step('02-totp', async () => {
    if (!temp.user) return
    const context = await browser.newContext({ baseURL: test.info().project.use.baseURL, viewport: { width: 1440, height: 900 }, locale: 'id-ID', timezoneId: 'Asia/Jakarta' })
    context.setDefaultTimeout(15_000)
    const p = await context.newPage()
    const r = await p.request.post('/api/v1/session', { data: { email: TEMP_USER_EMAIL, password: TEMP_USER_PASSWORD } })
    if (!r.ok()) throw new Error(`temp user login: ${r.status()}`)
    await setPrefsFor(p, { language: 'id' })
    await go(p, '/settings/account?tab=security')
    const start = p.getByTestId('totp-setup')
    if (await start.count()) {
      await start.first().click()
      await p.getByTestId('totp-qr').waitFor().catch(() => {})
      await p.waitForTimeout(600)
      const form = p.getByTestId('totp-enroll-form')
      await form.scrollIntoViewIfNeeded().catch(() => {})
      await shot((await form.count()) ? form : p, '02-totp-qr')
    }
    // the enforced-2FA page (security.totpEnforce): simulate the restricted session flag
    await p.route('**/api/v1/session', async (route) => {
      if (route.request().method() !== 'GET') return route.continue()
      const res = await route.fetch()
      const body = (await res.json()) as Json
      await route.fulfill({ response: res, json: { ...body, totpSetupRequired: true } })
    })
    await go(p, '/setup-2fa')
    await p.getByTestId('totp-qr').waitFor().catch(() => {})
    await p.waitForTimeout(600)
    await shot(p, '02-setup-2fa')
    await context.close()
  })

  // ---------- AI assistant (mocked: the assistant stays disabled on the server) ----------
  await step('23-assistant', async () => {
    const p = await newPage(browser)
    const now = new Date()
    const iso = (min: number) => new Date(now.getTime() - min * 60_000).toISOString()
    const notice = 'Pertanyaan Anda, pesan sebelumnya dalam percakapan ini, dan data armada yang diambil asisten untuk Anda (nama perangkat, posisi, alamat, perjalanan, kejadian) dikirim ke penyedia AI yang dipilih. Tidak ada yang dikirim sebelum Anda bertanya. Asisten hanya dapat membaca data yang boleh Anda lihat dan tidak dapat mengirim perintah.'
    const kmh = (v?: number) => `${Math.round((v ?? 0) * 3.6)} km/j`
    const rows = devices.map((d) => `| ${d.name} | ${(d as Dev & { connection?: string }).connection === 'online' ? 'Online' : 'Offline'} | ${kmh(d.speed)} | ${d.fixTime ? new Date(d.fixTime).toLocaleString('id-ID', { timeZone: 'Asia/Jakarta', dateStyle: 'medium', timeStyle: 'short' }) : '–'} |`).join('\n')
    const answer = [
      'Saat ini **tidak ada kendaraan yang mengirim data langsung**: keenam kendaraan berstatus **Offline** sejak kemarin malam.',
      '',
      'Keadaan terakhir yang tercatat:',
      '',
      '| Kendaraan | Koneksi | Kecepatan terakhir | Posisi terakhir (WIB) |',
      '|---|---|---|---|',
      rows,
      '',
      'Periksa sinyal atau daya alat bila kendaraan seharusnya sedang beroperasi.',
    ].join('\n')
    const sse = (event: string, data: unknown) => `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`
    const conversations = [
      { id: 'cm-conv-1', title: 'Kendaraan yang sedang bergerak', providerId: 'claude', createdAt: iso(1), updatedAt: iso(1) },
      { id: 'cm-conv-2', title: 'Ringkasan perjalanan kemarin', providerId: 'claude', createdAt: iso(60 * 20), updatedAt: iso(60 * 20) },
      { id: 'cm-conv-3', title: 'Perawatan yang jatuh tempo', providerId: 'local', createdAt: iso(60 * 48), updatedAt: iso(60 * 48) },
    ]
    await p.route('**/api/v1/assistant/**', async (route) => {
      const url = new URL(route.request().url())
      const path = url.pathname.replace('/api/v1/assistant', '')
      const method = route.request().method()
      if (path === '/info') {
        return route.fulfill({ json: {
          enabled: true, defaultProvider: 'claude', dataNotice: notice, maxToolCalls: 8,
          providers: [
            { id: 'claude', name: 'Claude', type: 'anthropic', model: 'claude-opus-5-5' },
            { id: 'local', name: 'Local (Ollama)', type: 'openai', model: 'llama3.3' },
          ],
        } })
      }
      if (path === '/conversations' && method === 'GET') return route.fulfill({ json: { items: conversations, nextCursor: null } })
      if (path.startsWith('/conversations/') && method === 'DELETE') return route.fulfill({ status: 204, body: '' })
      if (path.startsWith('/conversations/')) {
        return route.fulfill({ json: { ...conversations[0], messages: [
          { role: 'user', text: 'Kendaraan mana yang sedang bergerak?', createdAt: iso(1) },
          { role: 'assistant', text: answer, tools: [{ name: 'server_time', status: 'done' }, { name: 'get_live_status', status: 'done' }], createdAt: iso(1) },
        ] } })
      }
      if (path === '/chat' && method === 'POST') {
        const body = [
          sse('conversation', { id: 'cm-conv-1', title: 'Kendaraan yang sedang bergerak' }),
          sse('tool', { id: 't1', name: 'server_time', status: 'started' }),
          sse('tool', { id: 't1', name: 'server_time', status: 'done' }),
          sse('tool', { id: 't2', name: 'get_live_status', status: 'started' }),
          sse('tool', { id: 't2', name: 'get_live_status', status: 'done' }),
          ...answer.match(/[\s\S]{1,60}/g)!.map((delta) => sse('text', { delta })),
          sse('done', { usage: { inputTokens: 1830, outputTokens: 214 }, stopReason: 'end_turn' }),
        ].join('')
        return route.fulfill({ status: 200, headers: { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' }, body })
      }
      return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'not mocked', requestId: 'manual' } } })
    })
    await go(p, '/fleet', true)
    const open = p.getByTestId('assistant-open')
    if (await open.count()) await shot(open.first(), '23-tombol-asisten')
    if (await open.count()) await open.first().click()
    else await p.keyboard.press('Alt+Shift+KeyA')
    const panel = p.getByTestId('assistant-panel')
    await panel.waitFor()
    await p.waitForTimeout(800)
    await shot(p, '23-asisten-pemberitahuan')
    const accept = p.getByTestId('assistant-notice-accept')
    if (await accept.count()) await accept.click()
    await p.waitForTimeout(500)
    await shot(p, '23-asisten-kosong')
    await p.getByTestId('assistant-input').fill('Kendaraan mana yang sedang bergerak?')
    await p.getByTestId('assistant-send').click()
    await p.getByTestId('assistant-answer').last().waitFor().catch(() => {})
    await p.waitForTimeout(1500)
    await shot(p, '23-asisten-jawaban')
    await shot(panel, '23-panel-asisten')
    const hist = p.getByTestId('assistant-history')
    if (await hist.count()) {
      await hist.click()
      await p.waitForTimeout(700)
      await shot(panel, '23-asisten-riwayat')
    }
    await p.unroute('**/api/v1/assistant/**')
    await p.context().close()
  })

  // ---------- 04: mobile ----------
  await step('04-mobile', async () => {
    await setPrefs({ mapLayer: 'osm' })
    const m = await newPage(browser, true)
    await go(m, '/fleet', true)
    await mapIdle(m, 3000)
    await shot(m, '04-mobile-ringkas')
    const handle = m.getByTestId('sheet-handle')
    if (await handle.count()) {
      await handle.click()
      await m.waitForTimeout(800)
      await shot(m, '04-mobile-daftar')
    }
    await go(m, `/fleet?device=${moving.id}`, true)
    await mapIdle(m, 3000)
    await shot(m, '04-mobile-detail')
    await m.getByTestId('open-nav').click().catch(() => {})
    await m.waitForTimeout(600)
    await shot(m, '04-mobile-menu')
    await m.context().close()
  })

  // close the desktop page before afterAll restores the preferences: an open
  // page could still save preferences and race the restore
  await page.context().close()
})
