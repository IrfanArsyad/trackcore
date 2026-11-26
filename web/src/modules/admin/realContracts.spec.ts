import { describe, expect, it } from 'vitest'
import { ApiError } from '@/shared/api/client'
import {
  applyModuleChange,
  conflictProblems,
  dependencyProblem,
  normalizeAdminHealth,
  normalizeConnections,
  normalizeModule,
  normalizePacket,
  normalizeProtocol,
  restorePhrase,
  summarizeReplay,
} from './helpers'
import { diffSettings, normalizeSchema, readOverrides, secretIsSet, toEdit, unwrapValues, validateSetting, fromEdit } from './settingsSchema'
import { tenantPayload } from './tenants'

/** Payloads captured from the real backend (internal/modules/{admin,gateway,identity}). */

describe('settings (admin module contract)', () => {
  const schema = {
    items: [
      { key: 'geocoder.enabled', type: 'bool', group: 'geocoder', description: 'Enable reverse geocoding', scope: 'admin', default: false },
      { key: 'geocoder.provider', type: 'enum', group: 'geocoder', scope: 'admin', default: 'nominatim', enum: ['nominatim', 'google'] },
      { key: 'map.defaultZoom', type: 'int', group: 'map', scope: 'public', default: 12, min: 1, max: 22 },
      { key: 'map.defaultLatitude', type: 'number', group: 'map', scope: 'public', default: -6.2 },
      { key: 'map.layers', type: 'stringList', group: 'map', scope: 'public', default: ['osm'], maxItems: 20 },
      { key: 'device.defaultAttributes', type: 'object', group: 'devices', scope: 'admin', default: {}, maxBytes: 16384 },
      { key: 'server.announcement', type: 'string', group: 'server', scope: 'public', default: '', maxLength: 10, format: 'multiline' },
      { key: 'notificator.traccar.key', type: 'string', group: 'notifications', scope: 'admin', default: '', secret: true },
    ],
  }
  const fields = normalizeSchema(schema)
  const by = (k: string) => fields.find((f) => f.key === k)!

  it('maps backend type names and limits', () => {
    expect(by('geocoder.enabled').type).toBe('boolean')
    expect(by('geocoder.provider')).toMatchObject({ type: 'string', enum: ['nominatim', 'google'] })
    expect(by('map.defaultZoom')).toMatchObject({ type: 'integer', minimum: 1, maximum: 22, group: 'map' })
    expect(by('map.layers').type).toBe('list')
    expect(by('server.announcement')).toMatchObject({ maxLength: 10, format: 'multiline' })
    expect(by('notificator.traccar.key').secret).toBe(true)
  })

  it('reads {values, overrides} and write-only secrets', () => {
    const raw = { values: { 'map.layers': ['osm', 'sat'], 'notificator.traccar.key': 'set' }, overrides: { 'map.layers': { updatedAt: '2026-11-26T14:00:00Z' } } }
    expect(unwrapValues(raw)['map.layers']).toEqual(['osm', 'sat'])
    expect(readOverrides(raw)).toEqual({ 'map.layers': { updatedAt: '2026-11-26T14:00:00Z' } })
    expect(secretIsSet('set')).toBe(true)
    expect(secretIsSet('')).toBe(false)
    expect(toEdit(by('notificator.traccar.key'), 'set')).toBe('')
  })

  it('edits string lists one per line', () => {
    const f = by('map.layers')
    expect(toEdit(f, ['osm', 'sat'])).toBe('osm\nsat')
    expect(fromEdit(f, ' osm \n\n sat\r\n')).toEqual(['osm', 'sat'])
  })

  it('validates maxLength', () => {
    expect(validateSetting(by('server.announcement'), 'x'.repeat(11))).toEqual({ code: 'maxLength', value: 10 })
    expect(validateSetting(by('server.announcement'), 'short')).toBeNull()
  })

  it('sends null for keys reset to their default', () => {
    const original = Object.fromEntries(fields.map((f) => [f.key, toEdit(f, f.default)]))
    expect(diffSettings(fields, original, { ...original }, new Set(), new Set(['map.layers']))).toEqual({ 'map.layers': null })
    expect(diffSettings(fields, original, { ...original, 'map.defaultZoom': 14 }, new Set())).toEqual({ 'map.defaultZoom': 14 })
  })
})

