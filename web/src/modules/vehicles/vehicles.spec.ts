import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import { DEVICE_CATEGORIES } from '@/shared/api/types'
import { usePreferences } from '@/shared/session/preferences'
import { DETAIL_OPACITY, VEHICLE_CATEGORIES, VEHICLE_ICONS, categoryLabelKey, isVehicleCategory, vehicleCategory } from './icons'
import deviceLocales from '@/modules/devices/locales'
import { drawVehicleImage, parseVehicleImageId, vehicleImageId } from './draw'
import locales from './locales'
import VehicleIcon from './VehicleIcon.vue'
import CategoryPicker from './CategoryPicker.vue'

beforeEach(() => {
  setActivePinia(createPinia())
  localStorage.clear()
})
afterEach(() => {
  document.body.innerHTML = ''
})

describe('vehicle icon set', () => {
  it('covers every device category of the backend', () => {
    expect([...VEHICLE_CATEGORIES].sort()).toEqual([...DEVICE_CATEGORIES].sort())
    expect(VEHICLE_CATEGORIES).toHaveLength(22)
  })

  it('has a silhouette path (and only valid path data) for every category', () => {
    for (const c of VEHICLE_CATEGORIES) {
      const icon = VEHICLE_ICONS[c]
      expect(icon.paths.length, c).toBeGreaterThan(0)
      for (const d of icon.paths) {
        expect(d, c).toMatch(/^M/)
        expect(d, c).toMatch(/^[MmLlHhVvCcSsQqTtAaZz0-9.,\s-]+$/)
        // stays inside the 32×32 viewBox (absolute coordinates only)
        for (const n of d.match(/-?\d*\.?\d+/g) ?? []) expect(Math.abs(Number(n)), `${c} ${d}`).toBeLessThanOrEqual(32)
      }
    }
    expect(DETAIL_OPACITY).toBeGreaterThan(0)
  })

  it('maps unknown or empty categories to the default icon', () => {
    expect(vehicleCategory('motorcycle')).toBe('motorcycle')
    expect(vehicleCategory(' truck ')).toBe('truck')
    expect(vehicleCategory('spaceship')).toBe('default')
    expect(vehicleCategory('')).toBe('default')
    expect(vehicleCategory(null)).toBe('default')
    expect(isVehicleCategory('Car')).toBe(false)
  })

  it('has labels for every category in English and Indonesian', () => {
    for (const c of VEHICLE_CATEGORIES) {
      expect(locales.en.categories[c], c).toBeTruthy()
      expect(locales.id.categories[c], c).toBeTruthy()
    }
    expect(locales.id.categories.car).toBe('Mobil')
    expect(locales.id.categories.motorcycle).toBe('Sepeda motor')
    expect(locales.id.categories.pickup).toBe('Pikap')
  })

  it('has one source of truth for category labels (device table and icon picker)', () => {
    expect(categoryLabelKey('pickup')).toBe('vehicles.categories.pickup')
    expect(categoryLabelKey('')).toBe('vehicles.categories.default')
    expect(categoryLabelKey(null)).toBe('vehicles.categories.default')
    expect(categoryLabelKey('spaceship')).toBeNull()
    // the devices namespace must not carry its own (diverging) copy
    expect('categories' in deviceLocales.en).toBe(false)
    expect('categories' in deviceLocales.id).toBe(false)
  })
})

describe('map image ids', () => {
  it('round-trips category, state and selection', () => {
    expect(vehicleImageId('truck', 'moving')).toBe('vehicle-truck-moving')
    expect(vehicleImageId('unknown', 'alarm', true)).toBe('vehicle-default-alarm-selected')
    expect(parseVehicleImageId('vehicle-truck-moving')).toEqual({ category: 'truck', state: 'moving', selected: false })
    expect(parseVehicleImageId('vehicle-scooter-offline-selected')).toEqual({ category: 'scooter', state: 'offline', selected: true })
    for (const c of VEHICLE_CATEGORIES) expect(parseVehicleImageId(vehicleImageId(c, 'idle'))?.category).toBe(c)
    expect(parseVehicleImageId('vehicle-rocket-moving')).toBeNull()
    expect(parseVehicleImageId('vehicle-car-flying')).toBeNull()
    expect(parseVehicleImageId('marker-moving')).toBeNull()
  })

  it('returns null when Canvas/Path2D is unavailable (jsdom)', () => {
    expect(drawVehicleImage('car', '#008567')).toBeNull()
  })

  it('draws a status-filled, white-outlined silhouette with a canvas', () => {
    const calls: string[] = []
    const ctx = {
      beginPath: () => calls.push('beginPath'),
      arc: () => calls.push('arc'),
      fill: (p?: unknown) => calls.push(p ? 'fillPath' : 'fill'),
      stroke: () => calls.push('stroke'),
      save: () => {},
      restore: () => {},
      translate: () => {},
      scale: () => {},
      getImageData: (_x: number, _y: number, w: number, h: number) => ({ width: w, height: h }),
      set fillStyle(v: string) {
        calls.push(`fill:${v}`)
      },
      set strokeStyle(v: string) {
        calls.push(`stroke:${v}`)
      },
    } as unknown as CanvasRenderingContext2D
    vi.stubGlobal(
      'Path2D',
      class {
        constructor(public d?: string) {}
      },
    )
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctx as never)
    const img = drawVehicleImage('bus', '#008567', { size: 30, selected: true })
    expect(img).toMatchObject({ width: 60, height: 60 })
    expect(calls).toContain('arc') // selection halo
    expect(calls).toContain('stroke:#ffffff')
    expect(calls).toContain('fill:#008567')
    const hollow: string[] = []
    calls.length = 0
    drawVehicleImage('bus', '#929292', { hollow: true, dark: true })
    hollow.push(...calls)
    expect(hollow).toContain('stroke:#929292')
    expect(hollow).toContain('fill:#ffffff')
    vi.unstubAllGlobals()
  })
})

