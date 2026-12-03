import { test, expect, MockApi, expectNoA11yViolations } from './fixtures/mockApi'

test.describe('public share page', () => {
  test('renders shared vehicles without a session', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    mock.on('GET', /^\/public\/share\/good-token$/, () => ({
      body: [{ name: 'Toyota Hilux', latitude: -6.2, longitude: 106.82, speed: 12, course: 45, fixTime: new Date().toISOString(), status: 'online' }],
    }))
    await page.goto('/share/good-token')
    await expect(page.getByRole('heading', { name: 'Shared location' })).toBeVisible()
    const list = page.getByTestId('share-list')
    await expect(list).toContainText('Toyota Hilux')
    await expect(list.getByTestId('motion-badge')).toContainText('Moving')
    await expect(list).toContainText('43 km/h')
    await expect(page).toHaveURL(/\/share\/good-token$/)
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas', '.maplibregl-ctrl-attrib'] })
  })

  test('shows a stale vehicle as outdated with its last known speed, in Indonesian units', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ language: 'id' })))
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    const old = new Date(Date.now() - 3 * 3600_000).toISOString()
    mock.on('GET', /^\/public\/share\/stale$/, () => ({
      body: [
        { name: 'Toyota Hilux', latitude: -6.2, longitude: 106.82, speed: 20.3, course: 45, fixTime: old, status: 'offline' },
        { name: 'Isuzu ELF', latitude: -6.21, longitude: 106.83, speed: 20.3, course: 90, fixTime: new Date().toISOString(), status: 'online' },
      ],
    }))
    await page.goto('/share/stale')
    const items = page.getByTestId('share-list').locator('li')
    await expect(items.nth(0).getByTestId('motion-badge')).toContainText('Data lama')
    await expect(items.nth(0).getByTestId('share-speed')).toHaveText('Kecepatan terakhir: 73 km/j')
    await expect(items.nth(1).getByTestId('motion-badge')).toContainText('Bergerak')
    await expect(items.nth(1).getByTestId('share-speed')).toHaveText('73 km/j')
  })

  test('shows the expired state for revoked links', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    // real backend: unknown, expired and revoked tokens all return the same 404
    mock.on('GET', /^\/public\/share\/old$/, () => ({ status: 404, body: { error: { code: 'not_found', message: 'share not found', requestId: 'r' } } }))
    await page.goto('/share/old')
    await expect(page.getByTestId('share-expired')).toContainText('expired or was revoked')
  })

  test('shows an error with retry on server failure', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    let fail = true
    mock.on('GET', /^\/public\/share\/flaky$/, () =>
      fail ? { status: 500, body: { error: { code: 'internal', message: 'boom', requestId: 'req-share' } } } : { body: [] },
    )
    await page.goto('/share/flaky')
    await expect(page.getByTestId('share-error')).toContainText('req-share')
    fail = false
    await page.getByRole('button', { name: 'Retry' }).click()
    await expect(page.getByTestId('share-empty')).toBeVisible()
  })

  test('opens links created by Traccar clients (/?token=<share token>) without a session', async ({ page }) => {
    const token = 'A'.repeat(21) + '-_' + 'b'.repeat(20) // 43 base64url characters
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    mock.on('GET', new RegExp(`^/public/share/${token}$`), () => ({
      body: [{ name: 'Toyota Hilux', latitude: -6.2, longitude: 106.82, speed: 0, course: 0, fixTime: new Date().toISOString(), status: 'online' }],
    }))
    await page.goto(`/?token=${token}`)
    await expect(page).toHaveURL(new RegExp(`/share/${token}$`))
    await expect(page.getByTestId('share-list')).toContainText('Toyota Hilux')
  })
})
