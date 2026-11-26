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

    await expect(page.getByTestId('report-csv')).toHaveAttribute('href', /\/api\/v1\/reports\/summary\?.*format=csv/)
    await expect(page.getByTestId('report-xlsx')).toHaveAttribute('href', /format=xlsx/)
    await expect(page.getByTestId('report-csv')).toHaveAttribute('href', new RegExp(`deviceId=${data.ids.dev1}`))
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

  test('queues a background job and lists it', async ({ page, mock }) => {
    await page.goto('/reports')
    await pickDevice(page)
    await page.getByTestId('report-queue').click()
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
  })

  test('creates a schedule', async ({ page, mock }) => {
    await page.goto('/reports')
    await page.getByRole('tab', { name: 'Schedules' }).click()
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name' }).fill('Daily summary')
    await dialog.getByRole('combobox', { name: 'Device', exact: true }).selectOption({ label: 'Toyota Hilux' })
    await dialog.getByLabel('Recipients').fill('ops@example.test, boss@example.test')
    await page.getByTestId('form-submit').click()
    await expect(dialog).toBeHidden()
    const body = mock.last('POST', '/reports/schedules')?.body as { name: string; recipients: string[]; every: string; enabled: boolean; filters: Record<string, unknown> }
    expect(body.name).toBe('Daily summary')
    expect(body.recipients).toEqual(['ops@example.test', 'boss@example.test'])
    expect(body.every).toBe('daily')
    expect(body.enabled).toBe(true)
    expect(body.filters.deviceIds).toEqual([data.ids.dev1])
    // schedules compute their own period: no from/to/period
    expect(body.filters).not.toHaveProperty('from')
    expect(body.filters).not.toHaveProperty('to')
  })

  test('renders a per-device chart report from {key, points:[{t, v}]}', async ({ page, mock }) => {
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
    await page.getByRole('checkbox', { name: 'speed' }).check()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('checkbox', { name: 'ignition' })).toHaveCount(0)
    await page.getByTestId('report-run').click()
    await expect(page.getByTestId('report-chart')).toBeVisible()
    await expect(page.locator('figcaption')).toContainText('speed: 2 values')
    expect(mock.last('GET', '/reports/chart')?.query.get('keys')).toBe('speed')
  })

  test('reports page has no accessibility violations', async ({ page }) => {
    await page.goto('/reports')
    await pickDevice(page)
    await page.getByTestId('report-run').click()
    await expect(page.getByTestId('report-table')).toContainText('Toyota Hilux')
    await expectNoA11yViolations(page, {})
  })
})
