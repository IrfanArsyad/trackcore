<script setup lang="ts">
import { computed, type Component } from 'vue'
import { LoaderCircle } from '@lucide/vue'

/**
 * Button hierarchy (DESIGN-NOTES "Buttons"):
 *  - primary   solid orange, one per view region (the main action)
 *  - secondary neutral tinted + border (default for most actions)
 *  - outline   surface + border, for toolbars next to inputs
 *  - ghost     no chrome, low-emphasis actions inside dense UI
 *  - danger    solid red for the confirming destructive action;
 *    danger-soft for a destructive action that still needs a confirm step
 *  - subtle    legacy alias of secondary; pill: legacy alias of primary
 *  All variants are flat: no gradients, inner highlights or drop shadows.
 */
const props = withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger' | 'danger-soft' | 'pill' | 'subtle'
    size?: 'xs' | 'sm' | 'md' | 'lg'
    type?: 'button' | 'submit' | 'reset'
    loading?: boolean
    disabled?: boolean
    icon?: Component
    /** Icon placed after the label (e.g. chevrons). */
    iconRight?: Component
    block?: boolean
  }>(),
  { variant: 'secondary', size: 'md', type: 'button' },
)

const sizes = {
  xs: 'h-6 gap-1 px-2 text-xs rounded-md',
  sm: 'h-7 gap-1 px-2.5 text-xs rounded-md',
  md: 'h-8 gap-1.5 px-3 text-[13px] rounded-md',
  lg: 'h-9 gap-1.5 px-3.5 text-[13px] rounded-md',
}

const variants = {
  primary: 'bg-primary text-on-primary hover:bg-primary-hover active:bg-primary-active',
  pill: 'bg-primary text-on-primary hover:bg-primary-hover active:bg-primary-active',
  secondary: 'border border-border-strong bg-surface text-fg hover:bg-surface-muted hover:border-border-hover active:bg-neutral-soft',
  subtle: 'border border-border-strong bg-surface text-fg hover:bg-surface-muted hover:border-border-hover active:bg-neutral-soft',
  outline: 'border border-border-strong bg-surface text-fg hover:bg-surface-muted hover:border-border-hover active:bg-neutral-soft',
  ghost: 'text-fg hover:bg-bg-hover active:bg-bg-active',
  danger: 'bg-danger-solid text-white hover:bg-danger-solid-hover',
  'danger-soft': 'border border-danger-border bg-danger-soft text-danger hover:bg-danger-soft-hover',
}

const iconSize = computed(() => (props.size === 'xs' ? 'size-3.5' : 'size-4'))

const cls = computed(() => [
  'relative inline-flex items-center justify-center font-medium whitespace-nowrap select-none',
  'transition-[background-color,border-color,color] duration-150 ease-tc',
  'disabled:opacity-50',
  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus',
  sizes[props.size],
  props.block ? 'w-full' : '',
  variants[props.variant],
])
</script>

<template>
  <button :type="type" :class="cls" :disabled="disabled || loading" :aria-busy="loading || undefined">
    <LoaderCircle v-if="loading" class="shrink-0 animate-spin" :class="iconSize" aria-hidden="true" />
    <component :is="icon" v-else-if="icon" class="shrink-0" :class="iconSize" aria-hidden="true" />
    <slot />
    <component :is="iconRight" v-if="iconRight" class="shrink-0 opacity-70" :class="iconSize" aria-hidden="true" />
  </button>
</template>
