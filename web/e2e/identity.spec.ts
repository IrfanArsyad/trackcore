import { test, expect, MockApi, expectNoA11yViolations, data } from './fixtures/mockApi'

/**
 * Identity / admin journeys fixed in the documentation review: server-driven
 * password policy, completed setup, enforced TOTP enrolment with QR code,
 * admin 2FA reset, user limits, run-now and tenant delete confirmations,
 * localised server errors.
 */
const QR = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII='
const rotated = (p: Record<string, unknown>) => ({ ...data.sessionBody(p, 'test-csrf-token'), totpSetupRequired: false })

test.describe('identity and administration', () => {
  test('setup page shows "already set up" once setup is complete, password hints follow the server', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    mock.serverInfo = { ...mock.serverInfo, setupRequired: false, passwordMinLength: 12 }
    await mock.install(page)
    await page.goto('/setup')
    await expect(page.getByTestId('setup-done')).toContainText('Setup has already been completed')
    await expect(page.getByTestId('setup-form')).toHaveCount(0)
    await page.goto('/reset-password?token=abc')
    await expect(page.getByText('At least 12 characters.')).toBeVisible()
    await page.getByLabel('New password').fill('only-eleven')
    await page.getByLabel('Confirm password').fill('only-eleven')
    await page.getByRole('button', { name: 'Update password' }).click()
    await expect(page.getByText('Must be at least 12 characters.')).toBeVisible()
    expect(mock.last('POST', '/password/update')).toBeUndefined()
  })

  test('setup wizard explains where the token comes from and validates the server minimum', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    mock.serverInfo = { ...mock.serverInfo, setupRequired: true }
    await mock.install(page)
    await page.goto('/setup')
    await expect(page.getByText(/TRACKCORE_SETUP_TOKEN/)).toBeVisible()
    await expect(page.getByText('At least 10 characters.')).toBeVisible()
  })

  test('enforced TOTP: a restricted session is routed to enrolment with a QR code, then into the app', async ({ page }) => {
    const mock = new MockApi({ loggedIn: false })
    mock.serverInfo = { ...mock.serverInfo, totpEnforce: true }
    await mock.install(page)
    let restricted = false
    mock.on('POST', '/session', () => {
      mock.principal = data.principal({ role: 'operator', serverAdmin: false })
      restricted = true
      return { body: { ...data.sessionBody(mock.principal, 'test-csrf-token'), totpSetupRequired: true } }
    })
    mock.on('GET', '/session', () => (mock.principal ? { body: { ...data.sessionBody(mock.principal, 'test-csrf-token'), totpSetupRequired: restricted } } : undefined))
    // every other endpoint answers like the server does for restricted sessions
    mock.on('GET', /^\/(account|tracking\/.*|devices|groups|users)$/, () =>
      restricted ? { status: 403, body: { error: { code: 'totp_setup_required', message: 'two-factor authentication must be enabled before continuing', requestId: 'r-totp' } } } : undefined,
    )
    mock.on('POST', '/account/totp', () => ({ body: { secret: 'JBSWY3DPEHPK3PXP', url: 'otpauth://totp/TrackCore:a@b.c?secret=JBSWY3DPEHPK3PXP&issuer=TrackCore', qrCode: QR } }))
    mock.on('PUT', '/account/totp', ({ body }) => {
      if ((body as { code?: string }).code !== '123456')
        return { status: 422, body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'r', details: [{ field: 'code', message: 'invalid one-time code' }] } } }
      restricted = false
      return { body: rotated(mock.principal!) }
    })

    await page.goto('/login')
    await page.getByLabel('Email').fill('op@example.test')
    await page.getByLabel('Password').fill('secret123')
    await page.getByTestId('login-submit').click()
    await expect(page).toHaveURL(/\/setup-2fa$/)
    await expect(page.getByRole('heading', { name: 'Set up two-factor authentication' })).toBeVisible()
    await expect(page.getByTestId('totp-qr')).toHaveAttribute('src', QR)
    // manual fallback stays available
    await page.getByText('Cannot scan? Enter the key manually').click()
    await expect(page.getByRole('textbox', { name: 'Secret key' })).toHaveValue('JBSWY3DPEHPK3PXP')
    await expectNoA11yViolations(page)
    // a deep link while restricted lands on enrolment again
    await page.goto('/devices')
    await expect(page).toHaveURL(/\/setup-2fa$/)
    await page.getByLabel('Verification code').fill('000000')
    await page.getByTestId('totp-enable').click()
    await expect(page.getByText('invalid one-time code')).toBeVisible()
    await page.getByLabel('Verification code').fill('123456')
    await page.getByTestId('totp-enable').click()
    await expect(page).toHaveURL(/\/fleet/)
  })

  test('a 403 totp_setup_required from any request routes to enrolment', async ({ page, mock }) => {
    mock.on('GET', '/devices', () => ({ status: 403, body: { error: { code: 'totp_setup_required', message: 'two-factor authentication must be enabled before continuing', requestId: 'r' } } }))
    mock.on('POST', '/account/totp', () => ({ body: { secret: 'JBSWY3DPEHPK3PXP', url: 'otpauth://totp/x', qrCode: QR } }))
    await page.goto('/devices')
    await expect(page).toHaveURL(/\/setup-2fa$/)
    await page.getByTestId('totp-enroll-signout').click()
    await expect(page).toHaveURL(/\/login/)
  })

  test('account: disabling 2FA is not offered when the server enforces it', async ({ page, mock }) => {
    mock.serverInfo = { ...mock.serverInfo, totpEnforce: true }
    mock.on('GET', '/account', () => ({ body: { id: data.USER_ID, email: 'admin@example.test', name: 'Ayu Admin', phone: '', role: 'admin', preferences: {}, totpEnabled: true, hasPassword: true } }))
    await page.goto('/settings/account?tab=security')
    await expect(page.getByTestId('totp-enforced')).toBeVisible()
    await expect(page.getByTestId('totp-disable')).toHaveCount(0)
  })

  test('users: admins reset a user’s 2FA after confirming; own password is not editable here', async ({ page, mock }) => {
    mock.collections.users.push({ id: 'u-op-1', email: 'op@example.test', name: 'Oki Operator', role: 'operator', readonly: false, deviceReadonly: false, limitCommands: false, disabled: false, deviceLimit: -1, userLimit: 0, attributes: {}, totpEnabled: true })
    mock.on('DELETE', '/users/u-op-1/totp', () => ({ status: 204 }))
    await page.goto('/settings/users')
    await expect(page.getByRole('row', { name: /Oki Operator/ }).getByText('2FA')).toBeVisible()
    await page.getByRole('button', { name: 'Actions for Oki Operator' }).click()
    await page.getByRole('menuitem', { name: 'Reset two-factor authentication' }).click()
    await expect(page.getByTestId('confirm-message')).toContainText('Oki Operator')
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByTestId('toast').getByText('Two-factor authentication of Oki Operator was reset')).toBeVisible()
    expect(mock.last('DELETE', '/users/u-op-1/totp')).toBeDefined()
    // own row: no reset action, no password field
    await page.getByRole('button', { name: 'Actions for Ayu Admin' }).click()
    await expect(page.getByRole('menuitem', { name: 'Reset two-factor authentication' })).toHaveCount(0)
    await page.keyboard.press('Escape')
    await page.getByRole('row', { name: /Ayu Admin/ }).getByText('Ayu Admin').click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('Email')).toBeVisible()
    await expect(dialog.getByLabel('Password')).toHaveCount(0)
  })

  test('users: a new manager starts with the server user limit; a changed limit (-1 unlimited) is sent', async ({ page, mock }) => {
    await page.goto('/settings/users')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('User limit')).toHaveCount(0) // operators cannot manage users
    await dialog.getByLabel('Name').fill('Maya Manager')
    await dialog.getByLabel('Email').fill('maya@example.test')
    await dialog.getByLabel('Password').fill('long-enough-1')
    await dialog.getByLabel('Role').selectOption('manager')
    await expect(dialog.getByLabel('User limit')).toHaveValue('2') // limits.userLimit (GET /users/defaults)
    await dialog.getByLabel('User limit').fill('-1')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('POST', '/users')?.body).toMatchObject({ role: 'manager', userLimit: -1 })
  })

  test('jobs: deleting jobs need the name typed before "Run now"', async ({ page, mock }) => {
    mock.on('GET', '/admin/jobs', () => ({ body: { items: [{ name: 'reports.retention', intervalSeconds: 3600, enabled: true, runCount: 1 }] } }))
    mock.on('POST', '/admin/jobs/reports.retention/run', () => ({ body: { name: 'reports.retention', ran: true, status: 'success' } }))
    await page.goto('/admin/jobs')
    await expect(page.getByText('Report file retention')).toBeVisible()
    await page.getByRole('button', { name: 'Run reports.retention now' }).click()
    await expect(page.getByTestId('confirm-message')).toContainText('cannot be undone')
    await expect(page.getByTestId('confirm-ok')).toBeDisabled()
    await page.getByRole('dialog').getByRole('textbox').fill('reports.retention')
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByTestId('toast').getByText(/finished: success/)).toBeVisible()
    expect(mock.last('POST', '/admin/jobs/reports.retention/run')).toBeDefined()
  })

  test('tenants: deleting names the tenant, lists consequences and requires typing its name', async ({ page, mock }) => {
    mock.on('GET', '/tenants', () => ({ body: { items: [{ id: 'tn-1', name: 'Demo Logistics', status: 'active', attributes: {} }, { id: 'tn-2', name: 'Acme', status: 'active', attributes: {} }] } }))
    mock.on('DELETE', '/tenants/tn-2', () => ({ status: 204 }))
    await page.goto('/admin/tenants')
    await page.getByRole('button', { name: 'Actions for Acme' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByRole('heading', { name: 'Delete organisation “Acme”?' })).toBeVisible()
    await expect(page.getByTestId('confirm-message')).toContainText('devices, positions')
    await expect(page.getByTestId('confirm-ok')).toBeDisabled()
    await dialog.getByRole('textbox').fill('Acme')
    await page.getByTestId('confirm-ok').click()
    await expect.poll(() => mock.last('DELETE', '/tenants/tn-2')).toBeDefined()
  })

  test('Indonesian UI shows localised server errors', async ({ page, mock }) => {
    await page.addInitScript(() => localStorage.setItem('tc.locale', 'id'))
    mock.on('POST', '/users', () => ({ status: 403, body: { error: { code: 'quota_exceeded', message: 'quota exceeded', requestId: 'r-q', details: { userLimit: 0 } } } }))
    await page.goto('/settings/users')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Nama').fill('Rina')
    await dialog.getByLabel('Email').fill('rina@example.test')
    await dialog.getByLabel('Kata sandi').fill('long-enough-1')
    await page.getByTestId('form-submit').click()
    await expect(dialog.getByTestId('form-error')).toContainText('Batas jumlah pengguna Anda (0) telah tercapai.')
  })
})
