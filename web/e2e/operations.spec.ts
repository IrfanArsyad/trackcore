import { test, expect, data, expectNoA11yViolations } from './fixtures/mockApi'

test.describe('maintenance', () => {
  // the mock fixture is lazy: make sure every test installs it
  test.beforeEach(({ mock }) => void mock)

  test('creates an item in user units and completes it', async ({ page, mock }) => {
    // POST /maintenance/{id}/complete → 201 Completion (internal/modules/maintenance)
    mock.on('POST', /^\/maintenance\/[^/]+\/complete$/, ({ path, body }) => {
      const b = body as { deviceId: string; notes: string; odometer?: number; hours?: number }
      return {
        status: 201,
        body: { id: 'c1', maintenanceId: path.split('/')[2], deviceId: b.deviceId, completedAt: new Date().toISOString(), completedBy: data.USER_ID, value: b.odometer ?? null, odometer: b.odometer ?? null, hours: b.hours ?? null, notes: b.notes },
      }
    })
    await page.goto('/maintenance')
    await expect(page.getByText('No maintenance items')).toBeVisible()
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name').fill('Oil change')
    await dialog.getByLabel('Start (km)').fill('10000')
    await dialog.getByLabel('Interval (km)').fill('5000')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    const body = mock.last('POST', '/maintenance')?.body as { type: string; start: number; period: number }
    expect(body).toMatchObject({ type: 'totalDistance', start: 10_000_000, period: 5_000_000 })
    await expect(page.getByRole('table')).toContainText('Oil change')

    await page.getByRole('button', { name: 'Actions for Oil change' }).click()
    await page.getByRole('menuitem', { name: 'Mark as done' }).click()
    const complete = page.getByRole('dialog')
    await complete.getByRole('combobox', { name: 'Device', exact: true }).selectOption({ label: 'Toyota Hilux' })
    await complete.getByLabel(/Odometer at service/).fill('10010')
    await page.getByTestId('form-submit').click()
    await expect(complete).toBeHidden()
    const done = mock.last('POST', /\/complete$/)?.body as { deviceId: string; odometer: number }
    expect(done.deviceId).toBe(data.ids.dev1)
    expect(done.odometer).toBe(10_010_000)
  })

  test('validates required fields', async ({ page, mock }) => {
    await page.goto('/maintenance')
    await page.getByTestId('create-button').click()
    await page.getByTestId('form-submit').click()
    await expect(page.getByRole('dialog').getByText('This field is required.').first()).toBeVisible()
    expect(mock.last('POST', '/maintenance')).toBeUndefined()
  })

  test('shows per-device status with due badges', async ({ page, mock }) => {
    mock.on('GET', '/maintenance/status', ({ query }) => ({
      body: {
        deviceId: query.get('deviceId'),
        items: [
          { maintenanceId: 'm1', name: 'Tyres', type: 'totalDistance', start: 0, period: 49000, currentValue: 50000, lastDue: 49000, nextDue: 49000, remaining: -1000, overdue: true, lastCompletion: null },
          { maintenanceId: 'm2', name: 'Engine service', type: 'hours', start: 0, period: 36000000, currentValue: null, lastDue: null, nextDue: 0, remaining: null, overdue: false, lastCompletion: null },
        ],
      },
    }))
    await page.goto('/maintenance')
    await page.getByRole('tab', { name: 'Status by device' }).click()
    await page.getByRole('combobox', { name: 'Device', exact: true }).selectOption({ label: 'Toyota Hilux' })
    await expect(page.getByTestId('maintenance-status')).toContainText('Overdue')
    await expect(page.getByTestId('maintenance-status')).toContainText('Tyres')
    await expect(page.getByTestId('maintenance-status')).toContainText('No data yet')
  })

  test('stores engine-hour thresholds in milliseconds (upstream `hours`)', async ({ page, mock }) => {
    await page.goto('/maintenance?create=1')
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name').fill('Engine service')
    await dialog.getByLabel('Type').selectOption('hours')
    await dialog.getByLabel('Start (h)').fill('0')
    await dialog.getByLabel('Interval (h)').fill('250')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('POST', '/maintenance')?.body).toMatchObject({ type: 'hours', start: 0, period: 900_000_000 })
  })

  test('maintenance page has no accessibility violations', async ({ page }) => {
    await page.goto('/maintenance')
    await expect(page.getByText('No maintenance items')).toBeVisible()
    await expectNoA11yViolations(page, {})
  })
})

