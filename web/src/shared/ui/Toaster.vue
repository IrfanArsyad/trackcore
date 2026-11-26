<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { CircleAlert, CircleCheck, Info, TriangleAlert, X } from '@lucide/vue'
import { dismissToast, toasts } from '@/shared/composables/toast'

const { t } = useI18n()
const icons = { info: Info, success: CircleCheck, error: CircleAlert, warning: TriangleAlert }
const tones = {
  info: 'text-info',
  success: 'text-success',
  error: 'text-danger',
  warning: 'text-warning',
}
</script>

<template>
  <section
    :aria-label="t('toast.region')"
    class="pointer-events-none fixed bottom-4 right-4 z-[60] flex w-[min(380px,calc(100vw-32px))] flex-col gap-2"
  >
    <div aria-live="polite" class="sr-only">
      <span v-for="toast in toasts.filter((x) => x.tone !== 'error')" :key="toast.id">{{ toast.message }}</span>
    </div>
    <div aria-live="assertive" class="sr-only">
      <span v-for="toast in toasts.filter((x) => x.tone === 'error')" :key="toast.id">{{ toast.message }}</span>
    </div>
    <TransitionGroup name="toast">
      <div
        v-for="toast in toasts"
        :key="toast.id"
        class="pointer-events-auto flex items-start gap-2.5 rounded-lg border border-border bg-surface-raised p-3 text-[13px] shadow-pop"
        :data-tone="toast.tone"
        data-testid="toast"
      >
        <component :is="icons[toast.tone]" class="mt-0.5 size-4 shrink-0" :class="tones[toast.tone]" aria-hidden="true" />
        <div class="min-w-0 flex-1">
          <p class="break-words">{{ toast.message }}</p>
          <p v-if="toast.detail" class="mt-0.5 font-mono text-[11px] text-muted select-all">{{ toast.detail }}</p>
        </div>
        <button
          type="button"
          class="-m-1 rounded p-1 text-muted hover:bg-bg-hover"
          :aria-label="t('toast.dismiss')"
          @click="dismissToast(toast.id)"
        >
          <X class="size-3.5" aria-hidden="true" />
        </button>
      </div>
    </TransitionGroup>
  </section>
</template>

<style scoped>
.toast-enter-active,
.toast-leave-active {
  transition: all 0.18s ease;
}
.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(8px);
}
</style>
