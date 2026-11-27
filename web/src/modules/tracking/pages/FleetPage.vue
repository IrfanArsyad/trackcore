<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Plus } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { Geofence, Poi } from '@/shared/api/types'
import { useIsMobile } from '@/shared/composables/dom'
import { toast } from '@/shared/composables/toast'
import { useSession } from '@/shared/session/session'
import MapView from '@/shared/map/MapView.vue'
import GeofenceLayer from '@/shared/map/GeofenceLayer.vue'
import PoiLayer from '@/shared/map/PoiLayer.vue'
import SplitPane from '@/shared/ui/SplitPane.vue'
import BottomSheet from '@/shared/ui/BottomSheet.vue'
import States from '@/shared/ui/States.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import type { SheetSnap } from '@/shared/ui/sheet'
import VehicleList from '../components/VehicleList.vue'
import VehicleDetailCard from '../components/VehicleDetailCard.vue'
import FleetMap from '../components/FleetMap.vue'
import MapLegend from '../components/MapLegend.vue'
import { useTracking } from '../store'
import { buildRows, filterRows, sortRows, SORT_KEYS, STATUS_FILTERS, type SortKey, type StatusFilter } from '../fleet'

/**
 * Fleet live view (TC-28-005/006/007/011/014): resizable vehicle list + map
 * on desktop, full map + draggable bottom sheet on mobile. Selection is
 * deep-linkable via `?device=<id>`.
 */
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const session = useSession()
const tracking = useTracking()
const isMobile = useIsMobile()

const PREF_KEY = 'tc.fleet.view'
function loadPrefs(): { status?: StatusFilter; sort?: SortKey; layers?: { geofences: boolean; poi: boolean } } {
  try {
    return JSON.parse(localStorage.getItem(PREF_KEY) ?? '{}')
  } catch {
    return {}
  }
}
const saved = loadPrefs()
const search = ref('')
const status = ref<StatusFilter>(saved.status && STATUS_FILTERS.includes(saved.status) ? saved.status : 'all')
const sort = ref<SortKey>(saved.sort && SORT_KEYS.includes(saved.sort) ? saved.sort : 'name')
const layers = ref({ geofences: saved.layers?.geofences ?? false, poi: saved.layers?.poi ?? false })
watch([status, sort, layers], () => {
  try {
    localStorage.setItem(PREF_KEY, JSON.stringify({ status: status.value, sort: sort.value, layers: layers.value }))
  } catch {
    /* ignore */
  }
}, { deep: true })

// ---- selection (deep link ?device=)
const selectedId = computed<string | null>(() => (typeof route.query.device === 'string' ? route.query.device : null))
const followId = ref<string | null>(null)
const sheetSnap = ref<SheetSnap>('peek')

function select(id: string | null) {
  if (id === selectedId.value) return
  const q = { ...route.query }
  if (id) q.device = id
  else delete q.device
  void router.replace({ query: q })
  if (followId.value && followId.value !== id) followId.value = null
  if (id && isMobile.value && sheetSnap.value === 'peek') sheetSnap.value = 'half'
}
watch(
  () => [selectedId.value, tracking.version] as const,
  ([id]) => {
    if (id && tracking.loaded && !tracking.devices.has(id)) select(null)
  },
)

// ---- rows: rebuilt once per store flush, filtered/sorted on filter change
const allRows = computed(() => {
  void tracking.version
  return buildRows(tracking.devices.values(), tracking.positions, tracking.clock, tracking.driverNames)
})
const rows = computed(() => sortRows(filterRows(allRows.value, search.value, status.value, tracking.favorites), sort.value))

async function toggleFavorite(id: string) {
  try {
    await tracking.toggleFavorite(id)
  } catch (e) {
    toast.fromError(e)
  }
}

// ---- map overlays
const geofences = shallowRef<Geofence[]>([])
const pois = shallowRef<Poi[]>([])
const loadedOverlay = new Set<string>()
async function ensureOverlay(id: 'geofences' | 'poi') {
  if (loadedOverlay.has(id)) return
  loadedOverlay.add(id)
  try {
    const list = await api.listAll<Geofence | Poi>(id === 'geofences' ? '/geofences' : '/poi', {}, 10)
    if (id === 'geofences') geofences.value = list as Geofence[]
    else pois.value = list as Poi[]
  } catch (e) {
    loadedOverlay.delete(id)
    toast.fromError(e)
  }
}
watch(
  layers,
  (l) => {
    if (l.geofences) void ensureOverlay('geofences')
    if (l.poi) void ensureOverlay('poi')
  },
  { immediate: true, deep: true },
)
const toggles = computed(() => [
  { id: 'geofences', label: t('map.geofences'), visible: layers.value.geofences },
  { id: 'poi', label: t('map.poi'), visible: layers.value.poi },
])
function onToggle(id: string, visible: boolean) {
  if (id === 'geofences' || id === 'poi') layers.value = { ...layers.value, [id]: visible }
}

const fleetMap = ref<InstanceType<typeof FleetMap> | null>(null)
const loadingState = computed(() => !tracking.loaded && !tracking.error)
const errorState = computed(() => (!tracking.loaded ? tracking.error : null))
const canAdd = computed(() => session.can('writeDevices'))
</script>

