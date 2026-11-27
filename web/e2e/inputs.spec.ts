import { test, expect, expectNoA11yViolations } from './fixtures/mockApi'

// Date/time fields and file pickers follow the app language, not the browser locale
// (the browser here runs en-GB; native inputs would show the browser's format and "Choose File").
test.describe('localized form inputs', () => {
  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ language: 'id', timeZone: 'Asia/Jakarta' })))
  })

  test('date-time field shows and accepts the Indonesian format', async ({ page, mock }) => {
    mock.on('POST', '/tokens', ({ body }) => ({
      status: 201,
      body: { id: 'tok-1', name: (body as { name: string }).name, prefix: 'tct_x', createdAt: new Date().toISOString(), expiresAt: null, lastUsedAt: null, token: 'tct_xsecret' },
    }))
    await page.goto('/settings/account?tab=tokens')
    await page.getByTestId('token-create').click()
    const dialog = page.getByRole('dialog')
    const field = dialog.getByLabel('Kedaluwarsa pada')
    await expect(field).toHaveAttribute('placeholder', 'hh/bb/tttt jj.mm')
    await expect(field).toHaveAttribute('lang', 'id-ID')
    await expect(dialog.getByRole('button', { name: 'Buka kalender' })).toBeVisible()
    // ISO typed input is normalised to the app format on blur
    await field.fill('2026-12-31T17:45')
    await field.blur()
    await expect(field).toHaveValue('31/12/2026 17.45')
    // the localized order is day/month/year
    await field.fill('01/02/2027 08.30')
    await field.blur()
    await expect(field).not.toHaveAttribute('aria-invalid', 'true')
    await dialog.getByLabel('Nama token').fill('ekspor')
    await expectNoA11yViolations(page)
    await page.getByTestId('token-submit').click()
    await expect(page.getByTestId('token-value')).toHaveValue('tct_xsecret')
    expect(mock.last('POST', '/tokens')?.body).toEqual({ name: 'ekspor', expiresAt: '2027-02-01T01:30:00.000Z' })
  })

  test('an invalid date is flagged and not submitted as a value', async ({ page }) => {
    await page.goto('/settings/account?tab=tokens')
    await page.getByTestId('token-create').click()
    const field = page.getByRole('dialog').getByLabel('Kedaluwarsa pada')
    await field.fill('31/02/2026 10.00')
    await field.blur()
    await expect(field).toHaveAttribute('aria-invalid', 'true')
  })

  test('file picker uses the app language', async ({ page }) => {
    await page.goto('/poi')
    await page.getByTestId('poi-import-button').click()
    const dialog = page.getByRole('dialog')
    const picker = dialog.getByTestId('file-input')
    await expect(picker).toContainText('Pilih berkas')
    await expect(picker).toContainText('Belum ada berkas')
    await dialog.getByLabel('Berkas GeoJSON').setInputFiles({ name: 'titik.geojson', mimeType: 'application/geo+json', buffer: Buffer.from('{"type":"FeatureCollection","features":[]}') })
    await expect(dialog.getByTestId('file-input-name')).toHaveText('titik.geojson')
    await expectNoA11yViolations(page)
  })
})
