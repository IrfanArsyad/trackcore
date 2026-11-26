<script setup lang="ts">
import { Lock } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

defineProps<{ message?: string }>()
const { t } = useI18n()
</script>

<template>
  <div class="flex items-start gap-2 rounded-lg border border-border bg-surface-muted px-3 py-2 text-[13px] text-muted" role="note" data-testid="readonly-notice">
    <Lock class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
    <p><strong class="text-fg">{{ t('states.readonly') }}.</strong> {{ message ?? t('states.readonlyHint') }}</p>
  </div>
</template>
