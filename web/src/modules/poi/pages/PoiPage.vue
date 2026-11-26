<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { Map as MlMap, MapMouseEvent } from 'maplibre-gl'
import { Crosshair, Eye, MapPin, Pencil, Plus, Trash2 } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import type { Poi } from '@/shared/api/types'
import { download } from '@/shared/api/download'
import { useQuery } from '@/shared/composables/useQuery'
import { confirm } from '@/shared/composables/confirm'
import { toast } from '@/shared/composables/toast'
import { debounce, useIsMobile, usePrefersReducedMotion } from '@/shared/composables/dom'
import { useSession } from '@/shared/session/session'
import MapView from '@/shared/map/MapView.vue'
import PoiLayer from '@/shared/map/PoiLayer.vue'
import Button from '@/shared/ui/Button.vue'
import SplitPane from '@/shared/ui/SplitPane.vue'
import BottomSheet from '@/shared/ui/BottomSheet.vue'
import type { SheetSnap } from '@/shared/ui/sheet'
import type { MenuAction } from '@/shared/ui/types'
import FormDialog from '@/shared/crud/FormDialog.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import PoiImportDialog from '../components/PoiImportDialog.vue'
import PoiList from '../components/PoiList.vue'
import { poiDefaults, poiFromItem, poiPayload, roundCoord, toPlain, validLat, validLon, type ImportReport } from '../poi'

/** Points of interest (TC-20): list + map, CRUD with map picking, server search, GeoJSON import/export. */
const { t } = useI18n()
const session = useSession()
const route = useRoute()
const router = useRouter()
const isMobile = useIsMobile()
const reduced = usePrefersReducedMotion()
const canWrite = computed(() => session.can('write'))

const listQ = useQuery(() => api.listAll<Poi>('/poi'), { initial: [] as Poi[] })
const all = computed(() => listQ.data.value ?? [])
const map = shallowRef<MlMap | null>(null)
const selectedId = ref<string | null>(null)
const sheet = ref<SheetSnap>('half')

// ---- search: client filter + debounced server search within the map bbox
const search = ref('')
const serverResults = ref<Poi[] | null>(null)
const searchFailed = ref(false)
const searching = ref(false)
const runSearch = debounce(async (q: string) => {
  if (q.length < 2) {
    serverResults.value = null
    searchFailed.value = false
    return
  }
  searching.value = true
  try {
    const b = map.value?.getBounds()
    const bbox = b ? [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()].map((v) => roundCoord(v)).join(',') : undefined
    const res = await api.get<Poi[] | { items: Poi[] }>('/poi/search', { q, bbox })
    if (search.value.trim() === q) {
      serverResults.value = itemsOf(res)
      searchFailed.value = false
    }
  } catch {
    serverResults.value = null
    searchFailed.value = true
  } finally {
    searching.value = false
  }
}, 350)
watch(search, (v) => void runSearch(v.trim()))

const displayed = computed(() => {
  const q = search.value.trim().toLowerCase()
  const local = q ? all.value.filter((p) => [p.name, p.category, p.description].some((x) => (x ?? '').toLowerCase().includes(q))) : all.value
  if (!q || !serverResults.value) return [...local].sort((a, b) => a.name.localeCompare(b.name))
  const merged = new Map<string, Poi>()
  for (const p of [...serverResults.value, ...local]) merged.set(p.id, p)
  return [...merged.values()].sort((a, b) => a.name.localeCompare(b.name))
})

