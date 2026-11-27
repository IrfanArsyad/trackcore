<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Upload } from '@lucide/vue'

/**
 * File picker in the app language. The native `<input type="file">` (whose
 * "Choose File / No file chosen" text follows the browser locale) is kept
 * for accessibility and form semantics but visually hidden; a styled,
 * localized button and the selected file name are drawn instead. Attributes
 * and listeners (`id`, `accept`, `@change`, `aria-*`, `data-testid`) go to the
 * native input, so `<label for>` / `getByLabel()` / `setInputFiles()` work.
 */
defineOptions({ inheritAttrs: false })

const props = defineProps<{ disabled?: boolean; multiple?: boolean; accept?: string; buttonLabel?: string }>()
const emit = defineEmits<{ files: [files: File[]] }>()
const { t } = useI18n()

const input = ref<HTMLInputElement | null>(null)
const names = ref<string[]>([])

function onChange(e: Event) {
  const files = [...((e.target as HTMLInputElement).files ?? [])]
  names.value = files.map((f) => f.name)
  emit('files', files)
}

function open() {
  if (!props.disabled) input.value?.click()
}

const summary = computed(() => {
  if (!names.value.length) return t('inputs.file.none')
  return names.value.length === 1 ? names.value[0] : t('inputs.file.count', { count: names.value.length })
})

/** Clears the selection (also the native value, so re-picking the same file fires `change`). */
function clear() {
  names.value = []
  if (input.value) input.value.value = ''
}
defineExpose({ clear, input })
</script>

<template>
  <div class="relative min-w-0" :class="$attrs.class as string" data-testid="file-input">
    <input
      v-bind="{ ...$attrs, class: undefined }"
      ref="input"
      type="file"
      class="peer sr-only"
      :accept="accept"
      :multiple="multiple"
      :disabled="disabled"
      @change="onChange"
    />
    <div
      class="tc-input flex cursor-pointer items-center gap-2 !py-1 peer-focus-visible:border-focus peer-focus-visible:shadow-[0_0_0_3px_color-mix(in_srgb,var(--tc-focus)_24%,transparent)] peer-aria-[invalid=true]:border-danger"
      :class="disabled ? 'pointer-events-none !bg-surface-muted opacity-60' : ''"
      aria-hidden="true"
      data-testid="file-input-button"
      @click="open"
    >
      <span
        class="inline-flex h-7 shrink-0 items-center gap-1.5 rounded border border-border-strong bg-surface-muted px-2.5 text-[13px] font-medium text-fg shadow-xs hover:bg-neutral-soft"
      >
        <Upload class="size-4" aria-hidden="true" />{{ buttonLabel || t('inputs.file.choose') }}
      </span>
      <span class="min-w-0 truncate text-[13px]" :class="names.length ? 'text-fg' : 'text-subtle'" data-testid="file-input-name">{{ summary }}</span>
    </div>
  </div>
</template>
