import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import type { Device, Position } from '@/shared/api/types'
import { useTracking } from '../store'
import { buildRow, buildRows } from '../fleet'
import VehicleRow from './VehicleRow.vue'
import VehicleList from './VehicleList.vue'
import VehicleDetailCard from './VehicleDetailCard.vue'
import { useSession } from '@/shared/session/session'
import { api } from '@/shared/api/client'

const dev = (id: string, name: string, status = 'online'): Device => ({ id, name, uniqueId: `U${id}`, status, disabled: false, attributes: {}, model: 'Hilux', contact: 'Budi' })
const pos = (deviceId: string, speed: number, attrs: Record<string, unknown> = {}): Position => ({
  id: 1,
  deviceId,
  serverTime: new Date().toISOString(),
  deviceTime: new Date().toISOString(),
  fixTime: new Date().toISOString(),
  valid: true,
  latitude: -6.2,
  longitude: 106.8,
  altitude: 0,
  speed,
  course: 90,
  accuracy: 0,
  address: 'Jl. Sudirman',
  attributes: attrs,
  totalDistance: 12345,
})

beforeEach(() => {
  setActivePinia(createPinia())
  vi.spyOn(api, 'get').mockResolvedValue({ items: [] })
})

describe('VehicleRow', () => {
  it('shows name, motion text, speed in km/h, address and connection separately', () => {
    const w = mount(VehicleRow, {
      props: { row: buildRow(dev('a', 'Truck A'), pos('a', 10)), domId: 'r1', selected: true, active: false, favorite: false, now: Date.now(), posinset: 1, setsize: 3 },
    })
    expect(w.attributes('role')).toBe('option')
    expect(w.attributes('aria-selected')).toBe('true')
    expect(w.attributes('aria-posinset')).toBe('1')
    expect(w.text()).toContain('Truck A')
    expect(w.text()).toContain('Moving')
    expect(w.find('[data-testid="vehicle-speed"]').text()).toBe('36 km/h')
    expect(w.text()).toContain('Jl. Sudirman')
    expect(w.text()).toContain('Budi')
    expect(w.find('[data-testid="connection-badge"]').attributes('data-status')).toBe('online')
  })

  it('shows an offline vehicle as outdated, without a live speed, and the driver name with its card code', () => {
    const p = { ...pos('a', 20.3, { driverUniqueId: 'RFID-001' }), fixTime: new Date(Date.now() - 3 * 3600_000).toISOString() }
    const row = buildRow(dev('a', 'Truck A', 'offline'), p, undefined, new Map([['RFID-001', 'Budi Santoso']]))
    const w = mount(VehicleRow, { props: { row, domId: 'r1', selected: false, active: false, favorite: false, now: Date.now(), posinset: 1, setsize: 1 } })
    expect(w.find('[data-testid="motion-badge"]').attributes('data-stale')).toBe('true')
    expect(w.text()).toContain('Outdated')
    expect(w.text()).not.toContain('Moving')
    expect(w.find('[data-testid="vehicle-speed"]').exists()).toBe(false)
    const driver = w.find('[data-testid="vehicle-driver"]')
    expect(driver.text()).toContain('Budi Santoso')
    expect(driver.text()).toContain('RFID-001')
  })

  it('emits select and favourite toggle (star is not focusable)', async () => {
    const w = mount(VehicleRow, {
      props: { row: buildRow(dev('a', 'Truck A', 'offline'), undefined), domId: 'r1', selected: false, active: false, favorite: true, now: Date.now(), posinset: 1, setsize: 1 },
    })
    expect(w.text()).toContain('No position received yet')
    expect(w.text()).toContain('Offline')
    const star = w.find('[data-testid="row-favorite"]')
    expect(star.attributes('tabindex')).toBeUndefined()
    await star.trigger('click')
    expect(w.emitted('toggleFavorite')?.[0]).toEqual(['a'])
    expect(w.emitted('select')).toBeUndefined()
    await w.trigger('click')
    expect(w.emitted('select')?.[0]).toEqual(['a'])
  })
})

