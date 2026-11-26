<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Copy } from '@lucide/vue'
import { uid } from '@/shared/composables/dom'
import { copyText } from '../clipboard'

/** Read-only value with a copy button (tokens, secrets, share links). */
defineProps<{ label: string; value: string; testid?: string }>()
const { t } = useI18n()
const id = uid('copy')
</script>

<template>
  <div class="min-w-0">
    <label :for="id" class="tc-label">{{ label }}</label>
    <div class="flex gap-2">
      <input :id="id" class="tc-input font-mono text-xs" :value="value" readonly :data-testid="testid" @focus="($event.target as HTMLInputElement).select()" />
      <button
        type="button"
        class="inline-flex size-9 shrink-0 items-center justify-center rounded-md border border-border hover:bg-bg-hover"
        :aria-label="`${t('common.copy')}: ${label}`"
        :title="t('common.copy')"
        @click="copyText(value)"
      >
        <Copy class="size-4" aria-hidden="true" />
      </button>
    </div>
  </div>
</template>
