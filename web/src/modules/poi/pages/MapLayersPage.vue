<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, Save, Trash2 } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { toast } from '@/shared/composables/toast'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import { useSession } from '@/shared/session/session'
import { useMapConfig } from '@/shared/map/mapConfig'
import Button from '@/shared/ui/Button.vue'
import States from '@/shared/ui/States.vue'
import TextField from '@/shared/ui/TextField.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import CheckboxField from '@/shared/ui/CheckboxField.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'
import { layerFromApi, layerToApi, MAX_LAYERS, serverLayerErrors, validateLayers, type LayerDraft, type LayerField, type LayerType, type MapLayer } from '../poi'

/**
 * Tenant overlay layers (`GET /map/layers` for every user, `PUT /map/layers`
 * tenant admin; replaces the whole list, ≤ 20 layers).
 */
const { t } = useI18n()
const session = useSession()
const mapCfg = useMapConfig()
const canWrite = computed(() => session.can('admin') && session.can('write'))

let seq = 0
const drafts = ref<LayerDraft[]>([])
const loadQ = useQuery(async () => {
  const res = await api.get<{ layers?: MapLayer[] }>('/map/layers')
  const list = Array.isArray(res?.layers) ? res.layers : []
  drafts.value = list.map((l) => layerFromApi(l, ++seq))
  return list
})

const touched = ref(false)
const errors = computed(() => (touched.value ? validateLayers(drafts.value) : {}))
const serverErrors = ref<Record<number, Partial<Record<LayerField, string>>>>({})
const saving = ref(false)
const saveError = ref<unknown>(null)
const tokens = '{z}, {x}, {y}'
const bbox = '{bbox-epsg-3857}'
const example = 'https://tiles.example.com/{z}/{x}/{y}.png'
const typeOptions = computed(() => [
  { value: 'xyz' as LayerType, label: t('poi.layers.typeXyz') },
  { value: 'wms' as LayerType, label: t('poi.layers.typeWms') },
])

function errText(d: LayerDraft, field: LayerField): string | undefined {
  const server = serverErrors.value[d.key]?.[field]
  if (server) return server
  const code = errors.value[d.key]?.[field]
  if (!code) return undefined
  if (code === 'required') return t('validation.required')
  return t(`poi.layers.errors.${code}`, { tokens, bbox, quad: '{quadkey}' })
}

function add() {
  drafts.value.push({ key: ++seq, name: '', type: 'xyz', urlTemplate: '', attribution: '', opacity: 0.8, minZoom: null, maxZoom: null, enabled: true })
}
function removeAt(key: number) {
  drafts.value = drafts.value.filter((d) => d.key !== key)
}
const numOrNull = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : null)

async function save() {
  touched.value = true
  saveError.value = null
  serverErrors.value = {}
  if (Object.keys(validateLayers(drafts.value)).length || drafts.value.length > MAX_LAYERS) return
  saving.value = true
  try {
    const res = await api.put<{ layers?: MapLayer[] }>('/map/layers', { layers: drafts.value.map(layerToApi) })
    if (Array.isArray(res?.layers)) drafts.value = res.layers.map((l) => layerFromApi(l, ++seq))
    touched.value = false
    toast.success(t('poi.layers.saved'))
    await mapCfg.load(true)
  } catch (e) {
    if (isApiError(e)) {
      serverErrors.value = serverLayerErrors(e.fieldErrors, drafts.value)
      if (!Object.keys(serverErrors.value).length) saveError.value = e
    } else toast.fromError(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="flex max-w-3xl flex-col gap-4">
    <div>
      <h2 class="text-base font-semibold">{{ t('poi.layers.title') }}</h2>
      <p class="mt-1 text-[13px] text-muted">{{ t('poi.layers.intro') }}</p>
    </div>
    <ReadonlyNotice v-if="!canWrite" />
    <States :loading="loadQ.loading.value" :error="loadQ.error.value" @retry="loadQ.reload()">
      <div v-if="saveError" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">
        <p>{{ errorMessage(saveError) }}</p>
        <p v-if="errorRequestId(saveError)" class="font-mono text-[11px]">{{ t('states.requestId', { id: errorRequestId(saveError) }) }}</p>
      </div>
      <p v-if="!drafts.length" class="rounded-lg border border-dashed border-border p-6 text-center text-[13px] text-muted">{{ t('poi.layers.empty') }}</p>
      <form class="space-y-3" novalidate data-testid="map-layers-form" @submit.prevent="save">
        <fieldset v-for="(d, i) in drafts" :key="d.key" class="tc-card p-4" :disabled="!canWrite">
          <legend class="sr-only">{{ t('poi.layers.layer', { n: i + 1 }) }}</legend>
          <div class="mb-3 flex items-center justify-between gap-2">
            <h3 class="truncate text-[13px] font-semibold" aria-hidden="true">{{ d.name || t('poi.layers.layer', { n: i + 1 }) }}</h3>
            <button
              v-if="canWrite"
              type="button"
              class="inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-danger"
              :aria-label="t('poi.layers.remove', { name: d.name || i + 1 })"
              @click="removeAt(d.key)"
            >
              <Trash2 class="size-4" aria-hidden="true" />
            </button>
          </div>
          <div class="grid gap-3 md:grid-cols-2">
            <TextField v-model="d.name" :label="t('poi.layers.name')" required :error="errText(d, 'name')" />
            <SelectField v-model="d.type" :label="t('poi.layers.type')" :options="typeOptions" />
            <TextField
              v-model="d.urlTemplate"
              class="md:col-span-2"
              :label="t('poi.layers.tiles')"
              required
              :hint="t('poi.layers.tilesHint', { tokens, bbox, example })"
              :error="errText(d, 'urlTemplate')"
              inputmode="url"
              autocomplete="off"
            />
            <TextField v-model="d.attribution" class="md:col-span-2" :label="t('poi.layers.attribution')" :error="errText(d, 'attribution')" />
            <TextField :model-value="d.opacity" type="number" min="0" max="1" step="0.05" :label="t('poi.layers.opacity')" :error="errText(d, 'opacity')" @update:model-value="d.opacity = numOrNull($event)" />
            <div class="grid grid-cols-2 gap-3">
              <TextField :model-value="d.minZoom" type="number" min="0" max="24" step="1" :label="t('poi.layers.minZoom')" :error="errText(d, 'zoom')" @update:model-value="d.minZoom = numOrNull($event)" />
              <TextField :model-value="d.maxZoom" type="number" min="0" max="24" step="1" :label="t('poi.layers.maxZoom')" @update:model-value="d.maxZoom = numOrNull($event)" />
            </div>
            <CheckboxField v-model="d.enabled" class="md:col-span-2" :label="t('poi.layers.enabled')" />
          </div>
        </fieldset>
        <p v-if="drafts.length > MAX_LAYERS" class="text-[13px] text-danger" role="alert">{{ t('poi.layers.tooMany', { max: MAX_LAYERS }) }}</p>
        <div v-if="canWrite" class="flex flex-wrap justify-between gap-2">
          <Button :icon="Plus" data-testid="add-layer" :disabled="drafts.length >= MAX_LAYERS" @click="add">{{ t('poi.layers.add') }}</Button>
          <Button type="submit" variant="primary" :icon="Save" :loading="saving" data-testid="save-layers">{{ t('common.save') }}</Button>
        </div>
      </form>
    </States>
  </div>
</template>