test.describe('orders', () => {
  // the mock fixture is lazy: make sure every test installs it
  test.beforeEach(({ mock }) => void mock)

  test('creates an order and moves it through the lifecycle', async ({ page, mock }) => {
    // Real lifecycle: pending → assigned → in_progress → completed; a device on create assigns it.
    mock.on('POST', '/orders', ({ body }) => {
      const b = body as Record<string, unknown>
      const o = { id: '77777777-7777-4777-8777-000000000001', legacyId: 1, fromLatitude: null, fromLongitude: null, toLatitude: null, toLongitude: null, ...b, status: b.deviceId ? 'assigned' : 'pending', createdAt: new Date().toISOString() }
      mock.collections.orders.unshift(o)
      return { status: 201, body: o }
    })
    mock.on('POST', /^\/orders\/[^/]+\/transition$/, ({ path, body }) => {
      const id = path.split('/')[2]
      const o = mock.collections.orders.find((x) => x.id === id)!
      o.status = (body as { status: string }).status
      return { body: o }
    })
    await page.goto('/orders?create=1')
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Order number').fill('INV-001')
    await dialog.getByLabel('Assigned vehicle').selectOption({ label: 'Isuzu ELF' })
    await dialog.getByLabel('Delivery address').fill('Jl. Thamrin 1')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('table')).toContainText('INV-001')
    await expect(page.getByRole('table')).toContainText('Isuzu ELF')
    await expect(page.getByRole('table')).toContainText('Assigned')

    await page.getByRole('button', { name: 'Actions for INV-001' }).click()
    await page.getByRole('menuitem', { name: 'Change status' }).click()
    const tr = page.getByRole('dialog')
    await expect(tr.getByLabel('New status')).toHaveValue('in_progress')
    await tr.getByLabel('Note').fill('Driver Budi')
    await page.getByTestId('form-submit').click()
    await expect(tr).toBeHidden()
    await expect(page.getByRole('table')).toContainText('In progress')
    expect(mock.last('POST', /\/transition$/)?.body).toEqual({ status: 'in_progress', note: 'Driver Budi' })
  })

  test('shows the server conflict when a transition is not allowed', async ({ page, mock }) => {
    mock.collections.orders = [{ id: '77777777-7777-4777-8777-000000000002', uniqueId: 'INV-009', status: 'pending', deviceId: null, attributes: {} }]
    mock.on('POST', /^\/orders\/[^/]+\/transition$/, () => ({
      status: 409,
      body: { error: { code: 'conflict', message: 'transition pending → completed is not allowed', requestId: 'rid-ord', details: { allowed: ['assigned', 'cancelled'], from: 'pending', to: 'completed' } } },
    }))
    await page.goto('/orders')
    await page.getByRole('button', { name: 'Actions for INV-009' }).click()
    await page.getByRole('menuitem', { name: 'Change status' }).click()
    const tr = page.getByRole('dialog')
    // without a device only cancellation is offered
    await expect(tr.getByLabel('New status')).toHaveValue('cancelled')
    await page.getByTestId('form-submit').click()
    await expect(page.getByTestId('form-error')).toContainText('not allowed')
    await expect(page.getByTestId('form-error')).toContainText('rid-ord')
  })

  test('shows the order history timeline', async ({ page, mock }) => {
    mock.collections.orders = [{ id: '77777777-7777-4777-8777-000000000003', uniqueId: 'INV-010', status: 'in_progress', deviceId: data.ids.dev1, attributes: {} }]
    mock.on('GET', /^\/orders\/[^/]+\/history$/, () => ({
      body: {
        items: [
          { id: 1, orderId: 'x', occurredAt: '2026-01-05T01:00:00Z', actorId: data.USER_ID, action: 'create', fromStatus: null, toStatus: 'pending', deviceId: null, note: '' },
          { id: 2, orderId: 'x', occurredAt: '2026-01-05T01:05:00Z', actorId: data.USER_ID, action: 'assign', fromStatus: 'pending', toStatus: 'assigned', deviceId: data.ids.dev1, note: '' },
          { id: 3, orderId: 'x', occurredAt: '2026-01-05T01:10:00Z', actorId: data.USER_ID, action: 'transition', fromStatus: 'assigned', toStatus: 'in_progress', deviceId: data.ids.dev1, note: 'go' },
        ],
      },
    }))
    await page.goto('/orders')
    await page.getByRole('button', { name: 'Actions for INV-010' }).click()
    await page.getByRole('menuitem', { name: 'History' }).click()
    const h = page.getByTestId('order-history')
    await expect(h).toContainText('Vehicle assigned')
    await expect(h).toContainText('In progress')
    await expect(h).toContainText('Toyota Hilux')
    await expect(h).toContainText('go')
  })

  test('filters by status', async ({ page, mock }) => {
    await page.goto('/orders')
    await page.getByTestId('order-status-filter').selectOption('completed')
    await expect.poll(() => mock.last('GET', '/orders')?.query.get('status')).toBe('completed')
  })

  test('orders page has no accessibility violations', async ({ page }) => {
    await page.goto('/orders')
    await expect(page.getByText('No orders')).toBeVisible()
    await expectNoA11yViolations(page, {})
  })
})

