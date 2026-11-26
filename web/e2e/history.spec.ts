import { test, expect, data, expectNoA11yViolations } from './fixtures/mockApi'

const { ids } = data

/**
 * Mirrors the real `GET /history/route` payload (internal/modules/history):
 * 0-based `band` + label `speedBand`, `bands` thresholds, stops/events with
 * `pointIndex` (stops have no id/address), events placed with lat/lon,
 * stats without a stop count, `timeline`, `simplified`.
 */
function realRoute(opts: { nextCursor?: string; offset?: number; count?: number } = {}) {
  const base = Date.now() - 3600_000
  const offset = opts.offset ?? 0
  const count = opts.count ?? 30
  const points = Array.from({ length: count }, (_, k) => {
    const i = k + offset
    return {
      id: 1000 + i,
      t: new Date(base + i * 60_000).toISOString(),
      lat: -6.2 + i * 0.001,
      lon: 106.82 + i * 0.0015,
      speed: i % 10 === 0 ? 0 : 5 + (i % 7) * 3,
      course: 60,
      ...(i === 10 ? { stop: true, event: 'ignitionOff' } : {}),
      ...(i === 20 ? { event: 'deviceOverspeed' } : {}),
    }
  })
  const bands = [
    { index: 0, label: '0-20', minKmh: 0, maxKmh: 20, minMps: 0, maxMps: 5.555555555555555 },
    { index: 1, label: '20-60', minKmh: 20, maxKmh: 60, minMps: 5.555555555555555, maxMps: 16.666666666666668 },
    { index: 2, label: '60-90', minKmh: 60, maxKmh: 90, minMps: 16.666666666666668, maxMps: 25 },
    { index: 3, label: '90+', minKmh: 90, minMps: 25 },
  ]
  const at = (i: number) => points[i - offset]
  const last = count - 1
  return {
    deviceId: ids.dev1,
    from: new Date(base).toISOString(),
    to: new Date().toISOString(),
    points,
    segments: [
      { fromIndex: 0, toIndex: Math.min(10, last), speedBand: '0-20', band: 0 },
      { fromIndex: Math.min(10, last), toIndex: Math.min(20, last), speedBand: '20-60', band: 1 },
      { fromIndex: Math.min(20, last), toIndex: last, speedBand: '60-90', band: 2 },
    ],
    bands,
    stops:
      offset === 0
        ? [{ startTime: at(10).t, endTime: at(11).t, duration: 60, latitude: at(10).lat, longitude: at(10).lon, positionId: at(10).id, pointIndex: 10, source: 'trips' }]
        : [],
    events:
      offset === 0
        ? [{ id: 'e1', type: 'deviceOverspeed', eventTime: at(20).t, positionId: at(20).id, pointIndex: 20, latitude: at(20).lat, longitude: at(20).lon }]
        : [],
    stats: { distance: 4200, duration: 1740, maxSpeed: 23, averageSpeed: 12, movingAverageSpeed: 13, points: count, simplifiedPoints: count, partial: !!opts.nextCursor },
    timeline: { start: points[0].t, end: points[last].t, duration: last * 60 },
    simplified: false,
    ...(opts.nextCursor ? { nextCursor: opts.nextCursor } : {}),
  }
}

