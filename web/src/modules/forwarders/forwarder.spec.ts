import { describe, expect, it } from 'vitest'
import { DELIVERY_KINDS, DELIVERY_STATUSES, dataOptionsFor, deliveryKindLabel, deliveryStatusLabel, deliveryStatusTone, formToForwarder, forwarderToForm, validAddress, validHeaderLines, validUrl, type Forwarder } from './forwarder'
import { EVENT_TYPES } from '@/modules/events/eventTypes'
import locales from './locales'

const fwd: Forwarder = {
  id: 'f',
  name: 'A',
  type: 'json',
  data: 'positions',
  url: 'https://example.com/hook',
  address: '',
  enabled: false,
  deviceIds: [],
  groupIds: [],
  eventTypes: [],
  authType: 'bearer',
  authUsername: '',
  timeoutMs: 10000,
  maxQueue: 10000,
  authSecretSet: true,
  signingSecretSet: true,
  attributes: {},
}

describe('forwarder helpers', () => {
  it('limits payload kinds per transport (server combinations)', () => {
    expect(dataOptionsFor('json')).toEqual(['positions', 'events'])
    expect(dataOptionsFor('url')).toEqual(['positions'])
    expect(dataOptionsFor('udp')).toEqual(['raw'])
  })
  it('validates targets', () => {
    expect(validUrl('https://example.com/hook')).toBe(true)
    expect(validUrl('ftp://example.com')).toBe(false)
    expect(validAddress('receiver.example.com:5055')).toBe(true)
    expect(validAddress('receiver.example.com')).toBe(false)
    expect(validHeaderLines('X-Api-Key: abc\nX-Env: prod')).toBe(true)
    expect(validHeaderLines('no colon')).toBe(false)
  })
  it('keeps secrets write-only and omits them when not typed', () => {
    const form = forwarderToForm(fwd)
    expect(form.authSecret).toBe('')
    const body = formToForwarder(form)
    expect(body).not.toHaveProperty('authSecret')
    expect(body).not.toHaveProperty('signingSecret')
    expect(formToForwarder({ ...form, authSecret: 'tok' }).authSecret).toBe('tok')
  })
  it('clears auth for raw transports and event types for non-event data', () => {
    const raw = formToForwarder({ ...forwarderToForm(fwd), type: 'tcp', data: 'raw', address: 'host:5000', eventTypes: ['alarm'] })
    expect(raw).toMatchObject({ type: 'tcp', data: 'raw', url: '', address: 'host:5000', authType: 'none', authSecret: '', signingSecret: '', eventTypes: [] })
  })
})

describe('forwarder signing secret removal', () => {
  it('sends an explicit empty signing secret only when the remove switch is on', () => {
    const form = forwarderToForm(fwd)
    expect(form.clearSigningSecret).toBe(false)
    expect(formToForwarder(form)).not.toHaveProperty('signingSecret')
    expect(formToForwarder({ ...form, clearSigningSecret: true }).signingSecret).toBe('')
    // removal wins over a value typed before the switch was turned on
    expect(formToForwarder({ ...form, signingSecret: 'abcdefghijklmnopq', clearSigningSecret: true }).signingSecret).toBe('')
    expect(formToForwarder({ ...form, signingSecret: 'abcdefghijklmnopq' }).signingSecret).toBe('abcdefghijklmnopq')
  })
})

describe('forwarder delivery labels', () => {
  const t = (k: string) => `T:${k}`
  it('localises every server status and kind, falling back to the raw value', () => {
    for (const s of DELIVERY_STATUSES) expect(deliveryStatusLabel(t, s)).toBe(`T:forwarders.deliveryStatuses.${s}`)
    for (const k of DELIVERY_KINDS) expect(deliveryKindLabel(t, k)).toBe(`T:forwarders.deliveryKinds.${k}`)
    expect(deliveryStatusLabel(t, 'weird')).toBe('weird')
    expect(deliveryStatusLabel(t, undefined)).toBe('–')
    expect(deliveryStatusTone('success')).toBe('success')
    expect(deliveryStatusTone('failure')).toBe('warning')
    expect(deliveryStatusTone('dead')).toBe('danger')
  })
  it('has en and id strings for every status and kind', () => {
    for (const lang of ['en', 'id'] as const) {
      for (const s of DELIVERY_STATUSES) {
        expect(locales[lang].deliveryStatuses[s]).toBeTruthy()
        expect(locales[lang].deliveryStatusHints[s]).toBeTruthy()
      }
      for (const k of DELIVERY_KINDS) expect(locales[lang].deliveryKinds[k]).toBeTruthy()
    }
  })
})

describe('forwarder event type filter', () => {
  // The Go guard TestWebListsMatchServerRegistries (internal/modules/forwarding)
  // keeps EVENT_TYPES equal to contracts.EventTypes.
  it('uses real event types only', () => {
    expect(EVENT_TYPES).not.toContain('proximity')
    expect(EVENT_TYPES).toEqual(expect.arrayContaining(['geofenceCrossed', 'proximityEnter', 'proximityExit', 'unaccompaniedMotion']))
  })
})
