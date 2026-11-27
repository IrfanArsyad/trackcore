import { test, expect, MockApi, expectNoA11yViolations, data } from './fixtures/mockApi'

/**
 * Admin area against mocks that mirror the real backend payloads
 * (internal/modules/admin, internal/modules/gateway, internal/modules/identity).
 */
const err = (status: number, code: string, message: string, details?: unknown) => ({
  status,
  body: { error: { code, message, requestId: `req-${code}`, details } },
})

const settingsSchema = {
  items: [
    { key: 'map.defaultZoom', type: 'int', group: 'map', description: 'Initial zoom level', scope: 'public', default: 12, min: 1, max: 22 },
    { key: 'map.layers', type: 'stringList', group: 'map', description: 'Enabled base layers', scope: 'public', default: ['osm'], maxItems: 20 },
    { key: 'geocoder.enabled', type: 'bool', group: 'geocoder', description: 'Enable reverse geocoding', scope: 'admin', default: false },
    { key: 'geocoder.provider', type: 'enum', group: 'geocoder', description: 'Reverse geocoding provider', scope: 'admin', default: 'nominatim', enum: ['nominatim', 'google'] },
    { key: 'notificator.traccar.key', type: 'string', group: 'notifications', description: 'Traccar push key', scope: 'admin', default: '', maxLength: 512, secret: true },
  ],
}
const settingsValues = (over: Record<string, unknown> = {}) => ({
  values: { 'map.defaultZoom': 12, 'map.layers': ['osm', 'sat'], 'geocoder.enabled': false, 'geocoder.provider': 'nominatim', 'notificator.traccar.key': 'set', ...over },
  overrides: { 'map.layers': { updatedAt: '2026-11-26T14:00:00Z', updatedBy: data.USER_ID } },
})

const protocol = (over: Record<string, unknown> = {}) => ({
  id: 'gt06',
  name: 'GT06',
  transports: ['tcp'],
  defaultPort: 5023,
  maxFrame: 32768,
  commands: ['custom', 'engineResume', 'engineStop'],
  status: 'implemented',
  upstream: 'org.traccar.protocol.Gt06ProtocolDecoder@v6.17.0',
  auth: 'imei-login',
  notes: 'IMEI login identifies the device.',
  retrySafe: false,
  config: { enabled: true, port: 5023, transports: ['tcp'], tls: false, source: 'config' },
  runtime: { protocol: 'gt06', running: true, listeners: [{ transport: 'tcp', address: '[::]:5023' }], startedAt: data.ago(600), sessions: 4 },
  ...over,
})
const candidate = {
  id: 'ywt',
  name: 'Ywt',
  transports: ['tcp'],
  defaultPort: 5035,
  status: 'candidate',
  notes: 'candidate: no TrackCore adapter; inventory only',
  config: { enabled: false, port: 5035, transports: ['tcp'], tls: false, source: 'default' },
  runtime: { protocol: 'ywt', running: false, listeners: [], sessions: 0 },
}

const moduleItem = (id: string, over: Record<string, unknown> = {}) => ({
  id,
  version: '1.0.0',
  description: `${id} module`,
  required: false,
  dependencies: [],
  dependents: [],
  enabled: true,
  running: true,
  startedAt: data.ago(600),
  desiredEnabled: true,
  pinnedByConfig: false,
  restartRequired: false,
  ...over,
})

