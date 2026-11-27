import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import type { LayerSpecification, StyleSpecification } from 'maplibre-gl'
import type { MapLayerConfig } from '@/shared/api/types'
import { ApiError, api } from '@/shared/api/client'
import { BasemapController } from './basemap'
import { normalizeMapConfig } from './mapConfig'
import { markerImageExpression, onMissingImage, refreshMarkerImages } from './markers'
import { basemapLabel } from './basemapLabels'
import { paintOptions, rasterStyle } from './style'
import { useMapPrefs } from './useMapPrefs'
import BasemapPicker from './BasemapPicker.vue'
import { usePreferences } from '@/shared/session/preferences'
import { normalizeSession, useSession } from '@/shared/session/session'

const osm: MapLayerConfig = { id: 'osm', name: 'Standard', type: 'raster', tiles: ['https://t/{z}/{x}/{y}.png'], basemap: true }
const dark: MapLayerConfig = { id: 'dark', name: 'Dark', type: 'raster', tiles: ['https://d/{z}/{x}/{y}.png'], basemap: true, dark: true }
const vivid: MapLayerConfig = { id: 'vivid', name: 'Vivid navigation', type: 'vector', url: '/map-styles/vivid.json', basemap: true }

/** Minimal stand-in for maplibregl.Map holding a style document. */
class FakeMap {
  style: StyleSpecification
  setStyle = vi.fn()
  constructor(style: StyleSpecification) {
    this.style = structuredClone(style)
  }
  getStyle() {
    return this.style
  }
  getLayer(id: string) {
    return this.style.layers.find((l) => l.id === id)
  }
  getSource(id: string) {
    return this.style.sources[id]
  }
  removeLayer(id: string) {
    this.style.layers = this.style.layers.filter((l) => l.id !== id)
  }
  removeSource(id: string) {
    delete this.style.sources[id]
  }
  addSource(id: string, src: StyleSpecification['sources'][string]) {
    this.style.sources[id] = src
  }
  addLayer(layer: LayerSpecification, before?: string) {
    const i = before ? this.style.layers.findIndex((l) => l.id === before) : -1
    if (i < 0) this.style.layers.push(layer)
    else this.style.layers.splice(i, 0, layer)
  }
  setPaintProperty = vi.fn()
}

const opts = { invert: false, grayscale: true }

function appContent(m: FakeMap) {
  m.addSource('vehicles', { type: 'geojson', data: { type: 'FeatureCollection', features: [{ type: 'Feature', properties: { id: 'd1' }, geometry: { type: 'Point', coordinates: [1, 2] } }] }, cluster: true })
  m.addLayer({ id: 'vehicles-clusters', type: 'circle', source: 'vehicles' })
  m.addLayer({ id: 'vehicles-markers', type: 'symbol', source: 'vehicles', layout: { 'icon-image': 'marker-moving' } })
  m.addSource('geofences', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } })
  m.addLayer({ id: 'geofences-fill', type: 'fill', source: 'geofences' }, 'vehicles-clusters')
}

const vectorStyle: StyleSpecification = {
  version: 8,
  glyphs: 'https://fonts/{fontstack}/{range}.pbf',
  sources: { openmaptiles: { type: 'vector', url: 'https://tiles/planet' } },
  layers: [
    { id: 'background', type: 'background' },
    { id: 'water', type: 'fill', source: 'openmaptiles', 'source-layer': 'water' },
  ],
}

