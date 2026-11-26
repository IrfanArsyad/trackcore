import { describe, expect, it } from 'vitest'
import { diffSettings, filterFields, fromEdit, groupFields, humanize, normalizeSchema, readValue, toEdit, unwrapValues, validateSetting, type SettingField } from './settingsSchema'

const flat = {
  properties: {
    'server.timeout': { type: 'integer', title: 'Timeout', minimum: 1, maximum: 600, default: 30 },
    'mail.smtp.password': { type: 'string', secret: true },
    'mail.smtp.host': { type: 'string', description: 'SMTP host' },
    'geocoder.enabled': { type: 'boolean', default: false },
    'geocoder.type': { type: 'string', enum: ['nominatim', 'google'] },
    'web.origins': { type: 'array' },
    debug: { type: 'boolean' },
  },
  required: ['server.timeout'],
}

describe('normalizeSchema', () => {
  it('normalises a flat JSON schema with groups from key prefixes', () => {
    const f = normalizeSchema(flat)
    expect(f.map((x) => x.key)).toContain('server.timeout')
    const timeout = f.find((x) => x.key === 'server.timeout')!
    expect(timeout).toMatchObject({ type: 'integer', title: 'Timeout', minimum: 1, maximum: 600, group: 'server', required: true })
    expect(f.find((x) => x.key === 'mail.smtp.password')!.secret).toBe(true)
    expect(f.find((x) => x.key === 'debug')!.group).toBe('general')
    expect(f.find((x) => x.key === 'mail.smtp.host')!.title).toBe('Host')
  })

  it('flattens nested object properties to dotted keys', () => {
    const f = normalizeSchema({ properties: { mail: { type: 'object', properties: { host: { type: 'string' }, port: { type: 'integer' } }, required: ['host'] } } })
    expect(f.map((x) => x.key)).toEqual(['mail.host', 'mail.port'])
    expect(f[0]).toMatchObject({ group: 'mail', required: true })
  })

  it('accepts field arrays and rejects garbage', () => {
    expect(normalizeSchema({ fields: [{ key: 'a.b', type: 'number', group: 'x' }] })[0]).toMatchObject({ key: 'a.b', type: 'number', group: 'x' })
    expect(normalizeSchema([{ name: 'c', format: 'password' }])[0].secret).toBe(true)
    expect(normalizeSchema(null)).toEqual([])
    expect(normalizeSchema('x')).toEqual([])
  })

  it('infers types from enum/default when missing', () => {
    const f = normalizeSchema({ properties: { a: { enum: [1, 2] }, b: { default: true } } })
    expect(f.find((x) => x.key === 'a')!.type).toBe('number')
    expect(f.find((x) => x.key === 'b')!.type).toBe('boolean')
  })
})

describe('grouping and search', () => {
  const f = normalizeSchema(flat)
  it('groups with general first', () => {
    const g = groupFields(f)
    expect(g[0].id).toBe('general')
    expect(g.map((x) => x.id)).toEqual(['general', 'geocoder', 'mail', 'server', 'web'])
  })
  it('filters by key, title and description', () => {
    expect(filterFields(f, 'smtp host').map((x) => x.key)).toEqual(['mail.smtp.host'])
    expect(filterFields(f, 'nothing-like-this')).toEqual([])
    expect(filterFields(f, 'SMTP').map((x) => x.key)).toEqual(expect.arrayContaining(['mail.smtp.host', 'mail.smtp.password']))
    expect(filterFields(f, '').length).toBe(f.length)
  })
  it('humanizes keys', () => {
    expect(humanize('server.maxConnections')).toBe('Max connections')
    expect(humanize('snake_case-key')).toBe('Snake case key')
  })
})

describe('values', () => {
  it('reads flat, nested and wrapped values', () => {
    expect(readValue({ 'a.b': 1 }, 'a.b')).toBe(1)
    expect(readValue({ a: { b: 2 } }, 'a.b')).toBe(2)
    expect(readValue({ a: 3 }, 'a.b')).toBeUndefined()
    expect(unwrapValues({ settings: { x: 1 } })).toEqual({ x: 1 })
    expect(unwrapValues([1])).toEqual({})
  })

  it('round-trips edit values', () => {
    const [arr, bool, int, secret] = normalizeSchema({
      properties: { a: { type: 'array' }, b: { type: 'boolean' }, c: { type: 'integer', default: 5 }, d: { type: 'string', secret: true } },
    })
    expect(toEdit(arr, ['x'])).toBe('[\n  "x"\n]')
    expect(fromEdit(arr, '["x"]')).toEqual(['x'])
    expect(fromEdit(arr, '')).toEqual([])
    expect(toEdit(bool, 'true')).toBe(true)
    expect(toEdit(int, undefined)).toBe(5)
    expect(fromEdit(int, '')).toBeNull()
    expect(toEdit(secret, 'hunter2')).toBe('')
  })
})

describe('validateSetting', () => {
  const field = (p: Partial<SettingField>): SettingField => ({ key: 'k', type: 'string', title: 'K', secret: false, required: false, group: 'g', ...p })
  it('validates required, numbers and ranges', () => {
    expect(validateSetting(field({ required: true }), '')).toEqual({ code: 'required' })
    expect(validateSetting(field({ type: 'integer' }), 1.5)).toEqual({ code: 'integer' })
    expect(validateSetting(field({ type: 'number', minimum: 2 }), 1)).toEqual({ code: 'min', value: 2 })
    expect(validateSetting(field({ type: 'number', maximum: 2 }), 3)).toEqual({ code: 'max', value: 2 })
    expect(validateSetting(field({ type: 'number' }), 2)).toBeNull()
  })
  it('validates JSON shape for arrays and objects', () => {
    expect(validateSetting(field({ type: 'array' }), '{')).toEqual({ code: 'json' })
    expect(validateSetting(field({ type: 'array' }), '{}')).toEqual({ code: 'json' })
    expect(validateSetting(field({ type: 'object' }), '[]')).toEqual({ code: 'json' })
    expect(validateSetting(field({ type: 'object' }), '{"a":1}')).toBeNull()
  })
  it('skips untouched secrets', () => {
    expect(validateSetting(field({ secret: true, required: true }), '')).toBeNull()
  })
})

describe('diffSettings', () => {
  const fields = normalizeSchema(flat)
  const original = Object.fromEntries(fields.map((f) => [f.key, toEdit(f, f.key === 'server.timeout' ? 30 : f.key === 'web.origins' ? ['a'] : undefined)]))
  it('returns only changed keys with API values', () => {
    const current = { ...original, 'server.timeout': 60, 'web.origins': '[ "a" ]' }
    expect(diffSettings(fields, original, current, new Set())).toEqual({ 'server.timeout': 60 })
  })
  it('includes secrets only when typed', () => {
    const current = { ...original, 'mail.smtp.password': 'new' }
    expect(diffSettings(fields, original, current, new Set())).toEqual({})
    expect(diffSettings(fields, original, current, new Set(['mail.smtp.password']))).toEqual({ 'mail.smtp.password': 'new' })
    expect(diffSettings(fields, original, { ...original }, new Set(['mail.smtp.password']))).toEqual({})
  })
  it('returns an empty diff for unchanged forms', () => {
    expect(diffSettings(fields, original, { ...original }, new Set())).toEqual({})
  })
})
