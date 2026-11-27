<script setup lang="ts">
import { useI18n } from 'vue-i18n'

/** Small, muted product credit (sidebar footer, auth pages). */
const { t } = useI18n()
</script>

<template>
  <p class="text-[11px] leading-4 text-muted">
    <a
      href="https://studiolab.id"
      target="_blank"
      rel="noopener"
      class="rounded-sm underline-offset-2 hover:text-fg hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
      :aria-label="t('app.poweredByLabel')"
      data-testid="credit-link"
      >{{ t('app.poweredBy') }} <span class="font-semibold">studiolab.id</span></a
    >
  </p>
</template>
