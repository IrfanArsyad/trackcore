import { describe, expect, it } from 'vitest'
import { inspectGeoJson, layerFromApi, layerToApi, normalizeImportReport, poiFromItem, poiPayload, serverLayerErrors, slugify, templateError, validateLayers, validLat, validLon, type LayerDraft } from './poi'

const draft = (over: Partial<LayerDraft> = {}): LayerDraft => ({
  key: 1,
  name: 'Traffic',
  type: 'xyz',
  urlTemplate: 'https://tiles.example.com/{z}/{x}/{y}.png',
  attribution: '',
  opacity: 0.8,
  minZoom: null,
  maxZoom: null,
  enabled: true,
  ...over,
})

describe('poi form', () => {
  it('maps a POI to a trimmed payload', () => {
    const f = poiFromItem({ id: 'p', name: ' Depot ', latitude: -6.2, longitude: 106.8, attributes: {} })
    expect(poiPayload(f)).toEqual({ name: 'Depot', category: '', description: '', latitude: -6.2, longitude: 106.8, attributes: {} })
  })
  it('validates coordinates', () => {
    expect(validLat(-90)).toBe(true)
    expect(validLat(91)).toBe(false)
    expect(validLon(180)).toBe(true)
    expect(validLon(Number.NaN)).toBe(false)
    expect(validLat('1')).toBe(false)
  })
})

describe('geojson import', () => {
  it('inspects feature collections', () => {
    const fc = { type: 'FeatureCollection', features: [{ geometry: { type: 'Point' } }, { geometry: { type: 'LineString' } }] }
    expect(inspectGeoJson(JSON.stringify(fc))).toEqual({ ok: true, points: 1, skipped: 1 })
    expect(inspectGeoJson('{').ok).toBe(false)
    expect(inspectGeoJson('{"type":"Feature"}').ok).toBe(false)
    expect(inspectGeoJson('{"type":"FeatureCollection","features":[]}').ok).toBe(false)
  })
  it('normalises the server import report', () => {
    const real = {
      dryRun: true,
      created: 1,
      errors: 2,
      rows: [
        { index: 0, name: 'Imp A', status: 'created' },
        { index: 1, status: 'error', message: 'name: required' },
        { index: 2, status: 'error', message: 'geometry must be a Point' },
      ],
    }
    expect(normalizeImportReport(real)).toEqual(real)
    expect(normalizeImportReport({ rows: [{ index: 0, status: 'created' }] })).toMatchObject({ dryRun: false, created: 1, errors: 0 })
    expect(normalizeImportReport(undefined)).toEqual({ dryRun: false, created: 0, errors: 0, rows: [] })
  })
})

describe('map layers', () => {
  it('requires https templates with type-specific placeholders', () => {
    expect(templateError('https://a.example/{z}/{x}/{y}.png', 'xyz')).toBeNull()
    expect(templateError('https://a.example/{z}/{x}/{-y}.png', 'xyz')).toBeNull()
    expect(templateError('https://a.example/t/{quadkey}.png', 'xyz')).toBeNull()
    expect(templateError('https://a.example/{z}/{x}.png', 'xyz')).toBe('xyz')
    expect(templateError('/tiles/{z}/{x}/{y}.png', 'xyz')).toBe('url')
    expect(templateError('https://ows.example/wms?bbox={bbox-epsg-3857}', 'wms')).toBeNull()
    expect(templateError('https://ows.example/wms?layers=a', 'wms')).toBe('wms')
    expect(templateError(' ', 'xyz')).toBe('required')
  })
  it('reports name, attribution, opacity and zoom errors', () => {
    expect(validateLayers([draft()])).toEqual({})
    const errs = validateLayers([draft({ key: 3, name: '', attribution: '<b>x</b>' }), draft({ key: 4, opacity: 2, minZoom: 10, maxZoom: 5, urlTemplate: 'x' })])
    expect(errs[3]).toEqual({ name: 'required', attribution: 'attribution' })
    expect(errs[4]).toEqual({ urlTemplate: 'url', opacity: 'opacity', zoom: 'zoom' })
  })
  it('round-trips the real /map/layers shape (id kept, list order as position)', () => {
    const real = {
      id: 'a1e08cef-3f54-4db4-a1d3-84e92c255563',
      name: 'Sea',
      type: 'xyz' as const,
      urlTemplate: 'https://tiles.openseamap.org/seamark/{z}/{x}/{y}.png',
      attribution: 'OpenSeaMap',
      minZoom: 0,
      maxZoom: 18,
      opacity: 0.8,
      enabled: true,
      position: 0,
      updatedAt: '2026-11-26T21:13:46.103391+07:00',
    }
    const d = layerFromApi(real, 7)
    expect(d).toMatchObject({ key: 7, name: 'Sea', type: 'xyz', opacity: 0.8, minZoom: 0, maxZoom: 18, enabled: true })
    expect(layerToApi(d, 2)).toEqual({ id: real.id, name: 'Sea', type: 'xyz', urlTemplate: real.urlTemplate, attribution: 'OpenSeaMap', enabled: true, opacity: 0.8, minZoom: 0, maxZoom: 18, position: 2 })
    expect(layerToApi(draft({ opacity: null }))).not.toHaveProperty('opacity')
  })
  it('maps server field paths to drafts', () => {
    const drafts = [draft({ key: 11 }), draft({ key: 12 })]
    expect(serverLayerErrors({ 'layers[1].urlTemplate': 'only https layers are allowed', 'layers[1].minZoom': 'must not exceed maxZoom', other: 'x' }, drafts)).toEqual({
      12: { urlTemplate: 'only https layers are allowed', zoom: 'must not exceed maxZoom' },
    })
  })
  it('slugifies names', () => {
    expect(slugify('  Lalu Lintas — Jakarta! ')).toBe('lalu-lintas-jakarta')
  })
})
