<script setup lang="ts">
import type { Component } from 'vue'
import type { BadgeTone } from './tones'

/**
 * Status / category tag. `soft` (default) is a tinted fill with a hairline
 * border in the same hue; `outline` is for low-emphasis metadata; `solid` is
 * reserved for counts that must stand out. Colour carries meaning only —
 * pair it with text (and an icon or dot where the state matters).
 */
withDefaults(
  defineProps<{
    tone?: BadgeTone
    variant?: 'soft' | 'outline' | 'solid'
    size?: 'sm' | 'md'
    dot?: boolean
    icon?: Component
  }>(),
  { tone: 'neutral', variant: 'soft', size: 'sm' },
)

const soft: Record<BadgeTone, string> = {
  neutral: 'bg-neutral-soft text-neutral-text border-neutral-border',
  success: 'bg-success-soft text-success border-success-border',
  warning: 'bg-warning-soft text-warning border-warning-border',
  danger: 'bg-danger-soft text-danger border-danger-border',
  info: 'bg-info-soft text-info border-info-border',
  primary: 'bg-primary-soft text-primary-text border-primary-border',
  violet: 'bg-violet-soft text-violet-text border-violet-border',
}
const outline: Record<BadgeTone, string> = {
  neutral: 'text-neutral-text border-border-strong',
  success: 'text-success border-success-border',
  warning: 'text-warning border-warning-border',
  danger: 'text-danger border-danger-border',
  info: 'text-info border-info-border',
  primary: 'text-primary-text border-primary-border',
  violet: 'text-violet-text border-violet-border',
}
const solid: Record<BadgeTone, string> = {
  neutral: 'bg-fg text-surface border-transparent',
  success: 'bg-moving text-white border-transparent dark:text-on-primary',
  warning: 'bg-idle text-on-primary border-transparent',
  danger: 'bg-danger-solid text-white border-transparent',
  info: 'bg-info-solid text-white border-transparent',
  primary: 'bg-primary text-on-primary border-transparent',
  violet: 'bg-violet text-white border-transparent',
}
const dotColor: Record<BadgeTone, string> = {
  neutral: 'bg-stationary',
  success: 'bg-moving',
  warning: 'bg-idle',
  danger: 'bg-alarm',
  info: 'bg-info',
  primary: 'bg-primary',
  violet: 'bg-violet',
}
</script>

<template>
  <span
    class="inline-flex max-w-full items-center gap-1 rounded-md border font-medium whitespace-nowrap"
    :class="[
      size === 'md' ? 'h-6 px-2 text-xs' : 'h-5 px-1.5 text-[11px] leading-none',
      { soft, outline, solid }[variant][tone],
    ]"
  >
    <span v-if="dot" class="size-1.5 shrink-0 rounded-full" :class="dotColor[tone]" aria-hidden="true" />
    <component :is="icon" v-if="icon" class="size-3 shrink-0" aria-hidden="true" />
    <span class="truncate"><slot /></span>
  </span>
</template>