test.describe('drivers', () => {
  // the mock fixture is lazy: make sure every test installs it
  test.beforeEach(({ mock }) => void mock)

  test('assigns a driver to devices and groups', async ({ page, mock }) => {
    mock.links.push({ ownerType: 'group', ownerId: data.ids.grp1, propertyType: 'driver', propertyId: 'drv-1' })
    await page.goto('/drivers')
    await page.getByRole('button', { name: 'Actions for Budi Santoso' }).click()
    await page.getByRole('menuitem', { name: 'Assign to devices & groups' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Toyota Hilux').check()
    await dialog.getByRole('tab', { name: /Groups/ }).click()
    await expect(dialog.getByLabel('Jakarta Fleet')).toBeChecked()
    await dialog.getByTestId('assign-save').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('GET', '/permissions')!.query.get('propertyId')).toBe('drv-1')
    expect(mock.last('POST', '/permissions/bulk')?.body).toEqual([{ ownerType: 'device', ownerId: data.ids.dev1, propertyType: 'driver', propertyId: 'drv-1' }])
  })

  test('creates and deletes a driver', async ({ page, mock }) => {
    await page.goto('/drivers')
    await expect(page.getByRole('table')).toContainText('Budi Santoso')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name').fill('Sari Dewi')
    await dialog.getByLabel(/Identifier/).fill('RFID 2')
    await page.getByTestId('form-submit').click()
    await expect(dialog.getByText('The identifier must not contain spaces.')).toBeVisible()
    await dialog.getByLabel(/Identifier/).fill('RFID-002')
    await dialog.getByLabel('Alternative identifiers').fill('0012345, IB-77')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('table')).toContainText('Sari Dewi')
    expect(mock.last('POST', '/drivers')?.body).toMatchObject({ name: 'Sari Dewi', uniqueId: 'RFID-002', identifiers: ['0012345', 'IB-77'] })

    await page.getByRole('button', { name: 'Actions for Budi Santoso' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByRole('table')).not.toContainText('Budi Santoso')
  })

  test('shows vehicle history', async ({ page, mock }) => {
    mock.on('GET', /^\/drivers\/[^/]+\/history$/, () => ({
      body: { items: [{ id: 11, deviceId: data.ids.dev2, driverId: 'drv-1', driverUniqueId: 'RFID-001', from: '2026-01-05T01:00:00Z', to: '2026-01-05T03:00:00Z', fromPositionId: 10, toPositionId: 20 }] },
    }))
    await page.goto('/drivers')
    await page.getByRole('button', { name: 'Actions for Budi Santoso' }).click()
    await page.getByRole('menuitem', { name: 'Vehicle history' }).click()
    await expect(page.getByTestId('driver-history')).toContainText('Mitsubishi Fuso')
  })

  test('read-only users cannot create drivers', async ({ page, mock }) => {
    mock.principal = data.principal({ role: 'viewer', serverAdmin: false })
    await page.goto('/drivers')
    await expect(page.getByTestId('readonly-notice')).toBeVisible()
    await expect(page.getByTestId('create-button')).toHaveCount(0)
  })

  test('drivers page has no accessibility violations', async ({ page }) => {
    await page.goto('/drivers')
    await expect(page.getByRole('table')).toContainText('Budi Santoso')
    await expectNoA11yViolations(page, {})
  })
})
