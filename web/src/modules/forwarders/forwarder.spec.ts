import { describe, expect, it } from 'vitest'
import { dataOptionsFor, formToForwarder, forwarderToForm, validAddress, validHeaderLines, validUrl, type Forwarder } from './forwarder'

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
