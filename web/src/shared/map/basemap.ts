import type { LayerSpecification, Map as MlMap, SourceSpecification, StyleSpecification } from 'maplibre-gl'
import type { MapLayerConfig } from '@/shared/api/types'
import { BASE_LAYER_IDS, applyTheme, isVector, rasterStyle, setBaseLayer, styleUrl, type PaintOptions } from './style'

/**
 * Switches basemaps without losing the application's own map content.
 *
 * Raster → raster swaps the `base` source in place. Any switch involving a
 * vector style goes through `map.setStyle(next, { transformStyle })`: the
 * transform copies every source/layer that is not part of the current
 * basemap (vehicle markers + clusters, geofences, POI, history route,
 * drawing handles, overlays — including current GeoJSON data) on top of the
 * new basemap, so components never have to re-add their layers. Layer click
 * listeners are bound by layer id and survive; missing marker images are
 * regenerated on `styleimagemissing`.
 */
export class BasemapController {
  private baseLayers = new Set<string>(BASE_LAYER_IDS)
  private baseSources = new Set<string>(['base'])
  current: MapLayerConfig | null = null

  constructor(private readonly map: MlMap) {}

  /** Records the basemap's own layers once the initial style has loaded (before app layers exist). */
  captureBase(layer: MapLayerConfig): void {
    const style = this.map.getStyle()
    this.baseLayers = new Set(style.layers.map((l) => l.id))
    this.baseSources = new Set(Object.keys(style.sources ?? {}))
    this.current = layer
  }

  isBaseLayer(id: string): boolean {
    return this.baseLayers.has(id)
  }

  /** First application layer (to insert overlays below markers/geofences). */
  firstAppLayerId(): string | undefined {
    return this.map.getStyle().layers.find((l) => !this.baseLayers.has(l.id))?.id
  }

  /** Builds the next style: new basemap + every app source/layer from `prev`. */
  transform(prev: StyleSpecification | undefined, next: StyleSpecification): StyleSpecification {
    const appSources: Record<string, SourceSpecification> = {}
    for (const [id, src] of Object.entries(prev?.sources ?? {})) if (!this.baseSources.has(id)) appSources[id] = src
    const appLayers: LayerSpecification[] = (prev?.layers ?? []).filter((l) => !this.baseLayers.has(l.id))
    this.baseSources = new Set(Object.keys(next.sources ?? {}))
    this.baseLayers = new Set(next.layers.map((l) => l.id))
    const taken = new Set(next.layers.map((l) => l.id))
    return {
      ...next,
      glyphs: next.glyphs ?? prev?.glyphs,
      sources: { ...appSources, ...next.sources },
      layers: [...next.layers, ...appLayers.filter((l) => !taken.has(l.id))],
    }
  }

  /** Applies a basemap (and paint options for raster basemaps). */
  apply(layer: MapLayerConfig, opts: PaintOptions, glyphs?: string): 'swap' | 'style' | 'paint' {
    const prev = this.current
    this.current = layer
    if (prev && prev.id === layer.id) {
      if (!isVector(layer)) applyTheme(this.map, layer, opts)
      return 'paint'
    }
    if (prev && !isVector(prev) && !isVector(layer) && this.map.getSource('base')) {
      setBaseLayer(this.map, layer, opts)
      return 'swap'
    }
    const next = isVector(layer) && layer.url ? styleUrl(layer.url) : rasterStyle(layer, opts, glyphs)
    this.map.setStyle(next, { diff: false, transformStyle: (p, n) => this.transform(p, n) })
    return 'style'
  }
}
