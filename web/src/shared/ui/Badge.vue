<script setup lang="ts">
withDefaults(defineProps<{ tone?: 'neutral' | 'success' | 'warning' | 'danger' | 'info' | 'primary' }>(), { tone: 'neutral' })
</script>

<template>
  <span
    class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-semibold whitespace-nowrap"
    :class="{
      neutral: 'bg-bg-active text-fg',
      success: 'bg-moving-soft text-moving-text',
      warning: 'bg-warning-soft text-warning',
      danger: 'bg-danger-soft text-danger',
      info: 'bg-info-soft text-info',
      primary: 'bg-primary-soft text-fg',
    }[tone]"
  >
    <slot />
  </span>
</template>
