import { test, expect, MockApi, expectNoA11yViolations } from './fixtures/mockApi'

test.describe('authentication', () => {
  test('redirects to login, rejects bad credentials with request id, then signs in', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    await page.goto('/devices')
    await expect(page).toHaveURL(/\/login\?redirect=(%2F|\/)devices/)
    await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()

    await page.getByLabel('Email').fill('admin@example.test')
    await page.getByLabel('Password').fill('wrong')
    await page.getByTestId('login-submit').click()
    await expect(page.getByTestId('auth-error')).toContainText('Incorrect email or password')
    await expect(page.getByTestId('auth-error')).toContainText('req-unauthenticated-401')

    await page.getByLabel('Password').fill('secret123')
    await page.getByTestId('login-submit').click()
    await expect(page).toHaveURL(/\/devices$/)
  })

  test('validates required fields client-side', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    await page.goto('/login')
    await page.getByTestId('login-submit').click()
    await expect(page.getByText('This field is required.').first()).toBeVisible()
    expect(mock.last('POST', '/session')).toBeUndefined()
  })

  test('asks for a TOTP code when the server requires it', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    mock.on('POST', '/session', ({ body }) => {
      const b = body as { totp?: string }
      if (!b.totp) return { status: 401, body: { error: { code: 'totp_required', message: 'code required', requestId: 'r1' } } }
      mock.principal = { userId: 'u', tenantId: 't', email: 'a@b.c', name: 'A', role: 'admin', serverAdmin: false, readonly: false, deviceReadonly: false, limitCommands: false, deviceLimit: -1, userLimit: -1 }
      return { body: { principal: mock.principal, csrfToken: 'test-csrf-token' } }
    })
    await page.goto('/login')
    await page.getByLabel('Email').fill('a@b.c')
    await page.getByLabel('Password').fill('secret123')
    await page.getByTestId('login-submit').click()
    await expect(page.getByRole('heading', { name: 'Two-factor authentication' })).toBeVisible()
    await page.getByLabel('Authentication code').fill('123456')
    await page.getByTestId('login-submit').click()
    await expect(page).toHaveURL(/\/fleet/)
    expect((mock.last('POST', '/session')?.body as { totp?: string }).totp).toBe('123456')
  })

  test('shows the setup wizard when setup is required', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    mock.serverInfo = { ...mock.serverInfo, setupRequired: true }
    await mock.install(page)
    await page.goto('/fleet')
    await expect(page).toHaveURL(/\/setup/)
    await expect(page.getByRole('heading', { name: 'Set up TrackCore' })).toBeVisible()
    await expect(page.getByLabel('Setup token')).toBeVisible()
  })

  test('shows the SSO button when OIDC is enabled', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    mock.serverInfo = { ...mock.serverInfo, oidcEnabled: true }
    await mock.install(page)
    await page.goto('/login')
    await expect(page.getByTestId('oidc-login')).toHaveAttribute('href', /\/api\/v1\/session\/oidc\/login/)
  })

  test('login page has no accessibility violations', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    await page.goto('/login')
    await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
    await expectNoA11yViolations(page)
  })

  test('switches the login page to Indonesian', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    await mock.install(page)
    await page.goto('/login')
    await page.getByLabel('Language').selectOption('id')
    await expect(page.getByRole('heading', { name: 'Masuk' })).toBeVisible()
    await expect(page.locator('html')).toHaveAttribute('lang', 'id')
  })
})