// ---- CRUD
const fields = computed<FieldDef[]>(() => [
  { key: 'name', label: t('poi.name'), type: 'text', required: true, autocomplete: 'off' },
  { key: 'category', label: t('poi.category'), type: 'text', hint: t('poi.categoryHint') },
  { key: 'latitude', label: t('poi.latitude'), type: 'number', required: true, min: -90, max: 90, step: 0.000001, validate: (v) => (validLat(v) ? undefined : t('poi.invalidLatitude')) },
  { key: 'longitude', label: t('poi.longitude'), type: 'number', required: true, min: -180, max: 180, step: 0.000001, validate: (v) => (validLon(v) ? undefined : t('poi.invalidLongitude')) },
  { key: 'description', label: t('poi.description'), type: 'textarea' },
  { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
])
const dialogOpen = ref(false)
const mode = ref<'create' | 'edit'>('create')
const current = ref<Poi | null>(null)
const initial = shallowRef<FormModel>(poiDefaults())

function openCreate(preset?: Partial<FormModel>) {
  mode.value = 'create'
  current.value = null
  initial.value = toPlain({ ...poiDefaults(), ...(preset ?? {}) })
  dialogOpen.value = true
}
function openEdit(p: Poi) {
  mode.value = 'edit'
  current.value = p
  selectedId.value = p.id
  initial.value = toPlain(poiFromItem(p))
  dialogOpen.value = true
}
async function submit(f: FormModel) {
  const body = poiPayload(f)
  return mode.value === 'create' ? api.post<Poi>('/poi', body) : api.put<Poi>(`/poi/${current.value!.id}`, body)
}
async function onSaved(res: unknown) {
  toast.success(mode.value === 'create' ? t('common.created') : t('common.saved'))
  await listQ.reload()
  if (res && typeof res === 'object' && 'id' in res) selectPoi((res as Poi).id)
}
async function remove(p: Poi) {
  const ok = await confirm({ title: t('confirm.deleteTitle'), message: t('confirm.deleteMessage', { name: p.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.delete(`/poi/${p.id}`)
    toast.success(t('common.deleted'))
    if (selectedId.value === p.id) selectedId.value = null
    await listQ.reload()
  } catch (e) {
    toast.fromError(e)
  }
}

// ---- pick on map (dialog is closed while picking, then reopened with the coordinates)
const picking = ref(false)
let pendingForm: FormModel | null = null
function startPick(form: FormModel) {
  pendingForm = toPlain({ ...form })
  dialogOpen.value = false
  picking.value = true
  if (isMobile.value) sheet.value = 'peek'
}
function endPick(lngLat?: [number, number]) {
  picking.value = false
  if (!pendingForm) return
  initial.value = toPlain(lngLat ? { ...pendingForm, longitude: roundCoord(lngLat[0]), latitude: roundCoord(lngLat[1]) } : pendingForm)
  pendingForm = null
  dialogOpen.value = true
}
function onMapClick(e: MapMouseEvent) {
  if (picking.value) endPick([e.lngLat.lng, e.lngLat.lat])
}
function onKey(e: KeyboardEvent) {
  if (picking.value && e.key === 'Escape') {
    e.preventDefault()
    endPick()
  }
}
onMounted(() => document.addEventListener('keydown', onKey))
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKey)
  map.value?.off('click', onMapClick)
})
watch(picking, (p) => {
  if (map.value) map.value.getCanvas().style.cursor = p ? 'crosshair' : ''
})

function onMapReady(m: MlMap) {
  map.value = m
  m.on('click', onMapClick)
}

function selectPoi(id: string, fly = true) {
  selectedId.value = id
  const p = all.value.find((x) => x.id === id) ?? displayed.value.find((x) => x.id === id)
  if (p && fly && map.value) map.value.easeTo({ center: [p.longitude, p.latitude], zoom: Math.max(map.value.getZoom(), 14), duration: reduced.value ? 0 : 500 })
}

function onLayerSelect(id: string) {
  if (!picking.value) selectPoi(id, false)
}

function actions(p: Poi): MenuAction[] {
  return [
    canWrite.value ? { label: t('common.edit'), icon: Pencil, onSelect: () => openEdit(p) } : { label: t('common.view'), icon: Eye, onSelect: () => openEdit(p) },
    { label: t('poi.show'), icon: MapPin, onSelect: () => selectPoi(p.id) },
    { label: t('common.delete'), icon: Trash2, danger: true, hidden: !canWrite.value, onSelect: () => void remove(p) },
  ]
}

const importOpen = ref(false)
function onImported(o: ImportReport) {
  toast.success(t('poi.importDone', { created: o.created }))
  void listQ.reload()
}

onMounted(() => {
  if (route.query.create === '1') {
    if (canWrite.value) openCreate()
    const q = { ...route.query }
    delete q.create
    void router.replace({ query: q })
  }
})
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <Teleport defer to="#page-actions">
      <Button v-if="canWrite" variant="primary" :icon="Plus" data-testid="create-button" @click="openCreate()">
        <span class="max-sm:sr-only">{{ t('poi.add') }}</span>
      </Button>
    </Teleport>

    <component :is="isMobile ? 'div' : SplitPane" v-bind="isMobile ? { class: 'relative flex min-h-0 flex-1' } : { label: t('sheet.handle'), storageKey: 'tc.poi.panel' }">
      <template v-if="!isMobile" #side>
        <section class="tc-scroll flex min-h-0 flex-1 flex-col overflow-y-auto border-r border-border p-4" :aria-label="t('poi.list')">
          <PoiList
            v-model:search="search"
            :pois="displayed"
            :total="all.length"
            :selected-id="selectedId"
            :loading="listQ.loading.value"
            :error="listQ.error.value"
            :can-write="canWrite"
            :searching="searching"
            :search-failed="searchFailed"
            :actions="actions"
            @select="selectPoi"
            @edit="openEdit"
            @retry="listQ.reload()"
            @create="openCreate()"
            @import="importOpen = true"
            @export="download('/poi/export', undefined, 'poi.geojson')"
          />
        </section>
      </template>
      <section class="relative flex min-h-0 flex-1" :aria-label="t('poi.mapPanel')">
        <MapView :label="t('poi.mapPanel')" @ready="onMapReady">
          <PoiLayer :pois="displayed" :selected-id="selectedId" @select="onLayerSelect" />
        </MapView>
        <div v-if="picking" class="absolute top-3 left-1/2 z-20 flex -translate-x-1/2 items-center gap-2 rounded-lg border border-border bg-surface px-3 py-2 text-[13px] shadow-pop" role="status" data-testid="pick-banner">
          <Crosshair class="size-4 text-muted" aria-hidden="true" />{{ t('poi.picking') }}
          <Button size="sm" @click="endPick()">{{ t('poi.cancelPick') }}</Button>
        </div>
        <BottomSheet v-if="isMobile" v-model:snap="sheet" :label="t('poi.list')">
          <div class="px-4 pb-4">
          <PoiList
            v-model:search="search"
            :pois="displayed"
            :total="all.length"
            :selected-id="selectedId"
            :loading="listQ.loading.value"
            :error="listQ.error.value"
            :can-write="canWrite"
            :searching="searching"
            :search-failed="searchFailed"
            :actions="actions"
            @select="selectPoi"
            @edit="openEdit"
            @retry="listQ.reload()"
            @create="openCreate()"
            @import="importOpen = true"
            @export="download('/poi/export', undefined, 'poi.geojson')"
          />
          </div>
        </BottomSheet>
      </section>
    </component>

    <FormDialog
      v-model:open="dialogOpen"
      :title="mode === 'create' ? t('poi.add') : (current?.name ?? t('poi.edit'))"
      :fields="fields"
      :initial="initial"
      :mode="mode"
      :readonly="!canWrite"
      :submit="submit"
      @saved="onSaved"
    >
      <template #default="{ form }">
        <div v-if="canWrite" class="md:col-span-2">
          <Button size="sm" :icon="Crosshair" data-testid="pick-on-map" @click="startPick(form)">{{ t('poi.pickOnMap') }}</Button>
        </div>
      </template>
    </FormDialog>
    <PoiImportDialog v-model:open="importOpen" @imported="onImported" />
  </div>
</template>

<style scoped>
/* Workaround: maplibre-gl.css (unlayered) sets .maplibregl-map{position:relative}, which beats
   Tailwind's layered `absolute inset-0` on the shared MapView container (reported upstream). */
:deep(.tc-map-canvas.maplibregl-map) {
  position: absolute;
}
</style>
