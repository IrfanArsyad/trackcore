import { test, expect, type APIRequestContext } from '@playwright/test'
import { LiveApi, loginUi, type LiveDevice } from './live'

/**
 * Core journeys against a real TrackCore server (opt-in, see playwright.config.ts).
 * API setup/cleanup uses its own request context (own cookie jar), so it
 * never rotates the browser session.
 */
let api: LiveApi
let ctx: APIRequestContext
let devices: LiveDevice[] = []
interface LiveAccount {
  name: string
  phone?: string
  preferences?: Record<string, unknown>
}
/** The account's preferences before the run (restored afterwards). */
let original: LiveAccount

test.beforeAll(async ({ playwright, baseURL }) => {
  ctx = await playwright.request.newContext({ baseURL })
  api = new LiveApi(ctx)
  await api.login()
  devices = (await api.get<{ devices: LiveDevice[] }>('/tracking/snapshot')).devices
  // journeys assert English labels: pin the UI language for the run
  original = await api.get<LiveAccount>('/account')
  await api.put('/account', { name: original.name, phone: original.phone ?? '', preferences: { ...(original.preferences ?? {}), language: 'en' } })
  expect(devices.length, 'the live server needs seeded devices').toBeGreaterThan(0)
})

test.afterAll(async () => {
  if (original) await api.put('/account', { name: original.name, phone: original.phone ?? '', preferences: original.preferences ?? {} })
  await ctx?.dispose()
})

test('login, fleet list with live WebSocket data, map and vehicle selection', async ({ page }) => {
  await loginUi(page, '/fleet')
  await expect(page.getByTestId('ws-status')).toHaveAttribute('data-status', 'live', { timeout: 15_000 })
  await expect(page.getByTestId('vehicle-count')).toHaveText(String(devices.length))
  await expect(page.getByTestId('vehicle-row')).toHaveCount(Math.min(devices.length, 8))
  await expect(page.locator('.maplibregl-canvas')).toBeVisible()
  await expect(page.getByTestId('map-legend')).toBeVisible()

  const first = devices.find((d) => d.positionId) ?? devices[0]
  const row = page.locator(`[data-device-id="${first.id}"]`)
  await row.click()
  const card = page.getByTestId('vehicle-detail')
  await expect(card).toBeVisible()
  await expect(card.getByTestId('detail-name')).toHaveText(first.name)
  await expect(page).toHaveURL(new RegExp(`device=${first.id}`))
  await expect(card.getByTestId('sensors')).toBeVisible()
  await card.getByTestId('action-follow').click()
  await expect(card.getByTestId('action-follow')).toHaveAttribute('aria-pressed', 'true')
})

test('history playback over the latest day of real positions', async ({ page }) => {
  const d = devices.find((x) => x.fixTime)!
  const to = new Date(Date.parse(d.fixTime!) + 60_000)
  const from = new Date(to.getTime() - 24 * 3600_000)
  await loginUi(page, `/history?deviceId=${d.id}&from=${encodeURIComponent(from.toISOString())}&to=${encodeURIComponent(to.toISOString())}`)
  await expect(page.getByTestId('history-stats')).toBeVisible({ timeout: 20_000 })
  const play = page.getByTestId('play-toggle')
  await expect(play).toBeEnabled()
  await page.getByTestId('rate').selectOption('32')
  const start = Number(await page.getByTestId('seek').inputValue())
  await play.click()
  await expect(play).toHaveAttribute('data-playing', 'true')
  await expect.poll(async () => Number(await page.getByTestId('seek').inputValue()), { timeout: 10_000 }).toBeGreaterThan(start)
  await play.click()
  await expect(play).toHaveAttribute('data-playing', 'false')
  await expect(page.getByTestId('history-export')).toBeVisible()
})

