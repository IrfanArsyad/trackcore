<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { RotateCcw, Save, Undo2 } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import TextField from '@/shared/ui/TextField.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import SwitchField from '@/shared/ui/SwitchField.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import Badge from '@/shared/ui/Badge.vue'
import { useFormat } from '@/shared/composables/useFormat'
import {
  diffSettings,
  filterFields,
  groupFields,
  humanize,
  normalizeSchema,
  readOverrides,
  readValue,
  secretIsSet,
  toEdit,
  unwrapValues,
  validateSetting,
  type EditValue,
  type SettingField,
  type SettingOverride,
} from '../settingsSchema'

/** Schema-driven server settings (TC-26-001): `GET /admin/settings/schema` + `GET/PUT /admin/settings`. */
const { t, te } = useI18n()
const fmt = useFormat()

const fields = ref<SettingField[]>([])
const original = ref<Record<string, EditValue>>({})
const form = ref<Record<string, EditValue>>({})
const touchedSecrets = ref<Set<string>>(new Set())
const resetKeys = ref<Set<string>>(new Set())
const overrides = ref<Record<string, SettingOverride>>({})
const secretsSet = ref<Set<string>>(new Set())
const errors = ref<Record<string, string>>({})
const saveError = ref<unknown>(null)
const saving = ref(false)
const search = ref('')

const query = useQuery(async (signal) => {
  const [schema, values] = await Promise.all([api.get<unknown>('/admin/settings/schema', undefined, { signal }), api.get<unknown>('/admin/settings', undefined, { signal })])
  const fs = normalizeSchema(schema).map(localizeField)
  fields.value = fs
  applyValues(values)
  return fs.length
})

/** `admin.settingFields.<key, dots → _>` path of a setting. */
function settingPath(key: string): string {
  return `admin.settingFields.${key.replace(/[.-]/g, '_')}`
}

/** Localised label and description; the server schema text is the fallback. */
function localizeField(f: SettingField): SettingField {
  const base = settingPath(f.key)
  return {
    ...f,
    title: te(`${base}.label`) ? t(`${base}.label`) : f.title,
    description: te(`${base}.hint`) ? t(`${base}.hint`) : f.description,
  }
}

/** Loads `{values, overrides}` (GET or PUT response) into the form. */
function applyValues(raw: unknown) {
  const vals = unwrapValues(raw)
  const edit: Record<string, EditValue> = {}
  const set = new Set<string>()
  for (const f of fields.value) {
    const v = readValue(vals, f.key)
    edit[f.key] = toEdit(f, v)
    if (f.secret && secretIsSet(v)) set.add(f.key)
  }
  original.value = edit
  form.value = { ...edit }
  overrides.value = readOverrides(raw)
  secretsSet.value = set
  touchedSecrets.value = new Set()
  resetKeys.value = new Set()
  errors.value = {}
}

const changes = computed(() => diffSettings(fields.value, original.value, form.value, touchedSecrets.value, resetKeys.value))
const dirtyCount = computed(() => Object.keys(changes.value).length)
const visibleGroups = computed(() => groupFields(filterFields(fields.value, search.value)))

// ---- one group per tab; a search shows the matches of every group at once
const route = useRoute()
const router = useRouter()
const allGroups = computed(() => groupFields(fields.value))
const searching = computed(() => search.value.trim() !== '')
const activeGroup = computed<string>({
  get: () => {
    const q = route.query.group
    const ids = allGroups.value.map((g) => g.id)
    return typeof q === 'string' && ids.includes(q) ? q : (ids[0] ?? '')
  },
  set: (v) => void openGroup(v),
})
function openGroup(id: string) {
  return router.replace({ query: { ...route.query, group: id === allGroups.value[0]?.id ? undefined : id } })
}
const shownGroups = computed(() => (searching.value ? visibleGroups.value : visibleGroups.value.filter((g) => g.id === activeGroup.value)))
const groupOf = computed(() => {
  const m: Record<string, string> = {}
  for (const g of allGroups.value) for (const f of g.fields) m[f.key] = g.id
  return m
})
/** Changed fields per group (count chip on the tab). */
const dirtyByGroup = computed(() => {
  const m: Record<string, number> = {}
  for (const k of Object.keys(changes.value)) {
    const g = groupOf.value[k]
    if (g) m[g] = (m[g] ?? 0) + 1
  }
  return m
})
const errorGroups = computed(() => new Set(Object.keys(errors.value).map((k) => groupOf.value[k]).filter(Boolean)))

