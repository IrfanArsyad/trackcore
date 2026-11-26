<script setup lang="ts">
import { computed, provide } from 'vue'
import { uid } from '@/shared/composables/dom'
import { FIELD_CTX } from './field'

/**
 * Label + control + hint + error wrapper. Provides ids so controls get
 * `aria-describedby` / `aria-invalid` without extra wiring.
 */
const props = defineProps<{
  label?: string
  hint?: string
  error?: string
  required?: boolean
  id?: string
  srOnlyLabel?: boolean
}>()

const fieldId = props.id ?? uid('field')
const hintId = `${fieldId}-hint`
const errorId = `${fieldId}-error`
const describedBy = computed(() => [props.hint ? hintId : '', props.error ? errorId : ''].filter(Boolean).join(' ') || undefined)

provide(FIELD_CTX, {
  id: fieldId,
  describedBy,
  invalid: computed(() => !!props.error),
  required: computed(() => !!props.required),
})
</script>

<template>
  <div class="min-w-0">
    <label v-if="label" :for="fieldId" class="tc-label" :class="srOnlyLabel ? 'sr-only' : ''">
      {{ label }}<span v-if="required" class="text-danger" aria-hidden="true"> *</span>
    </label>
    <slot :id="fieldId" :described-by="describedBy" :invalid="!!error" />
    <p v-if="hint && !error" :id="hintId" class="mt-1 text-xs text-muted">{{ hint }}</p>
    <p v-if="error" :id="errorId" class="mt-1 text-xs text-danger" role="alert">{{ error }}</p>
  </div>
</template>
