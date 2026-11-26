<script setup lang="ts">
import { computed } from 'vue'

/** Read-only, scrollable, pretty-printed JSON (text only, no HTML injection). */
const props = defineProps<{ value: unknown; label: string; maxHeight?: string }>()
const text = computed(() => {
  if (typeof props.value === 'string') return props.value
  try {
    return JSON.stringify(props.value, null, 2) ?? ''
  } catch {
    return String(props.value)
  }
})
</script>

<template>
  <pre
    class="tc-scroll overflow-auto rounded-lg border border-border bg-surface-muted p-3 font-mono text-xs leading-relaxed whitespace-pre"
    :style="{ maxHeight: maxHeight ?? '50vh' }"
    :aria-label="label"
    tabindex="0"
  >{{ text }}</pre>
</template>
