<script setup lang="ts">
import { SwitchRoot, SwitchThumb } from 'reka-ui'
import { uid } from '@/shared/composables/dom'

const model = defineModel<boolean>({ default: false })
const props = defineProps<{ label: string; hint?: string; disabled?: boolean; id?: string }>()
const id = props.id ?? uid('sw')
</script>

<template>
  <div class="flex items-center justify-between gap-3">
    <div class="min-w-0">
      <label :for="id" class="text-[13px] font-medium">{{ label }}</label>
      <p v-if="hint" :id="`${id}-hint`" class="text-xs text-muted">{{ hint }}</p>
    </div>
    <SwitchRoot
      :id="id"
      v-model="model"
      :disabled="disabled"
      :aria-describedby="hint ? `${id}-hint` : undefined"
      class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border border-border-strong bg-bg-active transition-colors data-[state=checked]:border-transparent data-[state=checked]:bg-primary-strong disabled:opacity-50"
    >
      <SwitchThumb class="block size-4 translate-x-0.5 rounded-full bg-white shadow transition-transform data-[state=checked]:translate-x-4" />
    </SwitchRoot>
  </div>
</template>
