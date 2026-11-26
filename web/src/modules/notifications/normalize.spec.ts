import { describe, expect, it } from 'vitest'
import { formToRule, normalizeChannels, normalizeTestResults, normalizeTypes, ruleToForm, urlBase64ToUint8Array, usableChannels } from './normalize'

describe('notification normalisation (real payloads)', () => {
  it('reads types with alarm subtypes', () => {
    expect(normalizeTypes({ items: [{ type: 'deviceOnline' }, { type: 'alarm', alarms: ['sos', 'general'] }, 1] })).toEqual([
      { type: 'deviceOnline', alarms: [] },
      { type: 'alarm', alarms: ['sos', 'general'] },
    ])
    expect(normalizeTypes(undefined)).toEqual([])
  })

  it('reads channel state and keeps only enabled + configured channels usable', () => {
    const ch = normalizeChannels({
      items: [
        { channel: 'web', enabled: true, configured: true, implemented: true },
        { channel: 'mail', enabled: true, configured: false, implemented: true },
        { channel: 'pushover', enabled: false, configured: false, implemented: true },
        { channel: 'push', enabled: true, configured: true, implemented: true, vapidPublicKey: 'K' },
      ],
    })
    expect(ch.find((c) => c.channel === 'push')?.publicKey).toBe('K')
    expect(usableChannels(ch)).toEqual(['web', 'push'])
  })

  it('round-trips alarms, geofence filter and webhook URL through attributes', () => {
    const form = ruleToForm({
      id: '1',
      type: 'alarm',
      always: true,
      channels: ['web', 'webhook'],
      attributes: { alarms: 'sos,overspeed', webhookUrl: 'https://hook.example', foo: 1 },
    })
    expect(form.alarms).toEqual(['sos', 'overspeed'])
    expect(form.webhookUrl).toBe('https://hook.example')
    expect(form.attributes).toEqual({ foo: 1 })
    const rule = formToRule({ ...form, alarms: ['sos'] })
    expect(rule.attributes).toEqual({ foo: 1, alarms: 'sos', webhookUrl: 'https://hook.example' })
    expect(rule.channels).toEqual(['web', 'webhook'])
    const geo = formToRule({ type: 'geofenceEnter', channels: ['web'], geofenceIds: ['g1'], attributes: {} })
    expect(geo.attributes).toEqual({ geofenceIds: ['g1'] })
  })

  it('drops alarms for non-alarm types and the command unless the command channel is used', () => {
    const rule = formToRule({ type: 'deviceOnline', channels: ['web'], alarms: ['sos'], commandId: 'c1', attributes: {} })
    expect(rule.attributes).toEqual({})
    expect(rule.commandId).toBeNull()
    expect(formToRule({ type: 'deviceOnline', channels: ['command'], commandId: 'c1' }).commandId).toBe('c1')
  })

  it('reads per-channel test results', () => {
    expect(normalizeTestResults({ items: [{ channel: 'web', status: 'sent' }, { channel: 'mail', status: 'failed', error: 'not configured' }] })).toEqual([
      { channel: 'web', status: 'sent', recipient: undefined, error: undefined },
      { channel: 'mail', status: 'failed', recipient: undefined, error: 'not configured' },
    ])
  })

  it('decodes VAPID keys', () => {
    expect(Array.from(urlBase64ToUint8Array('AQID'))).toEqual([1, 2, 3])
  })
})

describe('webhook signing secret', () => {
  it('accepts empty, the stored mask, or 16–256 characters', async () => {
    const { webhookSecretValid, formToRule, ruleToForm, SECRET_MASK } = await import('./normalize')
    expect(webhookSecretValid('')).toBe(true)
    expect(webhookSecretValid(SECRET_MASK)).toBe(true)
    expect(webhookSecretValid('short')).toBe(false)
    expect(webhookSecretValid('x'.repeat(16))).toBe(true)
    expect(webhookSecretValid('x'.repeat(257))).toBe(false)
    const form = ruleToForm({ id: 'r', type: 'alarm', always: true, channels: ['webhook'], attributes: { webhookUrl: 'https://h', webhookSecret: SECRET_MASK } })
    expect(form.webhookSecret).toBe(SECRET_MASK)
    expect(formToRule(form).attributes).toMatchObject({ webhookUrl: 'https://h', webhookSecret: SECRET_MASK })
    expect(formToRule({ ...form, webhookSecret: '' }).attributes).not.toHaveProperty('webhookSecret')
    expect(formToRule({ ...form, channels: ['web'] }).attributes).not.toHaveProperty('webhookSecret')
  })
})
