import { defineConfig, devices, type PlaywrightTestConfig } from '@playwright/test'

/**
 * Two modes:
 *
 * - default: mocked E2E. Tests run against the Vite dev server; every
 *   `/api/v1` request and the `/ws/v1/tracking` socket are intercepted by
 *   e2e/fixtures/mockApi.ts (payloads mirror the real backend).
 * - live (opt-in): `E2E_LIVE_URL=http://127.0.0.1:8082 npm run e2e:live` runs
 *   e2e/live/** against a real TrackCore server serving the embedded build
 *   (`npm run build` first). Credentials: E2E_LIVE_EMAIL / E2E_LIVE_PASSWORD
 *   (default: the dev seed admin). Live tests create and delete their own
 *   temporary records.
 */
const PORT = Number(process.env.E2E_PORT ?? 5174)
const LIVE = process.env.E2E_LIVE_URL

const shared: PlaywrightTestConfig['use'] = {
  trace: 'retain-on-failure',
  locale: 'en-GB',
  timezoneId: 'Asia/Jakarta',
}

const mocked: PlaywrightTestConfig = {
  testDir: './e2e',
  // live journeys and the manual screenshot generator (own config) never run in the mocked suite
  testIgnore: ['**/live/**', '**/manual/**'],
  fullyParallel: true,
  use: { ...shared, baseURL: `http://127.0.0.1:${PORT}` },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } }, grepInvert: /@mobile/ },
    { name: 'mobile', use: { ...devices['Pixel 7'] }, grep: /@mobile/ },
  ],
  webServer: {
    command: `npx vite --port ${PORT} --strictPort --host 127.0.0.1`,
    url: `http://127.0.0.1:${PORT}`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
    env: { TRACKCORE_E2E: '1' },
  },
}

const live: PlaywrightTestConfig = {
  testDir: './e2e/live',
  // journeys share one real server and its data: run them in order
  fullyParallel: false,
  workers: 1,
  use: { ...shared, baseURL: LIVE },
  projects: [{ name: 'live', use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 }, baseURL: LIVE } }],
}

export default defineConfig({
  timeout: 45_000,
  expect: { timeout: 8_000 },
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  workers: process.env.CI ? 2 : undefined,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  ...(LIVE ? live : mocked),
})
