<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Wifi, WifiOff, CircleHelp } from '@lucide/vue'
import type { ConnectionStatus } from '@/shared/api/types'

/** Connection status: icon + text; `iconOnly` keeps the text for screen readers; `pill` adds the tint. */
const props = defineProps<{ status: ConnectionStatus; iconOnly?: boolean; variant?: 'text' | 'pill' }>()
const { t } = useI18n()
const view = computed(
  () =>
    ({
      online: { icon: Wifi, cls: 'text-online', pill: 'bg-moving-soft border-moving-border' },
      offline: { icon: WifiOff, cls: 'text-offline', pill: 'bg-stationary-soft border-stationary-border' },
      unknown: { icon: CircleHelp, cls: 'text-unknown', pill: 'bg-idle-soft border-idle-border' },
    })[props.status],
)
const label = computed(() => `${t('status.connection')}: ${t(`status.${props.status}`)}`)
</script>

<template>
  <span
    class="inline-flex items-center gap-1 text-xs font-medium whitespace-nowrap"
    :class="[view.cls, variant === 'pill' && !iconOnly ? ['h-6 rounded-full border pr-2 pl-1.5', view.pill] : '']"
    :title="label"
    data-testid="connection-badge"
    :data-status="status"
  >
    <component :is="view.icon" class="size-3.5 shrink-0" aria-hidden="true" />
    <span :class="iconOnly ? 'sr-only' : ''">{{ iconOnly ? label : t(`status.${status}`) }}</span>
  </span>
</template>
