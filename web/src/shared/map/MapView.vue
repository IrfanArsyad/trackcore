<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, provide, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import maplibregl, { type Map as MlMap } from 'maplibre-gl'
import { Compass, Layers, LocateFixed, Maximize2, Minus, Plus, Rotate3d } from '@lucide/vue'
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from 'reka-ui'
import { useMapConfig, centerOf, DEFAULT_ZOOM } from './mapConfig'
import { activeBaseLayerId, buildStyle, isVector, paintOptions, pickLayer, rasterSource } from './style'
import { maxPitchFor, TILT_3D_PITCH } from './view'
import { BasemapController } from './basemap'
import { onMissingImage, refreshMarkerImages, registerMarkerImages } from './markers'
import { MAP_KEY, type FeatureToggle } from './context'
import { useMapPrefs } from './useMapPrefs'
import BasemapPicker from './BasemapPicker.vue'
import { usePreferences } from '@/shared/session/preferences'
import { usePrefersReducedMotion } from '@/shared/composables/dom'
import { toast } from '@/shared/composables/toast'
import IconButton from '@/shared/ui/IconButton.vue'
import SwitchField from '@/shared/ui/SwitchField.vue'
import type { MapLayerConfig, MarkerStylePref } from '@/shared/api/types'

/**
 * MapLibre map with TrackCore controls (TC-28-007): zoom in/out, locate,
 * optional fit-all, and a layer control with the basemap catalogue (swatch
 * picker, raster or vector styles), the grayscale toggle for raster
 * basemaps, the vehicle marker style, tenant overlays and caller-provided
 * feature toggles (geofences, POI). The view starts flat and north-up;
 * vector styles may be tilted (3D buildings, e.g. "Liberty 3D") with the 3D
 * button, right-drag / two-finger gestures or Shift + arrow keys, and every
 * map can be rotated; the compass button resets north and tilt. Raster
 * styles stay flat (tilted raster tiles only blur). Switching basemaps keeps every layer
 * added by child components (see BasemapController). Child components
 * receive the map via provide/inject (`useMap()`).
 */
const props = withDefaults(
  defineProps<{
    label?: string
    center?: [number, number]
    zoom?: number
    fitAll?: boolean
    toggles?: FeatureToggle[]
    controls?: boolean
    /** Show the arrow/icon marker style switch (maps with vehicle markers). */
    markerStyleControl?: boolean
  }>(),
  { fitAll: false, controls: true, toggles: () => [], markerStyleControl: false },
)
const emit = defineEmits<{ ready: [map: MlMap]; fitAll: []; toggle: [id: string, visible: boolean] }>()
defineSlots<{ default?: () => unknown; overlay?: () => unknown; controls?: () => unknown }>()

const { t } = useI18n()
const prefs = usePreferences()
const mapPrefs = useMapPrefs()
const mapCfg = useMapConfig()
const reduced = usePrefersReducedMotion()

const container = ref<HTMLDivElement | null>(null)
const map = shallowRef<MlMap | null>(null)
const ready = ref(false)
const failed = ref(false)
let controller: BasemapController | null = null
/** Previous basemap while a vector style is loading (to recover from a failed style fetch). */
let pendingFrom: MapLayerConfig | null = null
/** Application layer ids on top of the basemap (exposed as data-app-layers for diagnostics/tests). */
const appLayers = ref('')
/** Current camera bearing/pitch (degrees) for the 3D and reset-view controls. */
const bearing = ref(0)
const pitch = ref(0)

const OVERLAY_KEY = 'tc.map.overlays'
function loadOverlayPrefs(): string[] {
  try {
    return JSON.parse(localStorage.getItem(OVERLAY_KEY) ?? '[]') as string[]
  } catch {
    return []
  }
}
const enabledOverlays = ref<string[]>(loadOverlayPrefs())
const baseId = computed(() => activeBaseLayerId(mapCfg.config, prefs.mapLayer))
const baseLayer = computed(() => pickLayer(mapCfg.config, baseId.value))
const themeDark = computed(() => prefs.theme === 'dark')
const paint = computed(() => paintOptions(baseLayer.value, themeDark.value, prefs.mapGrayscale))
/** Dark map surface → light marker outlines/halos for contrast. */
const mapDark = computed(() => !!baseLayer.value.dark || paint.value.invert)
provide(MAP_KEY, { map, ready, dark: mapDark })

