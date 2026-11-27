import { test, expect, data, MockApi } from './fixtures/mockApi'

/**
 * UI mirrors of server permission rules that differ from the plain
 * "write" capability (internal/modules/sharing Revoke, internal/modules/media Delete).
 */
const share = () => ({
  id: 'sh-1',
  name: 'Delivery run',
  deviceIds: [data.ids.dev1],
  groupIds: [],
  createdAt: new Date().toISOString(),
  expiresAt: new Date(Date.now() + 86400_000).toISOString(),
  revokedAt: null,
  accessCount: 0,
  status: 'active',
})

const media = () => ({ id: 'med-1', deviceId: data.ids.dev1, contentType: 'video/mp4', name: 'front.mp4', size: 2048, createdAt: new Date().toISOString() })

test.describe('permission edge cases', () => {
  test('read-only users can still revoke their share links', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'operator', readonly: true, serverAdmin: false } })
    mock.collections.shares = [share()]
    await mock.install(page)
    await page.goto('/settings/shares')
    await expect(page.getByTestId('readonly-notice')).toBeVisible()
    await expect(page.getByTestId('create-share')).toHaveCount(0)
    await page.getByRole('button', { name: /^Actions for Delivery run/ }).click()
    await page.getByRole('menuitem', { name: 'Revoke' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect.poll(() => !!mock.last('DELETE', '/shares/sh-1')).toBe(true)
  })

  test('device-read-only users may upload but not delete media', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'operator', deviceReadonly: true, serverAdmin: false } })
    mock.collections.media = [media()]
    await mock.install(page)
    await page.goto('/settings/media')
    await expect(page.getByTestId('media-upload')).toBeVisible()
    await page.getByRole('button', { name: 'Open front.mp4' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await expect(dialog.getByRole('button', { name: 'Delete' })).toHaveCount(0)
  })

  test('users with device write access can delete media', async ({ page, mock }) => {
    mock.collections.media = [media()]
    await page.goto('/settings/media')
    await page.getByRole('button', { name: 'Open front.mp4' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect.poll(() => !!mock.last('DELETE', '/media/med-1')).toBe(true)
  })
})