/** Opens the tab holding the first invalid field and focuses that field. */
async function revealFirstError() {
  const first = fields.value.find((f) => errors.value[f.key])
  if (!first) return
  search.value = ''
  await openGroup(groupOf.value[first.key] ?? activeGroup.value)
  await nextTick()
  document.getElementById(fid(first.key))?.focus()
}
watch(errors, (e) => {
  if (Object.keys(e).length && !searching.value && !Object.keys(e).some((k) => groupOf.value[k] === activeGroup.value)) void revealFirstError()
})

function tabId(id: string) {
  return `settings-tab-${id}`
}

function onTabKey(e: KeyboardEvent, index: number) {
  const ids = allGroups.value.map((g) => g.id)
  let next = -1
  if (e.key === 'ArrowRight') next = (index + 1) % ids.length
  else if (e.key === 'ArrowLeft') next = (index - 1 + ids.length) % ids.length
  else if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = ids.length - 1
  if (next < 0) return
  e.preventDefault()
  activeGroup.value = ids[next]!
  void nextTick(() => document.getElementById(tabId(ids[next]!))?.focus())
}

function groupLabel(id: string): string {
  if (id === 'general') return t('admin.settings.general')
  const key = `admin.settings.groups.${id}`
  return te(key) ? t(key) : humanize(id)
}

function fid(key: string) {
  return `setting-${key.replace(/[^\w-]/g, '-')}`
}

function setValue(f: SettingField, v: unknown) {
  if (f.secret) touchedSecrets.value = new Set(touchedSecrets.value).add(f.key)
  if (resetKeys.value.has(f.key)) {
    const r = new Set(resetKeys.value)
    r.delete(f.key)
    resetKeys.value = r
  }
  form.value = { ...form.value, [f.key]: v as EditValue }
  if (errors.value[f.key]) {
    const next = { ...errors.value }
    delete next[f.key]
    errors.value = next
  }
}

/** Marks a stored override for reset (`null` in the PUT body) and shows the default. */
function useDefault(f: SettingField) {
  resetKeys.value = new Set(resetKeys.value).add(f.key)
  form.value = { ...form.value, [f.key]: toEdit(f, f.default) }
}

function overrideTitle(key: string): string {
  const o = overrides.value[key]
  return o?.updatedAt ? t('admin.settings.customisedTitle', { time: fmt.dateTime(o.updatedAt) }) : t('admin.settings.customised')
}

function isWide(f: SettingField): boolean {
  return f.type === 'array' || f.type === 'object' || f.type === 'list' || f.format === 'multiline' || f.format === 'json'
}

function hint(f: SettingField): string {
  const parts: string[] = []
  if (f.secret) parts.push(secretsSet.value.has(f.key) ? t('admin.settings.secretSet') : t('admin.settings.secretNotSet'))
  if (f.type === 'list') parts.push(t('admin.settings.listHint'))
  if (resetKeys.value.has(f.key)) parts.push(t('admin.settings.resetPending'))
  if (f.description) parts.push(f.description)
  if (!f.secret && f.default !== undefined && f.default !== null && f.default !== '')
    parts.push(
      t('admin.settings.defaultValue', {
        value: typeof f.default === 'boolean' ? t(f.default ? 'common.on' : 'common.off') : typeof f.default === 'object' ? JSON.stringify(f.default) : String(f.default),
      }),
    )
  parts.push(f.key)
  return parts.join(' · ')
}

function textValue(key: string): string | number | null {
  const v = form.value[key]
  return typeof v === 'boolean' ? String(v) : v
}

function enumOptions(f: SettingField) {
  const base = `admin.settingOptions.${f.key.replace(/[.-]/g, '_')}`
  return (f.enum ?? []).map((v) => ({
    value: String(v),
    label: v !== '' && te(`${base}.${v}`) ? t(`${base}.${v}`) : String(v),
  }))
}

