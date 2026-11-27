import { afterEach, describe, expect, it } from 'vitest'
import { setLocale } from '@/shared/i18n'
import { deliveryRecipient, deliveryTypeLabel } from './labels'

describe('delivery ledger labels', () => {
  afterEach(() => setLocale('en'))

  it('localises the test send type and event types', () => {
    setLocale('id')
    expect(deliveryTypeLabel('test')).toBe('Notifikasi uji')
    expect(deliveryTypeLabel('media')).toBe('Media diterima')
    expect(deliveryTypeLabel(undefined)).toBe('–')
    setLocale('en')
    expect(deliveryTypeLabel('test')).toBe('Test notification')
  })

  it('shows the user instead of the user id for web deliveries', () => {
    const uid = '7b0f4c1e-1111-4a2b-9c3d-000000000001'
    expect(deliveryRecipient({ channel: 'web', recipient: uid, userId: uid, userName: 'Budi', userEmail: 'budi@example.com' })).toBe('Budi · budi@example.com')
    expect(deliveryRecipient({ channel: 'web', recipient: uid, userId: uid, userEmail: 'budi@example.com' })).toBe('budi@example.com')
    // unknown (deleted) user: keep the id rather than nothing
    expect(deliveryRecipient({ channel: 'web', recipient: uid, userId: uid })).toBe(uid)
    // address channels keep their address
    expect(deliveryRecipient({ channel: 'mail', recipient: 'ops@example.com', userId: uid, userName: 'Budi' })).toBe('ops@example.com')
    expect(deliveryRecipient({ channel: 'sms' })).toBe('–')
  })
})
