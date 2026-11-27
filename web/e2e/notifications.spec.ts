import { test, expect, data, expectNoA11yViolations } from './fixtures/mockApi'

// Live socket `notifications` (internal/modules/tracking/ws.go, contracts.WebNotification).
const sos = { userId: data.USER_ID, eventId: '66666666-6666-4666-8666-0000000000a1', type: 'alarm', title: 'SOS alarm', message: 'Toyota Hilux reported an SOS alarm', deviceId: data.ids.dev1 }
const geo = { userId: data.USER_ID, eventId: '66666666-6666-4666-8666-0000000000a2', type: 'geofenceEnter', title: 'Geofence entered', message: 'Toyota Hilux entered Depot', deviceId: data.ids.dev1 }

test.describe('recent notifications', () => {
  test('keeps web notifications after the toast, counts unread and links to the device', async ({ page, mock }) => {
    await page.goto('/activity')
    await expect.poll(() => mock.wsRoute !== null).toBe(true)
    await page.getByTestId('notifications-open').click()
    await expect(page.getByTestId('notifications-empty')).toContainText('No notifications yet')
    await page.keyboard.press('Escape')

    mock.delta({ notifications: [sos] })
    await expect(page.getByTestId('toast').first()).toContainText('SOS alarm')
    await expect(page.getByTestId('notifications-unread')).toHaveText('1')
    mock.delta({ notifications: [geo] })
    await expect(page.getByTestId('notifications-unread')).toHaveText('2')
    await expect(page.getByTestId('notifications-open')).toHaveAccessibleName('Notifications, 2 unread')

    await page.getByTestId('notifications-open').click()
    const items = page.getByTestId('notification-item')
    await expect(items).toHaveCount(2)
    await expect(items.first()).toContainText('Geofence entered') // newest first
    await expect(items.nth(1)).toContainText('Toyota Hilux reported an SOS alarm')
    await expectNoA11yViolations(page, {})
    await page.keyboard.press('Escape')
    await expect(page.getByTestId('notifications-unread')).toHaveCount(0) // seen → read

    // the same event delivered again (resync) is not duplicated
    mock.delta({ notifications: [geo] })
    await page.getByTestId('notifications-open').click()
    await expect(items).toHaveCount(2)
    await items.nth(1).getByRole('button', { name: /SOS alarm/ }).click()
    await expect(page).toHaveURL(new RegExp(`/fleet\\?device=${data.ids.dev1}`))

    await page.getByTestId('notifications-open').click()
    await page.getByTestId('notifications-clear').click()
    await expect(page.getByTestId('notifications-empty')).toBeVisible()
  })
})