describe('VehicleIcon', () => {
  it('renders the directional arrow for markerStyle=arrow', () => {
    const w = mount(VehicleIcon, { props: { category: 'truck', state: 'moving', course: 90, markerStyle: 'arrow' } })
    expect(w.attributes('data-marker-style')).toBe('arrow')
    expect(w.attributes('aria-hidden')).toBe('true')
    expect(w.find('svg').attributes('viewBox')).toBe('0 0 24 24')
  })

  it('renders the rotated category silhouette for markerStyle=icon with an accessible label', () => {
    const w = mount(VehicleIcon, { props: { category: 'motorcycle', state: 'idle', course: 135, markerStyle: 'icon', label: 'Motorcycle, idle' } })
    expect(w.attributes('role')).toBe('img')
    expect(w.attributes('aria-label')).toBe('Motorcycle, idle')
    expect(w.attributes('data-category')).toBe('motorcycle')
    const svg = w.find('svg')
    expect(svg.attributes('viewBox')).toBe('0 0 32 32')
    expect(svg.attributes('style')).toContain('rotate(135deg)')
    const body = w.findAll('path')[0]
    expect(body.attributes('d')).toBe(VEHICLE_ICONS.motorcycle.paths[0])
    expect(body.attributes('fill')).toBe('var(--tc-idle)')
    expect(body.attributes('stroke')).toBe('#ffffff')
  })

  it('draws offline vehicles hollow and falls back to the default icon', () => {
    const w = mount(VehicleIcon, { props: { category: 'hovercraft', state: 'offline', markerStyle: 'icon' } })
    const body = w.findAll('path')[0]
    expect(body.attributes('d')).toBe(VEHICLE_ICONS.default.paths[0])
    expect(body.attributes('fill')).toBe('#ffffff')
    expect(body.attributes('stroke')).toBe('var(--tc-stationary)')
  })

  it('follows the markerStyle preference when no prop is given', async () => {
    const prefs = usePreferences()
    const w = mount(VehicleIcon, { props: { category: 'car' } })
    expect(w.attributes('data-marker-style')).toBe('arrow')
    prefs.apply({ markerStyle: 'icon' })
    await nextTick()
    expect(w.attributes('data-marker-style')).toBe('icon')
  })
})

describe('CategoryPicker', () => {
  it('exposes a radiogroup with one checked, focusable option', () => {
    const w = mount(CategoryPicker, { props: { modelValue: 'truck', label: 'Category' } })
    const group = w.find('[role="radiogroup"]')
    expect(group.exists()).toBe(true)
    const radios = w.findAll('[role="radio"]')
    expect(radios).toHaveLength(22)
    const checked = radios.filter((r) => r.attributes('aria-checked') === 'true')
    expect(checked).toHaveLength(1)
    expect(checked[0].attributes('data-category')).toBe('truck')
    expect(checked[0].attributes('tabindex')).toBe('0')
    expect(radios.filter((r) => r.attributes('tabindex') === '0')).toHaveLength(1)
    expect(checked[0].text()).toBe('Truck')
  })

  it('selects with click and moves with arrow keys / Home / End', async () => {
    const w = mount(CategoryPicker, {
      props: { modelValue: 'car', 'onUpdate:modelValue': (v: string | null | undefined) => w.setProps({ modelValue: v }) },
      attachTo: document.body,
    })
    const radio = (c: string) => w.find(`[data-category="${c}"]`)
    await radio('car').trigger('keydown', { key: 'ArrowRight' })
    expect(w.props('modelValue')).toBe('camper')
    await nextTick()
    expect(document.activeElement?.getAttribute('data-category')).toBe('camper')
    await radio('camper').trigger('keydown', { key: 'ArrowLeft' })
    expect(w.props('modelValue')).toBe('car')
    await radio('car').trigger('keydown', { key: 'End' })
    expect(w.props('modelValue')).toBe('scooter')
    await radio('scooter').trigger('keydown', { key: 'ArrowDown' })
    expect(w.props('modelValue')).toBe('default')
    await radio('motorcycle').trigger('click')
    expect(w.props('modelValue')).toBe('motorcycle')
    w.unmount()
  })

  it('collapsible: shows the current category and opens the grid on demand', async () => {
    const w = mount(CategoryPicker, { props: { modelValue: 'truck', label: 'Category', collapsible: true }, attachTo: document.body })
    const toggle = w.get('[data-testid="category-toggle"]')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    expect(toggle.text()).toBe('Truck')
    expect(w.find('[role="radiogroup"]').exists()).toBe(false)
    await toggle.trigger('click')
    await nextTick()
    expect(toggle.attributes('aria-expanded')).toBe('true')
    expect(w.find('[role="radiogroup"]').attributes('id')).toBe(toggle.attributes('aria-controls'))
    expect(document.activeElement?.getAttribute('data-category')).toBe('truck')
    await toggle.trigger('click')
    expect(w.find('[role="radiogroup"]').exists()).toBe(false)
    w.unmount()
  })

  it('treats unknown values as default and respects disabled', async () => {
    const w = mount(CategoryPicker, { props: { modelValue: 'zeppelin', disabled: true } })
    expect(w.find('[aria-checked="true"]').attributes('data-category')).toBe('default')
    await w.find('[data-category="car"]').trigger('click')
    expect(w.emitted('update:modelValue')).toBeUndefined()
  })
})
