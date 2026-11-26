<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { Map as MlMap } from 'maplibre-gl'
import { Plus } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { Geofence, GeofenceType } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { confirm } from '@/shared/composables/confirm'
import { toast } from '@/shared/composables/toast'
import { useIsMobile, usePrefersReducedMotion } from '@/shared/composables/dom'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { usePreferences } from '@/shared/session/preferences'
import { bboxOf, geometryCoords, type LngLat } from '@/shared/map/geo'
import { geofenceFeatures } from '@/shared/map/geofenceGeometry'
import { DEFAULT_CENTER } from '@/shared/map/mapConfig'
import MapView from '@/shared/map/MapView.vue'
import GeofenceLayer from '@/shared/map/GeofenceLayer.vue'
import Button from '@/shared/ui/Button.vue'
import SplitPane from '@/shared/ui/SplitPane.vue'
import BottomSheet from '@/shared/ui/BottomSheet.vue'
import type { SheetSnap } from '@/shared/ui/sheet'
import GeofenceList from '../components/GeofenceList.vue'
import GeofenceEditor from '../components/GeofenceEditor.vue'
import DrawingLayer from '../components/DrawingLayer.vue'
import AssignDialog from '../components/AssignDialog.vue'
import VisitsDialog from '../components/VisitsDialog.vue'
import { createState, finish, fromGeofence, previewFeatures, startDraw, validate, type DrawError, type DrawState } from '../drawing'
import { buildPayload, emptyForm, formFromGeofence, type GeofenceFormValues } from '../geofenceForm'

/** Geofence management with in-house map drawing/editing (TC-10, TC-28-009). */
const { t } = useI18n()
const session = useSession()
const lookups = useLookups()
const prefs = usePreferences()
const route = useRoute()
const router = useRouter()
const isMobile = useIsMobile()
const reduced = usePrefersReducedMotion()
const canWrite = computed(() => session.can('write'))

const listQ = useQuery(() => api.listAll<Geofence>('/geofences'), { initial: [] as Geofence[] })
const geofences = computed(() => listQ.data.value ?? [])
const selectedId = ref<string | null>(null)
const map = shallowRef<MlMap | null>(null)
const sheet = ref<SheetSnap>('half')

// ---- editor state
const panel = ref<'list' | 'editor'>('list')
const editorMode = ref<'create' | 'edit'>('create')
const editing = ref<Geofence | null>(null)
const shape = ref<DrawState>(createState())
const form = ref<GeofenceFormValues>(emptyForm())
const drawError = ref<DrawError | null>(null)
const nameError = ref<string | undefined>()
const saveError = ref<unknown>(null)
const saving = ref(false)

const visibleGeofences = computed(() => (panel.value === 'editor' && editing.value ? geofences.value.filter((g) => g.id !== editing.value!.id) : geofences.value))
const fallbackPoint = computed<LngLat>(() => {
  const c = map.value?.getCenter()
  return c ? [Math.round(c.lng * 1e6) / 1e6, Math.round(c.lat * 1e6) / 1e6] : DEFAULT_CENTER
})

function resetEditor() {
  shape.value = createState()
  form.value = emptyForm()
  drawError.value = null
  nameError.value = undefined
  saveError.value = null
}

function openCreate() {
  if (!canWrite.value) return
  resetEditor()
  editorMode.value = 'create'
  editing.value = null
  shape.value = startDraw('polygon')
  panel.value = 'editor'
  sheet.value = 'half'
}

function openEdit(g: Geofence) {
  resetEditor()
  editorMode.value = 'edit'
  editing.value = g
  selectedId.value = g.id
  shape.value = fromGeofence(g)
  form.value = formFromGeofence(g, prefs.speedUnit)
  panel.value = 'editor'
  sheet.value = 'half'
  fitGeofence(g)
}

function hasShape(s: DrawState) {
  return s.vertices.length > 0 || !!s.center
}

