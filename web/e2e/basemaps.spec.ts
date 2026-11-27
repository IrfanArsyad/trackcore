import { test, expect, expectNoA11yViolations } from './fixtures/mockApi'

/** Basemap catalogue, grayscale toggle and marker style (mocked `/tracking/map-config`). */
test.describe('map styles', () => {
  async function openLayers(page: import('@playwright/test').Page) {
    await page.goto('/fleet')
    await expect(page.getByTestId('vehicle-row').first()).toBeVisible()
    await page.getByTestId('layers-button').click()
    const pop = page.getByTestId('layers-popover')
    await expect(pop).toBeVisible()
    return pop
  }

  test('switches between raster and vector basemaps and persists the choice', async ({ page, mock }) => {
    const pop = await openLayers(page)
    const picker = pop.getByRole('radiogroup', { name: 'Map style' })
    await expect(picker.getByRole('radio')).toHaveCount(5)
    await expect(picker.getByRole('radio', { name: 'Standard' })).toHaveAttribute('aria-checked', 'true')
    await expect(pop.getByText('Grayscale map')).toBeVisible()

    await picker.getByRole('radio', { name: 'Dark' }).click()
    await expect(picker.getByRole('radio', { name: 'Dark' })).toHaveAttribute('aria-checked', 'true')
    await expect.poll(() => (mock.last('PUT', '/account')?.body as { preferences?: { mapLayer?: string } })?.preferences?.mapLayer).toBe('dark')

    const styleRequest = page.waitForRequest((r) => r.url().endsWith('/map-styles/vivid.json'))
    await picker.getByRole('radio', { name: 'Vivid navigation' }).click()
    await styleRequest
    await expect.poll(() => (mock.last('PUT', '/account')?.body as { preferences?: { mapLayer?: string } })?.preferences?.mapLayer).toBe('vivid')
    // app layers (vehicle markers + clusters) survive the vector style switch
    const mapEl = page.getByTestId('map')
    await expect(mapEl).toHaveAttribute('data-basemap', 'vivid')
    await expect(mapEl).toHaveAttribute('data-app-layers', /vehicles-clusters.*vehicles-markers/)
    await expect(mapEl).not.toHaveAttribute('data-app-layers', /base/)
    // grayscale only applies to raster basemaps
    await expect(pop.getByText('Grayscale map')).toHaveCount(0)
    // the map keeps working after the style switch
    await expect(page.locator('[role="alert"]', { hasText: 'WebGL' })).toHaveCount(0)
    await expect(page.getByTestId('map-legend')).toBeVisible()

    // keyboard: arrow keys move the selection
    await picker.getByRole('radio', { name: 'Vivid navigation' }).focus()
    await page.keyboard.press('ArrowRight')
    await expect(picker.getByRole('radio', { name: 'Satellite' })).toHaveAttribute('aria-checked', 'true')
    // and back to raster: still there
    await expect(mapEl).toHaveAttribute('data-basemap', 'satellite')
    await expect(mapEl).toHaveAttribute('data-app-layers', /vehicles-clusters.*vehicles-markers/)
  })

  test('tilts vector styles in 3D and resets north/tilt from the keyboard', async ({ page }) => {
    const pop = await openLayers(page)
    const picker = pop.getByRole('radiogroup', { name: 'Map style' })
    // raster styles stay flat: no 3D control
    await expect(page.getByTestId('tilt-3d')).toHaveCount(0)
    const styleRequest = page.waitForRequest((r) => r.url().endsWith('/map-styles/vivid.json'))
    await picker.getByRole('radio', { name: 'Vivid navigation' }).click()
    await styleRequest
    await page.keyboard.press('Escape')
    const tilt = page.getByRole('button', { name: '3D view' })
    await expect(tilt).toHaveAttribute('aria-pressed', 'false')
    await expect(page.getByTestId('reset-view')).toHaveCount(0)
    await tilt.focus()
    await page.keyboard.press('Enter')
    await expect(tilt).toHaveAttribute('aria-pressed', 'true')
    const reset = page.getByRole('button', { name: 'Reset to north and flat view' })
    await expect(reset).toBeVisible()
    await reset.focus()
    await page.keyboard.press('Enter')
    await expect(tilt).toHaveAttribute('aria-pressed', 'false')
    await expect(page.getByTestId('reset-view')).toHaveCount(0)
  })

  test('turns grayscale off and switches vehicle markers to icons', async ({ page, mock }) => {
    const pop = await openLayers(page)
    await pop.getByRole('switch', { name: 'Grayscale map' }).click()
    await expect.poll(() => (mock.last('PUT', '/account')?.body as { preferences?: { mapGrayscale?: boolean } })?.preferences?.mapGrayscale).toBe(false)

    const markers = pop.getByTestId('marker-style')
    await markers.getByLabel('Vehicle icon').check()
    await expect.poll(() => (mock.last('PUT', '/account')?.body as { preferences?: { markerStyle?: string } })?.preferences?.markerStyle).toBe('icon')
    await expect(page.getByTestId('vehicle-row').first().getByTestId('vehicle-icon')).toHaveAttribute('data-marker-style', 'icon')
    await markers.getByLabel('Direction arrow').check()
    await expect(page.getByTestId('vehicle-row').first().getByTestId('vehicle-icon')).toHaveAttribute('data-marker-style', 'arrow')
  })

  test('rolls back the basemap when saving fails', async ({ page, mock }) => {
    mock.on('PUT', '/account', () => ({ status: 422, body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'req-prefs', details: [{ field: 'preferences.mapLayer', message: 'invalid map layer identifier' }] } } }))
    const pop = await openLayers(page)
    const picker = pop.getByRole('radiogroup', { name: 'Map style' })
    await picker.getByRole('radio', { name: 'Classic' }).click()
    await expect(page.getByTestId('toast').first()).toContainText('req-prefs')
    await expect(picker.getByRole('radio', { name: 'Standard' })).toHaveAttribute('aria-checked', 'true')
  })

  test('shows localized basemap names in Indonesian', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ language: 'id' })))
    await page.goto('/fleet')
    await page.getByTestId('layers-button').click()
    const picker = page.getByTestId('layers-popover').getByRole('radiogroup', { name: 'Gaya peta' })
    await expect(picker.getByRole('radio', { name: 'Gelap' })).toBeVisible()
    await expect(picker.getByRole('radio', { name: 'Navigasi cerah' })).toBeVisible()
  })

  test('account preferences offer the same map options and stay accessible', async ({ page, mock }) => {
    await page.goto('/settings/account?tab=preferences')
    const prefs = page.getByTestId('map-preferences')
    await expect(prefs.getByRole('radiogroup', { name: 'Map style' }).getByRole('radio')).toHaveCount(5)
    await prefs.getByRole('radio', { name: 'Satellite' }).click()
    await expect.poll(() => (mock.last('PUT', '/account')?.body as { preferences?: { mapLayer?: string } })?.preferences?.mapLayer).toBe('satellite')
    await expectNoA11yViolations(page)
  })

  test('the layer control has no accessibility violations', async ({ page }) => {
    await openLayers(page)
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas'] })
  })
})
