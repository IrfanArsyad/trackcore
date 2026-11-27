import { describe, expect, it } from 'vitest'
import { validateStyleMin, type StyleSpecification } from '@maplibre/maplibre-gl-style-spec'
// raw text of the static file served at `/map-styles/vivid.json`
import raw from '../../../public/map-styles/vivid.json?raw'

/** Our own "Vivid navigation" basemap style. */
const style = JSON.parse(raw) as StyleSpecification

const OPENMAPTILES_LAYERS = new Set([
  'water',
  'waterway',
  'landcover',
  'landuse',
  'park',
  'building',
  'transportation',
  'transportation_name',
  'place',
  'water_name',
  'boundary',
  'aeroway',
])
const ALLOWED_FONTS = new Set(['Noto Sans Regular', 'Noto Sans Bold', 'Noto Sans Italic'])

type AnyLayer = { id: string; type: string; source?: string; 'source-layer'?: string; layout?: Record<string, unknown>; paint?: Record<string, unknown> }
const layers = style.layers as unknown as AnyLayer[]

describe('Vivid navigation style', () => {
  it('passes MapLibre style-spec validation', () => {
    const errors = validateStyleMin(style)
    expect(errors.map((e) => e.message)).toEqual([])
  })

  it('uses OpenFreeMap vector tiles and glyphs, no sprite', () => {
    expect(style.version).toBe(8)
    expect(style.name).toBe('Vivid navigation')
    expect(style.sources.openmaptiles).toMatchObject({ type: 'vector', url: 'https://tiles.openfreemap.org/planet' })
    expect(Object.keys(style.sources)).toEqual(['openmaptiles'])
    expect(style.glyphs).toBe('https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf')
    expect(style.sprite).toBeUndefined()
  })

  it('only references OpenMapTiles schema layers and unique layer ids', () => {
    const ids = layers.map((l) => l.id)
    expect(new Set(ids).size).toBe(ids.length)
    for (const l of layers) {
      if (l.type === 'background') continue
      expect(l.source, l.id).toBe('openmaptiles')
      expect(OPENMAPTILES_LAYERS.has(String(l['source-layer'])), `${l.id}: ${l['source-layer']}`).toBe(true)
    }
    // every required schema layer is styled
    const used = new Set(layers.map((l) => l['source-layer']).filter(Boolean))
    for (const name of OPENMAPTILES_LAYERS) expect(used.has(name), name).toBe(true)
  })

  it('renders 3D buildings at high zoom and labels with available fonts only', () => {
    const extrusion = style.layers.find((l) => l.type === 'fill-extrusion')
    expect(extrusion?.minzoom).toBeGreaterThanOrEqual(15)
    const symbols = layers.filter((l) => l.type === 'symbol')
    expect(symbols.length).toBeGreaterThan(5)
    for (const l of symbols) {
      const fonts = l.layout?.['text-font'] as string[] | undefined
      expect(Array.isArray(fonts), l.id).toBe(true)
      for (const f of fonts ?? []) expect(ALLOWED_FONTS.has(f), `${l.id}: ${f}`).toBe(true)
      expect(l.layout?.['icon-image'], l.id).toBeUndefined()
    }
  })

  it('contains no third-party brand names or icon references', () => {
    expect(raw.toLowerCase()).not.toContain('waze')
    expect(raw).not.toContain('icon-image')
    expect(raw).not.toContain('"sprite"')
  })
})
