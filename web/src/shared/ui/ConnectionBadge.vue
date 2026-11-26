<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Wifi, WifiOff, CircleHelp } from '@lucide/vue'
import type { ConnectionStatus } from '@/shared/api/types'

/** Connection status: icon + text; `iconOnly` keeps the text for screen readers. */
const props = defineProps<{ status: ConnectionStatus; iconOnly?: boolean }>()
const { t } = useI18n()
const view = computed(
  () =>
    ({
      online: { icon: Wifi, cls: 'text-online' },
      offline: { icon: WifiOff, cls: 'text-offline' },
      unknown: { icon: CircleHelp, cls: 'text-unknown' },
    })[props.status],
)
const label = computed(() => `${t('status.connection')}: ${t(`status.${props.status}`)}`)
</script>

<template>
  <span class="inline-flex items-center gap-1 text-xs" :class="view.cls" :title="label" data-testid="connection-badge" :data-status="status">
    <component :is="view.icon" class="size-3.5" aria-hidden="true" />
    <span :class="iconOnly ? 'sr-only' : ''">{{ iconOnly ? label : t(`status.${status}`) }}</span>
  </span>
</template>