test.describe('history playback', () => {
  test.beforeEach(async ({ mock }) => {
    mock.on('GET', '/history/route', () => ({ body: realRoute() }))
  })

  test('asks for a vehicle when none is selected', async ({ page, mock }) => {
    void mock
    await page.goto('/history')
    await expect(page.getByTestId('history-state')).toContainText('Choose a vehicle')
    await expect(page.getByTestId('play-toggle')).toBeDisabled()
  })

  test('loads the route and drives the timeline controls', async ({ page, mock }) => {
    await page.goto(`/history?deviceId=${ids.dev1}`)
    await expect(page.getByTestId('history-stats')).toContainText('4.2 km')
    await expect(page.getByTestId('history-stops')).toContainText('Stop at')
    await expect(page.getByTestId('history-events')).toContainText('Speed limit exceeded')
    const req = mock.last('GET', '/history/route')
    expect(req?.query.get('deviceId')).toBe(ids.dev1)
    expect(req?.query.get('from')).toBeTruthy()
    await expect(page).toHaveURL(/from=.*to=/)

    const time = page.getByTestId('playback-time')
    const t0 = await time.textContent()
    await page.getByTestId('step-forward').click()
    await expect(time).not.toHaveText(t0 ?? '')

    await page.getByTestId('rate').selectOption('32')
    await page.getByTestId('play-toggle').click()
    await expect(page.getByTestId('play-toggle')).toHaveAttribute('data-playing', 'true')
    await expect.poll(async () => Number(await page.getByTestId('seek').inputValue())).toBeGreaterThan(120)
    await page.getByTestId('play-toggle').click()
    await expect(page.getByTestId('play-toggle')).toHaveAttribute('data-playing', 'false')

    await page.getByTestId('seek').fill('0')
    await expect(page.getByTestId('seek')).toHaveValue('0')

    // keyboard: End jumps to the end, Space plays from the start again
    await page.getByTestId('step-back').focus()
    await page.keyboard.press('End')
    const max = await page.getByTestId('seek').getAttribute('max')
    await expect(page.getByTestId('seek')).toHaveValue(max ?? '')

    // clicking a stop seeks there
    await page.getByTestId('history-stops').getByRole('button').first().click()
    await expect(page.getByTestId('seek')).toHaveValue('600')
  })

  test('exports the route in the chosen format', async ({ page, mock }) => {
    mock.on('GET', '/history/export', () => ({ contentType: 'application/gpx+xml', body: '<gpx/>', headers: { 'Content-Disposition': 'attachment; filename="route.gpx"' } }))
    await page.goto(`/history?deviceId=${ids.dev1}`)
    await expect(page.getByTestId('history-stats')).toBeVisible()
    await page.getByTestId('history-export').click()
    const dl = page.waitForEvent('download')
    await page.getByTestId('export-gpx').click()
    await dl
    const req = mock.last('GET', '/history/export')
    expect(req?.query.get('format')).toBe('gpx')
    expect(req?.query.get('deviceId')).toBe(ids.dev1)
  })

  test('shows the empty state for a period without positions', async ({ page, mock }) => {
    mock.on('GET', '/history/route', () => ({ body: { points: [], segments: [], stops: [], events: [], stats: {} } }))
    await page.goto(`/history?deviceId=${ids.dev2}`)
    await expect(page.getByTestId('history-state')).toContainText('No positions in this period')
  })

  test('shows API errors with the request id', async ({ page, mock }) => {
    mock.on('GET', '/history/route', () => ({
      status: 422,
      body: { error: { code: 'validation_failed', message: 'validation failed', requestId: 'req-hist', details: [{ field: 'to', message: 'range exceeds maximum of 744h0m0s' }] } },
    }))
    await page.goto(`/history?deviceId=${ids.dev2}`)
    await expect(page.getByTestId('history-state')).toContainText('req-hist')
    await expect(page.getByTestId('history-error-detail')).toHaveText('range exceeds maximum of 744h0m0s')
  })

  test('shows the server speed bands in the user unit', async ({ page, mock }) => {
    void mock
    await page.goto(`/history?deviceId=${ids.dev1}`)
    const legend = page.getByRole('region', { name: 'Speed' })
    await expect(legend).toContainText('0–20 km/h')
    await expect(legend).toContainText('≥ 90 km/h')
  })

  test('follows nextCursor pages for long ranges', async ({ page, mock }) => {
    mock.on('GET', '/history/route', ({ query }) => ({
      body: query.get('cursor') === 'page-2' ? realRoute({ offset: 30, count: 10 }) : realRoute({ nextCursor: 'page-2' }),
    }))
    await page.goto(`/history?deviceId=${ids.dev1}`)
    await expect(page.getByTestId('history-stats')).toContainText('40 positions')
    expect(mock.last('GET', '/history/route')?.query.get('cursor')).toBe('page-2')
  })

  test('has no accessibility violations', async ({ page, mock }) => {
    void mock
    await page.goto(`/history?deviceId=${ids.dev1}`)
    await expect(page.getByTestId('history-stats')).toBeVisible()
    await expectNoA11yViolations(page, { exclude: ['.maplibregl-canvas', '.maplibregl-ctrl-attrib'] })
  })
})
