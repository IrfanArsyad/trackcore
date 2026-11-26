import { test, expect, data, expectNoA11yViolations } from './fixtures/mockApi'

const { ids } = data

test.describe('fleet live view', () => {
  test.beforeEach(async ({ page, mock }) => {
    void mock
    await page.goto('/fleet')
    await expect(page.getByTestId('vehicle-row')).toHaveCount(4)
    await expect(page.getByTestId('ws-status')).toHaveAttribute('data-status', 'live')
  })

  test('lists vehicles with motion, speed and connection status', async ({ page, mock }) => {
    void mock
    await expect(page.getByTestId('vehicle-count')).toHaveText('4')
    const hilux = page.locator(`[data-device-id="${ids.dev1}"]`)
    await expect(hilux.getByTestId('vehicle-name')).toHaveText('Toyota Hilux')
    await expect(hilux.getByTestId('motion-badge')).toContainText('Moving')
    await expect(hilux.getByTestId('vehicle-speed')).toHaveText('64 km/h')
    const granmax = page.locator(`[data-device-id="${ids.dev3}"]`)
    await expect(granmax.getByTestId('connection-badge')).toHaveAttribute('data-status', 'offline')
    await expect(granmax.getByTestId('motion-badge')).toContainText('Stationary')
    await expect(page.locator(`[data-device-id="${ids.dev4}"]`).getByTestId('motion-badge')).toContainText('Idle')
    await expect(page.getByTestId('map-legend')).toContainText(/2\s*Moving/)
  })

  test('filters by search text and status', async ({ page, mock }) => {
    void mock
    await page.getByRole('searchbox', { name: 'Search vehicles' }).fill('fuso')
    await expect(page.getByTestId('vehicle-row')).toHaveCount(1)
    await expect(page.getByTestId('vehicle-name')).toHaveText('Mitsubishi Fuso')
    await page.getByRole('searchbox', { name: 'Search vehicles' }).fill('')
    await page.getByTestId('fleet-status-filter').selectOption('offline')
    await expect(page.getByTestId('vehicle-row')).toHaveCount(1)
    await expect(page.getByTestId('vehicle-name')).toHaveText('Daihatsu Granmax')
    await page.getByRole('searchbox', { name: 'Search vehicles' }).fill('nothing-matches')
    await expect(page.getByTestId('fleet-empty')).toContainText('No vehicles match')
    await page.getByRole('button', { name: 'Clear filters' }).click()
    await expect(page.getByTestId('vehicle-row')).toHaveCount(4)
  })

  test('selecting a vehicle opens the detail card and deep-links it', async ({ page, mock }) => {
    void mock
    await page.locator(`[data-device-id="${ids.dev1}"]`).click()
    await expect(page).toHaveURL(new RegExp(`device=${ids.dev1}`))
    const card = page.getByTestId('vehicle-detail')
    await expect(card.getByTestId('detail-name')).toHaveText('Toyota Hilux')
    await expect(card.getByTestId('trip-progress')).toBeVisible()
    await expect(card.getByTestId('sensors')).toContainText('Battery level')
    await card.getByTestId('action-follow').click()
    await expect(card.getByTestId('action-follow')).toHaveAttribute('aria-pressed', 'true')
    await expect(card.getByTestId('action-history')).toHaveAttribute('href', new RegExp(`/history\\?deviceId=${ids.dev1}`))
    await card.getByTestId('detail-close').click()
    await expect(page.getByTestId('vehicle-detail')).toHaveCount(0)
  })

  test('applies WebSocket deltas to the list', async ({ page, mock }) => {
    const p = { ...data.positions()[0], id: 99, speed: 25, fixTime: new Date().toISOString(), address: 'Jl. Thamrin' }
    // the server sends the position together with the refreshed TrackedDevice
    const d = { ...data.devices().find((x) => x.id === ids.dev1)!, connection: 'online', motion: 'moving', speed: 25, fixTime: p.fixTime, positionId: 99, sensors: p.attributes }
    mock.delta({ positions: [p], devices: [d] })
    const row = page.locator(`[data-device-id="${ids.dev1}"]`)
    await expect(row.getByTestId('vehicle-speed')).toHaveText('90 km/h')
    await expect(row).toContainText('Jl. Thamrin')
  })

  test('uses the server motion/connection of tracked devices and removes `removedDevices`', async ({ page, mock }) => {
    const granmax = page.locator(`[data-device-id="${ids.dev3}"]`)
    const d3 = { ...data.devices().find((x) => x.id === ids.dev3)!, status: 'online', connection: 'online', motion: 'idle' }
    mock.delta({ devices: [d3] })
    await expect(granmax.getByTestId('motion-badge')).toContainText('Idle')
    await expect(granmax.getByTestId('connection-badge')).toHaveAttribute('data-status', 'online')
    mock.delta({ removedDevices: [ids.dev3] })
    await expect(page.getByTestId('vehicle-row')).toHaveCount(3)
  })

  test('requests a resync when a sequence gap is detected', async ({ page, mock }) => {
    mock.delta({ positions: [] }, mock.seq + 5)
    await expect.poll(() => mock.wsMessages.some((m) => (m as { type?: string }).type === 'resync')).toBe(true)
    await expect(page.getByTestId('ws-status')).toHaveAttribute('data-status', 'live')
  })

  test('keyboard: arrow keys move through the list and Enter selects', async ({ page, mock }) => {
    void mock
    const list = page.getByRole('listbox', { name: 'Vehicles' })
    await list.focus()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await expect(page.getByTestId('vehicle-detail')).toBeVisible()
    const second = await page.getByTestId('vehicle-name').nth(1).textContent()
    await expect(page.getByTestId('detail-name')).toHaveText(second ?? '')
    await page.getByTestId('detail-close').click()
    await page.keyboard.press('/')
    await expect(page.getByRole('searchbox', { name: 'Search vehicles' })).toBeFocused()
  })

  test('sort by speed puts the fastest vehicle first', async ({ page, mock }) => {
    void mock
    await page.getByTestId('fleet-sort').selectOption('speed')
    await expect(page.getByTestId('vehicle-name').first()).toHaveText('Toyota Hilux')
  })

  test('has no accessibility violations', async ({ page, mock }) => {
    void mock
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas', '.maplibregl-ctrl-attrib'] })
  })
})

test('shows an error state with retry when the snapshot fails and the socket is down', async ({ page, mock }) => {
  mock.autoSnapshot = false
  mock.on('GET', '/tracking/snapshot', () => ({ status: 503, body: { error: { code: 'unavailable', message: 'down', requestId: 'req-snap' } } }))
  await page.goto('/fleet')
  await expect(page.getByTestId('state-error')).toContainText('req-snap')
})