function validationMessage(f: SettingField): string | undefined {
  const r = validateSetting(f, form.value[f.key] ?? null, touchedSecrets.value.has(f.key))
  if (!r) return undefined
  switch (r.code) {
    case 'required':
      return t('validation.required')
    case 'number':
      return t('validation.number')
    case 'integer':
      return t('admin.settings.integer')
    case 'min':
      return t('validation.min', { min: r.value })
    case 'max':
      return t('validation.max', { max: r.value })
    case 'json':
      return t('admin.settings.invalidJson')
    case 'maxLength':
      return t('admin.settings.maxLength', { max: r.value })
  }
}

function reset() {
  form.value = { ...original.value }
  touchedSecrets.value = new Set()
  resetKeys.value = new Set()
  errors.value = {}
  saveError.value = null
}

async function save() {
  saveError.value = null
  const errs: Record<string, string> = {}
  for (const f of fields.value) {
    const m = validationMessage(f)
    if (m) errs[f.key] = m
  }
  errors.value = errs
  if (Object.keys(errs).length) {
    void revealFirstError()
    toast.error(t('admin.settings.invalid'))
    return
  }
  const body = changes.value
  if (!Object.keys(body).length) {
    toast.info(t('admin.settings.noChanges'))
    return
  }
  saving.value = true
  try {
    // PUT returns the effective view `{values, overrides}`.
    const res = await api.put<unknown>('/admin/settings', body)
    if (res && typeof res === 'object' && 'values' in res) applyValues(res)
    else await query.reload()
    toast.success(t('admin.settings.saved'))
  } catch (e) {
    if (isApiError(e) && Object.keys(e.fieldErrors).length) errors.value = e.fieldErrors
    saveError.value = e
  } finally {
    saving.value = false
  }
}

