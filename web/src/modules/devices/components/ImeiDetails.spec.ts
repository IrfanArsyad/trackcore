import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { api } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import ImeiDetails from './ImeiDetails.vue'

function login(serverAdmin: boolean) {
  useSession().setSession({
    principal: {
      userId: 'u', tenantId: 't', email: 'a@b.c', name: 'A', role: 'admin', serverAdmin, readonly: false,
      deviceReadonly: false, limitCommands: false, deviceLimit: -1, userLimit: -1,
    },
    csrfToken: 'x',
  })
}

const device = { id: 'd1', uniqueId: '490154203237518', name: 'Truck 1', status: 'online', protocol: 'startek', disabled: false, attributes: {}, lastUpdate: '2026-12-03T10:00:00Z' }
const position = {
  id: 1, deviceId: 'd1', serverTime: '2026-12-03T10:00:00Z', deviceTime: '2026-12-03T10:00:00Z', fixTime: '2026-12-03T10:00:00Z',
  valid: true, latitude: -6.28493, longitude: 106.64168, altitude: 37, speed: 0, course: 146, accuracy: 0,
  network: { cellTowers: [{ cellId: 35402519, signalStrength: -24, locationAreaCode: 1207, mobileCountryCode: 510, mobileNetworkCode: 10 }] },
  attributes: { sat: 31, hdop: 0.5, power: 12.61, battery: 4.08, ignition: false, odometer: 49941, alarm: 'powerCut' },
}
const seen = { uniqueId: '865491069573140', protocol: 'startek', remote: '10.0.0.1:5000', firstSeen: '2026-12-03T09:00:00Z', lastSeen: '2026-12-03T10:00:00Z', count: 3, quarantined: false }

async function settle() {
  await vi.advanceTimersByTimeAsync(450)
  await flushPromises()
}

describe('ImeiDetails', () => {
  let get: ReturnType<typeof vi.spyOn>
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
    get = vi.spyOn(api, 'get').mockImplementation(async (path: string, query?: Record<string, unknown>) => {
      if (path === '/devices/d1') return device
      if (path === '/devices') return { items: query?.uniqueId === device.uniqueId ? [device] : [] }
      if (path === '/positions') return { items: query?.deviceId === 'd1' ? [position] : [] }
      if (path === '/admin/unknown-devices') return { items: query?.uniqueId === seen.uniqueId ? [seen] : [] }
      throw new Error(path)
    })
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('renders nothing for an empty identifier', () => {
    login(false)
    const w = mount(ImeiDetails, { global: { stubs: { RouterLink: true } }, props: { uniqueId: '' } })
    expect(w.find('[data-testid="imei-details"]').exists()).toBe(false)
  })

  it('shows the IMEI structure and an existing registration after the debounce', async () => {
    login(false)
    const w = mount(ImeiDetails, { global: { stubs: { RouterLink: true } }, props: { uniqueId: device.uniqueId } })
    expect(w.get('[data-testid="imei-parts"]').text()).toContain('49015420')
    expect(w.find('[data-testid="imei-registered"]').exists()).toBe(false)
    await settle()
    expect(w.get('[data-testid="imei-registered"]').text()).toContain('Truck 1')
    expect(w.get('[data-testid="imei-registered"]').text()).toContain('startek')
    const tele = w.get('[data-testid="imei-telemetry"]')
    expect(w.get('[data-testid="imei-coords"]').text()).toContain('-6.28493')
    expect(w.get('[data-testid="imei-power"]').text()).toContain('12.61')
    expect(w.get('[data-testid="imei-battery"]').text()).toContain('4.08')
    expect(w.get('[data-testid="imei-ignition"]').text()).toBe('OFF')
    expect(w.get('[data-testid="imei-gps"]').text()).toContain('31')
    expect(w.get('[data-testid="imei-signal"]').text()).toContain('Telkomsel')
    expect(w.find('[data-testid="imei-alarm"]').exists()).toBe(true)
    expect(tele.find('a[href^="https://www.google.com/maps?q=-6.28493,106.64168"]').exists()).toBe(true)
    // non-admins never query the server-wide unknown list
    expect(get).not.toHaveBeenCalledWith('/admin/unknown-devices', expect.anything())
  })

  it('treats the edited device itself as "this device"', async () => {
    login(false)
    const w = mount(ImeiDetails, { global: { stubs: { RouterLink: true } }, props: { uniqueId: device.uniqueId, currentId: 'd1' } })
    await settle()
    expect(w.get('[data-testid="imei-registered"]').classes()).not.toContain('bg-warning-soft')
  })

  it('shows gateway connection attempts to server administrators', async () => {
    login(true)
    const w = mount(ImeiDetails, { global: { stubs: { RouterLink: true } }, props: { uniqueId: seen.uniqueId } })
    await settle()
    const card = w.get('[data-testid="imei-seen"]')
    expect(card.text()).toContain('startek')
    expect(card.text()).toContain('10.0.0.1:5000')
    expect(card.text()).toContain('3')
  })

  it('reports a free identifier and only queries the latest value', async () => {
    login(true)
    const w = mount(ImeiDetails, { global: { stubs: { RouterLink: true } }, props: { uniqueId: '1' } })
    await w.setProps({ uniqueId: '12' })
    await w.setProps({ uniqueId: '4209000001' })
    await settle()
    expect(get).toHaveBeenCalledTimes(2) // /devices + /admin/unknown-devices once (no position for unregistered ids)
    expect(w.find('[data-testid="imei-free"]').exists()).toBe(true)
    expect(w.find('[data-testid="imei-parts"]').exists()).toBe(false)
  })

  it('refreshes the registered device every 30 seconds', async () => {
    login(false)
    mount(ImeiDetails, { global: { stubs: { RouterLink: true } }, props: { uniqueId: device.uniqueId, currentId: 'd1' } })
    await settle()
    get.mockClear()
    await vi.advanceTimersByTimeAsync(30_000)
    await flushPromises()
    expect(get).toHaveBeenCalledWith('/devices/d1')
    expect(get).toHaveBeenCalledWith('/positions', { deviceId: 'd1' })
  })
})