describe('gateway contracts', () => {
  const gt06 = {
    id: 'gt06',
    name: 'GT06',
    transports: ['tcp'],
    defaultPort: 5023,
    status: 'implemented',
    config: { enabled: true, port: 5023, transports: ['tcp'], tls: false, source: 'config' },
    runtime: { protocol: 'gt06', running: true, listeners: [{ transport: 'tcp', address: '[::]:5023' }], sessions: 3 },
  }
  it('normalises protocol views (config + runtime)', () => {
    expect(normalizeProtocol(gt06)).toMatchObject({
      id: 'gt06',
      status: 'implemented',
      enabled: true,
      port: 5023,
      transports: ['tcp'],
      supportedTransports: ['tcp'],
      source: 'config',
      state: 'running',
      connections: 3,
      listeners: ['TCP [::]:5023'],
    })
    const ywt = normalizeProtocol({ id: 'ywt', name: 'Ywt', transports: ['tcp', 'udp'], status: 'candidate', config: { enabled: false, port: 5035, transports: ['tcp'], source: 'default' }, runtime: { running: false, listeners: [], sessions: 0 } })
    expect(ywt).toMatchObject({ status: 'candidate', enabled: false, state: 'disabled', supportedTransports: ['tcp', 'udp'], transports: ['tcp'] })
    expect(normalizeProtocol({ ...gt06, runtime: { running: false, error: 'bind: address in use', listeners: [] } }).state).toBe('error')
  })
  it('extracts 409 listener conflicts', () => {
    expect(conflictProblems(new ApiError(409, 'conflict', 'listener configuration conflict', 'r', ['tcp port 5023 also used by teltonika']))).toEqual(['tcp port 5023 also used by teltonika'])
    expect(conflictProblems(new ApiError(422, 'validation_failed', 'x'))).toEqual([])
  })
  it('normalises connections {stats, sessions}', () => {
    const v = normalizeConnections({
      stats: { sessions: 1, devicesOnline: 1, ingest: { workers: 8, capacity: 10000, depth: 2 }, quarantined: 0, runningProtocols: ['gt06', 'osmand'] },
      sessions: [
        { id: 7, protocol: 'gt06', transport: 'tcp', remote: '10.0.0.1:5000', state: 'active', deviceId: '00000000-0000-0000-0000-000000000000', uniqueId: '99', connectedAt: 'a', lastSeen: 'b', bytesIn: 10, bytesOut: 5, framesIn: 2, framesOut: 1, errors: 0 },
      ],
    })
    expect(v.stats).toMatchObject({ sessions: 1, devicesOnline: 1, ingestDepth: 2, ingestCapacity: 10000, runningProtocols: ['gt06', 'osmand'] })
    expect(v.sessions[0]).toMatchObject({ key: '7', deviceId: undefined, state: 'active', bytesIn: 10, framesOut: 1 })
  })
  it('normalises captured packets', () => {
    const p = normalizePacket({ id: 11788, time: '2026-11-26T21:09:53+07:00', protocol: 'gt06', transport: 'tcp', direction: 'out', remote: '127.0.0.1:50434', uniqueId: '990000000000060', length: 10, truncated: false, hex: '7878051203c04ec00d0a' }, 0)
    expect(p).toMatchObject({ id: '11788', transport: 'tcp', length: 10, truncated: false, hex: '7878051203c04ec00d0a' })
  })
  it('summarises replay results', () => {
    expect(
      summarizeReplay({ protocol: 'gt06', transport: 'tcp', frames: [{ hex: '7878', identify: '990000000000060', positions: [{}, {}] }, { hex: '00', error: 'bad crc', positions: [] }], remainder: 'ff' }),
    ).toEqual({ frames: 2, positions: 2, identify: '990000000000060', errors: ['bad crc'], remainder: 'ff' })
    expect(summarizeReplay({ positions: [] })).toBeNull()
  })
})

describe('admin module contracts', () => {
  it('uses desiredEnabled and pinnedByConfig', () => {
    const m = normalizeModule({ id: 'attributes', version: '1.0.0', required: false, dependencies: ['telemetry'], dependents: [], enabled: true, running: true, desiredEnabled: false, pinnedByConfig: true, restartRequired: true })
    expect(m).toMatchObject({ enabled: true, desiredEnabled: false, pinned: true, running: true, restartRequired: true })
    expect(applyModuleChange(m, { id: 'attributes', enabled: true, restartRequired: false }, true)).toMatchObject({ desiredEnabled: true, restartRequired: false })
  })
  it('reads enabledDependents / disabledDependencies conflict details', () => {
    expect(dependencyProblem(new ApiError(409, 'conflict', 'module telemetry is required by enabled modules', 'r', { enabledDependents: ['attributes'] }), false)).toMatchObject({
      dependents: ['attributes'],
      dependencies: [],
    })
    expect(dependencyProblem(new ApiError(409, 'conflict', 'module x requires disabled modules', 'r', { disabledDependencies: ['telemetry'] }), true)).toMatchObject({ dependencies: ['telemetry'] })
  })
  it('normalises /admin/health', () => {
    const h = normalizeAdminHealth({
      status: 'degraded',
      problems: ['disk backups below 10%'],
      database: { ok: true, latencyMs: 0.2, maxConns: 30, acquiredConns: 1, idleConns: 16 },
      outbox: [],
      jobs: [],
      modules: [
        { manifest: { id: 'platform' }, enabled: true, running: true, dependents: [] },
        { manifest: { id: 'media' }, enabled: true, running: false, error: 'storage unavailable' },
      ],
      disks: [{ purpose: 'data', path: './data', freeBytes: 10, totalBytes: 100, freePercent: 10 }],
    })
    expect(h.status).toBe('degraded')
    expect(h.problems).toEqual(['disk backups below 10%'])
    expect(h.components.map((c) => [c.name, c.status])).toEqual([
      ['database', 'ok'],
      ['platform', 'running'],
      ['media', 'error'],
    ])
    expect(h.disks[0]).toMatchObject({ purpose: 'data', freePercent: 10 })
  })
  it('builds the restore confirmation phrase', () => {
    expect(restorePhrase('trackcore-20261126T141500Z.tcbk')).toBe('RESTORE trackcore-20261126T141500Z.tcbk')
  })
})

describe('tenant payloads (identity strict decode)', () => {
  it('sends status instead of disabled and admin only on create', () => {
    expect(tenantPayload({ name: ' Acme ', status: 'suspended', attributes: {}, adminEmail: '', adminName: '', adminPassword: '' }, 'create')).toEqual({ name: 'Acme', status: 'suspended', attributes: {} })
    expect(tenantPayload({ name: 'Acme', status: 'active', attributes: {}, adminEmail: 'a@b.c', adminName: 'A', adminPassword: 'secret-pass-1' }, 'create')).toEqual({
      name: 'Acme',
      status: 'active',
      attributes: {},
      admin: { email: 'a@b.c', name: 'A', password: 'secret-pass-1' },
    })
    expect(tenantPayload({ name: 'Acme', status: 'active', attributes: {}, adminEmail: 'a@b.c' }, 'edit')).not.toHaveProperty('admin')
  })
})
