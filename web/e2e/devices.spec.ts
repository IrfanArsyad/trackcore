import { test, expect, MockApi, expectNoA11yViolations, data } from './fixtures/mockApi'

// The shared sidebar account-menu trigger has an aria-label that differs from its visible
// text (axe label-content-name-mismatch); owned by src/app/layout and reported upstream.
const SHELL_EXCLUDE: string[] = []

test.describe('devices', () => {
  test('lists devices with connection status and creates a device', async ({ page, mock }) => {
    await page.goto('/devices')
    const table = page.getByTestId('data-table')
    await expect(table.getByText('Toyota Hilux')).toBeVisible()
    await expect(table.locator('[data-testid="connection-badge"][data-status="offline"]')).toHaveCount(1)

    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Hino 500')
    await dialog.getByLabel('Identifier (IMEI)').fill('860000000000099')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    await expect(table.getByText('Hino 500')).toBeVisible()

    const req = mock.last('POST', '/devices')!
    expect(req.headers['x-csrf-token']).toBe('test-csrf-token')
    expect(req.body).toMatchObject({ name: 'Hino 500', uniqueId: '860000000000099', groupId: null, category: 'default', disabled: false })
  })

  test('validates required fields and shows server field and conflict errors', async ({ page, mock }) => {
    // real backend: duplicate identifier → 409 conflict; invalid fields → 422 with details
    let calls = 0
    mock.on('POST', '/devices', () => {
      calls++
      if (calls === 1)
        return {
          status: 422,
          body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'r-422', details: [{ field: 'name', message: 'at most 200 characters' }] } },
        }
      return { status: 409, body: { error: { code: 'conflict', message: 'a device with this identifier is already registered', requestId: 'r-409' } } }
    })
    await page.goto('/devices?create=1')
    const dialog = page.getByRole('dialog')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog.getByText('This field is required.').first()).toBeVisible()
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Dup')
    await dialog.getByLabel('Identifier (IMEI)').fill('860000000000001')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog.getByText('at most 200 characters')).toBeVisible()
    await dialog.getByTestId('form-submit').click()
    await expect(dialog.getByTestId('form-error')).toContainText('A device with this identifier is already registered.')
    await expect(dialog.getByTestId('form-error')).toContainText('r-409')
  })

  test('resets odometer and engine hours through the positions accumulators route (hours in ms)', async ({ page, mock }) => {
    mock.on('PUT', new RegExp(`^/positions/accumulators/${data.ids.dev1}$`), ({ body }) => ({ body: { id: 99, deviceId: data.ids.dev1, attributes: body } }))
    await page.goto('/devices')
    await page.getByRole('button', { name: 'Actions for Toyota Hilux' }).click()
    await page.getByRole('menuitem', { name: /odometer/i }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel(/Odometer/)).toHaveValue('120')
    await dialog.getByLabel('Engine hours (h)').fill('13.5')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('PUT', `/positions/accumulators/${data.ids.dev1}`)!.body).toEqual({ totalDistance: 120000, hours: 48_600_000 })
  })

  test('explains that accumulators need a reported position', async ({ page, mock }) => {
    mock.on('PUT', /^\/positions\/accumulators\//, () => ({
      status: 422,
      body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'r-acc', details: [{ field: 'deviceId', message: 'device has no position yet' }] } },
    }))
    await page.goto('/devices')
    await page.getByRole('button', { name: 'Actions for Isuzu ELF' }).click()
    await page.getByRole('menuitem', { name: /odometer/i }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog.getByTestId('form-error')).toContainText('has not reported a position yet')
    await expect(dialog.getByTestId('form-error')).toContainText('r-acc')
  })

  test('edits and deletes a device', async ({ page, mock }) => {
    await page.goto('/devices')
    await page.getByTestId('data-table').getByText('Isuzu ELF').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Isuzu ELF 2')
    await dialog.getByTestId('form-submit').click()
    await expect(page.getByTestId('data-table').getByText('Isuzu ELF 2')).toBeVisible()
    expect(mock.last('PUT', `/devices/${data.ids.dev4}`)?.body).toMatchObject({ name: 'Isuzu ELF 2', uniqueId: '860000000000004' })

    await page.getByRole('button', { name: 'Actions for Daihatsu Granmax' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await expect(page.getByTestId('confirm-message')).toContainText('Daihatsu Granmax')
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByTestId('data-table').getByText('Daihatsu Granmax')).toBeHidden()
    expect(mock.last('DELETE', `/devices/${data.ids.dev3}`)).toBeTruthy()
  })

  test('imports CSV with a dry run showing per-row diagnostics', async ({ page, mock }) => {
    await page.goto('/devices')
    await page.getByTestId('import-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Or paste CSV').fill('uniqueId,name\n123,New tracker\n,Broken\n860000000000001,Toyota Hilux')
    await expect(dialog.getByTestId('import-run')).toBeDisabled()
    await dialog.getByTestId('import-dry-run').click()
    const report = dialog.getByTestId('import-report')
    await expect(report).toContainText('nothing has been saved yet')
    await expect(report.getByTestId('import-created')).toHaveText('1')
    await expect(report.getByTestId('import-errors')).toHaveText('1')
    await expect(report.getByTestId('import-unchanged')).toHaveText('1')
    await expect(report.getByText('uniqueId: required')).toBeVisible()
    const dry = mock.last('POST', '/devices/import')!
    expect(dry.query.get('dryRun')).toBe('true')
    expect(dry.headers['content-type']).toContain('text/csv')
    expect(dry.body).toContain('123,New tracker')

    await dialog.getByTestId('import-run').click()
    await expect(report).toContainText('Import finished')
    expect(mock.last('POST', '/devices/import')!.query.get('dryRun')).toBe('false')
  })

  test('read-only device users see a notice and no write actions', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'operator', deviceReadonly: true, serverAdmin: false } })
    await mock.install(page)
    await page.goto('/devices')
    await expect(page.getByTestId('readonly-notice')).toBeVisible()
    await expect(page.getByTestId('create-button')).toHaveCount(0)
    await expect(page.getByTestId('import-button')).toHaveCount(0)
    // odometer/engine hours need device write access (PUT /positions/accumulators → CanWriteDevice)
    await page.getByRole('button', { name: 'Actions for Toyota Hilux' }).click()
    await expect(page.getByRole('menuitem', { name: 'Show on map' })).toBeVisible()
    await expect(page.getByRole('menuitem', { name: 'Odometer & engine hours' })).toHaveCount(0)
    await page.keyboard.press('Escape')
    await page.getByTestId('data-table').getByText('Toyota Hilux').click()
    await expect(page.getByRole('dialog').getByTestId('form-submit')).toHaveCount(0)
  })

  test('shows the protocol reported by the device in the table and the device form', async ({ page, mock: _mock }) => {
    await page.goto('/devices')
    const table = page.getByTestId('data-table')
    await expect(table.getByRole('columnheader', { name: 'Protocol' })).toBeVisible()
    await expect(table.getByRole('row', { name: /Toyota Hilux/ }).getByTestId('device-protocol')).toHaveText('gt06')
    await table.getByText('Mitsubishi Fuso').click()
    await expect(page.getByRole('dialog').getByTestId('device-protocol-detail')).toContainText('teltonika')
  })

  test('shows an error state with request id when loading fails', async ({ page, mock }) => {
    mock.on('GET', '/devices', () => ({ status: 500, body: { error: { code: 'internal', message: 'boom', requestId: 'req-dev-500' } } }))
    await page.goto('/devices')
    await expect(page.getByTestId('state-error')).toContainText('req-dev-500')
  })

  test('devices page has no accessibility violations', async ({ page, mock: _mock }) => {
    await page.goto('/devices')
    await expect(page.getByTestId('data-table').getByText('Toyota Hilux')).toBeVisible()
    await expectNoA11yViolations(page, { exclude: SHELL_EXCLUDE })
  })
})

