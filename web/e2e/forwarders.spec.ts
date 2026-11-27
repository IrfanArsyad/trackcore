import { test, expect } from './fixtures/mockApi'

/** Real payload shapes (internal/modules/forwarding View / Delivery). */
function forwarder(over: Record<string, unknown> = {}) {
  return {
    id: 'fwd-1',
    legacyId: 1,
    name: 'Webhook',
    type: 'json',
    data: 'events',
    url: 'https://hooks.example.test/in',
    address: '',
    enabled: true,
    deviceIds: [],
    groupIds: [],
    eventTypes: [],
    authType: 'none',
    authUsername: '',
    timeoutMs: 10000,
    maxQueue: 10000,
    queueDepth: 0,
    deliveredCount: 3,
    failedCount: 1,
    deadCount: 1,
    droppedCount: 0,
    skippedCount: 0,
    lastSuccessAt: null,
    lastError: null,
    lastErrorAt: null,
    attributes: {},
    authSecretSet: false,
    signingSecretSet: true,
    ...over,
  }
}

test.describe('forwarders', () => {
  test.beforeEach(({ mock }) => {
    mock.collections.forwarders = [forwarder()]
  })

  test('the stored signing secret can be removed explicitly', async ({ page, mock }) => {
    await page.goto('/settings/forwarders')
    await page.getByTestId('data-table').getByText('Webhook').click()
    const dialog = page.getByRole('dialog')
    const remove = dialog.getByRole('switch', { name: 'Remove signing secret' })
    await expect(remove).toBeVisible()
    await expect(dialog.getByLabel('Signing secret', { exact: true })).toBeVisible()
    await remove.click()
    await expect(dialog.getByLabel('Signing secret', { exact: true })).toHaveCount(0)
    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('PATCH', '/forwarders/fwd-1')?.body).toMatchObject({ signingSecret: '' })
  })

  test('saving without touching the secret keeps it', async ({ page, mock }) => {
    await page.goto('/settings/forwarders')
    await page.getByTestId('data-table').getByText('Webhook').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('PATCH', '/forwarders/fwd-1')?.body).not.toHaveProperty('signingSecret')
  })

  test('event filter offers real event types only', async ({ page }) => {
    await page.goto('/settings/forwarders')
    await page.getByTestId('data-table').getByText('Webhook').click()
    const dialog = page.getByRole('dialog')
    for (const name of ['Geofence crossed', 'Vehicle nearby', 'Vehicle moved away', 'Moving unaccompanied']) {
      await expect(dialog.getByRole('checkbox', { name, exact: true })).toBeAttached()
    }
    await expect(dialog.getByRole('checkbox', { name: 'Proximity', exact: true })).toHaveCount(0)
  })

  test('delivery log statuses are localised', async ({ page, mock }) => {
    const now = new Date().toISOString()
    mock.on('GET', /^\/forwarders\/fwd-1\/deliveries$/, () => ({
      body: {
        items: [
          { id: 3, forwarderId: 'fwd-1', kind: 'event', status: 'dead', test: false, attempt: 10, httpStatus: 400, latencyMs: 12, error: 'HTTP code 400', createdAt: now },
          { id: 2, forwarderId: 'fwd-1', kind: 'event', status: 'failure', test: false, attempt: 1, httpStatus: 503, latencyMs: 40, error: 'HTTP code 503', createdAt: now },
          { id: 1, forwarderId: 'fwd-1', kind: 'event', status: 'success', test: true, attempt: 1, httpStatus: 200, latencyMs: 8, createdAt: now },
        ],
        nextCursor: '',
      },
    }))
    await page.goto('/settings/forwarders')
    await page.getByRole('button', { name: 'Actions for Webhook' }).click()
    await page.getByRole('menuitem', { name: 'Deliveries' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByText('Failed permanently')).toBeVisible()
    await expect(dialog.getByText('Failed, will retry')).toBeVisible()
    await expect(dialog.getByText('Delivered', { exact: true })).toBeVisible()
    await expect(dialog.getByText('Event (test)')).toBeVisible()
  })
})