function syncOverlays(m: MlMap) {
  for (const o of mapCfg.overlays) {
    const id = `overlay-${o.id}`
    const on = enabledOverlays.value.includes(o.id)
    if (on && !m.getSource(id)) {
      m.addSource(id, rasterSource(o))
      const before = m.getStyle().layers.find((l) => !controller?.isBaseLayer(l.id) && !l.id.startsWith('overlay-'))?.id
      m.addLayer({ id, type: 'raster', source: id, paint: { 'raster-opacity': o.opacity ?? 0.8 } }, before)
    } else if (!on && m.getSource(id)) {
      if (m.getLayer(id)) m.removeLayer(id)
      m.removeSource(id)
    }
  }
}

onMounted(async () => {
  await mapCfg.load()
  if (!container.value) return
  try {
    const m = new maplibregl.Map({
      container: container.value,
      style: buildStyle(mapCfg.config, baseId.value, paint.value.invert, paint.value.grayscale),
      center: props.center ?? centerOf(mapCfg.config),
      zoom: props.zoom ?? mapCfg.config.zoom ?? DEFAULT_ZOOM,
      attributionControl: { compact: true, customAttribution: mapCfg.config.attribution },
      // 2D, north-up by default; rotation everywhere, tilt for vector styles only
      dragRotate: true,
      pitchWithRotate: true,
      maxPitch: maxPitchFor(baseLayer.value),
      fadeDuration: reduced.value ? 0 : 150,
    })
    const syncCamera = () => {
      bearing.value = m.getBearing()
      pitch.value = m.getPitch()
    }
    m.on('rotate', syncCamera)
    m.on('pitch', syncCamera)
    m.on('moveend', syncCamera)
    map.value = m
    m.getCanvas().setAttribute('aria-label', `${props.label ?? t('map.label')}. ${t('map.keyboardHint')}`)
    controller = new BasemapController(m)
    m.on('load', () => {
      controller?.captureBase(baseLayer.value)
      registerMarkerImages(m, mapDark.value)
      syncOverlays(m)
      ready.value = true
      emit('ready', m)
    })
    m.on('styleimagemissing', (e: { id: string }) => onMissingImage(m, e.id, mapDark.value))
    m.on('style.load', () => {
      pendingFrom = null
    })
    m.on('styledata', () => {
      try {
        appLayers.value = m
          .getStyle()
          .layers.filter((l) => !controller?.isBaseLayer(l.id))
          .map((l) => l.id)
          .join(' ')
      } catch {
        /* style still loading */
      }
    })
    m.on('error', (e: { error?: Error; sourceId?: string }) => {
      // a vector style that fails to load (network/JSON) → back to the previous basemap
      if (!pendingFrom || e.sourceId) return
      const back = pendingFrom
      pendingFrom = null
      toast.warning(t('map.styleError'))
      if (controller) {
        controller.current = null
        controller.apply(back, paintOptions(back, themeDark.value, prefs.mapGrayscale), mapCfg.config.glyphs)
      }
    })
    m.getCanvas().addEventListener('webglcontextlost', () => (failed.value = true))
  } catch (e) {
    console.error('map init failed', e)
    failed.value = true
  }
})

onBeforeUnmount(() => {
  map.value?.remove()
  map.value = null
})

watch(baseLayer, (layer) => {
  // leaving a vector style flattens the view (setMaxPitch clamps the pitch)
  map.value?.setMaxPitch(maxPitchFor(layer))
})
watch([baseLayer, paint], ([layer, opts]) => {
  const m = map.value
  if (!m || !ready.value || !controller) return
  const from = controller.current
  const how = controller.apply(layer, opts, mapCfg.config.glyphs)
  if (how === 'style') pendingFrom = from
})
watch(mapDark, (d) => {
  if (map.value && ready.value) refreshMarkerImages(map.value, d)
})

