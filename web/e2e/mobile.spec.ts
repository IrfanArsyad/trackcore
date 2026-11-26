import { test, expect, data } from './fixtures/mockApi'

test.describe('mobile fleet view @mobile', () => {
  test.skip(({ isMobile }) => !isMobile, 'mobile viewport only')

  test.beforeEach(async ({ page, mock }) => {
    void mock
    await page.goto('/fleet')
    await expect(page.getByTestId('bottom-sheet')).toBeVisible()
  })

  test('bottom sheet starts at peek with counts and expands with the keyboard', async ({ page, mock }) => {
    void mock
    const sheet = page.getByTestId('bottom-sheet')
    await expect(sheet).toHaveAttribute('data-snap', 'peek')
    await expect(page.getByTestId('sheet-summary')).toContainText('2 Moving')
    const handle = page.getByTestId('sheet-handle')
    await handle.focus()
    await page.keyboard.press('ArrowUp')
    await expect(sheet).toHaveAttribute('data-snap', 'half')
    await expect(handle).toHaveAttribute('aria-expanded', 'true')
    await expect(page.getByTestId('vehicle-row')).toHaveCount(4)
    await page.keyboard.press('Home')
    await expect(sheet).toHaveAttribute('data-snap', 'full')
    await page.keyboard.press('End')
    await expect(sheet).toHaveAttribute('data-snap', 'peek')
  })

  test('bottom sheet can be dragged up', async ({ page, mock }) => {
    void mock
    const sheet = page.getByTestId('bottom-sheet')
    const box = await page.getByTestId('sheet-handle').boundingBox()
    if (!box) throw new Error('no handle')
    const x = box.x + box.width / 2
    const y = box.y + box.height / 2
    await page.mouse.move(x, y)
    await page.mouse.down()
    for (let i = 1; i <= 10; i++) await page.mouse.move(x, y - i * 35)
    await page.mouse.up()
    await expect(sheet).not.toHaveAttribute('data-snap', 'peek', { timeout: 15_000 })
  })

  test('selecting a vehicle shows its card with a back button', async ({ page, mock }) => {
    void mock
    await page.getByTestId('sheet-handle').click()
    await expect(page.getByTestId('bottom-sheet')).toHaveAttribute('data-snap', 'half')
    await page.locator(`[data-device-id="${data.ids.dev2}"]`).click()
    await expect(page.getByTestId('detail-name')).toHaveText('Mitsubishi Fuso')
    await page.getByTestId('detail-back').click()
    await expect(page.getByTestId('vehicle-row').first()).toBeVisible()
  })

  test('navigation drawer opens from the header', async ({ page, mock }) => {
    void mock
    await page.getByTestId('open-nav').click()
    await expect(page.getByRole('dialog').getByTestId('nav-history')).toBeVisible()
    await page.getByRole('dialog').getByTestId('nav-history').click()
    await expect(page).toHaveURL(/\/history/, { timeout: 15_000 })
  })
})
