<script setup lang="ts">
import { onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import maplibregl, { type GeoJSONSource, type MapLayerMouseEvent, type Map as MlMap } from 'maplibre-gl'
import { onMapReady, removeLayers, upsertGeoJSON, useMap } from '@/shared/map/context'
import { bboxOf, type LngLat } from '@/shared/map/geo'
import { rafBatcher, usePrefersReducedMotion } from '@/shared/composables/dom'
import { markerImageExpression } from '@/shared/map/markers'
import { usePreferences } from '@/shared/session/preferences'
import { vehicleCategory } from '@/modules/vehicles/icons'
import { useMapConfig } from '@/shared/map/mapConfig'
import { trackedMarker, trackedStale } from '../tracked'
import { useTracking } from '../store'

/**
 * Live vehicle layer (TC-07-005, TC-28-007/014): clustered GeoJSON source,
 * status-coloured directional arrows or category vehicle icons (user
 * preference `markerStyle`) rotated by course, HTML cluster count
 * buttons (keyboard focusable, zoom to expansion), follow mode and fit-all.
 * Data updates are coalesced to one `setData` per animation frame.
 */
const props = defineProps<{ selectedId: string | null; followId: string | null }>()
const emit = defineEmits<{ select: [id: string] }>()
const { t } = useI18n()
const { map } = useMap()
const tracking = useTracking()
const reduced = usePrefersReducedMotion()
const prefs = usePreferences()
const mapCfg = useMapConfig()

const SRC = 'vehicles'
const L_CLUSTER = 'vehicles-clusters'
const L_MARKERS = 'vehicles-markers'
const clusterMarkers = new Map<number, maplibregl.Marker>()
let fittedOnce = false

function features(): GeoJSON.FeatureCollection {
  const out: GeoJSON.Feature[] = []
  for (const d of tracking.devices.values()) {
    const p = tracking.positions.get(d.id)
    if (!p || !Number.isFinite(p.latitude) || !Number.isFinite(p.longitude)) continue
    out.push({
      type: 'Feature',
      properties: {
        id: d.id,
        state: trackedMarker(d, p, trackedStale(d, p, tracking.clock)),
        category: vehicleCategory(d.category),
        course: p.course ?? 0,
        selected: d.id === props.selectedId,
        name: d.name,
      },
      geometry: { type: 'Point', coordinates: [p.longitude, p.latitude] },
    })
  }
  return { type: 'FeatureCollection', features: out }
}

function updateData() {
  const m = map.value
  if (!m || !m.getSource(SRC)) return
  upsertGeoJSON(m, SRC, features())
  followTick()
  if (!fittedOnce && tracking.loaded && tracking.positions.size) {
    fittedOnce = true
    fitAll(false)
  }
}
const schedule = rafBatcher(updateData)

function onMarkerClick(e: MapLayerMouseEvent) {
  const id = e.features?.[0]?.properties?.id
  if (typeof id === 'string') emit('select', id)
}
function onEnter() {
  if (map.value) map.value.getCanvas().style.cursor = 'pointer'
}
function onLeave() {
  if (map.value) map.value.getCanvas().style.cursor = ''
}

function updateClusters() {
  const m = map.value
  if (!m || !m.getSource(SRC)) return
  const seen = new Set<number>()
  for (const f of m.querySourceFeatures(SRC)) {
    const p = f.properties as { cluster?: boolean; cluster_id?: number; point_count?: number } | null
    if (!p?.cluster || p.cluster_id === undefined || f.geometry.type !== 'Point') continue
    const cid = p.cluster_id
    if (seen.has(cid)) continue
    seen.add(cid)
    const coords = f.geometry.coordinates as LngLat
    let mk = clusterMarkers.get(cid)
    if (!mk) {
      const el = document.createElement('button')
      el.type = 'button'
      el.className =
        'inline-flex min-w-9 h-9 items-center justify-center rounded-full bg-transparent px-1 text-xs font-semibold text-white focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--tc-focus)]'
      el.dataset.testid = 'cluster'
      el.addEventListener('click', (ev) => {
        ev.stopPropagation()
        void zoomToCluster(cid, coords)
      })
      mk = new maplibregl.Marker({ element: el }).setLngLat(coords).addTo(m)
      clusterMarkers.set(cid, mk)
    }
    const el = mk.getElement()
    el.textContent = String(p.point_count ?? '')
    el.setAttribute('aria-label', t('map.cluster', { count: p.point_count ?? 0 }))
    mk.setLngLat(coords)
  }
  for (const [cid, mk] of clusterMarkers) {
    if (!seen.has(cid)) {
      mk.remove()
      clusterMarkers.delete(cid)
    }
  }
}

async function zoomToCluster(cid: number, center: LngLat) {
  const m = map.value
  const src = m?.getSource(SRC) as GeoJSONSource | undefined
  if (!m || !src) return
  try {
    const zoom = await src.getClusterExpansionZoom(cid)
    m.easeTo({ center, zoom, duration: reduced.value ? 0 : 400 })
  } catch {
    m.easeTo({ center, zoom: m.getZoom() + 2, duration: reduced.value ? 0 : 400 })
  }
}

function moveTo(center: LngLat, zoom?: number) {
  const m = map.value
  if (!m) return
  if (reduced.value) m.jumpTo({ center, zoom })
  else m.easeTo({ center, zoom, duration: 600 })
}

let lastFollowKey = ''
function followTick() {
  const id = props.followId
  if (!id) return
  const p = tracking.positions.get(id)
  if (!p) return
  const key = `${p.id}:${p.fixTime}`
  if (key === lastFollowKey) return
  lastFollowKey = key
  moveTo([p.longitude, p.latitude], Math.max(map.value?.getZoom() ?? 15, 15))
}

function fitAll(animate = true) {
  const m = map.value
  if (!m) return
  const pts: LngLat[] = []
  for (const p of tracking.positions.values()) if (tracking.devices.has(p.deviceId)) pts.push([p.longitude, p.latitude])
  const bb = bboxOf(pts)
  if (!bb) return
  if (pts.length === 1) {
    m.jumpTo({ center: pts[0], zoom: 15 })
    return
  }
  m.fitBounds(
    [
      [bb[0], bb[1]],
      [bb[2], bb[3]],
    ],
    { padding: 64, maxZoom: 15, animate: animate && !reduced.value, duration: 600 },
  )
}

function focusDevice(id: string) {
  const p = tracking.positions.get(id)
  if (!p) return
  const m = map.value
  const z = m ? Math.max(m.getZoom(), 14) : 14
  moveTo([p.longitude, p.latitude], z)
}

watch(
  () => prefs.markerStyle,
  (style) => {
    const m = map.value
    if (m?.getLayer(L_MARKERS)) m.setLayoutProperty(L_MARKERS, 'icon-image', markerImageExpression(style))
  },
)

onMapReady(
  (m: MlMap) => {
    // map.clustering (admin setting / config) can turn clustering off
    const cl = mapCfg.config.clustering
    const cluster = cl?.enabled !== false
    upsertGeoJSON(m, SRC, features(), {
      cluster,
      clusterMaxZoom: typeof cl?.maxZoom === 'number' && cl.maxZoom > 0 ? cl.maxZoom : 12,
      clusterRadius: typeof cl?.radius === 'number' && cl.radius > 0 ? cl.radius : 48,
    })
    m.addLayer({
      id: L_CLUSTER,
      type: 'circle',
      source: SRC,
      filter: ['has', 'point_count'],
      paint: {
        'circle-color': '#3f3f46',
        'circle-opacity': 0.9,
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': 2,
        'circle-radius': ['step', ['get', 'point_count'], 16, 10, 19, 100, 23, 1000, 27],
      },
    })
    m.addLayer({
      id: L_MARKERS,
      type: 'symbol',
      source: SRC,
      filter: ['!', ['has', 'point_count']],
      layout: {
        'icon-image': markerImageExpression(prefs.markerStyle),
        'icon-rotate': ['get', 'course'],
        'icon-rotation-alignment': 'map',
        'icon-allow-overlap': true,
        'icon-ignore-placement': true,
        'symbol-sort-key': ['case', ['get', 'selected'], 1, 0],
      },
    })
    m.on('click', L_MARKERS, onMarkerClick)
    m.on('mouseenter', L_MARKERS, onEnter)
    m.on('mouseleave', L_MARKERS, onLeave)
    m.on('idle', updateClusters)
    m.on('moveend', updateClusters)
    updateData()
  },
  (m: MlMap) => {
    m.off('click', L_MARKERS, onMarkerClick)
    m.off('mouseenter', L_MARKERS, onEnter)
    m.off('mouseleave', L_MARKERS, onLeave)
    m.off('idle', updateClusters)
    m.off('moveend', updateClusters)
    removeLayers(m, [L_MARKERS, L_CLUSTER], [SRC])
  },
)

watch(() => tracking.version, schedule)
// positions age into "stale" between deltas
watch(() => tracking.clock, schedule)
watch(
  () => props.selectedId,
  (id) => {
    schedule()
    if (id) focusDevice(id)
  },
)
watch(
  () => props.followId,
  () => {
    lastFollowKey = ''
    schedule()
  },
)

onBeforeUnmount(() => {
  for (const mk of clusterMarkers.values()) mk.remove()
  clusterMarkers.clear()
})

defineExpose({ fitAll, focusDevice })
</script>

<template>
  <span class="hidden" />
</template>