async function setType(type: GeofenceType) {
  if (hasShape(shape.value)) {
    const ok = await confirm({ title: t('geofences.typeChangeTitle'), message: t('geofences.typeChangeMessage'), confirmLabel: t('common.confirm') })
    if (!ok) return
  }
  shape.value = startDraw(type)
  drawError.value = null
}

function doFinish() {
  const r = finish(shape.value)
  shape.value = r.state
  drawError.value = r.error
}

async function cancelEditor() {
  const dirty = editorMode.value === 'create' && (hasShape(shape.value) || !!form.value.name.trim())
  if (dirty && canWrite.value) {
    const ok = await confirm({ title: t('geofences.unsavedTitle'), message: t('confirm.unsavedTitle'), confirmLabel: t('common.confirm'), danger: true })
    if (!ok) return
  }
  panel.value = 'list'
  resetEditor()
}

async function save() {
  nameError.value = form.value.name.trim() ? undefined : t('validation.required')
  drawError.value = validate(shape.value)
  if (nameError.value || drawError.value) return
  const body = buildPayload(form.value, shape.value, prefs.speedUnit)
  if (!body) return
  saving.value = true
  saveError.value = null
  try {
    const res =
      editorMode.value === 'create' ? await api.post<Geofence>('/geofences', body) : await api.put<Geofence>(`/geofences/${editing.value!.id}`, body)
    toast.success(editorMode.value === 'create' ? t('common.created') : t('common.saved'))
    lookups.invalidate('geofences')
    await listQ.reload()
    selectedId.value = res && typeof res === 'object' && 'id' in res ? res.id : (editing.value?.id ?? null)
    panel.value = 'list'
    resetEditor()
  } catch (e) {
    saveError.value = e
  } finally {
    saving.value = false
  }
}

