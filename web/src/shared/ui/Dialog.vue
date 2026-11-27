<script setup lang="ts">
import { DialogClose, DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { X } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

/**
 * Accessible modal dialog / drawer (Reka UI): focus trap, Escape to close,
 * focus returned to the trigger, `aria-labelledby`/`describedby` wired.
 */
const open = defineModel<boolean>('open', { default: false })
withDefaults(
  defineProps<{
    title: string
    description?: string
    size?: 'sm' | 'md' | 'lg' | 'xl' | 'full'
    side?: 'center' | 'left' | 'right' | 'bottom'
    hideClose?: boolean
    /** Content renders its own header and scroll area (title stays for screen readers). */
    bare?: boolean
    /** Prevent closing on outside click (forms with unsaved data). */
    persistent?: boolean
  }>(),
  { size: 'md', side: 'center' },
)
const { t } = useI18n()
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-40 bg-[var(--tc-overlay)]" />
      <DialogContent
        class="fixed z-50 flex flex-col bg-surface text-fg shadow-lg focus:outline-none"
        :class="[
          side === 'center'
            ? [
                'left-1/2 top-1/2 max-h-[calc(100dvh-32px)] w-[calc(100vw-32px)] -translate-x-1/2 -translate-y-1/2 rounded-xl border border-border',
                { sm: 'max-w-sm', md: 'max-w-lg', lg: 'max-w-2xl', xl: 'max-w-4xl', full: 'max-w-6xl' }[size],
              ]
            : side === 'left'
              ? 'inset-y-0 left-0 w-[min(300px,88vw)] border-r border-border'
              : side === 'bottom'
                ? 'inset-x-0 bottom-0 h-[92dvh] rounded-t-2xl border-t border-border'
                : 'inset-y-0 right-0 w-[min(480px,100vw)] border-l border-border',
        ]"
        @interact-outside="persistent ? $event.preventDefault() : undefined"
      >
        <header v-if="!bare" class="flex items-start justify-between gap-3 border-b border-border px-5 py-4">
          <div class="min-w-0">
            <DialogTitle class="text-base font-semibold tracking-[-0.006em]">{{ title }}</DialogTitle>
            <DialogDescription v-if="description" class="mt-0.5 text-[13px] text-muted">{{ description }}</DialogDescription>
            <DialogDescription v-else class="sr-only">{{ title }}</DialogDescription>
          </div>
          <DialogClose
            v-if="!hideClose"
            class="-mr-1 inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
            :aria-label="t('common.close')"
          >
            <X class="size-4" aria-hidden="true" />
          </DialogClose>
        </header>
        <template v-if="bare">
          <DialogTitle class="sr-only">{{ title }}</DialogTitle>
          <DialogDescription class="sr-only">{{ description ?? title }}</DialogDescription>
          <slot />
        </template>
        <div v-else class="tc-scroll min-h-0 flex-1 overflow-y-auto px-5 py-4">
          <slot />
        </div>
        <footer v-if="$slots.footer" class="flex flex-wrap items-center justify-end gap-2 rounded-b-[inherit] border-t border-border bg-surface-muted px-5 py-3">
          <slot name="footer" />
        </footer>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
