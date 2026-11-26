<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, provide, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import maplibregl, { type Map as MlMap } from 'maplibre-gl'
import { Layers, LocateFixed, Maximize2, Minus, Plus } from '@lucide/vue'
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from 'reka-ui'
import { useMapConfig, centerOf, DEFAULT_ZOOM } from './mapConfig'
import { activeBaseLayerId, applyTheme, buildStyle, pickLayer, rasterSource, setBaseLayer } from './style'
import { registerMarkerImages } from './markers'
import { MAP_KEY, type FeatureToggle } from './context'
import { usePreferences } from '@/shared/session/preferences'
import { useSession } from '@/shared/session/session'
import { usePrefersReducedMotion } from '@/shared/composables/dom'
import { toast } from '@/shared/composables/toast'
import IconButton from '@/shared/ui/IconButton.vue'

/**
 * MapLibre map with TrackCore controls (TC-28-007): zoom in/out, locate,
 * optional fit-all, and a layer selector for base layers, external overlays
 * (`/map/layers`) and caller-provided feature toggles (geofences, POI).
 * Child components receive the map via provide/inject (`useMap()`).
 */
const props = withDefaults(
  defineProps<{
    label?: string
    center?: [number, number]
    zoom?: number
    fitAll?: boolean
    toggles?: FeatureToggle[]
    controls?: boolean
  }>(),
  { fitAll: false, controls: true, toggles: () => [] },
)
const emit = defineEmits<{ ready: [map: MlMap]; fitAll: []; toggle: [id: string, visible: boolean] }>()
defineSlots<{ default?: () => unknown; overlay?: () => unknown; controls?: () => unknown }>()

const { t } = useI18n()
const prefs = usePreferences()
const session = useSession()
const mapCfg = useMapConfig()
const reduced = usePrefersReducedMotion()

const container = ref<HTMLDivElement | null>(null)
const map = shallowRef<MlMap | null>(null)
const ready = ref(false)
const failed = ref(false)
provide(MAP_KEY, { map, ready })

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
const dark = computed(() => prefs.theme === 'dark')

function syncOverlays(m: MlMap) {
  for (const o of mapCfg.overlays) {
    const id = `overlay-${o.id}`
    const on = enabledOverlays.value.includes(o.id)
    if (on && !m.getSource(id)) {
      m.addSource(id, rasterSource(o))
      const before = m.getStyle().layers.find((l) => l.id !== 'background' && l.id !== 'base' && !l.id.startsWith('overlay-'))?.id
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
      style: buildStyle(mapCfg.config, baseId.value, dark.value),
      center: props.center ?? centerOf(mapCfg.config),
      zoom: props.zoom ?? mapCfg.config.zoom ?? DEFAULT_ZOOM,
      attributionControl: { compact: true, customAttribution: mapCfg.config.attribution },
      dragRotate: false,
      pitchWithRotate: false,
      maxPitch: 0,
      fadeDuration: reduced.value ? 0 : 150,
    })
    m.touchZoomRotate.disableRotation()
    map.value = m
    m.getCanvas().setAttribute('aria-label', `${props.label ?? t('map.label')}. ${t('map.keyboardHint')}`)
    m.on('load', () => {
      registerMarkerImages(m)
      syncOverlays(m)
      ready.value = true
      emit('ready', m)
    })
    m.on('styleimagemissing', () => registerMarkerImages(m))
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

watch([baseId, dark], ([id, d], [oldId]) => {
  const m = map.value
  if (!m || !ready.value) return
  const layer = pickLayer(mapCfg.config, id)
  if (id !== oldId) setBaseLayer(m, layer, d)
  else applyTheme(m, layer, d)
  registerMarkerImages(m)
})

function zoomBy(delta: number) {
  map.value?.easeTo({ zoom: (map.value.getZoom() ?? 0) + delta, duration: reduced.value ? 0 : 250 })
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

async function chooseBase(id: string) {
  try {
    await session.updatePreferences({ mapLayer: id })
  } catch (e) {
    toast.fromError(e)
  }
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
    <div ref="container" class="tc-map-canvas" style="position: absolute; inset: 0" data-testid="map" />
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
          <PopoverContent side="left" align="start" :side-offset="8" class="z-50 w-64 rounded-xl border border-border bg-surface-raised p-3 text-[13px] shadow-pop" data-testid="layers-popover">
            <fieldset>
              <legend class="mb-1.5 text-xs font-semibold text-muted uppercase">{{ t('map.baseLayers') }}</legend>
              <label v-for="l in mapCfg.baseLayers" :key="l.id" class="flex items-center gap-2 py-1">
                <input type="radio" name="tc-base-layer" class="accent-[var(--tc-primary)]" :checked="baseId === l.id" @change="chooseBase(l.id)" />
                {{ l.name }}
              </label>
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
      <IconButton :icon="LocateFixed" :label="t('map.locate')" variant="map" @click="locate" />
      <IconButton v-if="fitAll" :icon="Maximize2" :label="t('map.fitAll')" variant="map" data-testid="fit-all" @click="emit('fitAll')" />
      <slot name="controls" />
    </div>
  </div>
</template>
