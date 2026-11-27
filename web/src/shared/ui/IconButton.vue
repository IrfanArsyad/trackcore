<script setup lang="ts">
import type { Component } from 'vue'

/** Icon-only button; `label` is mandatory and becomes the accessible name + tooltip. */
withDefaults(
  defineProps<{
    icon: Component
    label: string
    size?: 'xs' | 'sm' | 'md' | 'lg'
    variant?: 'ghost' | 'secondary' | 'outline' | 'map' | 'danger'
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
    class="inline-flex shrink-0 items-center justify-center rounded-md transition-[background-color,border-color,color] duration-150 ease-tc disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
    :class="[
      size === 'xs' ? 'size-6' : size === 'sm' ? 'size-7' : size === 'lg' ? 'size-9' : 'size-8',
      variant === 'secondary' ? 'border border-border-strong bg-surface text-fg hover:bg-surface-muted hover:border-border-hover' : '',
      variant === 'outline' ? 'border border-border-strong bg-surface text-fg hover:bg-surface-muted hover:border-border-hover' : '',
      variant === 'ghost' ? 'text-muted hover:bg-bg-hover hover:text-fg active:bg-bg-active' : '',
      variant === 'danger' ? 'text-danger hover:bg-danger-soft' : '',
      variant === 'map' ? 'border border-border bg-surface text-fg shadow-sm hover:bg-surface-muted' : '',
      pressed ? '!border-primary-border !bg-primary-soft !text-primary-text' : '',
    ]"
  >
    <component :is="icon" :class="size === 'xs' ? 'size-3.5' : 'size-4'" aria-hidden="true" />
  </button>
</template>
