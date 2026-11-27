<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Dialog from '@/shared/ui/Dialog.vue'
import { useIsMobile } from '@/shared/composables/dom'
import { useAssistant } from '../store'
import { isAssistantShortcut } from '../shortcut'
import AssistantPanel from './AssistantPanel.vue'

/**
 * Places the assistant: a non-modal side panel next to the page on desktop
 * (the map stays usable while chatting) and a modal bottom sheet on mobile.
 * Owns the global Alt+Shift+A shortcut and returns focus to the trigger.
 */
const { t } = useI18n()
const a = useAssistant()
const isMobile = useIsMobile()

const sheetOpen = computed({
  get: () => a.open && isMobile.value,
  set: (v) => {
    if (!v) a.closePanel()
  },
})

function close() {
  a.closePanel()
}

watch(
  () => a.open,
  async (open, was) => {
    if (open || !was || isMobile.value) return
    await nextTick()
    document.getElementById('assistant-trigger')?.focus()
  },
)

function onKey(e: KeyboardEvent) {
  if (!isAssistantShortcut(e) || !a.available) return
  e.preventDefault()
  a.toggle()
}
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <aside
    v-if="a.open && !isMobile"
    id="assistant-region"
    class="flex w-[var(--tc-assistant-width)] max-w-[45vw] shrink-0 flex-col py-3 pr-3"
    :aria-label="t('assistant.title')"
  >
    <div class="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border border-border bg-surface shadow-xs">
      <AssistantPanel @close="close" />
    </div>
  </aside>
  <Dialog v-if="isMobile" v-model:open="sheetOpen" :title="t('assistant.title')" side="bottom" bare>
    <div id="assistant-region" class="flex min-h-0 flex-1 flex-col overflow-hidden rounded-t-2xl">
      <AssistantPanel @close="close" />
    </div>
  </Dialog>
</template>
