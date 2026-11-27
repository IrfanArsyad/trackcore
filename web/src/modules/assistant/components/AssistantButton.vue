<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Sparkles } from '@lucide/vue'
import { useAssistant } from '../store'
import { shortcutLabel } from '../shortcut'

/** Header entry point; rendered only when the assistant is enabled. */
const { t } = useI18n()
const a = useAssistant()
const keys = computed(() => shortcutLabel())
</script>

<template>
  <button
    v-if="a.available"
    id="assistant-trigger"
    type="button"
    class="inline-flex h-8 shrink-0 items-center gap-2 rounded-md border px-2.5 text-[13px] font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus max-sm:w-8 max-sm:justify-center max-sm:px-0 @max-2xl:w-8 @max-2xl:justify-center @max-2xl:px-0"
    :class="a.open ? 'border-violet-border bg-violet-soft text-violet-text' : 'border-border-strong bg-surface text-fg hover:bg-surface-muted hover:border-border-hover'"
    :aria-label="t('assistant.openLabel')"
    :title="`${t('assistant.openLabel')} (${keys})`"
    :aria-expanded="a.open"
    :aria-controls="a.open ? 'assistant-region' : undefined"
    aria-keyshortcuts="Alt+Shift+A"
    data-testid="assistant-open"
    @click="a.toggle()"
  >
    <Sparkles class="size-4 shrink-0 text-violet-text" aria-hidden="true" />
    <span class="max-sm:sr-only @max-2xl:sr-only">{{ t('assistant.open') }}</span>
    <kbd class="tc-kbd max-xl:hidden @max-4xl:hidden" aria-hidden="true">{{ keys }}</kbd>
  </button>
</template>
