<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { errorDetail, errorMessage, errorRequestId } from '@/shared/composables/errors'

defineProps<{ error: unknown; message?: string }>()
const { t } = useI18n()
</script>

<template>
  <div v-if="error || message" class="mb-4 rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert" data-testid="auth-error">
    <p>{{ message ?? errorMessage(error) }}</p>
    <p v-if="!message && errorDetail(error)" class="mt-0.5 text-[12px] opacity-80" data-testid="auth-error-detail">{{ errorDetail(error) }}</p>
    <p v-if="errorRequestId(error)" class="mt-0.5 font-mono text-[11px] opacity-80">{{ t('states.requestId', { id: errorRequestId(error) }) }}</p>
  </div>
</template>
