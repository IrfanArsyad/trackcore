<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from 'reka-ui'
import { ChevronDown } from '@lucide/vue'
import { uid } from '@/shared/composables/dom'
import SearchInput from '@/shared/ui/SearchInput.vue'
import type { SelectOption } from '@/shared/ui/types'

/** Compact multi-select: button showing the selection + popover checklist with search. */
const model = defineModel<string[]>({ default: () => [] })
const props = defineProps<{ label: string; options: SelectOption<string>[]; placeholder?: string; testid?: string; hint?: string; error?: string; disabled?: boolean }>()
const { t } = useI18n()
const id = uid('ms')
const search = ref('')

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return q ? props.options.filter((o) => o.label.toLowerCase().includes(q)) : props.options
})
const summary = computed(() => {
  if (!model.value.length) return props.placeholder ?? t('common.none')
  if (model.value.length === 1) return props.options.find((o) => o.value === model.value[0])?.label ?? model.value[0]
  return t('common.selectedCount', { count: model.value.length })
})
const describedBy = computed(() => (props.error ? `${id}-err` : props.hint ? `${id}-hint` : undefined))

function toggle(v: string, on: boolean) {
  const s = new Set(model.value)
  if (on) s.add(v)
  else s.delete(v)
  model.value = props.options.map((o) => o.value).filter((x) => s.has(x))
}
function all(on: boolean) {
  model.value = on ? filtered.value.map((o) => o.value) : []
}
</script>

<template>
  <div class="min-w-0">
    <span :id="`${id}-label`" class="tc-label">{{ label }}</span>
    <PopoverRoot>
      <PopoverTrigger
        class="tc-input flex items-center justify-between gap-2 text-left disabled:cursor-not-allowed disabled:opacity-60"
        :aria-labelledby="`${id}-label ${id}-value`"
        :aria-describedby="describedBy"
        :aria-invalid="error ? 'true' : undefined"
        :disabled="disabled"
        :data-testid="testid"
      >
        <span :id="`${id}-value`" class="truncate" :class="model.length ? '' : 'text-muted'">{{ summary }}</span>
        <ChevronDown class="size-4 shrink-0 text-muted" aria-hidden="true" />
      </PopoverTrigger>
      <PopoverPortal>
        <PopoverContent align="start" :side-offset="4" class="z-50 w-[min(320px,calc(100vw-32px))] rounded-xl border border-border bg-surface-raised p-3 shadow-pop">
          <SearchInput v-if="options.length > 8" v-model="search" :label="t('common.search')" class="mb-2" />
          <div class="mb-2 flex gap-2 text-xs">
            <button type="button" class="rounded px-1.5 py-0.5 text-info hover:bg-bg-hover" @click="all(true)">{{ t('common.selectAll') }}</button>
            <button type="button" class="rounded px-1.5 py-0.5 text-info hover:bg-bg-hover" @click="all(false)">{{ t('common.clear') }}</button>
          </div>
          <fieldset class="tc-scroll max-h-64 overflow-y-auto">
            <legend class="sr-only">{{ label }}</legend>
            <p v-if="!filtered.length" class="py-2 text-[13px] text-muted">{{ t('common.noResults') }}</p>
            <label v-for="o in filtered" :key="o.value" class="flex items-center gap-2 rounded px-1 py-1 text-[13px] hover:bg-bg-hover">
              <input
                type="checkbox"
                class="size-4 accent-[var(--tc-primary)]"
                :checked="model.includes(o.value)"
                @change="toggle(o.value, ($event.target as HTMLInputElement).checked)"
              />
              <span class="truncate">{{ o.label }}</span>
            </label>
          </fieldset>
        </PopoverContent>
      </PopoverPortal>
    </PopoverRoot>
    <p v-if="error" :id="`${id}-err`" class="mt-1 text-xs text-danger" role="alert">{{ error }}</p>
    <p v-else-if="hint" :id="`${id}-hint`" class="mt-1 text-xs text-muted">{{ hint }}</p>
  </div>
</template>
