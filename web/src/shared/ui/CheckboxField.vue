<script setup lang="ts">
import { uid } from '@/shared/composables/dom'

const model = defineModel<boolean | undefined>()
const props = defineProps<{ label: string; hint?: string; disabled?: boolean; id?: string }>()
const id = props.id ?? uid('chk')
</script>

<template>
  <div class="flex items-start gap-2">
    <input
      :id="id"
      type="checkbox"
      class="mt-0.5 size-4 shrink-0 accent-[var(--tc-primary-strong)]"
      :checked="!!model"
      :disabled="disabled"
      :aria-describedby="hint ? `${id}-hint` : undefined"
      @change="model = ($event.target as HTMLInputElement).checked"
    />
    <div class="min-w-0">
      <label :for="id" class="text-[13px] font-medium">{{ label }}</label>
      <p v-if="hint" :id="`${id}-hint`" class="text-xs text-muted">{{ hint }}</p>
    </div>
  </div>
</template>
