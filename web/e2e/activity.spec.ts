import { test, expect, data, expectNoA11yViolations } from './fixtures/mockApi'

// contracts.Event as returned by GET /events (`{items, nextCursor}`)
const ev = (id: string, type: string, attributes: Record<string, unknown> = {}, deviceId = data.ids.dev1) => ({
  id,
  legacyId: 500,
  tenantId: data.TENANT,
  deviceId,
  type,
  eventTime: new Date(Date.now() - 60_000).toISOString(),
  positionId: 4930,
  attributes,
})

test.describe('activity', () => {
  test.beforeEach(async ({ mock }) => {
    mock.collections.events = [
      ev('66666666-6666-4666-8666-000000000001', 'alarm', { alarm: 'sos' }),
      ev('66666666-6666-4666-8666-000000000002', 'deviceOverspeed', { speed: 25, speedLimit: 20 }, data.ids.dev2),
      ev('66666666-6666-4666-8666-000000000003', 'unaccompaniedMotion', {}, data.ids.dev4),
    ]
  })

  test('lists events with readable types and details, and filters by type', async ({ page, mock }) => {
    await page.goto('/activity')
    const table = page.getByRole('table')
    await expect(table).toContainText('SOS')
    await expect(table).toContainText('Speed limit exceeded')
    await expect(table).toContainText('Mitsubishi Fuso')
    await expect(table).toContainText('Moving unaccompanied')

    await page.getByTestId('event-type-filter').selectOption('alarm')
    await expect.poll(() => mock.last('GET', '/events')?.query.get('type')).toBe('alarm')
    expect(mock.last('GET', '/events')?.query.get('from')).toBeTruthy()
  })

  test('opens event details with a playback link', async ({ page }) => {
    await page.goto('/activity')
    await page.getByRole('row', { name: /SOS/ }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('Toyota Hilux')
    // the linked position is shown as fix time, address, coordinates and speed (not the raw id)
    const position = dialog.getByTestId('event-position')
    await expect(position).toContainText('Jl. Jend. Sudirman 1, Jakarta')
    await expect(position).toContainText('Speed')
    await expect(position).not.toContainText('4930')
    const link = dialog.getByRole('link', { name: 'Show on playback' })
    await expect(link).toHaveAttribute('href', new RegExp(`/history\\?deviceId=${data.ids.dev1}`))
    await expect(link).toHaveAttribute('href', /[?&]at=/)
  })

  test('announces live events and merges them on request', async ({ page, mock }) => {
    await page.goto('/activity')
    await expect(page.getByRole('table')).toContainText('SOS')
    await expect.poll(() => mock.wsRoute !== null).toBe(true)
    mock.delta({ events: [{ ...ev('66666666-6666-4666-8666-000000000009', 'geofenceEnter'), eventTime: new Date().toISOString(), geofenceId: data.ids.geo1 }] })
    const banner = page.getByTestId('new-events-banner')
    await expect(banner).toContainText('1 new event')
    await banner.getByRole('button', { name: 'Show' }).click()
    await expect(banner).toBeHidden()
    await expect(page.getByRole('table')).toContainText('Geofence entered')
  })

  test('activity page has no accessibility violations', async ({ page }) => {
    await page.goto('/activity')
    await expect(page.getByRole('table')).toContainText('SOS')
    await expectNoA11yViolations(page, {})
  })

  test('e-mail and push links (/event/<id>) open the event', async ({ page }) => {
    await page.goto('/event/66666666-6666-4666-8666-000000000002')
    await expect(page).toHaveURL(/\/activity\?event=66666666-6666-4666-8666-000000000002/)
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('Mitsubishi Fuso')
    await dialog.getByRole('button', { name: 'Close' }).first().click()
    await expect(dialog).toBeHidden()
    await expect(page).not.toHaveURL(/event=/)
  })

  test('registers the push service worker', async ({ page }) => {
    await page.goto('/activity')
    const scope = await page.evaluate(async () => (await navigator.serviceWorker.ready).scope)
    expect(new URL(scope).pathname).toBe('/')
    const res = await page.request.get('/sw.js')
    expect(res.ok()).toBe(true)
    expect(await res.text()).toContain("addEventListener('push'")
  })
})