test.describe('admin area', () => {
  test('server settings render from the real schema and save only changed keys', async ({ page, mock }) => {
    mock.on('GET', '/admin/settings/schema', () => ({ body: settingsSchema }))
    mock.on('GET', '/admin/settings', () => ({ body: settingsValues() }))
    mock.on('PUT', '/admin/settings', ({ body }) => ({ body: settingsValues(body as Record<string, unknown>) }))

    await page.goto('/admin/server')
    // one group per tab: the first group is open, the others are hidden
    const tabs = page.getByTestId('settings-tabs')
    await expect(tabs.getByRole('tab', { name: 'Address lookup' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByLabel('Geocoding provider', { exact: true })).toBeVisible()
    await expect(page.getByLabel('Base map layers', { exact: true })).toHaveCount(0)

    await tabs.getByRole('tab', { name: 'Notification channels' }).click()
    const secret = page.getByLabel('Traccar push relay key', { exact: true })
    await expect(secret).toHaveValue('')
    await expect(secret).toHaveAttribute('placeholder', 'Unchanged (write-only)')

    await tabs.getByRole('tab', { name: 'Map' }).click()
    await expect(page).toHaveURL(/[?&]group=map/)
    await expect(page.getByLabel('Base map layers', { exact: true })).toHaveValue('osm\nsat')
    await expect(page.locator('[data-setting="map.layers"]')).toContainText('Customised')

    await expectNoA11yViolations(page)

    // a search lists the matches of every group, without tabs
    await page.getByLabel('Search settings').fill('provider')
    await expect(tabs).toHaveCount(0)
    await expect(page.getByLabel('Geocoding provider', { exact: true })).toBeVisible()
    await page.getByLabel('Search settings').fill('')

    // invalid value is caught client-side (min from the schema); saving from another tab opens the invalid field's tab
    await tabs.getByRole('tab', { name: 'Map' }).click()
    await page.getByLabel('Initial zoom', { exact: true }).fill('0')
    await tabs.getByRole('tab', { name: 'Address lookup' }).click()
    await expect(tabs.getByRole('tab', { name: 'Map' })).toContainText('1')
    await page.getByTestId('settings-save').click()
    await expect(tabs.getByRole('tab', { name: 'Map' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByText('Must be at least 1.')).toBeVisible()
    await expect(page.getByLabel('Initial zoom', { exact: true })).toBeFocused()
    expect(mock.last('PUT', '/admin/settings')).toBeUndefined()

    await page.getByLabel('Initial zoom', { exact: true }).fill('14')
    await page.locator('[data-setting="map.layers"]').getByRole('button', { name: /Use default/ }).click()
    await expect(page.getByTestId('settings-dirty')).toContainText('2')
    await page.getByTestId('settings-save').click()
    await expect(page.getByTestId('toast').getByText('Server settings saved.')).toBeVisible()
    const put = mock.last('PUT', '/admin/settings')!
    expect(put.body).toEqual({ 'map.defaultZoom': 14, 'map.layers': null })
    expect(put.headers['x-csrf-token']).toBe('test-csrf-token')
    await expect(page.getByTestId('settings-dirty')).toHaveCount(0)
  })

  test('server settings show per-key validation errors from the server', async ({ page, mock }) => {
    mock.on('GET', '/admin/settings/schema', () => ({ body: settingsSchema }))
    mock.on('GET', '/admin/settings', () => ({ body: settingsValues() }))
    mock.on('PUT', '/admin/settings', () => err(422, 'validation_failed', 'validation failed', [{ field: 'geocoder.provider', message: 'must be one of nominatim, google' }]))
    await page.goto('/admin/server')
    await page.getByLabel('Geocoding provider', { exact: true }).selectOption('google')
    await page.getByTestId('settings-save').click()
    await expect(page.locator('[data-setting="geocoder.provider"]')).toContainText('must be one of nominatim, google')
  })

  test('protocols list implemented adapters and show listener conflicts', async ({ page, mock }) => {
    mock.on('GET', '/admin/protocols', () => ({ body: { items: [protocol(), candidate] } }))
    mock.on('PUT', '/admin/protocols/gt06', () => err(409, 'conflict', 'listener configuration conflict', ['tcp port 5024 is already used by teltonika']))

    await page.goto('/admin/protocols')
    await expect(page.getByRole('cell', { name: '5023', exact: true })).toBeVisible()
    await expect(page.getByText('TCP [::]:5023')).toBeVisible()
    await expect(page.getByRole('cell', { name: /Ywt/ })).toHaveCount(0)
    await expectNoA11yViolations(page)

    await page.getByRole('button', { name: 'Edit GT06' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByText('Saving restarts this listener')).toBeVisible()
    await dialog.getByLabel('Port').fill('70000')
    await dialog.getByTestId('protocol-save').click()
    await expect(dialog.getByText('Enter a port between 1 and 65535.')).toBeVisible()

    await dialog.getByLabel('Port').fill('5024')
    await dialog.getByTestId('protocol-save').click()
    await expect(dialog.getByText('Conflicts: tcp port 5024 is already used by teltonika')).toBeVisible()
    expect(mock.last('PUT', '/admin/protocols/gt06')!.body).toEqual({ enabled: true, port: 5024, transports: ['tcp'] })
  })

  test('candidate protocols are inventory only and cannot be enabled', async ({ page, mock }) => {
    mock.on('GET', '/admin/protocols', () => ({ body: { items: [protocol(), candidate] } }))
    await page.goto('/admin/protocols')
    await page.getByLabel('Show').selectOption('candidate')
    await page.getByRole('button', { name: 'Edit Ywt' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByText('cannot be enabled')).toBeVisible()
    await expect(dialog.getByRole('switch', { name: 'Enabled' })).toBeDisabled()
  })

  test('module disable is blocked by a dependency error', async ({ page, mock }) => {
    mock.on('GET', '/admin/modules', () => ({
      body: {
        items: [
          moduleItem('devices', { required: true, dependents: ['trips'] }),
          moduleItem('trips', { dependencies: ['devices'], dependents: ['reports'] }),
          moduleItem('reports', { dependencies: ['trips'] }),
          moduleItem('media', { pinnedByConfig: true }),
        ],
      },
    }))
    mock.on('PUT', '/admin/modules/trips', () => err(409, 'conflict', 'module trips is required by enabled modules', { enabledDependents: ['reports'] }))

    await page.goto('/admin/modules')
    await expect(page.getByTestId('module-switch-devices')).toBeDisabled()
    await expect(page.getByTestId('module-switch-media')).toBeDisabled()
    await expect(page.locator('[data-module="media"]')).toContainText('Pinned by configuration')
    await page.getByTestId('module-switch-trips').click()
    const alert = page.getByTestId('dependency-error')
    await expect(alert).toContainText('Trips and stops cannot be changed')
    await expect(alert).toContainText('Disable these modules first: Reports')
    await expect(page.getByTestId('restart-banner')).toHaveCount(0)
  })

  test('module change shows the restart banner from the PUT result', async ({ page, mock }) => {
    mock.on('GET', '/admin/modules', () => ({ body: { items: [moduleItem('reports')] } }))
    mock.on('PUT', '/admin/modules/reports', () => ({ body: { id: 'reports', enabled: false, restartRequired: true } }))
    await page.goto('/admin/modules')
    await page.getByTestId('module-switch-reports').click()
    await expect(page.getByTestId('restart-banner')).toBeVisible()
    await expect(page.locator('[data-module="reports"]')).toContainText('After restart: Disabled')
    expect(mock.last('PUT', '/admin/modules/reports')!.body).toEqual({ enabled: false })
  })

  test('backup restore requires the RESTORE phrase and sends it', async ({ page, mock }) => {
    const name = 'trackcore-20261101T020000Z.tcbk'
    mock.on('GET', '/admin/backups', () => ({ body: { items: [{ name, size: 1048576, createdAt: data.ago(3600), sha256: 'ab'.repeat(32) }] } }))
    mock.on('POST', `/admin/backups/${name}/restore`, () => ({ body: { name, restoredAt: new Date().toISOString(), durationMs: 4200, restartRequired: true } }))

    await page.goto('/admin/backups')
    await page.getByRole('button', { name: `Actions for ${name}` }).click()
    await page.getByRole('menuitem', { name: 'Restore' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('replaces ALL current data')
    await expect(dialog.getByTestId('confirm-ok')).toBeDisabled()
    await dialog.getByRole('textbox').fill(name)
    await expect(dialog.getByTestId('confirm-ok')).toBeDisabled()
    await dialog.getByRole('textbox').fill(`RESTORE ${name}`)
    await dialog.getByTestId('confirm-ok').click()
    await expect(page.getByTestId('toast').getByText(/Backup restored in/)).toBeVisible()
    expect(mock.last('POST', `/admin/backups/${name}/restore`)!.body).toEqual({ confirm: `RESTORE ${name}` })
  })

  test('backup creation explains a missing passphrase (412)', async ({ page, mock }) => {
    mock.on('GET', '/admin/backups', () => ({ body: { items: [] } }))
    mock.on('POST', '/admin/backups', () => err(412, 'precondition_failed', 'precondition failed', { reason: 'backup.passphrase is not configured' }))
    await page.goto('/admin/backups')
    await page.getByTestId('backup-create').click()
    await expect(page.getByTestId('backup-not-configured')).toContainText('backup.passphrase')
  })

  test('packet inspector shows a hex dump and replay decodes in isolation', async ({ page, mock }) => {
    mock.on('GET', '/admin/protocols', () => ({ body: { items: [protocol(), candidate] } }))
    mock.on('GET', '/admin/packets', () => ({
      body: {
        items: [
          { id: 11787, time: data.ago(30), protocol: 'gt06', transport: 'tcp', direction: 'in', remote: '10.0.0.5:4242', uniqueId: '860000000000001', length: 14, truncated: false, hex: '78780d0100000000000000010001' },
        ],
        nextCursor: '11787',
      },
    }))
    mock.on('POST', '/admin/packets/replay', () => ({
      body: { protocol: 'gt06', transport: 'tcp', frames: [{ hex: '78780d01', identify: '860000000000001', positions: [{ latitude: -6.2, longitude: 106.8, valid: true }], responses: ['78780501'] }] },
    }))

    await page.goto('/admin/packets')
    await page.getByRole('row', { name: /860000000000001/ }).click()
    await expect(page.getByTestId('hex-dump')).toContainText('00000000  78 78 0d 01')
    await page.getByRole('button', { name: 'Replay this packet' }).click()

    const panel = page.getByTestId('replay-panel')
    await panel.getByLabel('Packet (hex)').fill('zz')
    await panel.getByTestId('replay-submit').click()
    await expect(panel.getByText('Enter an even number of hexadecimal characters.')).toBeVisible()

    await panel.getByLabel('Packet (hex)').fill('78 78 0D 01')
    await panel.getByTestId('replay-submit').click()
    await expect(page.getByTestId('replay-summary')).toContainText('Frames decoded: 1 · Positions: 1')
    await expect(page.getByTestId('replay-summary')).toContainText('Identified as 860000000000001')
    expect(mock.last('POST', '/admin/packets/replay')!.body).toEqual({ protocol: 'gt06', hex: '78780d01' })

    // keyset pagination with the packet id cursor
    await page.getByRole('button', { name: 'Load more' }).click()
    await expect.poll(() => mock.last('GET', '/admin/packets')?.query.get('cursor')).toBe('11787')
  })

  test('connections show the gateway summary and sessions', async ({ page, mock }) => {
    mock.on('GET', '/admin/connections', () => ({
      body: {
        stats: { sessions: 1, devicesOnline: 1, byProtocol: {}, counters: {}, ingest: { workers: 8, capacity: 10000, depth: 3, inFlight: 0 }, maxConnections: 20000, quarantined: 0, runningProtocols: ['gt06', 'osmand'] },
        sessions: [
          { id: 1, protocol: 'gt06', transport: 'tcp', remote: '10.0.0.9:5100', state: 'active', deviceId: data.ids.dev1, tenantId: data.TENANT, uniqueId: '860000000000001', connectedAt: data.ago(300), lastSeen: data.ago(5), bytesIn: 2048, bytesOut: 512, framesIn: 20, framesOut: 20, errors: 0 },
        ],
      },
    }))
    await page.goto('/admin/connections')
    await expect(page.getByTestId('gateway-summary')).toContainText('gt06, osmand')
    await expect(page.getByTestId('gateway-summary')).toContainText('3 / 10,000')
    await expect(page.getByRole('cell', { name: /Toyota Hilux/ })).toBeVisible()
  })

  test('jobs run synchronously and the outbox lists consumers', async ({ page, mock }) => {
    mock.on('GET', '/admin/jobs', () => ({
      body: { items: [{ name: 'identity.cleanup', intervalSeconds: 600, enabled: true, nextRunAt: data.ago(-300), lastRunAt: data.ago(300), lastStatus: 'success', lastDurationMs: 4, runCount: 3 }] },
    }))
    mock.on('POST', '/admin/jobs/identity.cleanup/run', () => ({ body: { name: 'identity.cleanup', ran: true, status: 'success', durationMs: 5 } }))
    mock.on('GET', '/admin/outbox', () => ({ body: { consumers: [{ consumer: 'admin.stats', pending: 2, leased: 1, dead: 3, lagSeconds: 12 }], processed: 43064, failed: 3 } }))
    mock.on('POST', '/admin/outbox/admin.stats/requeue', () => ({ body: { consumer: 'admin.stats', requeued: 3 } }))

    await page.goto('/admin/jobs')
    await page.getByRole('button', { name: 'Run identity.cleanup now' }).click()
    await expect(page.getByTestId('confirm-message')).toContainText('Remove expired sessions and tokens')
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByTestId('toast').getByText('Job identity.cleanup finished: success.')).toBeVisible()
    await page.getByRole('tab', { name: /Outbox/ }).click()
    await expect(page.getByTestId('outbox-totals')).toContainText('43,064')
    await page.getByRole('button', { name: 'Requeue failed messages of admin.stats' }).click()
    await page.getByTestId('confirm-ok').click()
    await expect(page.getByTestId('toast').getByText('Failed messages requeued for admin.stats.')).toBeVisible()
  })

  test('health page shows problems, components, readiness checks and statistics', async ({ page, mock }) => {
    mock.on('GET', '/admin/health', () => ({
      body: {
        status: 'degraded',
        time: new Date().toISOString(),
        problems: ['outbox consumer admin.stats has 3 dead messages'],
        database: { ok: true, latencyMs: 0.3, maxConns: 30, acquiredConns: 2, idleConns: 16 },
        outbox: [],
        jobs: [],
        modules: [{ manifest: { id: 'gateway', version: '1.0.0' }, enabled: true, running: true, dependents: [] }],
        disks: [{ purpose: 'data', path: './data', freeBytes: 5e9, totalBytes: 1e10, freePercent: 50 }],
      },
    }))
    mock.on('GET', '/admin/statistics', () => ({
      body: { from: '2026-10-28', to: '2026-11-26', tenants: 1, devices: 6, devicesOnline: 2, messagesStored: 5888, days: [{ day: '2026-11-26', activeDevices: 6, messagesStored: 5888, protocols: { gt06: 5888 } }], runtime: { version: 'dev', goVersion: 'go1.27', uptimeSeconds: 260 } },
    }))
    await page.route('**/readyz', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ready: true, checks: { database: 'ok', listeners: 'ok', migrations: 'ok' } }) }))
    await page.goto('/admin/health')
    await expect(page.getByTestId('health-summary')).toContainText('Degraded')
    await expect(page.getByTestId('health-summary')).toContainText('3 dead messages')
    await expect(page.getByTestId('health-summary')).toContainText('Device listeners')
    await expect(page.getByRole('rowheader', { name: 'Module Device gateway' })).toBeVisible()
    await expect(page.getByTestId('health-stats')).toContainText('5,888')
  })

  test('registers an unknown device into a tenant', async ({ page, mock }) => {
    mock.on('GET', '/admin/unknown-devices', () => ({
      body: { items: [{ uniqueId: '999000111', protocol: 'gt06', remote: '10.1.1.1:3000', firstSeen: data.ago(600), lastSeen: data.ago(60), count: 3, quarantined: true, quarantinedUntil: data.ago(-600) }] },
    }))
    mock.on('POST', '/admin/unknown-devices/999000111/register', () => ({ status: 201, body: {} }))

    await page.goto('/admin/unknown-devices')
    await expect(page.getByRole('cell', { name: 'Quarantined' })).toBeVisible()
    await page.getByRole('button', { name: 'Register 999000111' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('Tenant')).toHaveValue(data.TENANT)
    await dialog.getByLabel('Device name').fill('Truck 7')
    await dialog.getByTestId('register-submit').click()
    await expect(page.getByTestId('toast').getByText('Device Truck 7 registered.')).toBeVisible()
    expect(mock.last('POST', '/admin/unknown-devices/999000111/register')!.body).toEqual({ tenantId: data.TENANT, name: 'Truck 7', protocol: 'gt06' })
    await expect(page.getByTestId('state-empty')).toBeVisible()
  })

  test('audit log filters and has no accessibility violations', async ({ page, mock }) => {
    mock.on('GET', '/admin/audit', ({ query }) => ({
      body: {
        items: [
          {
            id: 19,
            tenantId: data.TENANT,
            occurredAt: data.ago(120),
            actorType: 'user',
            actorId: data.USER_ID,
            actorEmail: 'admin@example.test',
            action: query.get('action') || 'device.update',
            objectType: 'device',
            objectId: data.ids.dev1,
            outcome: query.get('outcome') || 'success',
            ip: '10.0.0.9',
            requestId: 'req-abc',
            details: { name: 'Toyota Hilux' },
          },
        ],
        nextCursor: '',
      },
    }))
    await page.goto('/admin/audit')
    await expect(page.getByRole('cell', { name: 'device.update' })).toBeVisible()
    await expectNoA11yViolations(page)
    await page.getByLabel('Action', { exact: true }).fill('session.*')
    await expect(page.getByRole('cell', { name: 'session.*' })).toBeVisible()
    expect(mock.last('GET', '/admin/audit')!.query.get('action')).toBe('session.*')
    await page.getByLabel('Outcome', { exact: true }).selectOption('denied')
    await expect.poll(() => mock.last('GET', '/admin/audit')?.query.get('outcome')).toBe('denied')
    await page.getByRole('row', { name: /session/ }).click()
    await expect(page.getByRole('dialog')).toContainText('Toyota Hilux')
    await expect(page.getByRole('dialog')).toContainText('req-abc')
  })

  test('tenants use status and create an optional first administrator', async ({ page, mock }) => {
    mock.on('GET', '/tenants', () => ({ body: { items: [{ id: data.TENANT, name: 'Demo Logistics', status: 'active', attributes: {}, createdAt: data.ago(86400) }] } }))
    mock.on('POST', '/tenants', ({ body }) => ({ status: 201, body: { id: 'tn-2', createdAt: new Date().toISOString(), ...(body as object) } }))
    await page.goto('/admin/tenants')
    await expect(page.getByRole('cell', { name: 'Active' })).toBeVisible()
    await page.getByTestId('create-button').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Acme')
    await dialog.getByLabel('Administrator email').fill('ops@acme.test')
    await dialog.getByTestId('form-submit').click()
    await expect(dialog.getByRole('alert').filter({ hasText: 'Fill in all three fields' })).toBeVisible()
    expect(mock.last('POST', '/tenants')).toBeUndefined()
    await dialog.getByLabel('Administrator name').fill('Ops')
    await dialog.getByLabel('Administrator password').fill('Correct-Horse-9')
    await dialog.getByTestId('form-submit').click()
    await expect(page.getByTestId('toast').getByText('Created')).toBeVisible()
    expect(mock.last('POST', '/tenants')!.body).toEqual({ name: 'Acme', status: 'active', attributes: {}, admin: { email: 'ops@acme.test', name: 'Ops', password: 'Correct-Horse-9' } })
  })

  test('tenant admin only sees the audit log and is denied server pages', async ({ page }) => {
    const mock = new MockApi({ principal: { role: 'admin', serverAdmin: false } })
    await mock.install(page)
    mock.on('GET', '/admin/audit', () => ({ body: { items: [] } }))
    await page.goto('/fleet')
    await page.getByTestId('nav-admin').click()
    await expect(page).toHaveURL(/\/admin\/audit/)
    const links = page.getByRole('navigation', { name: 'Admin', exact: true }).getByRole('link')
    await expect(links).toHaveCount(1)
    await expect(links.first()).toHaveText('Audit log')
    await page.goto('/admin/server')
    await expect(page.getByTestId('forbidden-page')).toBeVisible()
  })

  test('handles a 403 from the API gracefully', async ({ page, mock }) => {
    mock.on('GET', '/admin/connections', () => err(403, 'forbidden', 'permission denied'))
    await page.goto('/admin/connections')
    await expect(page.getByTestId('state-error')).toContainText('Access denied')
  })
})
