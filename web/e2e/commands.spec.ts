import { test, expect, expectNoA11yViolations, data, type MockApi } from './fixtures/mockApi'

const SHELL_EXCLUDE: { exclude: string[] } = { exclude: [] }

/** Real payload shapes (internal/modules/commands): typed attribute specs, lifecycle states. */
function realCommandsApi(mock: MockApi) {
  mock.on('GET', '/commands/types', () => ({
    body: {
      items: [
        { type: 'custom', attributes: [{ key: 'data', type: 'string', required: true, maxLength: 512 }], risky: true, retryable: false },
        { type: 'engineStop', attributes: [], risky: true, retryable: false },
        { type: 'positionSingle', attributes: [], risky: false, retryable: true },
        { type: 'positionPeriodic', attributes: [{ key: 'frequency', type: 'number', required: true, min: 0, max: 86400, integer: true }], risky: false, retryable: true },
      ],
    },
  }))
}

function commandRecord(over: Record<string, unknown>) {
  const now = new Date().toISOString()
  return {
    id: 'cmd-1',
    legacyId: 1,
    deviceId: data.ids.dev1,
    userId: data.USER_ID,
    idempotencyKey: 'k',
    savedCommandId: null,
    type: 'positionSingle',
    attributes: {},
    channel: 'auto',
    deliveredVia: null,
    state: 'dispatched',
    risky: false,
    approvedBy: null,
    approvedAt: null,
    queuedOffline: false,
    attempts: 1,
    expiresAt: now,
    result: null,
    error: null,
    createdAt: now,
    updatedAt: now,
    ...over,
  }
}

test.describe('commands', () => {
  test.beforeEach(({ mock }) => realCommandsApi(mock))

  test('send: Idempotency-Key is sent and reused when retrying after a 503', async ({ page, mock }) => {
    let calls = 0
    mock.on('POST', '/commands/send', ({ body }) => {
      calls++
      if (calls === 1) return { status: 503, body: { error: { code: 'unavailable', message: 'gateway busy', requestId: 'req-503' } } }
      return { status: 201, body: commandRecord({ ...(body as object), state: 'dispatched' }) }
    })
    await page.goto('/settings/commands')
    await page.getByTestId('open-send-command').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Device').selectOption({ label: 'Toyota Hilux' })
    await dialog.getByLabel('Command type').selectOption('positionSingle')
    await page.getByTestId('command-submit').click()
    await expect(page.getByTestId('command-error')).toContainText('req-503')
    await expect(page.getByTestId('command-error')).toContainText('Retrying is safe')
    await page.getByTestId('command-submit').click()
    await expect(page.getByTestId('command-state')).toHaveText('Sent to device')

    const sends = mock.requests.filter((r) => r.method === 'POST' && r.path === '/commands/send')
    expect(sends).toHaveLength(2)
    const k1 = sends[0].headers['idempotency-key']
    expect(k1).toMatch(/.{8,}/)
    expect(sends[1].headers['idempotency-key']).toBe(k1)
    expect(sends[1].headers['x-csrf-token']).toBe('test-csrf-token')
    expect(sends[1].body).toMatchObject({ deviceId: data.ids.dev1, type: 'positionSingle', channel: 'auto' })
  })

  test('typed parameters are sent with their declared types', async ({ page, mock }) => {
    mock.on('POST', '/commands/send', ({ body }) => ({ status: 201, body: commandRecord({ ...(body as object), state: 'queued' }) }))
    await page.goto('/settings/commands')
    await page.getByTestId('open-send-command').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Device').selectOption({ label: 'Toyota Hilux' })
    await dialog.getByLabel('Command type').selectOption('positionPeriodic')
    await dialog.getByLabel('Interval (seconds)').fill('30')
    await page.getByTestId('command-submit').click()
    await expect(page.getByTestId('command-state')).toHaveText('Queued')
    expect(mock.last('POST', '/commands/send')?.body).toMatchObject({ type: 'positionPeriodic', attributes: { frequency: 30 } })
  })

  test('risky command needs typed confirmation and reports safe-state errors', async ({ page, mock }) => {
    mock.on('POST', '/commands/send', () => ({
      status: 409,
      body: {
        error: {
          code: 'unsafe_state',
          message: 'command rejected: device is not in a verified safe state',
          requestId: 'req-409',
          details: {
            commandId: 'cmd-x',
            reasons: ['device is moving at 11.7 m/s (maximum 1.0 m/s)'],
            reasonCodes: [{ code: 'device_moving', message: 'device is moving at 11.7 m/s (maximum 1.0 m/s)', params: { speed: 11.7, maxSpeed: 1 } }],
          },
        },
      },
    }))
    await page.goto('/settings/commands')
    await page.getByTestId('open-send-command').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Device').selectOption({ label: 'Toyota Hilux' })
    await dialog.getByLabel('Command type').selectOption('engineStop')
    await page.getByTestId('command-submit').click()
    await expect(page.getByTestId('risky-warning')).toBeVisible()
    await expect(page.getByTestId('command-submit')).toBeDisabled()
    expect(mock.last('POST', '/commands/send')).toBeUndefined()
    await page.getByTestId('risky-confirm-input').fill('CONFIRM')
    await page.getByTestId('command-submit').click()
    const err = page.getByTestId('command-error')
    await expect(err).toContainText('Device is not in a safe state')
    // reason codes are localised and speeds shown in the user's unit, not raw m/s
    await expect(page.getByTestId('unsafe-reasons')).toContainText('The device is moving at')
    await expect(page.getByTestId('unsafe-reasons')).not.toContainText('m/s')
    await expect(err).toContainText('req-409')
  })

  test('history: a different administrator approves a pending command', async ({ page, mock }) => {
    const other = '00000000-0000-4000-8000-0000000000bb'
    mock.collections.commands = [
      commandRecord({ id: 'cmd-9', deviceId: data.ids.dev2, userId: other, type: 'engineStop', state: 'pending_approval', risky: true, channel: 'tcp' }),
      commandRecord({ id: 'cmd-8', deviceId: data.ids.dev1, userId: data.USER_ID, type: 'engineResume', state: 'pending_approval', risky: true }),
    ]
    mock.on('POST', /^\/commands\/cmd-9\/approve$/, () => ({ body: commandRecord({ id: 'cmd-9', deviceId: data.ids.dev2, userId: other, type: 'engineStop', state: 'authorized', risky: true }) }))
    await page.goto('/settings/commands')
    await page.getByRole('tab', { name: 'History' }).click()
    await expect(page.getByRole('cell', { name: 'Awaiting approval' })).toHaveCount(2)
    // own request: self-approval is rejected by the server, so only Cancel is offered
    await page.getByRole('button', { name: 'Actions for Engine resume' }).click()
    await expect(page.getByRole('menuitem', { name: 'Approve' })).toHaveCount(0)
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: 'Actions for Engine stop' }).click()
    await page.getByRole('menuitem', { name: 'Approve' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByRole('cell', { name: 'Authorized' })).toBeVisible()
    expect(mock.last('POST', '/commands/cmd-9/approve')).toBeDefined()
  })

  test('saved commands explain device linking', async ({ page, mock: _mock }) => {
    await page.goto('/settings/commands')
    await expect(page.getByTestId('commands-saved-link-note')).toContainText('only for devices they are linked to')
  })

  test('a11y: commands page has no violations', async ({ page, mock: _mock }) => {
    await page.goto('/settings/commands')
    await expect(page.locator('#page-title')).toHaveText('Commands')
    await expect(page.getByText('Loading…')).toHaveCount(0)
    await expectNoA11yViolations(page, SHELL_EXCLUDE)
  })
})
