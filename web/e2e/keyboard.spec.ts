import { test, expect, expectNoA11yViolations } from './fixtures/mockApi'

/** Keyboard-only operation of the shell (TC-28-013). */
test.describe('keyboard-only navigation', () => {
  test('skip link moves focus to the main content', async ({ page }) => {
    await page.goto('/devices')
    await expect(page.getByRole('heading', { level: 1, name: 'Devices' })).toBeVisible()
    await page.keyboard.press('Tab')
    const skip = page.getByRole('link', { name: 'Skip to main content' })
    await expect(skip).toBeFocused()
    await expect(skip).toBeVisible()
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/#main$/)
  })

  test('sidebar links are reachable with Tab and focus moves to the new page title', async ({ page }) => {
    await page.goto('/devices')
    await expect(page.getByRole('heading', { level: 1, name: 'Devices' })).toBeVisible()
    const target = page.getByTestId('nav-geofences')
    for (let i = 0; i < 40 && !(await target.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press('Tab')
    await expect(target).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/geofences/)
    await expect(page.locator('#page-title')).toBeFocused()
    await expect(page.getByTestId('nav-geofences')).toHaveAttribute('aria-current', 'page')
  })

  test('dialogs trap focus, close with Escape and restore focus to the trigger', async ({ page }) => {
    await page.goto('/drivers')
    const create = page.getByTestId('create-button')
    await create.focus()
    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog')
    await expect(dialog).toBeVisible()
    // focus stays inside the dialog while tabbing
    for (let i = 0; i < 12; i++) {
      await page.keyboard.press('Tab')
      expect(await dialog.evaluate((d) => d.contains(document.activeElement))).toBe(true)
    }
    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    await expect(create).toBeFocused()
  })

  test('the account menu opens and is navigable from the keyboard', async ({ page }) => {
    await page.goto('/devices')
    const trigger = page.getByTestId('user-menu')
    await trigger.focus()
    await page.keyboard.press('Enter')
    const menu = page.getByRole('menu')
    await expect(menu).toBeVisible()
    // focus lands on the first item; arrows move through items
    await expect(menu.getByRole('menuitem', { name: 'Account settings' })).toBeFocused()
    await page.keyboard.press('ArrowDown')
    await expect(menu.getByRole('menuitemradio', { name: 'System' })).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(menu).toBeHidden()
    await expect(trigger).toBeFocused()
  })

  test('the sidebar collapses and expands and keeps accessible names', async ({ page }) => {
    await page.goto('/devices')
    await page.getByRole('button', { name: 'Collapse sidebar' }).click()
    const link = page.getByTestId('nav-devices')
    await expect(link).toHaveAccessibleName('Devices')
    await page.getByRole('button', { name: 'Expand sidebar' }).click()
    await expect(page.getByRole('button', { name: 'Collapse sidebar' })).toBeVisible()
  })

  test('dark theme keeps pages free of accessibility violations', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('tc.prefs', JSON.stringify({ theme: 'dark' })))
    await page.goto('/devices')
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    await expect(page.getByRole('heading', { level: 1, name: 'Devices' })).toBeVisible()
    await expect(page.getByTestId('data-table')).toBeVisible()
    await expectNoA11yViolations(page)
  })
})
