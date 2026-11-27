import { test, expect, expectNoA11yViolations, data, type MockApi } from './fixtures/mockApi'

const SHELL_EXCLUDE: { exclude: string[] } = { exclude: [] }

/**
 * Overrides mirroring the real backend payloads for the settings area
 * (verified against internal/modules/{identity,notifications,sharing,...}).
 */
function realSettingsApi(mock: MockApi) {
  mock.serverInfo = { ...mock.serverInfo, passwordMinLength: 10, totpEnforce: false }
  mock.on('GET', '/notifications/types', () => ({
    body: { items: [{ type: 'deviceOnline' }, { type: 'geofenceEnter' }, { type: 'alarm', alarms: ['general', 'sos', 'overspeed'] }] },
  }))
  mock.on('GET', '/notifications/channels', () => ({
    body: {
      items: [
        { channel: 'web', enabled: true, configured: true, implemented: true },
        { channel: 'mail', enabled: true, configured: true, implemented: true },
        { channel: 'sms', enabled: true, configured: false, implemented: true },
        { channel: 'webhook', enabled: true, configured: true, implemented: true },
        { channel: 'pushover', enabled: false, configured: false, implemented: true },
      ],
    },
  }))
  mock.on('GET', '/notifications/templates', () => ({ body: { types: ['alarm', 'deviceOnline', 'test'], languages: ['en', 'id'], alarms: ['sos'], overrides: [] } }))
}

