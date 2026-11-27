import { test, expect, data, expectNoA11yViolations } from './fixtures/mockApi'

test.describe('reports', () => {
  test.beforeEach(async ({ mock }) => {
    // `{kind, from, to, timezone, items}` envelope (internal/modules/reports/engine.go)
    mock.on('GET', '/reports/summary', ({ query }) => ({
      body: {
        kind: 'summary',
        from: query.get('from'),
        to: query.get('to'),
        timezone: query.get('timezone'),
        items: [
          {
            deviceId: data.ids.dev1,
            deviceName: 'Toyota Hilux',
            startTime: '2026-01-05T01:00:00Z',
            endTime: '2026-01-05T09:00:00Z',
            distance: 12345,
            averageSpeed: 10,
            maxSpeed: 22,
            engineHours: 3600,
            startHours: 0,
            endHours: 3600,
            spentFuel: 4,
            startOdometer: 1000,
            endOdometer: 13345,
          },
        ],
      },
    }))
    mock.on('POST', '/reports/jobs', ({ body }) => {
      const b = body as { kind: string; filters: Record<string, unknown>; format: string }
      const job = { id: 'job-1', ownerId: data.USER_ID, kind: b.kind, filters: b.filters, format: b.format, status: 'queued', progress: 0, rows: 0, createdAt: new Date().toISOString() }
      mock.collections['reports/jobs'].unshift(job)
      return { status: 202, body: job }
    })
  })

  async function pickDevice(page: import('@playwright/test').Page) {
    await page.getByTestId('report-devices').click()
    await page.getByRole('checkbox', { name: 'Toyota Hilux' }).check()
    await page.keyboard.press('Escape')
  }

  test('requires a target, then runs the summary report and offers CSV/XLSX downloads', async ({ page, mock }) => {
    await page.goto('/reports')
    await expect(page.getByTestId('report-run')).toBeDisabled()
    await expect(page.getByText('Select at least one device or a group.')).toBeVisible()

    await pickDevice(page)
    await page.getByTestId('report-run').click()
    const table = page.getByTestId('report-table')
    await expect(table).toContainText('Toyota Hilux')
    await expect(table).toContainText('12.35 km')

    const req = mock.last('GET', '/reports/summary')!
    expect(req.query.get('deviceId')).toBe(data.ids.dev1)
    expect(req.query.get('format')).toBe('json')
    expect(req.query.get('timezone')).toBe('Asia/Jakarta')

    // exports are fetched (errors are detected before saving) and saved under the server file name
    mock.on('GET', '/reports/summary', ({ query }) =>
      query.get('format') === 'csv'
        ? { contentType: 'text/csv', body: 'Device,Distance\r\n', headers: { 'Content-Disposition': 'attachment; filename=summary-2026-01-05.csv' } }
        : undefined,
    )
    const dl = page.waitForEvent('download')
    await page.getByTestId('report-csv').click()
    expect((await dl).suggestedFilename()).toBe('summary-2026-01-05.csv')
    const csv = mock.last('GET', '/reports/summary')!
    expect(csv.query.get('format')).toBe('csv')
    expect(csv.query.get('deviceId')).toBe(data.ids.dev1)
  })

  test('an export over the row limit shows a localised message with the limit instead of saving an error file', async ({ page, mock }) => {
    const tooLarge = {
      status: 413,
      body: { error: { code: 'report_too_large', message: 'report exceeds the row limit', requestId: 'rid-413', details: { limit: 50000, hint: 'use POST /api/v1/reports/jobs for large reports' } } },
    }
    mock.on('GET', '/reports/summary', () => tooLarge)
    await page.goto('/reports')
    await pickDevice(page)
    let downloads = 0
    page.on('download', () => downloads++)
    await page.getByTestId('report-xlsx').click()
    await expect(page.getByTestId('toast').getByText('The report has more than 50,000 rows. Narrow the period or the selection, or use “Run in background”.')).toBeVisible()
    expect(mock.last('GET', '/reports/summary')?.query.get('format')).toBe('xlsx')
    // the on-screen run shows the same message (with the request id)
    await page.getByTestId('report-run').click()
    await expect(page.getByTestId('report-table')).toContainText('more than 50,000 rows')
    await expect(page.getByTestId('report-table')).toContainText('rid-413')
    expect(downloads).toBe(0)
  })

  test('geofence report requires geofences and sends geofenceId', async ({ page, mock }) => {
    mock.on('GET', '/reports/geofences', ({ query }) => ({
      body: { kind: 'geofences', from: query.get('from'), to: query.get('to'), timezone: query.get('timezone'), items: [] },
    }))
    await page.goto('/reports')
    await page.getByTestId('report-kind').selectOption('geofences')
    await pickDevice(page)
    await expect(page.getByTestId('report-run')).toBeDisabled()
    await expect(page.getByText('Select the geofences to report on.')).toBeVisible()
    await page.getByTestId('report-geofences').click()
    await page.getByRole('checkbox', { name: 'Depot' }).check()
    await page.keyboard.press('Escape')
    await page.getByTestId('report-run').click()
    await expect.poll(() => mock.last('GET', '/reports/geofences')?.query.get('geofenceId')).toBe(data.ids.geo1)
  })

  test('queues a background job in the chosen format and lists it', async ({ page, mock }) => {
    await page.goto('/reports')
    await pickDevice(page)
    await page.getByTestId('report-queue').click()
    await page.getByTestId('report-queue-xlsx').click()
    await expect(page.getByRole('tab', { name: 'Background jobs', selected: true })).toBeVisible()
    await expect(page.getByTestId('jobs-table')).toContainText('Summary')
    const body = mock.last('POST', '/reports/jobs')?.body as { kind: string; format: string; filters: Record<string, unknown> }
    expect(body.kind).toBe('summary')
    expect(body.format).toBe('xlsx')
    // FiltersInput wire form: deviceIds (the server rejects unknown fields such as deviceId)
    expect(body.filters.deviceIds).toEqual([data.ids.dev1])
    expect(body.filters).not.toHaveProperty('deviceId')
    expect(body.filters.timezone).toBe('Asia/Jakarta')
    expect(body.filters.from).toBeTruthy()

    await page.getByRole('tab', { name: 'Run report' }).click()
    await page.getByTestId('report-queue').click()
    await page.getByTestId('report-queue-csv').click()
    await expect.poll(() => (mock.last('POST', '/reports/jobs')?.body as { format: string }).format).toBe('csv')
  })

  test('creates a schedule for several devices and groups', async ({ page, mock }) => {
    await page.goto('/reports')
    await page.getByRole('tab', { name: 'Schedules' }).click()
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog', { name: 'New schedule' })
    await dialog.getByRole('textbox', { name: 'Name' }).fill('Daily summary')
    // device or group is required
    await page.getByTestId('form-submit').click()
    await expect(dialog.getByText('Select at least one device or a group.')).toBeVisible()
    await dialog.getByTestId('field-deviceIds').click()
    await page.getByRole('checkbox', { name: 'Toyota Hilux' }).check()
    await page.getByRole('checkbox', { name: 'Mitsubishi Fuso' }).check()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeVisible()
    await dialog.getByTestId('field-groupIds').click()
    await page.getByRole('checkbox', { name: 'Jakarta Fleet' }).check()
    await page.keyboard.press('Escape')
    await dialog.getByRole('switch', { name: 'Split per day' }).click()
    await dialog.getByLabel('Recipients').fill('ops@example.test, boss@example.test')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    const body = mock.last('POST', '/reports/schedules')?.body as { name: string; recipients: string[]; every: string; enabled: boolean; filters: Record<string, unknown> }
    expect(body.name).toBe('Daily summary')
    expect(body.recipients).toEqual(['ops@example.test', 'boss@example.test'])
    expect(body.every).toBe('daily')
    expect(body.enabled).toBe(true)
    expect(body.filters.deviceIds).toEqual([data.ids.dev2, data.ids.dev1])
    expect(body.filters.groupIds).toEqual([data.ids.grp1])
    expect(body.filters.daily).toBe(true)
    // schedules compute their own period: no from/to/period
    expect(body.filters).not.toHaveProperty('from')
    expect(body.filters).not.toHaveProperty('to')
  })

  test('renders a per-device chart report from {key, points:[{t, v}]} in the user units', async ({ page, mock }) => {
    mock.on('GET', '/telemetry/sensors', () => ({ body: { sensors: [{ key: 'sat', valueType: 'integer', category: 'gnss' }, { key: 'ignition', valueType: 'boolean' }], families: [], units: [], categories: [] } }))
    mock.on('GET', '/reports/chart', () => ({
      body: {
        kind: 'chart',
        from: '2026-01-05T00:00:00Z',
        to: '2026-01-06T00:00:00Z',
        timezone: 'Asia/Jakarta',
        items: [{ deviceId: data.ids.dev1, deviceName: 'Toyota Hilux', key: 'speed', points: [{ t: '2026-01-05T01:00:00Z', v: 5 }, { t: '2026-01-05T01:01:00Z', v: 7 }] }],
      },
    }))
    await page.goto('/reports')
    await page.getByTestId('report-kind').selectOption('chart')
    await pickDevice(page)
    await page.getByRole('button', { name: /Values to chart/ }).click()
    await page.getByRole('checkbox', { name: 'Speed (speed)' }).check()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('checkbox', { name: 'ignition' })).toHaveCount(0)
    await page.getByTestId('report-run').click()
    await expect(page.getByTestId('report-chart')).toBeVisible()
    // 5 and 7 m/s are charted as 18 and 25.2 km/h
    await expect(page.locator('figcaption')).toContainText('Speed (km/h): 2 values, minimum 18 km/h, maximum 25.2 km/h')
    expect(mock.last('GET', '/reports/chart')?.query.get('keys')).toBe('speed')
    await page.getByText('Show data table').click()
    await expect(page.getByRole('cell', { name: '25.2 km/h' })).toBeVisible()
  })

  test('combined report shows routes and event markers per device on a map', async ({ page, mock }) => {
    mock.on('GET', '/reports/combined', ({ query }) => ({
      body: {
        kind: 'combined',
        from: query.get('from'),
        to: query.get('to'),
        timezone: query.get('timezone'),
        items: [
          {
            deviceId: data.ids.dev1,
            deviceName: 'Toyota Hilux',
            route: [
              [106.82, -6.2],
              [106.85, -6.25],
            ],
            events: [{ id: 'ev-c1', deviceId: data.ids.dev1, type: 'ignitionOn', eventTime: '2026-01-05T01:00:00Z', positionId: 4931, attributes: {} }],
            positions: [{ id: 4931, deviceId: data.ids.dev1, latitude: -6.2, longitude: 106.82, speed: 0, address: 'Depot gate' }],
          },
        ],
      },
    }))
    await page.goto('/reports')
    await page.getByTestId('report-kind').selectOption('combined')
    await pickDevice(page)
    await page.getByTestId('report-run').click()
    await expect(page.getByTestId('combined-map')).toBeVisible()
    await expect(page.getByTestId('combined-legend')).toContainText('Toyota Hilux')
    await expect(page.getByTestId('combined-legend')).toContainText('1 events · 2 points')
    const table = page.getByTestId('report-table')
    await expect(table).toContainText('Ignition on')
    await expect(table).toContainText('Depot gate')
  })

  test('reports page has no accessibility violations', async ({ page }) => {
    await page.goto('/reports')
    await pickDevice(page)
    await page.getByTestId('report-run').click()
    await expect(page.getByTestId('report-table')).toContainText('Toyota Hilux')
    await expectNoA11yViolations(page, {})
  })
})
