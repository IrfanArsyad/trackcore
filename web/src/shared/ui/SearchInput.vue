<script setup lang="ts">
import { Search, X } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

const model = defineModel<string>({ default: '' })
defineProps<{ label: string; placeholder?: string }>()
const { t } = useI18n()
</script>

<template>
  <div class="relative min-w-0">
    <Search class="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-subtle" aria-hidden="true" />
    <input
      v-model="model"
      type="search"
      class="tc-input tc-search !pl-8 !pr-8"
      :aria-label="label"
      :placeholder="placeholder ?? label"
      autocomplete="off"
      @keydown.esc="model = ''"
    />
    <button
      v-if="model"
      type="button"
      class="absolute top-1/2 right-1.5 inline-flex size-6 -translate-y-1/2 items-center justify-center rounded text-muted hover:bg-bg-hover"
      :aria-label="t('common.clear')"
      @click="model = ''"
    >
      <X class="size-3.5" aria-hidden="true" />
    </button>
  </div>
</template>

<style scoped>
/* the component has its own clear button; hide the browser's second one */
.tc-search::-webkit-search-cancel-button {
  -webkit-appearance: none;
  appearance: none;
  display: none;
}
</style>
