import { test as base, expect } from '@playwright/test'
import { MockApi, expectNoA11yViolations } from './fixtures/mockApi'

const SHELL_EXCLUDE: { exclude: string[] } = { exclude: [] }

const test = base

test.describe('permission-aware navigation', () => {
  test('viewer: admin and user management are hidden and guarded', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'viewer', serverAdmin: false, name: 'Vera Viewer' } })
    await mock.install(page)
    await page.goto('/settings/account')
    await expect(page.locator('#page-title')).toHaveText('Account')
    await expect(page.getByTestId('nav-settings')).toBeVisible()
    await expect(page.getByTestId('nav-admin')).toHaveCount(0)
    const settingsNav = page.getByRole('navigation', { name: 'Settings' })
    await expect(settingsNav.getByRole('link', { name: 'Users' })).toHaveCount(0)
    await expect(settingsNav.getByRole('link', { name: 'Permissions' })).toHaveCount(0)
    await expect(settingsNav.getByRole('link', { name: 'Forwarding' })).toHaveCount(0)

    await page.goto('/admin')
    await expect(page.getByTestId('forbidden-page')).toBeVisible()
    await expect(page).toHaveURL(/\/403/)

    await page.goto('/settings/users')
    await expect(page.getByTestId('forbidden-page')).toBeVisible()
    await expectNoA11yViolations(page, SHELL_EXCLUDE)
  })

  test('viewer: data pages are read-only and commands are disabled', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'viewer', serverAdmin: false } })
    await mock.install(page)
    await page.goto('/devices')
    await expect(page.getByTestId('readonly-notice')).toBeVisible()
    await expect(page.getByTestId('create-button')).toHaveCount(0)
    await expect(page.getByTestId('quick-add')).toHaveCount(0)

    await page.goto('/settings/commands')
    await expect(page.getByTestId('open-send-command')).toBeDisabled()
    await expect(page.getByTestId('commands-no-permission')).toBeVisible()
    await expect(page.getByTestId('readonly-notice')).toBeVisible()
  })

  test('limitCommands operator: can edit data and only send saved commands', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'operator', serverAdmin: false, limitCommands: true } })
    await mock.install(page)
    await page.goto('/settings/commands')
    await expect(page.getByTestId('readonly-notice')).toHaveCount(0)
    await page.getByTestId('open-send-command').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Device').selectOption({ label: 'Toyota Hilux' })
    await expect(page.getByTestId('commands-saved-only')).toBeVisible()
    await expect(dialog.getByLabel('Command type')).toHaveCount(0)
  })

  test('tenant admin without server admin sees only the audit log under Admin', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'admin', serverAdmin: false } })
    await mock.install(page)
    await page.goto('/fleet')
    await page.getByTestId('nav-admin').click()
    await expect(page).toHaveURL(/\/admin\/audit/)
    const adminNav = page.getByRole('navigation', { name: 'Admin' })
    await expect(adminNav.getByRole('link')).toHaveCount(1)
    await expect(adminNav.getByRole('link', { name: 'Audit log' })).toBeVisible()
    await page.goto('/admin/protocols')
    await expect(page.getByTestId('forbidden-page')).toBeVisible()
    await page.goto('/settings/users')
    await expect(page.locator('#page-title')).toHaveText('Users')
  })
})
