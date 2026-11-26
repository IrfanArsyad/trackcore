import { test, expect, expectNoA11yViolations, data } from './fixtures/mockApi'

// The shared sidebar account-menu trigger has an aria-label that differs from its visible
// text (axe label-content-name-mismatch); owned by src/app/layout and reported upstream.
const SHELL_EXCLUDE: string[] = []

test.describe('geofences', () => {
  test('creates a polygon with the keyboard coordinate editor', async ({ page, mock }) => {
    await page.goto('/geofences')
    await expect(page.getByTestId('geofence-list').getByText('Depot', { exact: true })).toBeVisible()
    await page.getByTestId('create-button').click()
    const editor = page.getByTestId('geofence-editor').first()
    await editor.getByLabel('Name').fill('Warehouse zone')

    // validation: no shape yet
    await editor.getByTestId('geofence-save').click()
    await expect(editor.getByTestId('draw-error')).toContainText('at least 3 distinct corners')

    for (let i = 0; i < 3; i++) await editor.getByTestId('add-vertex').click()
    await editor.getByLabel('Vertex 1 Latitude').fill('-6.2')
    await editor.getByLabel('Vertex 1 Latitude').press('Tab')
    await editor.getByTestId('geofence-save').click()
    await expect(page.getByTestId('geofence-list').getByText('Warehouse zone')).toBeVisible()

    const body = mock.last('POST', '/geofences')!.body as { type: string; geometry: { type: string; coordinates: number[][][] }; name: string }
    expect(body.name).toBe('Warehouse zone')
    expect(body.type).toBe('polygon')
    expect(body.geometry.type).toBe('Polygon')
    const ring = body.geometry.coordinates[0]
    expect(ring).toHaveLength(4)
    expect(ring[0]).toEqual(ring[3])
    expect(ring[0][1]).toBe(-6.2)
  })

  test('creates a circle via centre and radius inputs', async ({ page, mock }) => {
    await page.goto('/geofences?create=1')
    const editor = page.getByTestId('geofence-editor').first()
    await editor.getByText('Circle', { exact: true }).click()
    await editor.getByLabel('Name').fill('Gate')
    await editor.getByLabel('Centre · Latitude').fill('-6.21')
    await editor.getByLabel('Centre · Latitude').press('Tab')
    await editor.getByLabel('Centre · Longitude').fill('106.83')
    await editor.getByLabel('Centre · Longitude').press('Tab')
    await editor.getByLabel('Radius (m)').fill('250')
    await editor.getByLabel('Radius (m)').press('Tab')
    await editor.getByTestId('geofence-save').click()
    await expect(editor).toBeHidden()
    expect(mock.last('POST', '/geofences')!.body).toMatchObject({ type: 'circle', radius: 250, geometry: { type: 'Point', coordinates: [106.83, -6.21] } })
  })

  test('draws a polygon by clicking the map', async ({ page, mock }) => {
    await page.goto('/geofences?create=1')
    const canvas = page.locator('.maplibregl-canvas')
    const webglFailed = await page
      .getByText('WebGL is not available')
      .isVisible({ timeout: 4000 })
      .catch(() => false)
    test.skip(webglFailed, 'WebGL unavailable in this browser')
    await expect(canvas).toBeVisible()
    await page.waitForTimeout(500)
    const box = (await canvas.boundingBox())!
    const pts = [
      [0.3, 0.3],
      [0.6, 0.3],
      [0.5, 0.6],
    ]
    for (const [x, y] of pts) await page.mouse.click(box.x + box.width * x, box.y + box.height * y)
    await page.mouse.dblclick(box.x + box.width * 0.5, box.y + box.height * 0.6)
    const editor = page.getByTestId('geofence-editor').first()
    await expect(editor.getByTestId('draw-instructions')).toContainText('Drag handles')
    await expect(page.getByRole('button', { name: /^Vertex 1\./ })).toBeVisible()
    await editor.getByLabel('Name').fill('Clicked')
    await editor.getByTestId('geofence-save').click()
    await expect(editor).toBeHidden()
    const body = mock.last('POST', '/geofences')!.body as { geometry: { coordinates: number[][][] } }
    expect(body.geometry.coordinates[0]).toHaveLength(4)
  })

  test('assigns a geofence to devices (owners listed by property in one request)', async ({ page, mock }) => {
    mock.links.push({ ownerType: 'device', ownerId: data.ids.dev2, propertyType: 'geofence', propertyId: data.ids.geo1 })
    await page.goto('/geofences')
    await page.getByRole('button', { name: 'Actions for Depot' }).click()
    await page.getByRole('menuitem', { name: 'Assign to devices' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('Mitsubishi Fuso')).toBeChecked()
    await dialog.getByLabel('Toyota Hilux').check()
    await dialog.getByLabel('Mitsubishi Fuso').uncheck()
    await dialog.getByTestId('assign-save').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('POST', '/permissions/bulk')?.body).toEqual([{ ownerType: 'device', ownerId: data.ids.dev1, propertyType: 'geofence', propertyId: data.ids.geo1 }])
    expect(mock.last('DELETE', '/permissions/bulk')?.body).toEqual([{ ownerType: 'device', ownerId: data.ids.dev2, propertyType: 'geofence', propertyId: data.ids.geo1 }])
    const probes = mock.requests.filter((r) => r.method === 'GET' && r.path === '/permissions')
    expect(probes).toHaveLength(1)
    expect(probes[0].query.get('propertyType')).toBe('geofence')
    expect(probes[0].query.get('propertyId')).toBe(data.ids.geo1)
    expect(mock.links).toEqual([{ ownerType: 'device', ownerId: data.ids.dev1, propertyType: 'geofence', propertyId: data.ids.geo1 }])
  })

  test('creates a polyline with its distance from the line', async ({ page, mock }) => {
    await page.goto('/geofences?create=1')
    const editor = page.getByTestId('geofence-editor').first()
    await editor.getByText('Polyline', { exact: true }).click()
    await editor.getByLabel('Name').fill('Toll road')
    for (let i = 0; i < 2; i++) await editor.getByTestId('add-vertex').click()
    await editor.getByLabel('Vertex 2 Latitude').fill('-6.25')
    await editor.getByLabel('Vertex 2 Latitude').press('Tab')
    const dist = editor.getByLabel('Distance from line (m)')
    await expect(dist).toHaveValue('25')
    await dist.fill('60')
    await dist.press('Tab')
    await editor.getByTestId('geofence-save').click()
    await expect(editor).toBeHidden()
    expect(mock.last('POST', '/geofences')!.body).toMatchObject({ type: 'polyline', width: 60, radius: null, geometry: { type: 'LineString' } })
  })

  test('geofences page has no accessibility violations', async ({ page, mock: _mock }) => {
    await page.goto('/geofences')
    await expect(page.getByTestId('geofence-list').getByText('Depot', { exact: true })).toBeVisible()
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas', ...SHELL_EXCLUDE] })
    await page.getByTestId('create-button').click()
    await expect(page.getByTestId('geofence-editor').first()).toBeVisible()
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas', ...SHELL_EXCLUDE] })
  })

  test('mobile shows the list in a bottom sheet @mobile', async ({ page, mock: _mock }) => {
    test.skip(test.info().project.name !== 'mobile', 'mobile only')
    await page.goto('/geofences')
    const sheet = page.getByTestId('bottom-sheet')
    await expect(sheet).toBeVisible()
    await expect(sheet.getByText('Depot', { exact: true })).toBeVisible()
    await page.getByTestId('sheet-handle').press('ArrowUp')
    await expect(sheet).toHaveAttribute('data-snap', 'full')
  })
})
