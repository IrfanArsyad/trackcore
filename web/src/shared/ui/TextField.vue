<script setup lang="ts">
import FormField from './FormField.vue'

defineOptions({ inheritAttrs: false })

const model = defineModel<string | number | null | undefined>()
const props = withDefaults(
  defineProps<{
    label?: string
    type?: string
    hint?: string
    error?: string
    required?: boolean
    placeholder?: string
    autocomplete?: string
    disabled?: boolean
    readonly?: boolean
    min?: number | string
    max?: number | string
    step?: number | string
    srOnlyLabel?: boolean
    id?: string
    inputmode?: 'text' | 'numeric' | 'decimal' | 'email' | 'tel' | 'search' | 'url' | 'none'
  }>(),
  { type: 'text' },
)

function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  if (props.type === 'number') model.value = el.value === '' ? null : Number(el.value)
  else model.value = el.value
}
</script>

<template>
  <FormField :id="id" :label="label" :hint="hint" :error="error" :required="required" :sr-only-label="srOnlyLabel">
    <template #default="f">
      <input
        v-bind="$attrs"
        :id="f.id"
        class="tc-input"
        :type="type"
        :value="model ?? ''"
        :placeholder="placeholder"
        :autocomplete="autocomplete"
        :disabled="disabled"
        :readonly="readonly"
        :required="required"
        :min="min"
        :max="max"
        :step="step"
        :inputmode="inputmode"
        :aria-describedby="f.describedBy"
        :aria-invalid="f.invalid ? 'true' : undefined"
        @input="onInput"
      />
    </template>
  </FormField>
</template>
