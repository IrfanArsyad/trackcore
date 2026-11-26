import type { Map as MlMap, RasterSourceSpecification, StyleSpecification } from 'maplibre-gl'
import type { MapConfig, MapLayerConfig } from '@/shared/api/types'

/**
 * MapLibre style with one raster base layer. Grayscale is applied in WebGL
 * with `raster-saturation: -1` (the equivalent of a CSS grayscale filter on
 * the tiles only), so status-coloured markers keep their colours. Dark theme
 * inverts tile brightness by swapping brightness min/max.
 */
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

export function basePaint(l: MapLayerConfig, dark: boolean): Record<string, number> {
  const gray = l.grayscale !== false
  if (dark) return { 'raster-saturation': gray ? -1 : -0.3, 'raster-brightness-min': 0.92, 'raster-brightness-max': 0.12, 'raster-contrast': 0 }
  return gray
    ? { 'raster-saturation': -1, 'raster-contrast': -0.08, 'raster-brightness-min': 0.12, 'raster-brightness-max': 1 }
    : { 'raster-saturation': 0, 'raster-contrast': 0, 'raster-brightness-min': 0, 'raster-brightness-max': 1 }
}

export function pickLayer(cfg: MapConfig, layerId?: string): MapLayerConfig {
  return cfg.layers.find((l) => l.id === layerId) ?? cfg.layers.find((l) => l.id === cfg.defaultLayer) ?? cfg.layers[0]
}

export function buildStyle(cfg: MapConfig, layerId?: string, dark = false): StyleSpecification {
  const base = pickLayer(cfg, layerId)
  const style: StyleSpecification = {
    version: 8,
    sources: { base: rasterSource(base) },
    layers: [
      { id: 'background', type: 'background', paint: { 'background-color': dark ? '#1b1b1d' : '#efefed' } },
      { id: 'base', type: 'raster', source: 'base', paint: basePaint(base, dark) },
    ],
  }
  if (cfg.glyphs) style.glyphs = cfg.glyphs
  return style
}

/** Swaps the base raster source in place, keeping every overlay layer. */
export function setBaseLayer(map: MlMap, layer: MapLayerConfig, dark: boolean): void {
  if (map.getLayer('base')) map.removeLayer('base')
  if (map.getSource('base')) map.removeSource('base')
  map.addSource('base', rasterSource(layer))
  const before = map.getStyle().layers.find((l) => l.id !== 'background')?.id
  map.addLayer({ id: 'base', type: 'raster', source: 'base', paint: basePaint(layer, dark) }, before)
}

export function applyTheme(map: MlMap, layer: MapLayerConfig, dark: boolean): void {
  if (!map.getLayer('base')) return
  for (const [k, v] of Object.entries(basePaint(layer, dark))) map.setPaintProperty('base', k, v)
  if (map.getLayer('background')) map.setPaintProperty('background', 'background-color', dark ? '#1b1b1d' : '#efefed')
}

export function activeBaseLayerId(cfg: MapConfig, pref?: string): string {
  if (pref && cfg.layers.some((l) => l.id === pref)) return pref
  return cfg.defaultLayer && cfg.layers.some((l) => l.id === cfg.defaultLayer) ? cfg.defaultLayer : cfg.layers[0].id
}