const baseModel = computed({
  get: () => baseId.value,
  set: (id: string) => void mapPrefs.setBasemap(id),
})
const grayModel = computed({
  get: () => prefs.mapGrayscale,
  set: (v: boolean) => void mapPrefs.setGrayscale(v),
})
function setMarkerStyle(s: MarkerStylePref) {
  void mapPrefs.setMarkerStyle(s)
}

function zoomBy(delta: number) {
  map.value?.easeTo({ zoom: (map.value.getZoom() ?? 0) + delta, duration: reduced.value ? 0 : 250 })
}

const canTilt = computed(() => maxPitchFor(baseLayer.value) > 0)
const tilted = computed(() => pitch.value > 0.5)
const turned = computed(() => Math.abs(bearing.value) > 0.5)
function toggleTilt() {
  map.value?.easeTo({ pitch: tilted.value ? 0 : TILT_3D_PITCH, duration: reduced.value ? 0 : 400 })
}
function resetView() {
  map.value?.easeTo({ bearing: 0, pitch: 0, duration: reduced.value ? 0 : 400 })
}

function locate() {
  if (!navigator.geolocation) {
    toast.warning(t('map.locateFailed'))
    return
  }
  navigator.geolocation.getCurrentPosition(
    (p) => map.value?.flyTo({ center: [p.coords.longitude, p.coords.latitude], zoom: 15, animate: !reduced.value }),
    () => toast.warning(t('map.locateFailed')),
    { enableHighAccuracy: false, timeout: 10000 },
  )
}

function toggleOverlay(id: string, on: boolean) {
  const set = new Set(enabledOverlays.value)
  if (on) set.add(id)
  else set.delete(id)
  enabledOverlays.value = [...set]
  try {
    localStorage.setItem(OVERLAY_KEY, JSON.stringify(enabledOverlays.value))
  } catch {
    /* ignore */
  }
  if (map.value && ready.value) syncOverlays(map.value)
}

defineExpose({ map })
</script>

