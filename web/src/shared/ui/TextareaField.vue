<script setup lang="ts">
import FormField from './FormField.vue'

defineOptions({ inheritAttrs: false })

const model = defineModel<string | null | undefined>()
withDefaults(
  defineProps<{
    label?: string
    hint?: string
    error?: string
    required?: boolean
    disabled?: boolean
    readonly?: boolean
    rows?: number
    placeholder?: string
    mono?: boolean
    srOnlyLabel?: boolean
    id?: string
  }>(),
  { rows: 4 },
)
</script>

<template>
  <FormField :id="id" :label="label" :hint="hint" :error="error" :required="required" :sr-only-label="srOnlyLabel">
    <template #default="f">
      <textarea
        v-bind="$attrs"
        :id="f.id"
        class="tc-input min-h-20 resize-y"
        :class="mono ? 'font-mono text-xs' : ''"
        :rows="rows"
        :value="model ?? ''"
        :placeholder="placeholder"
        :disabled="disabled"
        :readonly="readonly"
        :required="required"
        spellcheck="false"
        :aria-describedby="f.describedBy"
        :aria-invalid="f.invalid ? 'true' : undefined"
        @input="model = ($event.target as HTMLTextAreaElement).value"
      />
    </template>
  </FormField>
</template>