<template>
  <Teleport v-if="canAdd" defer to="#page-actions">
    <RouterLink
      :to="{ name: 'devices', query: { create: '1' } }"
      class="inline-flex h-8 items-center gap-1.5 rounded-md border border-border-strong bg-surface px-3 text-[13px] font-medium whitespace-nowrap transition-colors hover:border-border-hover hover:bg-surface-muted"
    >
      <Plus class="size-4" aria-hidden="true" /><span class="max-sm:sr-only @max-3xl:sr-only">{{ t('tracking.addDevice') }}</span>
    </RouterLink>
  </Teleport>

  <!-- Desktop: list | map -->
  <SplitPane v-if="!isMobile" :label="t('sheet.handle')" storage-key="tc.fleet.panel" :min="340" :max="520" :initial="360">
    <template #side>
      <States :loading="loadingState" :error="errorState" @retry="tracking.loadSnapshot()">
        <VehicleList
          v-model:search="search"
          v-model:status="status"
          v-model:sort="sort"
          :rows="rows"
          :total="tracking.counts.total"
          :selected-id="selectedId"
          :favorites="tracking.favorites"
          @select="select"
          @toggle-favorite="toggleFavorite"
        >
          <template #empty-action>
            <RouterLink v-if="canAdd" :to="{ name: 'devices', query: { create: '1' } }" class="mt-3 inline-flex h-8 items-center rounded-md bg-primary px-3 text-[13px] font-medium text-on-primary">
              {{ t('tracking.addDevice') }}
            </RouterLink>
          </template>
        </VehicleList>
      </States>
    </template>
    <div class="relative min-h-0 flex-1 p-3 pl-0">
      <div class="relative h-full overflow-hidden rounded-xl border border-border">
        <MapView :fit-all="true" :toggles="toggles" marker-style-control @fit-all="fleetMap?.fitAll()" @toggle="onToggle">
          <GeofenceLayer :geofences="geofences" :visible="layers.geofences" />
          <PoiLayer :pois="pois" :visible="layers.poi" />
          <FleetMap ref="fleetMap" :selected-id="selectedId" :follow-id="followId" @select="select" />
          <template #overlay>
            <MapLegend />
            <div
              v-if="selectedId && tracking.device(selectedId)"
              class="tc-scroll absolute top-3 left-3 z-10 max-h-[calc(100%-24px)] w-[min(360px,calc(100%-80px))] overflow-y-auto rounded-xl border border-border bg-surface shadow-pop"
            >
              <VehicleDetailCard :device-id="selectedId" :following="followId === selectedId" @close="select(null)" @follow="followId = $event ? selectedId : null" />
            </div>
          </template>
        </MapView>
      </div>
    </div>
  </SplitPane>

  <!-- Mobile: map + bottom sheet -->
  <div v-else class="relative min-h-0 flex-1">
    <MapView :fit-all="true" :toggles="toggles" marker-style-control @fit-all="fleetMap?.fitAll()" @toggle="onToggle">
      <GeofenceLayer :geofences="geofences" :visible="layers.geofences" />
      <PoiLayer :pois="pois" :visible="layers.poi" />
      <FleetMap ref="fleetMap" :selected-id="selectedId" :follow-id="followId" @select="select" />
    </MapView>
    <BottomSheet v-model:snap="sheetSnap" :label="t('tracking.listLabel')">
      <States :loading="loadingState" :error="errorState" compact @retry="tracking.loadSnapshot()">
        <VehicleDetailCard
          v-if="selectedId && tracking.device(selectedId)"
          :device-id="selectedId"
          :following="followId === selectedId"
          mobile
          @close="select(null)"
          @follow="followId = $event ? selectedId : null"
        />
        <div v-else-if="sheetSnap === 'peek'" class="space-y-2 px-3 pb-3" data-testid="sheet-summary">
          <ul class="flex flex-wrap gap-x-3 gap-y-1 text-xs font-semibold">
            <li class="text-moving-text">{{ tracking.counts.moving }} {{ t('status.moving') }}</li>
            <li class="text-idle-text">{{ tracking.counts.idle }} {{ t('status.idle') }}</li>
            <li class="text-stationary-text">{{ tracking.counts.stationary }} {{ t('status.stationary') }}</li>
            <li v-if="tracking.counts.stale" class="text-muted">{{ tracking.counts.stale }} {{ t('status.stale') }}</li>
            <li class="text-muted">{{ tracking.counts.offline }} {{ t('status.offline') }}</li>
          </ul>
          <SearchInput v-model="search" :label="t('tracking.search')" @focusin="sheetSnap = 'half'" @update:model-value="sheetSnap = 'half'" />
        </div>
        <VehicleList
          v-else
          v-model:search="search"
          v-model:status="status"
          v-model:sort="sort"
          :rows="rows"
          :total="tracking.counts.total"
          :selected-id="selectedId"
          :favorites="tracking.favorites"
          @select="select"
          @toggle-favorite="toggleFavorite"
        />
      </States>
    </BottomSheet>
  </div>
</template>