test.describe('settings', () => {
  test.beforeEach(({ mock }) => realSettingsApi(mock))

  test('account: sections are tabs and the open tab is kept in the URL', async ({ page }) => {
    await page.goto('/settings/account')
    const tabs = page.getByRole('tablist', { name: 'Account sections' })
    await expect(tabs.getByRole('tab', { name: 'Profile' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByTestId('preferences-form')).toHaveCount(0)
    await tabs.getByRole('tab', { name: 'Security' }).click()
    await expect(page).toHaveURL(/[?&]tab=security/)
    await expect(page.getByLabel('Current password')).toBeVisible()
    await expect(page.getByTestId('token-create')).toHaveCount(0)
    await page.reload()
    await expect(page.getByRole('tab', { name: 'Security' })).toHaveAttribute('aria-selected', 'true')
    await page.getByRole('tab', { name: 'Security' }).focus()
    await page.keyboard.press('ArrowRight')
    await expect(page.getByRole('tab', { name: 'API tokens' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByTestId('token-create')).toBeVisible()
    await expectNoA11yViolations(page)
  })

  test('account: changing the language saves preferences and switches the UI', async ({ page, mock }) => {
    await page.goto('/settings/account?tab=preferences')
    await expect(page.locator('#page-title')).toHaveText('Account')
    const form = page.getByTestId('preferences-form')
    await form.getByLabel('Language').selectOption('id')
    await form.getByLabel('Speed unit').selectOption('mph')
    await page.getByTestId('preferences-save').click()
    await expect(page.locator('#page-title')).toHaveText('Akun')
    const put = mock.last('PUT', '/account')
    expect(put?.headers['x-csrf-token']).toBe('test-csrf-token')
    expect((put?.body as { preferences: Record<string, string> }).preferences).toMatchObject({ language: 'id', speedUnit: 'mph' })
  })

  test('account: password change sends newPassword and installs the rotated CSRF token', async ({ page, mock }) => {
    mock.on('PUT', '/account/password', ({ body }) => {
      const b = body as Record<string, string>
      if (!b.newPassword || 'password' in b) return { status: 422, body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'r', details: [{ field: 'password', message: 'unknown field' }] } } }
      return { body: { user: { ...mock.principal, id: data.USER_ID }, csrfToken: 'rotated-csrf', method: 'password', expiresAt: new Date(Date.now() + 86400_000).toISOString() } }
    })
    mock.on('POST', '/tokens', ({ request }) =>
      request.headers()['x-csrf-token'] === 'rotated-csrf'
        ? { status: 201, body: { id: 'tok-2', name: 'after', prefix: 'tct_abc', createdAt: new Date().toISOString(), expiresAt: new Date(Date.now() + 365 * 86400_000).toISOString(), lastUsedAt: null, token: 'tct_after' } }
        : { status: 403, body: { error: { code: 'csrf_failed', message: 'missing or invalid CSRF token', requestId: 'r-csrf' } } },
    )
    await page.goto('/settings/account?tab=security')
    await page.getByLabel('Current password').fill('Old-Pass-12345')
    await page.getByLabel(/^New password/).fill('short')
    await page.getByLabel('Confirm new password').fill('short')
    await page.getByRole('button', { name: 'Change password' }).click()
    await expect(page.getByText('Must be at least 10 characters.')).toBeVisible()
    await page.getByLabel(/^New password/).fill('New-Pass-67890')
    await page.getByLabel('Confirm new password').fill('New-Pass-67890')
    await page.getByRole('button', { name: 'Change password' }).click()
    await expect(page.getByTestId('toast').filter({ hasText: 'Password changed' })).toBeVisible()
    expect(mock.last('PUT', '/account/password')?.body).toEqual({ currentPassword: 'Old-Pass-12345', newPassword: 'New-Pass-67890' })
    await page.getByRole('tab', { name: 'API tokens' }).click()
    await page.getByTestId('token-create').click()
    await page.getByRole('dialog').getByLabel('Token name').fill('after')
    await page.getByTestId('token-submit').click()
    await expect(page.getByTestId('token-value')).toHaveValue('tct_after')
  })

  test('account: API token secret is shown once', async ({ page, mock }) => {
    mock.on('POST', '/tokens', ({ body }) => ({
      status: 201,
      body: { id: 'tok-1', name: (body as { name: string }).name, prefix: 'tct_n5DJnZ', createdAt: new Date().toISOString(), expiresAt: new Date(Date.now() + 365 * 86400_000).toISOString(), lastUsedAt: null, token: 'tct_n5DJnZsecret' },
    }))
    await page.goto('/settings/account?tab=tokens')
    await page.getByTestId('token-create').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Token name').fill('CI exporter')
    await page.getByTestId('token-submit').click()
    await expect(page.getByTestId('token-value')).toHaveValue('tct_n5DJnZsecret')
    await expect(dialog.getByText('It will not be shown again')).toBeVisible()
    expect(mock.last('POST', '/tokens')?.body).toEqual({ name: 'CI exporter' })
    await dialog.getByRole('button', { name: 'Close' }).last().click()
    await page.getByTestId('token-create').click()
    await expect(page.getByTestId('token-value')).toHaveCount(0)
    await expect(page.getByRole('dialog').getByLabel('Token name')).toHaveValue('')
  })

  test('account: disabling TOTP requires a current code', async ({ page, mock }) => {
    mock.on('GET', '/account', () => ({ body: { id: data.USER_ID, email: 'admin@example.test', name: 'Ayu Admin', phone: '', role: 'admin', preferences: {}, totpEnabled: true, hasPassword: true } }))
    mock.on('DELETE', '/account/totp', ({ body }) =>
      (body as { code?: string } | undefined)?.code === '123456'
        ? { status: 204 }
        : { status: 422, body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'r', details: [{ field: 'code', message: 'invalid one-time code' }] } } },
    )
    await page.goto('/settings/account?tab=security')
    await page.getByTestId('totp-disable').click()
    await page.getByLabel('Verification code').fill('000000')
    await page.getByRole('button', { name: 'Disable two-factor authentication' }).last().click()
    await expect(page.getByText('invalid one-time code')).toBeVisible()
    await page.getByLabel('Verification code').fill('123456')
    await page.getByRole('button', { name: 'Disable two-factor authentication' }).last().click()
    await expect(page.getByText('Two-factor authentication is not enabled.')).toBeVisible()
    expect(mock.last('DELETE', '/account/totp')?.body).toEqual({ code: '123456' })
  })

  test('notifications: quick-create opens the dialog and creates a rule', async ({ page, mock }) => {
    mock.on('POST', '/notifications', ({ body }) => ({
      status: 201,
      body: { id: 'n-1', legacyId: 1, calendarId: null, commandId: null, createdAt: new Date().toISOString(), updatedAt: new Date().toISOString(), ...(body as object) },
    }))
    await page.goto('/settings/notifications?create=1')
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByRole('heading', { name: 'New notification' })).toBeVisible()
    await dialog.getByLabel('Event type').selectOption('alarm')
    await expect(dialog.getByText('Alarm types')).toBeVisible()
    await expect(dialog.getByLabel('SMS')).toHaveCount(0)
    await expect(dialog.getByText(/Unavailable here: SMS/)).toBeVisible()
    await dialog.getByLabel('SOS').check()
    await dialog.getByLabel('Email').check()
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    const post = mock.last('POST', '/notifications')
    expect(post?.body).toMatchObject({ type: 'alarm', channels: ['web', 'mail'], attributes: { alarms: 'sos' } })
    expect(post?.body).not.toHaveProperty('notificators')
    await expect(page.getByRole('cell', { name: 'Alarm', exact: true }).first()).toBeVisible()
  })

  test('notifications: test send reports per-channel results', async ({ page, mock }) => {
    mock.on('POST', '/notifications/test', () => ({ body: { items: [{ channel: 'web', status: 'sent' }, { channel: 'mail', status: 'failed', error: 'smtp not reachable' }] } }))
    await page.goto('/settings/notifications')
    await page.getByTestId('open-test-notification').click()
    await page.getByTestId('send-test').click()
    const results = page.getByTestId('test-results')
    await expect(results).toContainText('Sent')
    await expect(results).toContainText('smtp not reachable')
  })

  test('notifications: templates load the default and save subject, digest and body', async ({ page, mock }) => {
    mock.on('GET', /^\/notifications\/templates\/alarm\.sos\/en$/, () => ({
      body: { type: 'alarm.sos', language: 'en', source: 'default', subject: '{{.Device.Name}}: alarm!', digest: '{{.Device.Name}} alarm', body: '<p>{{.Digest}}</p>' },
    }))
    mock.on('PUT', /^\/notifications\/templates\/alarm\.sos\/en$/, () => ({ status: 204 }))
    await page.goto('/settings/notifications')
    await page.getByRole('tab', { name: 'Templates' }).click()
    await page.getByLabel('Event type').selectOption('alarm.sos')
    await page.getByTestId('template-load').click()
    const form = page.getByTestId('template-form')
    await expect(form.getByText('Built-in default', { exact: true })).toBeVisible()
    await form.getByLabel('Subject').fill('SOS from {{.Device.Name}}')
    await form.getByRole('button', { name: 'Save' }).click()
    expect(mock.last('PUT', '/notifications/templates/alarm.sos/en')?.body).toEqual({ subject: 'SOS from {{.Device.Name}}', digest: '{{.Device.Name}} alarm', body: '<p>{{.Digest}}</p>' })
  })

  test('users: create a user with a role', async ({ page, mock }) => {
    await page.goto('/settings/users')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name').fill('Rina Operator')
    await dialog.getByLabel('Email').fill('rina@example.test')
    await dialog.getByLabel('Password').fill('short')
    await dialog.getByLabel('Role').selectOption('manager')
    // quotas are prefilled from the server defaults (GET /users/defaults)
    await expect(dialog.getByLabel('Device limit')).toHaveValue('5')
    await expect(dialog.getByLabel('User limit')).toHaveValue('2')
    await page.getByTestId('form-submit').click()
    await expect(dialog.getByText('Must be at least 10 characters.')).toBeVisible()
    await dialog.getByLabel('Password').fill('long-enough-1')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    const body = mock.last('POST', '/users')?.body as Record<string, unknown>
    expect(body).toMatchObject({ name: 'Rina Operator', email: 'rina@example.test', role: 'manager', password: 'long-enough-1', serverAdmin: false })
    // unchanged defaults are omitted so the server applies limits.deviceLimit / limits.userLimit
    expect(body).not.toHaveProperty('deviceLimit')
    expect(body).not.toHaveProperty('userLimit')
    await expect(page.getByRole('row', { name: /Rina Operator/ })).toHaveCount(1)
  })

  test('users: a changed quota is sent (-1 = unlimited)', async ({ page, mock }) => {
    await page.goto('/settings/users')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name').fill('Uli Unlimited')
    await dialog.getByLabel('Email').fill('uli@example.test')
    await dialog.getByLabel('Password').fill('long-enough-1')
    await expect(dialog.getByLabel('Device limit')).toHaveValue('5')
    await dialog.getByLabel('Device limit').fill('-1')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('POST', '/users')?.body).toMatchObject({ email: 'uli@example.test', role: 'operator', deviceLimit: -1 })
  })

  test('sharing: creating a share shows the one-time public link', async ({ page, mock }) => {
    mock.on('POST', '/shares', ({ body }) => ({
      status: 201,
      body: {
        id: 'sh-1',
        createdBy: data.USER_ID,
        createdAt: new Date().toISOString(),
        accessCount: 0,
        status: 'active',
        token: 'tok123',
        url: 'http://127.0.0.1:8082/share/tok123',
        ...(body as object),
      },
    }))
    await page.goto('/settings/shares')
    await page.getByTestId('create-share').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Device').selectOption({ label: 'Toyota Hilux' })
    await dialog.getByLabel('Label').fill('Delivery run')
    await dialog.getByLabel('Link expires').selectOption('7d')
    await page.getByTestId('share-submit').click()
    await expect(page.getByTestId('share-link')).toHaveValue('http://127.0.0.1:8082/share/tok123')
    const body = mock.last('POST', '/shares')?.body as { name: string; deviceIds: string[]; groupIds: string[]; expiresAt: string }
    expect(body).toMatchObject({ name: 'Delivery run', deviceIds: [data.ids.dev1], groupIds: [] })
    expect(Date.parse(body.expiresAt) - Date.now()).toBeGreaterThan(6 * 86400_000)
  })

  test('calendars: weekly schedule builder fills valid iCalendar data', async ({ page, mock }) => {
    await page.goto('/settings/calendars')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name').fill('Office hours')
    await page.getByTestId('form-submit').click()
    await expect(dialog.getByText('This field is required.')).toBeVisible()
    await dialog.getByLabel('iCalendar data').fill('BEGIN:VEVENT')
    await page.getByTestId('form-submit').click()
    await expect(dialog.getByText('Text must start with BEGIN:VCALENDAR')).toBeVisible()
    await page.getByTestId('generate-schedule').click()
    await expect(dialog.getByLabel('iCalendar data')).toHaveValue(/RRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR/)
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect((mock.last('POST', '/calendars')?.body as { data: string }).data).toContain('BEGIN:VCALENDAR')
  })

  test('calendars: delete warns which objects still use the calendar', async ({ page, mock }) => {
    const ics = 'BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:20260101T080000Z\r\nDTEND:20260101T170000Z\r\nEND:VEVENT\r\nEND:VCALENDAR'
    mock.collections.calendars = [{ id: 'cal-1', legacyId: 1, name: 'Office hours', data: ics, attributes: {} }]
    mock.collections.geofences = mock.collections.geofences.map((g, i) => (i === 0 ? { ...g, calendarId: 'cal-1' } : g))
    mock.collections['reports/schedules'] = [{ id: 'rs-1', name: 'Daily summary', kind: 'summary', every: 'daily', format: 'xlsx', calendarId: 'cal-1', filters: {} }]
    await page.goto('/settings/calendars')
    await page.getByRole('button', { name: 'Actions for Office hours' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    const msg = page.getByTestId('confirm-message')
    await expect(msg).toContainText('This calendar is still used by:')
    await expect(msg).toContainText('Geofences (1): Depot')
    await expect(msg).toContainText('Scheduled reports (1): Daily summary')
    await expect(msg).toContainText('apply at all times')
    await page.getByTestId('confirm-ok').click()
    await expect.poll(() => !!mock.last('DELETE', '/calendars/cal-1')).toBe(true)
  })

  const pages: [string, string][] = [
    ['/settings/account', 'Account'],
    ['/settings/notifications', 'Notifications'],
    ['/settings/users', 'Users'],
    ['/settings/shares', 'Location sharing'],
    ['/settings/calendars', 'Calendars'],
    ['/settings/attributes', 'Computed attributes'],
    ['/settings/media', 'Media'],
    ['/settings/forwarders', 'Forwarding'],
    ['/settings/permissions', 'Permissions'],
  ]
  for (const [path, title] of pages) {
    test(`a11y: ${path} has no violations`, async ({ page }) => {
      await page.goto(path)
      await expect(page.locator('#page-title')).toHaveText(title)
      await expect(page.getByText('Loading…')).toHaveCount(0)
      await expectNoA11yViolations(page, SHELL_EXCLUDE)
    })
  }
})
