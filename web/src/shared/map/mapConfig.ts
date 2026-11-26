import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api } from '@/shared/api/client'
import type { MapConfig, MapLayerConfig, ServerMapInfo } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'

/**
 * Map configuration.
 *
 * - `GET /tracking/map-config` (authenticated):
 *   `{defaults:{latitude,longitude,zoom}, tileUrl, styleUrl?, attribution,
 *     layers:[{id,name,type,url,attribution,maxZoom,overlay,default}], clustering}`
 *   where `layers[].url` is a `{z}/{x}/{y}` tile template.
 * - `GET /server/info` `map` block (public pages):
 *   `{tileUrl, attribution, defaultLatitude, defaultLongitude, defaultZoom, styleUrl}`.
 *   Enabled tenant overlays (poi `/map/layers`) are included there as
 *   `{id:"overlay:<id>", type:"raster", source:xyz|wms, url, overlay:true, opacity, position}`.
 *
 * Without any usable layer we fall back to grayscale OpenStreetMap.
 */
export const OSM_DEFAULT: MapLayerConfig = {
  id: 'osm',
  name: 'OpenStreetMap',
  type: 'raster',
  tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
  tileSize: 256,
  maxZoom: 19,
  attribution: '© OpenStreetMap contributors',
  grayscale: true,
}

export const DEFAULT_CENTER: [number, number] = [106.8456, -6.2088] // Jakarta
export const DEFAULT_ZOOM = 10

const isTemplate = (u: unknown): u is string => typeof u === 'string' && /\{(z|x|y|quadkey|bbox-epsg-3857)\}/.test(u)

type RawLayer = Partial<MapLayerConfig> & Record<string, unknown>

/** Converts any server layer description into a raster layer config (or null). */
export function normalizeLayer(l: RawLayer | null | undefined, fallbackAttribution?: string): MapLayerConfig | null {
  if (!l || typeof l !== 'object') return null
  const template = (isTemplate(l.urlTemplate) && l.urlTemplate) || (isTemplate(l.url) && l.url) || undefined
  const tiles = Array.isArray(l.tiles) && l.tiles.length ? (l.tiles as string[]) : template ? [template] : undefined
  const tileJson = !tiles && typeof l.url === 'string' && /^https?:\/\//.test(l.url) ? l.url : undefined
  if (!tiles && !tileJson) return null
  if (l.type === 'vector') return null // vector styles are not rendered by the raster basemap
  const id = typeof l.id === 'string' && l.id ? l.id : String(l.name ?? 'layer')
  return {
    id,
    name: (typeof l.name === 'string' && l.name) || id,
    type: 'raster',
    tiles,
    url: tileJson,
    tileSize: typeof l.tileSize === 'number' ? l.tileSize : 256,
    minZoom: typeof l.minZoom === 'number' ? l.minZoom : undefined,
    maxZoom: typeof l.maxZoom === 'number' ? l.maxZoom : undefined,
    attribution: (typeof l.attribution === 'string' && l.attribution) || fallbackAttribution,
    grayscale: l.grayscale !== false,
    overlay: !!l.overlay,
    default: !!l.default,
    opacity: typeof l.opacity === 'number' ? l.opacity : undefined,
    enabled: l.enabled !== false,
  }
}

export function normalizeMapConfig(raw: unknown): MapConfig {
  const r = (raw ?? {}) as Record<string, unknown>
  const attribution = typeof r.attribution === 'string' ? r.attribution : undefined
  const rawLayers = (Array.isArray(r.layers) ? r.layers : Array.isArray(r.baseLayers) ? r.baseLayers : []) as RawLayer[]
  let layers = [...rawLayers]
    .sort((a, b) => (a.overlay && b.overlay ? Number(a.position ?? 0) - Number(b.position ?? 0) : 0))
    .map((l) => normalizeLayer(l.overlay ? { ...l, grayscale: false } : l, l.overlay ? undefined : attribution))
    .filter((l): l is MapLayerConfig => !!l)
  if (!layers.some((l) => !l.overlay) && isTemplate(r.tileUrl)) {
    layers = [{ ...OSM_DEFAULT, id: 'tiles', name: 'Map', tiles: [r.tileUrl], attribution: attribution ?? OSM_DEFAULT.attribution }, ...layers]
  }
  if (!layers.some((l) => !l.overlay)) layers = [OSM_DEFAULT, ...layers]
  const base = layers.filter((l) => !l.overlay)
  const defaults = (r.defaults ?? {}) as { latitude?: number; longitude?: number; zoom?: number }
  const lat = defaults.latitude ?? (r.defaultLatitude as number | undefined)
  const lon = defaults.longitude ?? (r.defaultLongitude as number | undefined)
  const zoom = defaults.zoom ?? (r.defaultZoom as number | undefined) ?? (r.zoom as number | undefined)
  const center =
    typeof lat === 'number' && typeof lon === 'number' && (lat !== 0 || lon !== 0) ? { latitude: lat, longitude: lon } : (r.center as MapConfig['center'])
  return {
    layers,
    defaultLayer: (r.defaultLayer as string | undefined) ?? base.find((l) => l.default)?.id ?? base[0].id,
    attribution,
    center,
    zoom: typeof zoom === 'number' && zoom > 0 ? zoom : undefined,
    glyphs: typeof r.glyphs === 'string' ? r.glyphs : undefined,
    clustering: (r.clustering as MapConfig['clustering']) ?? undefined,
  }
}

export function centerOf(cfg: MapConfig): [number, number] {
  const c = cfg.center
  if (Array.isArray(c) && c.length === 2) return [Number(c[0]), Number(c[1])]
  if (c && typeof c === 'object' && 'latitude' in c) return [c.longitude, c.latitude]
  return DEFAULT_CENTER
}

export const useMapConfig = defineStore('mapConfig', () => {
  const config = ref<MapConfig>(normalizeMapConfig(null))
  const loaded = ref(false)
  const error = ref<unknown>(null)
  let pending: Promise<void> | null = null

  function fromServerInfo(map: ServerMapInfo | undefined) {
    if (map) config.value = normalizeMapConfig(map)
  }

  async function load(force = false): Promise<void> {
    if (loaded.value && !force) return
    if (pending) return pending
    const session = useSession()
    pending = (async () => {
      try {
        if (!session.isAuthenticated) {
          // Anonymous pages (public share): only the public server info is readable.
          if (!session.serverInfo) await session.loadServerInfo()
          fromServerInfo(session.serverInfo?.map)
          return
        }
        try {
          config.value = normalizeMapConfig(await api.get<unknown>('/tracking/map-config'))
        } catch (e) {
          error.value = e
          fromServerInfo(session.serverInfo?.map)
        }
      } finally {
        loaded.value = true
        pending = null
      }
    })()
    return pending
  }

  const baseLayers = computed(() => config.value.layers.filter((l) => !l.overlay))
  const overlays = computed(() => config.value.layers.filter((l) => l.overlay))
  return { config, overlays, loaded, error, load, baseLayers }
})
