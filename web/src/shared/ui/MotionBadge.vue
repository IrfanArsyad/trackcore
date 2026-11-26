<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CirclePause, CircleStop, Navigation, TriangleAlert } from '@lucide/vue'
import type { Motion } from '@/shared/status/status'

/** Motion status pill: icon + text (never colour alone). */
const props = defineProps<{ motion: Motion | null; alarm?: string | null; size?: 'sm' | 'md' }>()
const { t, te } = useI18n()

const view = computed(() => {
  if (props.alarm)
    return {
      icon: TriangleAlert,
      label: te(`alarms.${props.alarm}`) ? `${t('status.alarm')}: ${t(`alarms.${props.alarm}`)}` : t('status.alarm'),
      cls: 'text-alarm-text',
      dot: 'bg-alarm',
    }
  switch (props.motion) {
    case 'moving':
      return { icon: Navigation, label: t('status.moving'), cls: 'text-moving-text', dot: 'bg-moving' }
    case 'idle':
      return { icon: CirclePause, label: t('status.idle'), cls: 'text-idle-text', dot: 'bg-idle' }
    case 'stationary':
      return { icon: CircleStop, label: t('status.stationary'), cls: 'text-stationary-text', dot: 'bg-stationary' }
    default:
      return { icon: CircleStop, label: t('status.noPosition'), cls: 'text-muted', dot: 'bg-border-strong' }
  }
})
</script>

<template>
  <span class="inline-flex items-center gap-1 font-medium" :class="[view.cls, size === 'md' ? 'text-[13px]' : 'text-xs']" data-testid="motion-badge">
    <span class="size-1.5 rounded-full" :class="view.dot" aria-hidden="true" />
    <component :is="view.icon" class="size-3.5" aria-hidden="true" />
    <span>{{ view.label }}</span>
  </span>
</template>
