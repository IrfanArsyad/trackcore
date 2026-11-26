<script setup lang="ts">
import { computed, type Component } from 'vue'
import { LoaderCircle } from '@lucide/vue'

const props = withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'ghost' | 'danger' | 'pill' | 'subtle'
    size?: 'sm' | 'md'
    type?: 'button' | 'submit' | 'reset'
    loading?: boolean
    disabled?: boolean
    icon?: Component
    block?: boolean
  }>(),
  { variant: 'secondary', size: 'md', type: 'button' },
)

const cls = computed(() => [
  'inline-flex items-center justify-center gap-1.5 font-medium whitespace-nowrap select-none transition-colors',
  'disabled:opacity-55 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus',
  props.size === 'sm' ? 'h-8 px-2.5 text-[13px] rounded-md' : 'h-9 px-3.5 text-[13px] rounded-md',
  props.block ? 'w-full' : '',
  {
    primary: 'bg-primary text-on-primary hover:bg-primary-hover',
    pill: 'bg-primary text-on-primary hover:bg-primary-hover !rounded-full !h-10 px-5 text-sm',
    secondary: 'border border-border bg-surface text-fg hover:bg-bg-hover',
    ghost: 'text-fg hover:bg-bg-hover',
    subtle: 'bg-bg text-fg hover:bg-bg-hover',
    danger: 'bg-danger text-white hover:opacity-90',
  }[props.variant],
])
</script>

<template>
  <button :type="type" :class="cls" :disabled="disabled || loading" :aria-busy="loading || undefined">
    <LoaderCircle v-if="loading" class="size-4 animate-spin" aria-hidden="true" />
    <component :is="icon" v-else-if="icon" class="size-4 shrink-0" aria-hidden="true" />
    <slot />
  </button>
</template>
