import { test, expect, expectNoA11yViolations, data } from './fixtures/mockApi'

test.describe('vehicle icons', () => {
  test('device form: picks the vehicle icon with the keyboard', async ({ page, mock }) => {
    await page.goto('/devices')
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Honda Vario')
    await dialog.getByLabel('Identifier (IMEI)').fill('860000000000123')

    await dialog.getByTestId('category-toggle').click()
    const picker = dialog.getByRole('radiogroup', { name: 'Category' })
    await expect(picker.getByRole('radio', { checked: true })).toHaveText('Default')
    await expect(picker.getByRole('radio', { name: 'Default' })).toBeFocused()
    for (let i = 0; i < 9; i++) await page.keyboard.press('ArrowRight')
    await expect(picker.getByRole('radio', { name: 'Motorcycle' })).toBeFocused()
    await expect(picker.getByRole('radio', { name: 'Motorcycle' })).toHaveAttribute('aria-checked', 'true')
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas'] })

    await dialog.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    expect(mock.last('POST', '/devices')!.body).toMatchObject({ name: 'Honda Vario', category: 'motorcycle' })
  })

  test('device form: editing keeps and changes the category', async ({ page, mock }) => {
    await page.goto('/devices')
    await page.getByRole('button', { name: 'Actions for Mitsubishi Fuso' }).click()
    await page.getByRole('menuitem', { name: 'Edit' }).click()
    const toggle = page.getByRole('dialog').getByTestId('category-toggle')
    await expect(toggle).toHaveAccessibleName('Category Truck')
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await expect(page.getByRole('dialog').getByRole('radiogroup')).toHaveCount(0)
    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const picker = page.getByRole('dialog').getByRole('radiogroup', { name: 'Category' })
    await expect(picker.getByRole('radio', { checked: true })).toHaveText('Truck')
    await expect(picker.getByRole('radio', { checked: true })).toBeFocused()
    await picker.getByRole('radio', { name: 'Bus', exact: true }).click()
    await expect(toggle).toHaveAccessibleName('Category Bus')
    await page.getByRole('dialog').getByTestId('form-submit').click()
    await expect(page.getByRole('dialog')).toBeHidden()
    expect(mock.last('PUT', `/devices/${data.ids.dev2}`)!.body).toMatchObject({ category: 'bus' })
  })

  test('fleet rows show the category icon when markerStyle is "icon"', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ markerStyle: 'icon' })))
    await page.goto('/fleet')
    const row = page.locator(`[data-device-id="${data.ids.dev1}"]`)
    const icon = row.getByTestId('vehicle-icon')
    await expect(icon).toHaveAttribute('data-marker-style', 'icon')
    await expect(icon).toHaveAttribute('data-category', 'pickup')
    // status is never colour-only: the row still says it in text
    await expect(row.getByTestId('motion-badge')).toContainText('Moving')
    await row.click()
    await expect(page.getByTestId('vehicle-detail').getByTestId('vehicle-icon')).toHaveAttribute('data-category', 'pickup')
  })

  test('fleet rows keep the directional arrow by default', async ({ page }) => {
    await page.goto('/fleet')
    await expect(page.locator(`[data-device-id="${data.ids.dev2}"]`).getByTestId('vehicle-icon')).toHaveAttribute('data-marker-style', 'arrow')
  })
})
