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
})