onBeforeRouteLeave(async () => {
  if (!dirtyCount.value) return true
  return confirm({
    title: t('admin.settings.unsavedTitle'),
    message: t('admin.settings.unsavedMessage'),
    confirmLabel: t('admin.settings.leave'),
    danger: true,
  })
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RotateCcw" :disabled="!dirtyCount || saving" class="max-sm:hidden" @click="reset">{{ t('admin.settings.reset') }}</Button>
      <Button variant="primary" :icon="Save" :loading="saving" :disabled="!fields.length" data-testid="settings-save" @click="save">{{ t('admin.settings.save') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.settings.intro') }}</p>
    <States
      :loading="query.loading.value && !fields.length"
      :error="query.error.value"
      :empty="!query.loading.value && !fields.length"
      :empty-title="t('admin.settings.empty')"
      :empty-hint="t('admin.settings.emptyHint')"
      @retry="query.reload()"
    >
      <div class="flex flex-wrap items-center gap-2">
        <SearchInput v-model="search" class="w-full sm:w-72" :label="t('admin.settings.search')" />
        <p v-if="dirtyCount" class="text-[13px] font-medium text-warning" role="status" data-testid="settings-dirty">
          {{ t('admin.settings.dirty', { count: dirtyCount }) }}
        </p>
        <Button v-if="dirtyCount" size="sm" variant="ghost" class="sm:hidden" :icon="RotateCcw" @click="reset">{{ t('admin.settings.reset') }}</Button>
      </div>
      <div v-if="saveError" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert" data-testid="settings-error">
        <p>{{ errorMessage(saveError) }}</p>
        <p v-if="errorRequestId(saveError)" class="mt-0.5 font-mono text-[11px] opacity-80">
          {{ t('states.requestId', { id: errorRequestId(saveError) }) }}
        </p>
      </div>
      <div
        v-if="!searching && allGroups.length > 1"
        role="tablist"
        :aria-label="t('admin.settings.sections')"
        class="tc-scroll flex shrink-0 gap-5 overflow-x-auto border-b border-border"
        data-testid="settings-tabs"
      >
        <button
          v-for="(g, i) in allGroups"
          :id="tabId(g.id)"
          :key="g.id"
          type="button"
          role="tab"
          :aria-selected="g.id === activeGroup"
          :aria-controls="`settings-group-${g.id}`"
          :tabindex="g.id === activeGroup ? 0 : -1"
          class="-mb-px inline-flex items-center gap-1.5 border-b-2 px-0.5 py-2.5 text-[13px] font-medium whitespace-nowrap transition-colors"
          :class="g.id === activeGroup ? 'border-primary text-fg' : 'border-transparent text-muted hover:border-border-strong hover:text-fg'"
          @click="activeGroup = g.id"
          @keydown="onTabKey($event, i)"
        >
          {{ groupLabel(g.id) }}
          <span v-if="errorGroups.has(g.id)" class="size-1.5 rounded-full bg-danger" aria-hidden="true" />
          <span
            v-else-if="dirtyByGroup[g.id]"
            class="inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-warning-soft px-1.5 text-[11px] font-semibold text-warning tabular-nums"
            :title="t('admin.settings.dirty', { count: dirtyByGroup[g.id] })"
            >{{ dirtyByGroup[g.id] }}</span
          >
        </button>
      </div>
      <p v-if="!visibleGroups.length" class="py-8 text-center text-[13px] text-muted" role="status">
        {{ t('admin.settings.noMatch', { query: search }) }}
      </p>
      <form class="flex flex-col gap-4" novalidate data-testid="settings-form" @submit.prevent="save">
        <section
          v-for="g in shownGroups"
          :id="`settings-group-${g.id}`"
          :key="g.id"
          class="tc-card scroll-mt-4 p-4 md:p-5"
          :role="searching ? undefined : 'tabpanel'"
          :aria-labelledby="searching ? `settings-group-${g.id}-title` : tabId(g.id)"
        >
          <!-- the tab already names the group; the heading only appears when a search lists several groups -->
          <h2 v-if="searching" :id="`settings-group-${g.id}-title`" class="mb-4 text-base font-semibold">
            {{ groupLabel(g.id) }}
          </h2>
          <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <div v-for="f in g.fields" :key="f.key" :class="isWide(f) ? 'lg:col-span-2' : ''" :data-setting="f.key">
              <div v-if="overrides[f.key] && !resetKeys.has(f.key)" class="mb-1 flex items-center justify-end gap-2">
                <Badge tone="info" :title="overrideTitle(f.key)">{{ t('admin.settings.customised') }}</Badge>
                <Button size="sm" variant="ghost" :icon="Undo2" :aria-label="`${t('admin.settings.useDefault')}: ${f.title}`" @click="useDefault(f)">{{ t('admin.settings.useDefault') }}</Button>
              </div>
              <SwitchField v-if="f.type === 'boolean'" :id="fid(f.key)" :model-value="!!form[f.key]" :label="f.title" :hint="hint(f)" @update:model-value="setValue(f, $event)" />
              <SelectField
                v-else-if="f.enum?.length"
                :id="fid(f.key)"
                :model-value="form[f.key] === null ? null : String(form[f.key])"
                :label="f.title"
                :options="enumOptions(f)"
                :required="f.required"
                :placeholder="f.required ? undefined : t('common.none')"
                :hint="hint(f)"
                :error="errors[f.key]"
                @update:model-value="setValue(f, $event)"
              />
              <TextareaField
                v-else-if="isWide(f) && !f.secret"
                :id="fid(f.key)"
                :model-value="String(form[f.key] ?? '')"
                :label="f.title"
                :hint="hint(f)"
                :error="errors[f.key]"
                :rows="f.format === 'multiline' ? 3 : 5"
                :mono="f.type !== 'string'"
                @update:model-value="setValue(f, $event)"
              />
              <TextField
                v-else
                :id="fid(f.key)"
                :model-value="textValue(f.key)"
                :label="f.title"
                :type="f.secret ? 'password' : f.type === 'number' || f.type === 'integer' ? 'number' : f.format === 'email' ? 'email' : f.format === 'url' || f.format === 'uri' ? 'url' : 'text'"
                :step="f.type === 'integer' ? 1 : f.type === 'number' ? 'any' : undefined"
                :min="f.minimum"
                :max="f.maximum"
                :required="f.required && !f.secret"
                :placeholder="f.secret && secretsSet.has(f.key) ? t('admin.settings.secretUnchanged') : undefined"
                :maxlength="f.maxLength"
                :autocomplete="f.secret ? 'new-password' : 'off'"
                :hint="hint(f)"
                :error="errors[f.key]"
                @update:model-value="setValue(f, $event)"
              />
            </div>
          </div>
        </section>
      </form>
    </States>
  </div>
</template>
