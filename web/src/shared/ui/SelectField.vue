<script setup lang="ts" generic="V extends string | number | null">
import FormField from './FormField.vue'
import type { SelectOption } from './types'

defineOptions({ inheritAttrs: false })

const model = defineModel<V | undefined>()
const props = defineProps<{
  label?: string
  options: SelectOption<V>[]
  hint?: string
  error?: string
  required?: boolean
  disabled?: boolean
  placeholder?: string
  srOnlyLabel?: boolean
  id?: string
}>()

function onChange(e: Event) {
  const raw = (e.target as HTMLSelectElement).value
  if (raw === '') {
    model.value = null as V
    return
  }
  const opt = props.options.find((o) => String(o.value) === raw)
  model.value = (opt ? opt.value : raw) as V
}
</script>

<template>
  <FormField :id="id" :label="label" :hint="hint" :error="error" :required="required" :sr-only-label="srOnlyLabel">
    <template #default="f">
      <select
        v-bind="$attrs"
        :id="f.id"
        class="tc-input appearance-auto pr-8"
        :value="model === null || model === undefined ? '' : String(model)"
        :disabled="disabled"
        :required="required"
        :aria-describedby="f.describedBy"
        :aria-invalid="f.invalid ? 'true' : undefined"
        @change="onChange"
      >
        <option v-if="placeholder !== undefined" value="">{{ placeholder }}</option>
        <option v-for="o in options" :key="String(o.value)" :value="String(o.value)" :disabled="o.disabled">{{ o.label }}</option>
      </select>
    </template>
  </FormField>
</template>
