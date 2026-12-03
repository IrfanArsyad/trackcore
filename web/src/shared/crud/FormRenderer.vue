<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { usePreferences } from '@/shared/session/preferences'
import { isoToLocalInput, localInputToIso } from '@/shared/format/time'
import TextField from '@/shared/ui/TextField.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import CheckboxField from '@/shared/ui/CheckboxField.vue'
import SwitchField from '@/shared/ui/SwitchField.vue'
import AttributesEditor from '@/shared/ui/AttributesEditor.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import FormField from '@/shared/ui/FormField.vue'
import DateTimeInput from '@/shared/ui/DateTimeInput.vue'
import MultiSelect from '@/shared/ui/MultiSelect.vue'
import { resolveOptions, type FieldDef, type FormModel } from './types'

/** Renders a schema-driven form (two columns on wide screens). */
const form = defineModel<FormModel>({ required: true })
const props = defineProps<{ fields: FieldDef[]; errors?: Record<string, string>; mode?: 'create' | 'edit'; readonly?: boolean }>()
const { t } = useI18n()
const prefs = usePreferences()

const visible = computed(() => props.fields.filter((f) => !f.visible || f.visible(form.value)))

function set(key: string, v: unknown) {
  form.value = { ...form.value, [key]: v }
}
/** Form values are heterogeneous; each control coerces its own value. */
function get(key: string): never {
  return form.value[key] as never
}
function dis(f: FieldDef): boolean {
  return !!props.readonly || !!f.disabled?.(form.value, props.mode ?? 'create')
}
const statusTone = { success: 'text-success', warning: 'text-warning', info: 'text-info' } as const
/** Live status of a field; hidden while the field shows a validation error. */
function status(f: FieldDef) {
  return props.errors?.[f.key] ? undefined : f.status?.(form.value[f.key], form.value)
}
function toggleMulti(key: string, value: string | number, on: boolean) {
  const cur = new Set(((get(key) ?? []) as (string | number)[]).map(String))
  if (on) cur.add(String(value))
  else cur.delete(String(value))
  set(key, [...cur])
}
</script>

<template>
  <div class="grid grid-cols-1 gap-4 md:grid-cols-2" data-testid="form-renderer">
    <template v-for="f in visible" :key="f.key">
      <div :class="f.full || ['textarea', 'code', 'attributes', 'json'].includes(f.type) || (f.type === 'multiselect' && !f.compact) ? 'md:col-span-2' : ''">
        <TextField
          v-if="['text', 'email', 'password', 'number'].includes(f.type)"
          :model-value="get(f.key)"
          :label="f.label"
          :type="f.type"
          :required="f.required"
          :hint="f.hint"
          :error="errors?.[f.key]"
          :placeholder="f.placeholder"
          :min="f.min"
          :max="f.max"
          :step="f.step ?? (f.type === 'number' ? 'any' : undefined)"
          :autocomplete="f.autocomplete ?? (f.type === 'password' ? 'new-password' : undefined)"
          :disabled="dis(f)"
          :name="f.key"
          @update:model-value="set(f.key, $event)"
        />
        <TextareaField
          v-else-if="['textarea', 'code', 'json'].includes(f.type)"
          :model-value="get(f.key)"
          :label="f.label"
          :required="f.required"
          :hint="f.hint"
          :error="errors?.[f.key]"
          :rows="f.rows ?? (f.type === 'textarea' ? 3 : 8)"
          :mono="f.type !== 'textarea'"
          :placeholder="f.placeholder"
          :disabled="dis(f)"
          :name="f.key"
          @update:model-value="set(f.key, $event)"
        />
        <SelectField
          v-else-if="f.type === 'select'"
          :model-value="get(f.key)"
          :label="f.label"
          :options="resolveOptions(f)"
          :required="f.required"
          :hint="f.hint"
          :error="errors?.[f.key]"
          :placeholder="f.required ? undefined : (f.placeholder ?? t('common.none'))"
          :disabled="dis(f)"
          :name="f.key"
          @update:model-value="set(f.key, $event)"
        />
        <EntitySelect
          v-else-if="f.type === 'entity' && f.entity"
          :model-value="get(f.key)"
          :kind="f.entity"
          :label="f.label"
          :required="f.required"
          :hint="f.hint"
          :error="errors?.[f.key]"
          :disabled="dis(f)"
          @update:model-value="set(f.key, $event)"
        />
        <CheckboxField
          v-else-if="f.type === 'checkbox'"
          :model-value="!!get(f.key)"
          :label="f.label"
          :hint="f.hint"
          :disabled="dis(f)"
          @update:model-value="set(f.key, $event)"
        />
        <SwitchField
          v-else-if="f.type === 'switch'"
          :model-value="!!get(f.key)"
          :label="f.label"
          :hint="f.hint"
          :disabled="dis(f)"
          @update:model-value="set(f.key, $event)"
        />
        <FormField v-else-if="f.type === 'datetime'" :label="f.label" :hint="f.hint" :error="errors?.[f.key]" :required="f.required">
          <template #default="ff">
            <DateTimeInput
              :id="ff.id"
              type="datetime-local"
              :model-value="isoToLocalInput(get(f.key), prefs.timeZone)"
              :disabled="dis(f)"
              :required="f.required"
              :describedby="ff.describedBy"
              :invalid="ff.invalid"
              @update:model-value="set(f.key, $event ? localInputToIso($event, prefs.timeZone) : null)"
            />
          </template>
        </FormField>
        <MultiSelect
          v-else-if="f.type === 'multiselect' && f.compact"
          :model-value="((get(f.key) ?? []) as (string | number)[]).map(String)"
          :label="f.label"
          :options="resolveOptions(f).map((o) => ({ ...o, value: String(o.value) }))"
          :placeholder="f.placeholder"
          :hint="f.hint"
          :error="errors?.[f.key]"
          :disabled="dis(f)"
          :testid="`field-${f.key}`"
          @update:model-value="set(f.key, $event)"
        />
        <fieldset v-else-if="f.type === 'multiselect'" class="min-w-0">
          <legend class="tc-label">{{ f.label }}</legend>
          <div class="flex flex-wrap gap-x-4 gap-y-2">
            <label v-for="o in resolveOptions(f)" :key="String(o.value)" class="inline-flex items-center gap-1.5 text-[13px]">
              <input
                type="checkbox"
                class="size-4 accent-[var(--tc-primary)]"
                :checked="((get(f.key) ?? []) as (string | number)[]).map(String).includes(String(o.value))"
                :disabled="dis(f)"
                @change="toggleMulti(f.key, o.value, ($event.target as HTMLInputElement).checked)"
              />
              {{ o.label }}
            </label>
          </div>
          <p v-if="errors?.[f.key]" class="mt-1 text-xs text-danger" role="alert">{{ errors[f.key] }}</p>
          <p v-else-if="f.hint" class="mt-1 text-xs text-muted">{{ f.hint }}</p>
        </fieldset>
        <AttributesEditor
          v-else-if="f.type === 'attributes'"
          :model-value="get(f.key) ?? {}"
          :label="f.label"
          :disabled="dis(f)"
          @update:model-value="set(f.key, $event)"
        />
        <p v-if="f.status" class="text-xs" :class="status(f) ? ['mt-1', statusTone[status(f)!.tone]] : ''" aria-live="polite" :data-testid="`field-status-${f.key}`">{{ status(f)?.text }}</p>
        <slot :name="`field-${f.key}`" :value="form[f.key]" :form="form" />
      </div>
    </template>
    <slot />
  </div>
</template>