describe('BasemapController (style switch keeps app layers)', () => {
  let m: FakeMap
  let c: BasemapController
  beforeEach(() => {
    m = new FakeMap(rasterStyle(osm, opts))
    c = new BasemapController(m as never)
    c.captureBase(osm)
    appContent(m)
  })

  it('swaps raster basemaps in place without a style reload', () => {
    expect(c.apply(dark, opts)).toBe('swap')
    expect(m.setStyle).not.toHaveBeenCalled()
    expect((m.getSource('base') as { tiles: string[] }).tiles).toEqual(dark.tiles)
    expect(m.style.layers.map((l) => l.id)).toEqual(['background', 'base', 'geofences-fill', 'vehicles-clusters', 'vehicles-markers'])
  })

  it('reloads the style for vector basemaps and carries every app source/layer with data', () => {
    expect(c.apply(vivid, opts)).toBe('style')
    const [url, options] = m.setStyle.mock.calls[0] as [string, { transformStyle: (p: StyleSpecification, n: StyleSpecification) => StyleSpecification }]
    expect(url).toBe('http://localhost:3000/map-styles/vivid.json'.replace('http://localhost:3000', location.origin))
    const next = options.transformStyle(m.getStyle(), vectorStyle)
    expect(next.layers.map((l) => l.id)).toEqual(['background', 'water', 'geofences-fill', 'vehicles-clusters', 'vehicles-markers'])
    expect(Object.keys(next.sources).sort()).toEqual(['geofences', 'openmaptiles', 'vehicles'])
    expect((next.sources.vehicles as { data: GeoJSON.FeatureCollection; cluster: boolean }).data.features).toHaveLength(1)
    expect((next.sources.vehicles as { cluster: boolean }).cluster).toBe(true)
    expect(next.glyphs).toBe(vectorStyle.glyphs)
    // the vector basemap's own layers are now "base": switching back keeps only app layers
    m.style = next
    expect(c.isBaseLayer('water')).toBe(true)
    expect(c.firstAppLayerId()).toBe('geofences-fill')
    expect(c.apply(osm, opts)).toBe('style')
    const back = (m.setStyle.mock.calls[1][1] as { transformStyle: (p: StyleSpecification, n: StyleSpecification) => StyleSpecification }).transformStyle(m.getStyle(), rasterStyle(osm, opts))
    expect(back.layers.map((l) => l.id)).toEqual(['background', 'base', 'geofences-fill', 'vehicles-clusters', 'vehicles-markers'])
    expect(Object.keys(back.sources).sort()).toEqual(['base', 'geofences', 'vehicles'])
  })

  it('only repaints when the basemap is unchanged (grayscale / theme)', () => {
    expect(c.apply(osm, { invert: false, grayscale: false })).toBe('paint')
    expect(m.setStyle).not.toHaveBeenCalled()
    expect(m.setPaintProperty).toHaveBeenCalledWith('base', 'raster-saturation', 0)
  })
})

describe('paint options', () => {
  it('applies grayscale only to raster basemaps and inverts only light grayscale maps in the dark theme', () => {
    expect(paintOptions(osm, true, true)).toEqual({ grayscale: true, invert: true })
    expect(paintOptions(dark, true, true)).toEqual({ grayscale: true, invert: false })
    expect(paintOptions(osm, true, false)).toEqual({ grayscale: false, invert: false })
  })
})

describe('basemap catalogue', () => {
  it('normalises raster and vector catalogue entries with swatch colours', () => {
    const cfg = normalizeMapConfig({
      layers: [
        { id: 'osm', name: 'Standard', type: 'raster', url: 'https://tile/{z}/{x}/{y}.png', basemap: true, preview: '#e8e4d8', default: true },
        { id: 'vivid', name: 'Vivid navigation', type: 'vector', url: '/map-styles/vivid.json', basemap: true, preview: '#5ec8f2' },
        { id: 'satellite', name: 'Satellite', type: 'raster', url: 'https://sat/{z}/{y}/{x}', basemap: true, dark: true, preview: 'url(javascript:x)' },
      ],
    })
    expect(cfg.layers.map((l) => [l.id, l.type])).toEqual([
      ['osm', 'raster'],
      ['vivid', 'vector'],
      ['satellite', 'raster'],
    ])
    expect(cfg.layers[1]).toMatchObject({ url: '/map-styles/vivid.json', basemap: true, grayscale: false })
    expect(cfg.layers[2].dark).toBe(true)
    expect(cfg.layers[2].preview).toBeUndefined() // only colours are accepted for swatches
    expect(cfg.defaultLayer).toBe('osm')
  })

  it('localizes known basemap names and falls back to the server name', () => {
    const i18n = { t: (k: string) => `T(${k})`, te: (k: string) => k !== 'basemaps.custom' }
    expect(basemapLabel({ id: 'vivid', name: 'Vivid navigation' }, i18n)).toBe('T(basemaps.vivid)')
    expect(basemapLabel({ id: 'custom', name: 'Our tiles' }, i18n)).toBe('Our tiles')
  })
})

