<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CirclePause, CircleStop, History, Navigation, TriangleAlert } from '@lucide/vue'
import type { Motion } from '@/shared/status/status'

/**
 * Motion status: icon + text, never colour alone. `pill` adds the status
 * tint for tables and cards; the default inline form is for dense lists.
 * `stale` (offline device or outdated fix) replaces the motion with a
 * neutral "Outdated" state: the last position says nothing about now.
 */
const props = defineProps<{ motion: Motion | null; alarm?: string | null; stale?: boolean; size?: 'sm' | 'md'; variant?: 'text' | 'pill' }>()
const { t, te } = useI18n()

const view = computed(() => {
  if (props.alarm)
    return {
      icon: TriangleAlert,
      label: te(`alarms.${props.alarm}`) ? `${t('status.alarm')}: ${t(`alarms.${props.alarm}`)}` : t('status.alarm'),
      cls: 'text-alarm-text',
      pill: 'bg-alarm-soft border-alarm-border',
      dot: 'bg-alarm',
    }
  if (props.stale)
    return { icon: History, label: t('status.stale'), cls: 'text-muted', pill: 'bg-neutral-soft border-neutral-border', dot: 'bg-border-strong', title: t('status.staleHint') }
  switch (props.motion) {
    case 'moving':
      return { icon: Navigation, label: t('status.moving'), cls: 'text-moving-text', pill: 'bg-moving-soft border-moving-border', dot: 'bg-moving' }
    case 'idle':
      return { icon: CirclePause, label: t('status.idle'), cls: 'text-idle-text', pill: 'bg-idle-soft border-idle-border', dot: 'bg-idle' }
    case 'stationary':
      return { icon: CircleStop, label: t('status.stationary'), cls: 'text-stationary-text', pill: 'bg-stationary-soft border-stationary-border', dot: 'bg-stationary' }
    default:
      return { icon: CircleStop, label: t('status.noPosition'), cls: 'text-muted', pill: 'bg-neutral-soft border-neutral-border', dot: 'bg-border-strong' }
  }
})
</script>

<template>
  <span
    class="inline-flex items-center gap-1 font-medium whitespace-nowrap"
    :class="[view.cls, size === 'md' ? 'text-[13px]' : 'text-xs', variant === 'pill' ? ['h-6 rounded-full border pr-2 pl-1.5', view.pill] : '']"
    data-testid="motion-badge"
    :data-stale="stale && !alarm ? 'true' : undefined"
    :title="'title' in view ? view.title : undefined"
  >
    <span v-if="variant !== 'pill'" class="size-1.5 rounded-full" :class="view.dot" aria-hidden="true" />
    <component :is="view.icon" class="size-3.5 shrink-0" aria-hidden="true" />
    <span>{{ view.label }}</span>
  </span>
</template>
