import { defineConfig, devices } from '@playwright/test'

/**
 * Screenshot run for the user manual (docs/manual). Not a test suite:
 * `npm run manual:screenshots` drives a real, seeded TrackCore server
 * (MANUAL_URL, default http://127.0.0.1:8082) and writes PNGs to
 * docs/manual/img. The run restores the account preferences and deletes
 * every temporary record it created (names start with "Contoh Manual").
 */
export default defineConfig({
  testDir: '.',
  testMatch: 'screenshots.spec.ts',
  timeout: 60 * 60_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: 'list',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: process.env.MANUAL_URL ?? 'http://127.0.0.1:8082',
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 1,
    locale: 'id-ID',
    timezoneId: 'Asia/Jakarta',
    trace: 'off',
    actionTimeout: 15_000,
    navigationTimeout: 30_000,
  },
})