test('device create and delete', async ({ page }) => {
  const uniqueId = `e2elive${Date.now()}`
  const name = `E2E live ${uniqueId.slice(-6)}`
  try {
    await loginUi(page, '/devices')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill(name)
    await dialog.getByLabel('Identifier (IMEI)').fill(uniqueId)
    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    const table = page.getByTestId('data-table')
    await expect(table.getByText(name)).toBeVisible()

    const row = table.locator('tr', { hasText: name })
    await row.getByRole('button', { name: new RegExp(`Actions for ${name}`) }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect(table.getByText(name)).toHaveCount(0)
    const left = await api.get<{ items: LiveDevice[] }>(`/devices?uniqueId=${uniqueId}`)
    expect(left.items).toHaveLength(0)
  } finally {
    const left = await api.get<{ items: LiveDevice[] }>(`/devices?uniqueId=${uniqueId}`)
    for (const d of left.items) await api.delete(`/devices/${d.id}`)
  }
})

test('geofence create (circle) and delete', async ({ page }) => {
  const name = `E2E live zone ${Date.now().toString().slice(-6)}`
  try {
    await loginUi(page, '/geofences')
    await page.getByTestId('create-button').click()
    const editor = page.getByTestId('geofence-editor').first()
    await editor.getByText('Circle', { exact: true }).click()
    await editor.getByLabel('Name').fill(name)
    await editor.getByLabel('Centre · Latitude').fill('-6.29')
    await editor.getByLabel('Centre · Latitude').press('Tab')
    await editor.getByLabel('Centre · Longitude').fill('106.72')
    await editor.getByLabel('Centre · Longitude').press('Tab')
    await editor.getByLabel('Radius (m)').fill('150')
    await editor.getByLabel('Radius (m)').press('Tab')
    await editor.getByTestId('geofence-save').click()
    await expect(editor).toBeHidden()
    const list = page.getByTestId('geofence-list')
    await expect(list.getByText(name)).toBeVisible()

    await list.getByRole('button', { name: new RegExp(`Actions for ${name}`) }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect(list.getByText(name)).toHaveCount(0)
  } finally {
    const all = await api.get<{ items: { id: string; name: string }[] }>('/geofences')
    for (const g of all.items.filter((x) => x.name === name)) await api.delete(`/geofences/${g.id}`)
  }
})

test('summary report for a real device', async ({ page }) => {
  const d = devices.find((x) => x.fixTime)!
  await loginUi(page, '/reports')
  await page.getByTestId('report-devices').click()
  await page.getByRole('checkbox', { name: d.name }).check()
  await page.keyboard.press('Escape')
  // default range is "today"; extend to the last week so seeded data is included
  const preset = page.getByLabel('Time range')
  if (await preset.count()) await preset.first().selectOption('last7d')
  await page.getByTestId('report-run').click()
  const table = page.getByTestId('report-table')
  await expect(table).toContainText(d.name, { timeout: 20_000 })
  // the export is fetched first (errors become a toast), then saved
  const req = page.waitForRequest(/\/api\/v1\/reports\/summary\?.*format=csv/)
  const dl = page.waitForEvent('download')
  await page.getByTestId('report-csv').click()
  await req
  expect((await dl).suggestedFilename()).toMatch(/\.csv$/)
})

test('admin protocols page lists the real gateway adapters', async ({ page }) => {
  await loginUi(page, '/admin/protocols')
  await expect(page.getByRole('heading', { level: 1, name: 'Protocols & ports' })).toBeVisible()
  await expect(page.getByTestId('data-table')).toContainText(/gt06/i, { timeout: 15_000 })
})

test('map styles: vector basemap, back to raster, vehicle icons (preferences restored)', async ({ page }) => {
  const before = original.preferences ?? {}
  try {
    await loginUi(page, '/fleet')
    await expect(page.getByTestId('ws-status')).toHaveAttribute('data-status', 'live', { timeout: 15_000 })
    await page.getByTestId('layers-button').click()
    const pop = page.getByTestId('layers-popover')
    const picker = pop.getByRole('radiogroup', { name: 'Map style' })
    await expect(picker.getByRole('radio', { name: 'Vivid navigation' })).toBeVisible()
    const style = page.waitForResponse((r) => r.url().endsWith('/map-styles/vivid.json'))
    await picker.getByRole('radio', { name: 'Vivid navigation' }).click()
    expect((await style).status(), 'the embedded UI must serve /map-styles/vivid.json').toBe(200)
    const mapEl = page.getByTestId('map')
    await expect(mapEl).toHaveAttribute('data-basemap', 'vivid')
    await expect(mapEl).toHaveAttribute('data-app-layers', /vehicles-markers/, { timeout: 15_000 })
    await picker.getByRole('radio', { name: 'Dark' }).click()
    await expect(mapEl).toHaveAttribute('data-basemap', 'dark')
    await expect(mapEl).toHaveAttribute('data-app-layers', /vehicles-markers/, { timeout: 15_000 })
    await pop.getByTestId('marker-style').getByLabel('Vehicle icon').check()
    await expect(page.getByTestId('vehicle-row').first().getByTestId('vehicle-icon')).toHaveAttribute('data-marker-style', 'icon')
    await expect
      .poll(async () => (await api.get<{ preferences?: Record<string, unknown> }>('/account')).preferences)
      .toMatchObject({ mapLayer: 'dark', markerStyle: 'icon' })
  } finally {
    await api.put('/account', { name: original.name, phone: original.phone ?? '', preferences: { ...before, language: 'en', mapLayer: before.mapLayer ?? 'osm', markerStyle: before.markerStyle ?? 'arrow' } })
  }
})

test('logout returns to the login page and protects the app', async ({ page }) => {
  await loginUi(page, '/fleet')
  await page.getByTestId('user-menu').click()
  await page.getByTestId('logout').click()
  await expect(page).toHaveURL(/\/login/)
  await page.goto('/devices')
  await expect(page).toHaveURL(/\/login\?redirect=/)
})
