<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleCheck, CircleX, LoaderCircle } from '@lucide/vue'
import type { ToolActivity } from '../types'

/** One read-only tool call made by the assistant, with its live status (icon + text). */
const props = defineProps<{ tool: ToolActivity }>()
const { t, te } = useI18n()

const label = computed(() => {
  if (props.tool.summary) return props.tool.summary
  const key = `assistant.tools.names.${props.tool.name}`
  return te(key) ? t(key) : t('assistant.tools.generic', { name: props.tool.name })
})
const view = computed(
  () =>
    ({
      started: { icon: LoaderCircle, cls: 'border-info-border bg-info-soft text-info', spin: true },
      done: { icon: CircleCheck, cls: 'border-success-border bg-success-soft text-success', spin: false },
      error: { icon: CircleX, cls: 'border-danger-border bg-danger-soft text-danger', spin: false },
    })[props.tool.status] ?? { icon: LoaderCircle, cls: 'border-info-border bg-info-soft text-info', spin: true },
)
</script>

<template>
  <li
    class="inline-flex max-w-full items-center gap-1.5 rounded-full border py-0.5 pr-2.5 pl-1.5 text-xs font-medium"
    :class="view.cls"
    data-testid="assistant-tool"
    :data-status="tool.status"
  >
    <component :is="view.icon" class="size-3.5 shrink-0" :class="view.spin ? 'animate-spin' : ''" aria-hidden="true" />
    <span class="truncate">{{ label }}{{ tool.status === 'started' && !label.endsWith('…') ? '…' : '' }}</span>
    <span class="sr-only">({{ t(`assistant.tools.${tool.status}`) }})</span>
  </li>
</template>