test.describe('groups', () => {
  test('renders an accessible tree with keyboard navigation and creates a subgroup', async ({ page, mock }) => {
    await page.goto('/groups')
    const tree = page.getByRole('tree', { name: 'Group hierarchy' })
    await expect(tree.getByRole('treeitem', { name: /Jakarta Fleet/ })).toBeVisible()
    const root = tree.getByRole('treeitem').first()
    await root.focus()
    await page.keyboard.press('ArrowDown')
    await expect(tree.locator('[data-node-id="' + data.ids.grp2 + '"]')).toBeFocused()
    await page.keyboard.press('ArrowLeft')
    await expect(root).toBeFocused()
    await page.keyboard.press('ArrowLeft')
    await expect(root).toHaveAttribute('aria-expanded', 'false')
    await page.keyboard.press('Space')
    await expect(page.getByTestId('group-details')).toContainText('Jakarta Fleet')

    await page.getByRole('button', { name: 'Add subgroup' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('North')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('POST', '/groups')?.body).toMatchObject({ name: 'North', parentId: data.ids.grp1 })
  })

  test('parent options exclude the group itself and its descendants', async ({ page, mock: _mock }) => {
    await page.goto('/groups')
    await page.getByRole('tree').getByText('Jakarta Fleet', { exact: true }).click()
    await page.getByTestId('group-details').getByRole('button', { name: 'Edit' }).click()
    const options = page.getByRole('dialog').getByLabel('Parent group').locator('option')
    await expect(options).toHaveText(['None (top level)'])
  })

  test('groups page has no accessibility violations', async ({ page, mock: _mock }) => {
    await page.goto('/groups')
    await expect(page.getByRole('tree')).toBeVisible()
    await expectNoA11yViolations(page, { exclude: SHELL_EXCLUDE })
  })
})
