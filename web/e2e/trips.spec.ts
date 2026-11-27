import { test, expect, data, expectNoA11yViolations } from './fixtures/mockApi'

// Payloads mirror internal/modules/trips (contracts.Trip / Stop, trips.Summary).
const trip = {
  id: '44444444-4444-4444-8444-000000000001',
  deviceId: data.ids.dev1,
  startTime: '2026-01-05T01:00:00Z',
  endTime: '2026-01-05T01:30:00Z',
  startLat: -6.2,
  startLon: 106.82,
  endLat: -6.25,
  endLon: 106.85,
  startAddress: 'Depot',
  endAddress: 'Customer',
  distance: 12500,
  averageSpeed: 7,
  maxSpeed: 20,
  duration: 1800,
  spentFuel: 2.5,
  startOdometer: 100000,
  endOdometer: 112500,
  engineHours: 1800,
  startPositionId: 4931,
  endPositionId: 4948,
  version: 1,
  driverUniqueId: 'RFID-001',
  driverName: 'Budi',
}
const openTrip = { ...trip, id: '44444444-4444-4444-8444-000000000002', startTime: '2026-01-05T02:00:00Z', endTime: '2026-01-05T02:10:00Z', startAddress: 'Customer', endAddress: null, version: 2, open: true }
const stop = {
  id: '55555555-5555-4555-8555-000000000001',
  deviceId: data.ids.dev1,
  startTime: '2026-01-05T01:30:00Z',
  endTime: '2026-01-05T02:00:00Z',
  latitude: -6.25,
  longitude: 106.85,
  address: 'Customer yard',
  duration: 1800,
  engineHours: 0,
  idle: false,
  spentFuel: 0,
  positionId: 4948,
  startOdometer: 112500,
  endOdometer: 112500,
  version: 2,
}

test.describe('trips & stops', () => {
  test.beforeEach(async ({ mock }) => {
    mock.on('GET', '/trips', () => ({ body: { items: [trip, openTrip] } }))
    mock.on('GET', '/stops', () => ({ body: { items: [stop] } }))
    mock.on('GET', '/trips/summary', () => ({
      body: {
        items: [
          {
            deviceId: data.ids.dev1,
            from: '2026-01-05T00:00:00Z',
            to: '2026-01-06T00:00:00Z',
            distance: 12500,
            averageSpeed: 7,
            maxSpeed: 20,
            engineHours: 1800,
            spentFuel: 2.5,
            startOdometer: 100000,
            endOdometer: 112500,
            trips: 1,
            stops: 1,
            drivingDuration: 1800,
            stopDuration: 1800,
            idleDuration: 0,
            version: 3,
          },
        ],
      },
    }))
  })

  test('asks for a device first, then lists trips, stops and summary', async ({ page, mock }) => {
    await page.goto('/trips')
    await expect(page.getByText('Select a device', { exact: true })).toBeVisible()
    await page.getByRole('combobox', { name: 'Device', exact: true }).selectOption({ label: 'Toyota Hilux' })

    const table = page.getByRole('table')
    await expect(table).toContainText('Depot')
    await expect(table).toContainText('12.5 km')
    await expect(table).toContainText('Ongoing')
    const req = mock.last('GET', '/trips')!
    expect(req.query.get('deviceId')).toBe(data.ids.dev1)
    expect(req.query.get('from')).toBeTruthy()

    await page.getByRole('tab', { name: /Stops/ }).click()
    await expect(page.getByRole('table')).toContainText('Customer yard')
    await expect(page.getByRole('table')).toContainText('Parked')

    await page.getByRole('tab', { name: 'Summary' }).click()
    await expect(page.getByTestId('trips-summary')).toContainText('12.5 km')
    await expect(page.getByTestId('trips-summary')).toContainText('30 min')
  })

  test('shows start and end odometer, counts only loaded tabs and labels a deep-linked range as custom', async ({ page, mock }) => {
    await page.goto(`/trips?deviceId=${data.ids.dev1}&from=2026-01-05T00:00:00.000Z&to=2026-01-06T00:00:00.000Z`)
    await expect(page.getByRole('combobox', { name: 'Time range' })).toHaveValue('custom')
    const table = page.getByRole('table')
    await expect(table).toContainText('Depot')
    await expect(page.getByRole('columnheader', { name: 'Start odometer' })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: 'End odometer' })).toBeVisible()
    const first = table.getByRole('row').nth(1)
    await expect(first).toContainText('100 km')
    await expect(first).toContainText('112.5 km')
    // the trips tab shows its count; the stops tab has not been loaded yet → no "0" badge
    await expect(page.getByRole('tab', { name: /Trips/ })).toContainText('2')
    await expect(page.getByRole('tab', { name: /Stops/ })).toHaveText('Stops')
    expect(mock.last('GET', '/stops')).toBeUndefined()
    await page.getByRole('tab', { name: /Stops/ }).click()
    await expect(page.getByRole('tab', { name: /Stops/ })).toContainText('1')
  })

  test('play back opens history for the trip window', async ({ page }) => {
    await page.goto(`/trips?deviceId=${data.ids.dev1}`)
    await page.getByTestId('trip-playback').first().click()
    await expect(page).toHaveURL(new RegExp(`/history\\?deviceId=${data.ids.dev1}&from=2026-01-05T01`))
  })

  test('admins can recalculate trips', async ({ page, mock }) => {
    mock.on('POST', '/trips/recalculate', ({ body }) => {
      const b = body as { deviceId: string; from: string; to: string }
      return { body: { deviceId: b.deviceId, changed: true, version: 4, from: b.from, to: b.to, trips: 3, stops: 2 } }
    })
    await page.goto(`/trips?deviceId=${data.ids.dev1}`)
    await expect(page.getByRole('table')).toContainText('Depot')
    await page.getByTestId('trips-recalculate').click()
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByTestId('toast').first()).toContainText('Recalculated: 3 trips and 2 stops')
    await expect(page.getByTestId('toast').first()).toContainText('Recomputed')
    const body = mock.last('POST', '/trips/recalculate')?.body as { deviceId: string; from: string; to: string }
    expect(body.deviceId).toBe(data.ids.dev1)
    // the selected range ("To") is sent and honoured by the server
    expect(Date.parse(body.to)).toBeGreaterThan(Date.parse(body.from))
  })

  test('shows API errors with request id', async ({ page, mock }) => {
    mock.on('GET', '/trips', () => ({ status: 500, body: { error: { code: 'internal', message: 'boom', requestId: 'rid-trips' } } }))
    await page.goto(`/trips?deviceId=${data.ids.dev1}`)
    await expect(page.getByTestId('state-error')).toContainText('rid-trips')
  })

  test('trips page has no accessibility violations', async ({ page }) => {
    await page.goto(`/trips?deviceId=${data.ids.dev1}`)
    await expect(page.getByRole('table')).toContainText('Depot')
    await expectNoA11yViolations(page, {})
  })
})