<template>
  <div class="relative isolate h-full min-h-0 w-full overflow-hidden bg-[#efefed] dark:bg-[#1b1b1d]">
    <div ref="container" class="tc-map-canvas" style="position: absolute; inset: 0" data-testid="map" :data-basemap="baseId" :data-app-layers="appLayers" />
    <div v-if="failed" class="absolute inset-0 z-10 flex items-center justify-center bg-surface-muted p-6 text-center" role="alert">
      <p class="max-w-sm text-[13px] text-muted">{{ t('map.webglError') }}</p>
    </div>
    <template v-if="ready && map">
      <slot />
    </template>
    <slot name="overlay" />
    <div v-if="controls" class="absolute top-3 right-3 z-10 flex flex-col gap-2" role="group" :aria-label="t('map.label')">
      <PopoverRoot>
        <PopoverTrigger as-child>
          <IconButton :icon="Layers" :label="t('map.layers')" variant="map" data-testid="layers-button" />
        </PopoverTrigger>
        <PopoverPortal>
          <PopoverContent
            side="left"
            align="start"
            :side-offset="8"
            class="tc-scroll z-50 max-h-[min(80dvh,560px)] w-[min(300px,calc(100vw-80px))] overflow-y-auto rounded-xl border border-border bg-surface-raised p-3 text-[13px] shadow-pop"
            data-testid="layers-popover"
          >
            <p class="mb-1.5 text-xs font-semibold text-muted uppercase" aria-hidden="true">{{ t('map.basemap') }}</p>
            <BasemapPicker v-model="baseModel" :layers="mapCfg.baseLayers" :label="t('map.basemap')" compact />
            <div v-if="!isVector(baseLayer)" class="mt-3">
              <SwitchField v-model="grayModel" :label="t('map.grayscale')" :hint="t('map.grayscaleHint')" data-testid="grayscale-switch" />
            </div>
            <fieldset v-if="markerStyleControl" class="mt-3 border-t border-border pt-3" data-testid="marker-style">
              <legend class="mb-1.5 text-xs font-semibold text-muted uppercase">{{ t('map.markerStyle') }}</legend>
              <div class="grid grid-cols-2 gap-1">
                <label
                  v-for="s in ['arrow', 'icon'] as const"
                  :key="s"
                  class="flex cursor-pointer items-center gap-2 rounded-md border px-2 py-1.5"
                  :class="prefs.markerStyle === s ? 'border-primary bg-primary-soft' : 'border-border hover:bg-bg-hover'"
                >
                  <input type="radio" name="tc-marker-style" class="accent-[var(--tc-primary)]" :checked="prefs.markerStyle === s" :value="s" @change="setMarkerStyle(s)" />
                  {{ s === 'arrow' ? t('map.markerArrow') : t('map.markerIcon') }}
                </label>
              </div>
            </fieldset>
            <fieldset v-if="toggles.length || mapCfg.overlays.length" class="mt-3 border-t border-border pt-3">
              <legend class="mb-1.5 text-xs font-semibold text-muted uppercase">{{ t('map.overlays') }}</legend>
              <label v-for="tg in toggles" :key="tg.id" class="flex items-center gap-2 py-1">
                <input type="checkbox" class="accent-[var(--tc-primary)]" :checked="tg.visible" @change="emit('toggle', tg.id, ($event.target as HTMLInputElement).checked)" />
                {{ tg.label }}
              </label>
              <label v-for="o in mapCfg.overlays" :key="o.id" class="flex items-center gap-2 py-1">
                <input type="checkbox" class="accent-[var(--tc-primary)]" :checked="enabledOverlays.includes(o.id)" @change="toggleOverlay(o.id, ($event.target as HTMLInputElement).checked)" />
                {{ o.name }}
              </label>
            </fieldset>
          </PopoverContent>
        </PopoverPortal>
      </PopoverRoot>
      <div class="flex flex-col overflow-hidden rounded-md border border-border bg-surface shadow-sm">
        <button type="button" class="inline-flex size-9 items-center justify-center hover:bg-bg-hover" :aria-label="t('map.zoomIn')" :title="t('map.zoomIn')" @click="zoomBy(1)">
          <Plus class="size-4" aria-hidden="true" />
        </button>
        <span class="h-px bg-border" aria-hidden="true" />
        <button type="button" class="inline-flex size-9 items-center justify-center hover:bg-bg-hover" :aria-label="t('map.zoomOut')" :title="t('map.zoomOut')" @click="zoomBy(-1)">
          <Minus class="size-4" aria-hidden="true" />
        </button>
      </div>
      <IconButton v-if="canTilt" :icon="Rotate3d" :label="t('map.tilt3d')" variant="map" :pressed="tilted" data-testid="tilt-3d" @click="toggleTilt" />
      <button
        v-if="turned || tilted"
        type="button"
        class="inline-flex size-9 shrink-0 items-center justify-center rounded-md border border-border bg-surface text-fg shadow-sm transition-[background-color] duration-150 ease-tc hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
        :aria-label="t('map.resetView')"
        :title="t('map.resetView')"
        data-testid="reset-view"
        @click="resetView"
      >
        <!-- the needle points north: rotated against the map bearing -->
        <Compass class="size-4" :style="{ transform: `rotate(${-bearing - 45}deg)` }" aria-hidden="true" />
      </button>
      <IconButton :icon="LocateFixed" :label="t('map.locate')" variant="map" @click="locate" />
      <IconButton v-if="fitAll" :icon="Maximize2" :label="t('map.fitAll')" variant="map" data-testid="fit-all" @click="emit('fitAll')" />
      <slot name="controls" />
    </div>
  </div>
</template>
