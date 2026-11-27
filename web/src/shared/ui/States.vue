<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert, Inbox, LoaderCircle, ShieldX } from '@lucide/vue'
import { isApiError } from '@/shared/api/client'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import Button from './Button.vue'

/**
 * Unified loading / empty / error / permission-denied state block
 * (DESIGN-SYSTEM: every page has loading, empty, error, permission states).
 */
const props = withDefaults(
  defineProps<{
    loading?: boolean
    error?: unknown
    empty?: boolean
    emptyTitle?: string
    emptyHint?: string
    compact?: boolean
  }>(),
  { loading: false, error: undefined, empty: false },
)
defineEmits<{ retry: [] }>()
const { t } = useI18n()

const forbidden = computed(() => isApiError(props.error) && props.error.status === 403)
const rid = computed(() => errorRequestId(props.error))
</script>

<template>
  <div v-if="loading" class="flex items-center justify-center gap-2 text-muted" :class="compact ? 'py-6' : 'py-16'" role="status" aria-live="polite">
    <LoaderCircle class="size-5 animate-spin text-primary-text" aria-hidden="true" />
    <span class="text-[13px]">{{ t('states.loading') }}</span>
  </div>
  <div
    v-else-if="error"
    class="mx-auto flex max-w-md flex-col items-center text-center"
    :class="compact ? 'py-6' : 'py-16'"
    role="alert"
    data-testid="state-error"
  >
    <span class="mb-3 inline-flex size-11 items-center justify-center rounded-full border" :class="forbidden ? 'border-neutral-border bg-neutral-soft text-muted' : 'border-danger-border bg-danger-soft text-danger'" aria-hidden="true">
      <component :is="forbidden ? ShieldX : CircleAlert" class="size-5" />
    </span>
    <p class="text-[15px] font-semibold">{{ forbidden ? t('states.forbidden') : t('states.error') }}</p>
    <p class="mt-1 text-[13px] text-muted">{{ forbidden ? t('states.forbiddenHint') : errorMessage(error) }}</p>
    <p v-if="rid" class="mt-1 font-mono text-[11px] text-muted select-all">{{ t('states.requestId', { id: rid }) }}</p>
    <Button v-if="!forbidden" class="mt-4" size="sm" @click="$emit('retry')">{{ t('common.retry') }}</Button>
  </div>
  <div v-else-if="empty" class="mx-auto flex max-w-md flex-col items-center text-center" :class="compact ? 'py-6' : 'py-16'" data-testid="state-empty">
    <span class="mb-3 inline-flex size-11 items-center justify-center rounded-full border border-neutral-border bg-neutral-soft text-muted" aria-hidden="true">
      <Inbox class="size-5" />
    </span>
    <p class="text-[15px] font-semibold">{{ emptyTitle ?? t('states.empty') }}</p>
    <p class="mt-1 text-[13px] text-muted">{{ emptyHint ?? t('states.emptyHint') }}</p>
    <div v-if="$slots.action" class="mt-4"><slot name="action" /></div>
  </div>
  <slot v-else />
</template>
