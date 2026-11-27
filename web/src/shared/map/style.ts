import type { Map as MlMap, RasterSourceSpecification, StyleSpecification } from 'maplibre-gl'
import type { MapConfig, MapLayerConfig } from '@/shared/api/types'

/**
 * Basemap styles.
 *
 * Raster basemaps get a minimal style (`background` + `base`). Grayscale (the
 * approved design default, user-switchable) is applied in WebGL with
 * `raster-saturation: -1` so status-coloured markers keep their colours; with
 * the dark UI theme a grayscale light basemap is inverted by swapping
 * brightness min/max. Vector basemaps use their own style URL unchanged.
 */
export interface PaintOptions {
  /** Invert brightness (dark UI theme on a light, grayscale raster basemap). */
  invert: boolean
  /** User preference `mapGrayscale` (default on). */
  grayscale: boolean
}

export const BASE_LAYER_IDS = ['background', 'base']

export function rasterSource(l: MapLayerConfig): RasterSourceSpecification {
  const src: RasterSourceSpecification = {
    type: 'raster',
    tileSize: l.tileSize ?? 256,
    attribution: l.attribution,
    maxzoom: l.maxZoom ?? 19,
    minzoom: l.minZoom ?? 0,
  }
  if (l.tiles?.length) src.tiles = l.tiles
  else if (l.url) src.url = l.url
  return src
}

export function isVector(l: MapLayerConfig | null | undefined): boolean {
  return l?.type === 'vector'
}

/** Inversion only makes sense for a grayscale, light raster basemap under the dark theme. */
export function paintOptions(l: MapLayerConfig, themeDark: boolean, grayscale: boolean): PaintOptions {
  const gray = grayscale && l.grayscale !== false
  return { grayscale: gray, invert: themeDark && gray && !l.dark }
}

export function basePaint(_l: MapLayerConfig, invert: boolean, grayscale = true): Record<string, number> {
  if (invert) return { 'raster-saturation': -1, 'raster-brightness-min': 0.92, 'raster-brightness-max': 0.12, 'raster-contrast': 0 }
  return grayscale
    ? { 'raster-saturation': -1, 'raster-contrast': -0.08, 'raster-brightness-min': 0.12, 'raster-brightness-max': 1 }
    : { 'raster-saturation': 0, 'raster-contrast': 0, 'raster-brightness-min': 0, 'raster-brightness-max': 1 }
}

export function pickLayer(cfg: MapConfig, layerId?: string): MapLayerConfig {
  const base = cfg.layers.filter((l) => !l.overlay)
  return base.find((l) => l.id === layerId) ?? base.find((l) => l.id === cfg.defaultLayer) ?? base[0] ?? cfg.layers[0]
}

function background(invert: boolean): string {
  return invert ? '#1b1b1d' : '#efefed'
}

/** Raster style for a raster basemap. */
export function rasterStyle(base: MapLayerConfig, opts: PaintOptions = { invert: false, grayscale: true }, glyphs?: string): StyleSpecification {
  const style: StyleSpecification = {
    version: 8,
    sources: { base: rasterSource(base) },
    layers: [
      { id: 'background', type: 'background', paint: { 'background-color': background(opts.invert) } },
      { id: 'base', type: 'raster', source: 'base', paint: basePaint(base, opts.invert, opts.grayscale) },
    ],
  }
  if (glyphs) style.glyphs = glyphs
  return style
}

/** Absolute style URL (MapLibre resolves same-origin files such as `/map-styles/vivid.json`). */
export function styleUrl(url: string, origin = typeof location !== 'undefined' ? location.origin : 'http://localhost'): string {
  try {
    return new URL(url, origin).href
  } catch {
    return url
  }
}

/** Initial style for the selected basemap (style URL for vector basemaps). */
export function buildStyle(cfg: MapConfig, layerId?: string, invert = false, grayscale = true): StyleSpecification | string {
  const base = pickLayer(cfg, layerId)
  if (isVector(base) && base.url) return styleUrl(base.url)
  return rasterStyle(base, { invert, grayscale: grayscale && base.grayscale !== false }, cfg.glyphs)
}

/** Swaps the raster base source in place, keeping every overlay layer. */
export function setBaseLayer(map: MlMap, layer: MapLayerConfig, opts: PaintOptions): void {
  if (map.getLayer('base')) map.removeLayer('base')
  if (map.getSource('base')) map.removeSource('base')
  map.addSource('base', rasterSource(layer))
  const before = map.getStyle().layers.find((l) => l.id !== 'background')?.id
  map.addLayer({ id: 'base', type: 'raster', source: 'base', paint: basePaint(layer, opts.invert, opts.grayscale) }, before)
  applyTheme(map, layer, opts)
}

export function applyTheme(map: MlMap, layer: MapLayerConfig, opts: PaintOptions): void {
  if (!map.getLayer('base')) return
  for (const [k, v] of Object.entries(basePaint(layer, opts.invert, opts.grayscale))) map.setPaintProperty('base', k, v)
  if (map.getLayer('background')) map.setPaintProperty('background', 'background-color', background(opts.invert))
}

export function activeBaseLayerId(cfg: MapConfig, pref?: string): string {
  const base = cfg.layers.filter((l) => !l.overlay)
  if (pref && base.some((l) => l.id === pref)) return pref
  return cfg.defaultLayer && base.some((l) => l.id === cfg.defaultLayer) ? cfg.defaultLayer : (base[0]?.id ?? cfg.layers[0].id)
}
