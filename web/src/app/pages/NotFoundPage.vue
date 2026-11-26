<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { MapPinOff } from '@lucide/vue'

const { t } = useI18n()
</script>

<template>
  <div class="mx-auto flex max-w-md flex-col items-center py-20 text-center" data-testid="not-found-page">
    <MapPinOff class="mb-3 size-10 text-muted" aria-hidden="true" />
    <h2 class="text-lg font-semibold">{{ t('states.notFound') }}</h2>
    <p class="mt-2 text-[13px] text-muted">{{ t('states.notFoundHint') }}</p>
    <RouterLink to="/fleet" class="mt-6 inline-flex h-9 items-center rounded-md border border-border px-3.5 text-[13px] font-medium hover:bg-bg-hover">
      {{ t('states.goHome') }}
    </RouterLink>
  </div>
</template>