describe('VehicleList keyboard model', () => {
  const devices = [dev('a', 'Alpha'), dev('b', 'Bravo'), dev('c', 'Charlie')]
  const rows = buildRows(devices, new Map())

  function mountList() {
    return mount(VehicleList, {
      props: { rows, total: 3, selectedId: null, favorites: new Set<string>(), search: '', status: 'all', sort: 'name' },
      attachTo: document.body,
    })
  }

  it('moves the active descendant with arrows/Home/End and selects with Enter', async () => {
    const w = mountList()
    const lb = w.find('[role="listbox"]')
    await lb.trigger('focus')
    expect(lb.attributes('aria-activedescendant')).toContain('opt-a')
    await lb.trigger('keydown', { key: 'ArrowDown' })
    expect(lb.attributes('aria-activedescendant')).toContain('opt-b')
    await lb.trigger('keydown', { key: 'End' })
    expect(lb.attributes('aria-activedescendant')).toContain('opt-c')
    await lb.trigger('keydown', { key: 'ArrowDown' })
    expect(lb.attributes('aria-activedescendant')).toContain('opt-c')
    await lb.trigger('keydown', { key: 'Home' })
    await lb.trigger('keydown', { key: 'Enter' })
    expect(w.emitted('select')?.[0]).toEqual(['a'])
    await lb.trigger('keydown', { key: 'f' })
    expect(w.emitted('toggleFavorite')?.[0]).toEqual(['a'])
    w.unmount()
  })

  it('shows the filtered empty state with a clear button', async () => {
    const w = mount(VehicleList, {
      props: { rows: [], total: 3, selectedId: null, favorites: new Set<string>(), search: 'zzz', status: 'all', sort: 'name' },
    })
    expect(w.find('[data-testid="fleet-empty"]').text()).toContain('No vehicles match the filters')
    await w.find('[data-testid="fleet-empty"] button').trigger('click')
    expect(w.emitted('update:search')?.[0]).toEqual([''])
  })

  it('focuses the search box with "/"', async () => {
    const w = mountList()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '/' }))
    await nextTick()
    expect(document.activeElement?.getAttribute('type')).toBe('search')
    w.unmount()
  })
})

describe('VehicleDetailCard', () => {
  function setup(perm: Partial<{ limitCommands: boolean; readonly: boolean }> = {}) {
    const tracking = useTracking()
    tracking.applySnapshot([dev('a', 'Truck A')], [pos('a', 0, { ignition: true, batteryLevel: 80, sat: 7 })])
    const session = useSession()
    session.setSession({
      principal: { userId: 'u', tenantId: 't', email: 'e', name: 'n', role: 'operator', serverAdmin: false, readonly: !!perm.readonly, deviceReadonly: false, limitCommands: !!perm.limitCommands, deviceLimit: -1, userLimit: -1 },
      csrfToken: 'x',
    })
    return mount(VehicleDetailCard, {
      props: { deviceId: 'a', following: false },
      global: { stubs: { RouterLink: RouterLinkStub, SendCommandDialog: true, CreateShareDialog: true } },
    })
  }

  it('renders connection and motion separately with live sensors', () => {
    const w = setup()
    expect(w.find('[data-testid="detail-name"]').text()).toBe('Truck A')
    expect(w.text()).toContain('Idle')
    expect(w.find('[data-testid="connection-badge"]').text()).toContain('Online')
    const sensors = w.find('[data-testid="sensors"]').text()
    expect(sensors).toContain('Ignition')
    expect(sensors).toContain('80%')
    expect(sensors).toContain('Satellites')
    expect(sensors).toContain('Odometer')
  })

  it('emits follow and close; disables command without permission', async () => {
    const w = setup({ limitCommands: true })
    await w.find('[data-testid="action-follow"]').trigger('click')
    expect(w.emitted('follow')?.[0]).toEqual([true])
    // limitCommands users keep the button: the dialog offers saved commands only
    expect(w.find('[data-testid="action-command"]').attributes('disabled')).toBeUndefined()
    expect(w.find('[data-testid="action-share"]').attributes('disabled')).toBeUndefined()
    await w.find('[data-testid="detail-close"]').trigger('click')
    expect(w.emitted('close')).toBeTruthy()
  })

  it('disables share for read-only users', () => {
    const w = setup({ readonly: true })
    expect(w.find('[data-testid="action-share"]').attributes('disabled')).toBeDefined()
    expect(w.find('[data-testid="action-command"]').attributes('disabled')).toBeDefined()
  })
})
