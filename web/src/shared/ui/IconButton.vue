<script setup lang="ts">
import type { Component } from 'vue'

/** Icon-only button; `label` is mandatory and becomes the accessible name + tooltip. */
withDefaults(
  defineProps<{
    icon: Component
    label: string
    size?: 'sm' | 'md' | 'lg'
    variant?: 'ghost' | 'secondary' | 'map'
    pressed?: boolean
    disabled?: boolean
    type?: 'button' | 'submit'
  }>(),
  { size: 'md', variant: 'ghost', type: 'button', pressed: undefined },
)
</script>

<template>
  <button
    :type="type"
    :aria-label="label"
    :title="label"
    :aria-pressed="pressed"
    :disabled="disabled"
    class="inline-flex shrink-0 items-center justify-center rounded-md text-fg transition-colors disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
    :class="[
      size === 'sm' ? 'size-7' : size === 'lg' ? 'size-10' : 'size-9',
      variant === 'secondary' ? 'border border-border bg-surface hover:bg-bg-hover' : '',
      variant === 'ghost' ? 'hover:bg-bg-hover' : '',
      variant === 'map' ? 'border border-border bg-surface shadow-sm hover:bg-bg-hover' : '',
      pressed ? '!bg-primary-soft text-fg' : '',
    ]"
  >
    <component :is="icon" class="size-4" aria-hidden="true" />
  </button>
</template>