describe('marker images', () => {
  it('selects arrow or vehicle icon images', () => {
    expect(JSON.stringify(markerImageExpression('arrow'))).toContain('"marker-"')
    expect(JSON.stringify(markerImageExpression('icon'))).toContain('"vehicle-"')
  })
  it('generates vehicle images lazily and arrows in bulk', () => {
    const map = { hasImage: vi.fn(() => false), addImage: vi.fn(), updateImage: vi.fn() }
    onMissingImage(map as never, 'vehicle-truck-moving', false)
    onMissingImage(map as never, 'unrelated', false)
    // jsdom has no canvas: nothing is drawn, but the handler must not throw
    expect(map.addImage).not.toHaveBeenCalled()
  })
  it('skips refreshing images while a new style is loading', () => {
    const map = { isStyleLoaded: () => false, listImages: vi.fn(() => { throw new Error('Style is not done loading') }), hasImage: vi.fn(), addImage: vi.fn(), updateImage: vi.fn() }
    expect(() => refreshMarkerImages(map as never, true)).not.toThrow()
    expect(map.listImages).not.toHaveBeenCalled()
  })
})

describe('map preferences (optimistic, rollback)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('persists the basemap to PUT /account', async () => {
    const put = vi.spyOn(api, 'put').mockResolvedValue({ email: 'e', name: 'n', preferences: { mapLayer: 'vivid' } })
    useSession().setSession({ principal: normalizeSession({ userId: 'u', name: 'N' })!.principal, csrfToken: 'c' })
    const ok = await useMapPrefs().setBasemap('vivid')
    expect(ok).toBe(true)
    expect(put).toHaveBeenCalledWith('/account', expect.objectContaining({ preferences: expect.objectContaining({ mapLayer: 'vivid' }) }))
    expect(usePreferences().mapLayer).toBe('vivid')
  })

  it('rolls back when saving fails', async () => {
    vi.spyOn(api, 'put').mockRejectedValue(new ApiError(422, 'validation_failed', 'x'))
    useSession().setSession({ principal: normalizeSession({ userId: 'u' })!.principal, csrfToken: 'c' })
    const prefs = usePreferences()
    prefs.apply({ markerStyle: 'arrow' })
    const ok = await useMapPrefs().setMarkerStyle('icon')
    expect(ok).toBe(false)
    expect(prefs.markerStyle).toBe('arrow')
  })

  it('keeps anonymous choices locally (public share page)', async () => {
    const put = vi.spyOn(api, 'put')
    await useMapPrefs().setGrayscale(false)
    expect(put).not.toHaveBeenCalled()
    expect(JSON.parse(localStorage.getItem('tc.prefs') ?? '{}').mapGrayscale).toBe(false)
  })
})

describe('BasemapPicker', () => {
  it('is a radiogroup operable with arrow keys', async () => {
    const w = mount(BasemapPicker, { props: { modelValue: 'osm', layers: [osm, dark, vivid], label: 'Map style', 'onUpdate:modelValue': (v: string) => w.setProps({ modelValue: v }) } })
    const radios = w.findAll('[role="radio"]')
    expect(radios.map((r) => r.attributes('aria-checked'))).toEqual(['true', 'false', 'false'])
    await radios[0].trigger('keydown', { key: 'ArrowRight' })
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['dark'])
    await w.findAll('[role="radio"]')[2].trigger('click')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['vivid'])
    expect(w.text()).toContain('Vivid navigation')
  })
})
