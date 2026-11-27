import { inject, onBeforeUnmount, watch, type InjectionKey, type Ref, type ShallowRef } from 'vue'
import type { GeoJSONSource, Map as MlMap } from 'maplibre-gl'

export interface MapContext {
  map: ShallowRef<MlMap | null>
  ready: Ref<boolean>
  /** The current basemap is dark (dark/satellite or inverted): use light outlines/labels. */
  dark?: Readonly<Ref<boolean>>
}

export const MAP_KEY: InjectionKey<MapContext> = Symbol('tc-map')

/** Access the parent <MapView> map inside slotted child components. */
export function useMap(): MapContext {
  const ctx = inject(MAP_KEY)
  if (!ctx) throw new Error('useMap() must be used inside <MapView>')
  return ctx
}

/** Runs `setup` once the map is ready; `cleanup` on unmount. */
export function onMapReady(setup: (map: MlMap) => void, cleanup?: (map: MlMap) => void): void {
  const { map, ready } = useMap()
  let done = false
  watch(
    ready,
    (r) => {
      if (r && map.value && !done) {
        done = true
        setup(map.value)
      }
    },
    { immediate: true },
  )
  onBeforeUnmount(() => {
    const m = map.value
    if (m && done && cleanup) {
      try {
        cleanup(m)
      } catch {
        /* map may already be removed */
      }
    }
  })
}

export function emptyFC(): GeoJSON.FeatureCollection {
  return { type: 'FeatureCollection', features: [] }
}

/** Creates or updates a GeoJSON source. */
export function upsertGeoJSON(map: MlMap, id: string, data: GeoJSON.FeatureCollection, opts: Record<string, unknown> = {}): void {
  const src = map.getSource(id) as GeoJSONSource | undefined
  if (src) src.setData(data)
  else map.addSource(id, { type: 'geojson', data, ...opts })
}

export function removeLayers(map: MlMap, layerIds: string[], sourceIds: string[] = []): void {
  for (const l of layerIds) if (map.getLayer(l)) map.removeLayer(l)
  for (const s of sourceIds) if (map.getSource(s)) map.removeSource(s)
}

export interface FeatureToggle {
  id: string
  label: string
  visible: boolean
}