async function remove(g: Geofence) {
  const ok = await confirm({ title: t('confirm.deleteTitle'), message: t('confirm.deleteMessage', { name: g.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await api.delete(`/geofences/${g.id}`)
    toast.success(t('common.deleted'))
    if (selectedId.value === g.id) selectedId.value = null
    lookups.invalidate('geofences')
    await listQ.reload()
  } catch (e) {
    toast.fromError(e)
  }
}

// ---- map
function fitCoords(coords: LngLat[]) {
  const b = bboxOf(coords)
  if (!b || !map.value) return
  map.value.fitBounds(
    [
      [b[0], b[1]],
      [b[2], b[3]],
    ],
    { padding: isMobile.value ? 40 : 80, maxZoom: 17, duration: reduced.value ? 0 : 500 },
  )
}
function fitGeofence(g: Geofence) {
  fitCoords(geofenceFeatures(g).flatMap((f) => geometryCoords(f.geometry)))
}
function fitShape() {
  fitCoords(previewFeatures({ ...shape.value, mode: 'edit' }).features.flatMap((f) => geometryCoords(f.geometry)))
}
function selectFromList(id: string) {
  selectedId.value = id
  const g = geofences.value.find((x) => x.id === id)
  if (g) fitGeofence(g)
}
function onMapReady(m: MlMap) {
  map.value = m
  const g = editing.value ?? geofences.value.find((x) => x.id === selectedId.value)
  if (g) fitGeofence(g)
}

// ---- dialogs
const assignOpen = ref(false)
const visitsOpen = ref(false)
const target = ref<Geofence | null>(null)
function openAssign(g: Geofence) {
  target.value = g
  assignOpen.value = true
}
function openVisits(g: Geofence) {
  target.value = g
  visitsOpen.value = true
}

onMounted(() => {
  if (route.query.create === '1') {
    openCreate()
    const q = { ...route.query }
    delete q.create
    void router.replace({ query: q })
  }
})
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <Teleport defer to="#page-actions">
      <Button v-if="canWrite && panel === 'list'" variant="primary" :icon="Plus" data-testid="create-button" @click="openCreate">
        <span class="max-sm:sr-only">{{ t('geofences.add') }}</span>
      </Button>
    </Teleport>

    <component :is="isMobile ? 'div' : SplitPane" v-bind="isMobile ? { class: 'relative flex min-h-0 flex-1' } : { label: t('sheet.handle'), storageKey: 'tc.geofences.panel', max: 480 }">
      <template v-if="!isMobile" #side>
        <section class="tc-scroll flex min-h-0 flex-1 flex-col overflow-y-auto border-r border-border p-4" :aria-label="panel === 'editor' ? t(editorMode === 'create' ? 'geofences.newTitle' : 'geofences.editTitle') : t('geofences.list')">
          <h2 v-if="panel === 'editor'" class="mb-3 text-base font-semibold">{{ editorMode === 'create' ? t('geofences.newTitle') : (editing?.name ?? t('geofences.editTitle')) }}</h2>
          <GeofenceEditor
            v-if="panel === 'editor'"
            v-model:shape="shape"
            v-model:form="form"
            :mode="editorMode"
            :saving="saving"
            :error="saveError"
            :draw-error="drawError"
            :name-error="nameError"
            :readonly="!canWrite"
            :fallback-point="fallbackPoint"
            @set-type="setType"
            @finish="doFinish"
            @save="save"
            @cancel="cancelEditor"
            @fit="fitShape"
          />
          <GeofenceList
            v-else
            :geofences="geofences"
            :selected-id="selectedId"
            :loading="listQ.loading.value"
            :error="listQ.error.value"
            :can-write="canWrite"
            @select="selectFromList"
            @edit="openEdit"
            @assign="openAssign"
            @visits="openVisits"
            @remove="remove"
            @fit="fitGeofence"
            @retry="listQ.reload()"
            @create="openCreate"
          />
        </section>
      </template>
      <section class="relative flex min-h-0 flex-1" :aria-label="t('geofences.mapPanel')">
        <MapView :label="t('geofences.mapPanel')" @ready="onMapReady">
          <GeofenceLayer :geofences="visibleGeofences" :selected-id="panel === 'list' ? selectedId : null" @select="selectedId = $event" />
          <DrawingLayer v-if="panel === 'editor' && canWrite" v-model="shape" @error="drawError = $event" @cancel="drawError = null" />
        </MapView>
        <BottomSheet v-if="isMobile" v-model:snap="sheet" :label="panel === 'editor' ? t('geofences.editTitle') : t('geofences.list')">
          <div class="px-4 pb-4">
            <GeofenceEditor
              v-if="panel === 'editor'"
              v-model:shape="shape"
              v-model:form="form"
              :mode="editorMode"
              :saving="saving"
              :error="saveError"
              :draw-error="drawError"
              :name-error="nameError"
              :readonly="!canWrite"
              :fallback-point="fallbackPoint"
              @set-type="setType"
              @finish="doFinish"
              @save="save"
              @cancel="cancelEditor"
              @fit="fitShape"
            />
            <GeofenceList
              v-else
              :geofences="geofences"
              :selected-id="selectedId"
              :loading="listQ.loading.value"
              :error="listQ.error.value"
              :can-write="canWrite"
              @select="selectFromList"
              @edit="openEdit"
              @assign="openAssign"
              @visits="openVisits"
              @remove="remove"
              @fit="fitGeofence"
              @retry="listQ.reload()"
              @create="openCreate"
            />
          </div>
        </BottomSheet>
      </section>
    </component>

    <template v-if="target">
      <AssignDialog v-model:open="assignOpen" :geofence-id="target.id" :geofence-name="target.name" :readonly="!canWrite" />
      <VisitsDialog v-model:open="visitsOpen" :geofence-id="target.id" :geofence-name="target.name" />
    </template>
  </div>
</template>

<style scoped>
/* Workaround: maplibre-gl.css (unlayered) sets .maplibregl-map{position:relative}, which beats
   Tailwind's layered `absolute inset-0` on the shared MapView container (reported upstream). */
:deep(.tc-map-canvas.maplibregl-map) {
  position: absolute;
}
</style>
