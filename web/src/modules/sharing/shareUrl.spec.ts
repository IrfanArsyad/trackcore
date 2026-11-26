import { describe, expect, it } from 'vitest'
import { expiryFromPreset, normalizeShare, shareBody, shareStatus, shareUrl } from './shareUrl'

describe('shareUrl', () => {
  it('prefers the server-provided absolute URL returned on create', () => {
    expect(shareUrl({ token: 'x', url: 'http://127.0.0.1:8082/share/x' }, 'https://track.example')).toBe('http://127.0.0.1:8082/share/x')
  })
  it('builds the public route from the token', () => {
    expect(shareUrl({ token: 'abc/def' }, 'https://track.example')).toBe('https://track.example/share/abc%2Fdef')
  })
  it('resolves a relative server URL against the origin', () => {
    expect(shareUrl({ url: '/share/zz' }, 'https://track.example')).toBe('https://track.example/share/zz')
  })
  it('returns null without token or url (lists never include tokens)', () => {
    expect(shareUrl({}, 'https://track.example')).toBeNull()
  })
})

describe('share records', () => {
  const now = Date.parse('2026-01-01T00:00:00Z')
  it('uses the server status and derives expiry', () => {
    expect(shareStatus({ expiresAt: '2026-01-02T00:00:00Z', status: 'active' }, now)).toBe('active')
    expect(shareStatus({ expiresAt: '2026-01-02T00:00:00Z', status: 'revoked' }, now)).toBe('revoked')
    expect(shareStatus({ expiresAt: '2025-12-31T00:00:00Z', status: 'active' }, now)).toBe('expired')
    expect(shareStatus({ expiresAt: '2026-01-02T00:00:00Z', revokedAt: '2026-01-01T00:00:00Z' }, now)).toBe('revoked')
  })
  it('normalizes list rows and builds the create body', () => {
    const s = normalizeShare({ id: '1', name: 'Trip', deviceIds: ['d1'], groupIds: null, expiresAt: '2026-01-02T00:00:00Z', status: 'active', accessCount: 2 })
    expect(s).toMatchObject({ id: '1', deviceIds: ['d1'], groupIds: [], accessCount: 2 })
    expect(shareBody({ name: '  ', deviceIds: ['d1'], expiresAt: 'x' })).toEqual({ deviceIds: ['d1'], groupIds: [], expiresAt: 'x' })
    expect(shareBody({ name: 'Delivery', groupIds: ['g1'], expiresAt: 'x' })).toEqual({ name: 'Delivery', deviceIds: [], groupIds: ['g1'], expiresAt: 'x' })
  })
  it('computes preset expiries', () => {
    expect(expiryFromPreset('24h', now)).toBe('2026-01-02T00:00:00.000Z')
    expect(expiryFromPreset('7d', now)).toBe('2026-01-08T00:00:00.000Z')
  })
})
