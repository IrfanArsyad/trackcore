import { test, expect, expectNoA11yViolations } from './fixtures/mockApi'

// The shared sidebar account-menu trigger has an aria-label that differs from its visible
// text (axe label-content-name-mismatch); owned by src/app/layout and reported upstream.
const SHELL_EXCLUDE: string[] = []

test.describe('points of interest', () => {
  test('creates a point with coordinates', async ({ page, mock }) => {
    await page.goto('/poi')
    await expect(page.getByTestId('state-empty')).toBeVisible()
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Main depot')
    await dialog.getByLabel('Category').fill('depot')
    await dialog.getByLabel('Latitude').fill('95')
    await dialog.getByLabel('Longitude').fill('106.82')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog.getByText('Latitude must be between -90 and 90.')).toBeVisible()
    await dialog.getByLabel('Latitude').fill('-6.2')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    await expect(page.getByTestId('poi-list').getByText('Main depot')).toBeVisible()
    expect(mock.last('POST', '/poi')!.body).toMatchObject({ name: 'Main depot', category: 'depot', latitude: -6.2, longitude: 106.82 })
  })

  test('imports a GeoJSON file after a server dry run', async ({ page, mock }) => {
    // real report: {dryRun, created, errors, rows:[{index, name?, status, message?}]}
    mock.on('POST', '/poi/import', ({ query }) => {
      const dryRun = query.get('dryRun') === 'true'
      return {
        body: {
          dryRun,
          created: 2,
          errors: 1,
          rows: [
            { index: 0, name: 'A', status: 'created', ...(dryRun ? {} : { id: 'p-a' }) },
            { index: 1, name: 'B', status: 'created', ...(dryRun ? {} : { id: 'p-b' }) },
            { index: 2, status: 'error', message: 'name: required' },
          ],
        },
      }
    })
    await page.goto('/poi')
    await page.getByTestId('poi-import-button').click()
    const dialog = page.getByRole('dialog')
    const fc = {
      type: 'FeatureCollection',
      features: [
        { type: 'Feature', properties: { name: 'A' }, geometry: { type: 'Point', coordinates: [106.8, -6.2] } },
        { type: 'Feature', properties: { name: 'B' }, geometry: { type: 'Point', coordinates: [106.9, -6.3] } },
        { type: 'Feature', properties: {}, geometry: { type: 'Point', coordinates: [106.7, -6.1] } },
      ],
    }
    await dialog.getByLabel('GeoJSON file').setInputFiles({ name: 'poi.geojson', mimeType: 'application/geo+json', buffer: Buffer.from(JSON.stringify(fc)) })
    await expect(dialog).toContainText('3 point features found')
    await dialog.getByTestId('poi-import-check').click()
    await expect(dialog.getByTestId('poi-import-result')).toContainText('2 will be created, 1 with errors')
    await expect(dialog.getByRole('table')).toContainText('name: required')
    expect(mock.last('POST', '/poi/import')!.query.get('dryRun')).toBe('true')
    await dialog.getByTestId('poi-import-run').click()
    await expect(dialog.getByTestId('poi-import-result')).toContainText('Created: 2')
    const req = mock.last('POST', '/poi/import')!
    expect(req.query.get('dryRun')).toBe('false')
    expect(req.headers['content-type']).toContain('application/geo+json')
  })

  test('poi page has no accessibility violations', async ({ page, mock: _mock }) => {
    await page.goto('/poi')
    await expect(page.getByTestId('state-empty')).toBeVisible()
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas', ...SHELL_EXCLUDE] })
  })
})

test.describe('external map layers', () => {
  test('validates and saves overlay layers in the real /map/layers shape', async ({ page, mock }) => {
    mock.on('GET', '/map/layers', () => ({
      body: {
        layers: [
          { id: 'a1e08cef-3f54-4db4-a1d3-84e92c255563', name: 'Sea marks', type: 'xyz', urlTemplate: 'https://tiles.openseamap.org/seamark/{z}/{x}/{y}.png', attribution: 'OpenSeaMap', minZoom: 0, maxZoom: 18, opacity: 0.8, enabled: true, position: 0, updatedAt: '2026-11-26T21:13:46.103391+07:00' },
        ],
      },
    }))
    mock.on('PUT', '/map/layers', ({ body }) => {
      const b = body as { layers: Record<string, unknown>[] }
      return { body: { layers: b.layers.map((l, i) => ({ id: `id-${i}`, minZoom: 0, maxZoom: 22, opacity: 1, position: i, updatedAt: '2026-11-26T21:16:23+07:00', ...l })) } }
    })
    await page.goto('/settings/map-layers')
    await expect(page.getByLabel('Display name').first()).toHaveValue('Sea marks')
    await page.getByTestId('add-layer').click()
    const second = page.locator('fieldset').nth(1)
    await second.getByLabel('Display name').fill('Traffic Jakarta')
    await second.getByLabel('Tile URL template').fill('https://tiles.example.com/{z}/{x}.png')
    await page.getByTestId('save-layers').click()
    await expect(second.getByText('XYZ templates need')).toBeVisible()
    await second.getByLabel('Tile URL template').fill('https://tiles.example.com/{z}/{x}/{y}.png')
    await page.getByTestId('save-layers').click()
    await expect(page.getByTestId('toast').first()).toContainText('Map layers saved')
    // the server accepts what GET returns: id is echoed, position follows the list order
    expect(mock.last('PUT', '/map/layers')!.body).toEqual({
      layers: [
        { id: 'a1e08cef-3f54-4db4-a1d3-84e92c255563', name: 'Sea marks', type: 'xyz', urlTemplate: 'https://tiles.openseamap.org/seamark/{z}/{x}/{y}.png', attribution: 'OpenSeaMap', enabled: true, opacity: 0.8, minZoom: 0, maxZoom: 18, position: 0 },
        { name: 'Traffic Jakarta', type: 'xyz', urlTemplate: 'https://tiles.example.com/{z}/{x}/{y}.png', attribution: '', enabled: true, opacity: 0.8, position: 1 },
      ],
    })
    await expectNoA11yViolations(page, { exclude: SHELL_EXCLUDE })
  })

  test('shows server validation errors on the matching layer', async ({ page, mock }) => {
    mock.on('GET', '/map/layers', () => ({ body: { layers: [] } }))
    mock.on('PUT', '/map/layers', () => ({
      status: 422,
      body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'r-ml', details: [{ field: 'layers[0].urlTemplate', message: 'only https layers are allowed' }] } },
    }))
    await page.goto('/settings/map-layers')
    await page.getByTestId('add-layer').click()
    await page.getByLabel('Display name').fill('Local')
    await page.getByLabel('Tile URL template').fill('http://tiles.example.com/{z}/{x}/{y}.png')
    await page.getByTestId('save-layers').click()
    await expect(page.getByText('only https layers are allowed')).toBeVisible()
  })
})
