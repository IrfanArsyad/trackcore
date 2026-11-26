<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave } from 'vue-router'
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
  const [schema, values] = await Promise.all([
    api.get<unknown>('/admin/settings/schema', undefined, { signal }),
    api.get<unknown>('/admin/settings', undefined, { signal }),
  ])
  const fs = normalizeSchema(schema)
  fields.value = fs
  applyValues(values)
  return fs.length
})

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
    parts.push(t('admin.settings.defaultValue', { value: typeof f.default === 'object' ? JSON.stringify(f.default) : String(f.default) }))
  parts.push(f.key)
  return parts.join(' · ')
}

function textValue(key: string): string | number | null {
  const v = form.value[key]
  return typeof v === 'boolean' ? String(v) : v
}

function enumOptions(f: SettingField) {
  return (f.enum ?? []).map((v) => ({ value: String(v), label: String(v) }))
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
    search.value = ''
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
        <p v-if="errorRequestId(saveError)" class="mt-0.5 font-mono text-[11px] opacity-80">{{ t('states.requestId', { id: errorRequestId(saveError) }) }}</p>
      </div>
      <nav v-if="visibleGroups.length > 1" :aria-label="t('admin.settings.sections')">
        <ul class="flex flex-wrap gap-1.5">
          <li v-for="g in visibleGroups" :key="g.id">
            <a :href="`#settings-group-${g.id}`" class="inline-flex rounded-md border border-border px-2.5 py-1 text-xs font-medium hover:bg-bg-hover">{{ groupLabel(g.id) }}</a>
          </li>
        </ul>
      </nav>
      <p v-if="!visibleGroups.length" class="py-8 text-center text-[13px] text-muted" role="status">{{ t('admin.settings.noMatch', { query: search }) }}</p>
      <form class="flex flex-col gap-4" novalidate data-testid="settings-form" @submit.prevent="save">
        <section
          v-for="g in visibleGroups"
          :id="`settings-group-${g.id}`"
          :key="g.id"
          class="tc-card scroll-mt-4 p-4 md:p-5"
          :aria-labelledby="`settings-group-${g.id}-title`"
        >
          <h2 :id="`settings-group-${g.id}-title`" class="mb-4">{{ groupLabel(g.id) }}</h2>
          <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <div v-for="f in g.fields" :key="f.key" :class="isWide(f) ? 'lg:col-span-2' : ''" :data-setting="f.key">
              <div v-if="overrides[f.key] && !resetKeys.has(f.key)" class="mb-1 flex items-center justify-end gap-2">
                <Badge tone="info" :title="overrideTitle(f.key)">{{ t('admin.settings.customised') }}</Badge>
                <Button size="sm" variant="ghost" :icon="Undo2" :aria-label="`${t('admin.settings.useDefault')}: ${f.title}`" @click="useDefault(f)">{{ t('admin.settings.useDefault') }}</Button>
              </div>
              <SwitchField
                v-if="f.type === 'boolean'"
                :id="fid(f.key)"
                :model-value="!!form[f.key]"
                :label="f.title"
                :hint="hint(f)"
                @update:model-value="setValue(f, $event)"
              />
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
