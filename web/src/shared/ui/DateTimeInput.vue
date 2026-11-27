<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarDays, Clock } from '@lucide/vue'
import { intlLocale } from '@/shared/i18n'
import { formatDateInput, parseDateInput, placeholderFor, type DateInputKind } from '@/shared/format/dateInput'

/**
 * Date / time / date-time field in the app language (not the browser
 * locale): a text input in the locale's field order (24-hour clock) plus a
 * button that opens the browser's native picker. The model keeps the
 * native wire formats (`YYYY-MM-DD`, `HH:mm`, `YYYY-MM-DDTHH:mm`).
 * Invalid text is flagged with `aria-invalid` and never emitted; clearing
 * the field emits ''.
 */
defineOptions({ inheritAttrs: false })

const model = defineModel<string | null | undefined>()
const props = withDefaults(
  defineProps<{
    type?: DateInputKind
    id?: string
    disabled?: boolean
    readonly?: boolean
    required?: boolean
    min?: string
    max?: string
    invalid?: boolean
    describedby?: string
  }>(),
  { type: 'datetime-local' },
)
const emit = defineEmits<{ change: [value: string] }>()
const { t, locale } = useI18n()

const lang = computed(() => intlLocale(String(locale.value)))
const placeholder = computed(() =>
  placeholderFor(props.type, lang.value, {
    day: t('inputs.date.day'),
    month: t('inputs.date.month'),
    year: t('inputs.date.year'),
    hour: t('inputs.date.hour'),
    minute: t('inputs.date.minute'),
  }),
)
const text = ref(formatDateInput(model.value, props.type, lang.value))
const bad = ref(false)
const native = ref<HTMLInputElement | null>(null)

// external changes re-render the text unless it already denotes the model value (keeps what the user types)
watch(
  () => model.value,
  () => {
    if (parseDateInput(text.value, props.type, lang.value) === (model.value ?? '') && !bad.value) return
    text.value = formatDateInput(model.value, props.type, lang.value)
    bad.value = false
  },
)
// a language switch re-renders in the new order/separators
watch(lang, () => {
  if (!bad.value) text.value = formatDateInput(model.value, props.type, lang.value)
})

function commit(v: string) {
  if (v !== (model.value ?? '')) {
    model.value = v
    emit('change', v)
  }
}

function onInput(e: Event) {
  text.value = (e.target as HTMLInputElement).value
  const v = parseDateInput(text.value, props.type, lang.value)
  if (v === null) return
  bad.value = false
  commit(v)
}

function onBlur() {
  const v = parseDateInput(text.value, props.type, lang.value)
  bad.value = v === null
  if (v !== null) text.value = formatDateInput(v, props.type, lang.value)
}

function onNative(e: Event) {
  const v = (e.target as HTMLInputElement).value
  bad.value = false
  text.value = formatDateInput(v, props.type, lang.value)
  commit(v)
}

function openPicker() {
  const el = native.value
  if (!el) return
  try {
    if (typeof el.showPicker === 'function') {
      el.showPicker()
      return
    }
  } catch {
    /* not allowed (e.g. no user activation): fall back */
  }
  el.focus()
  el.click()
}

const ariaInvalid = computed(() => (props.invalid || bad.value ? 'true' : undefined))
const pickerLabel = computed(() => (props.type === 'time' ? t('inputs.date.openTimePicker') : t('inputs.date.openPicker')))
</script>

<template>
  <div class="relative min-w-0" :class="$attrs.class as string" data-testid="date-time-input">
    <input
      v-bind="{ ...$attrs, class: undefined }"
      :id="id"
      type="text"
      class="tc-input pr-9 tabular-nums"
      :value="text"
      :lang="lang"
      :placeholder="placeholder"
      :disabled="disabled"
      :readonly="readonly"
      :required="required"
      :aria-invalid="ariaInvalid"
      :aria-describedby="describedby"
      :data-kind="type"
      inputmode="numeric"
      autocomplete="off"
      spellcheck="false"
      @input="onInput"
      @blur="onBlur"
    />
    <input
      ref="native"
      :type="type"
      :lang="lang"
      :value="model ?? ''"
      :min="min"
      :max="max"
      :disabled="disabled || readonly"
      tabindex="-1"
      aria-hidden="true"
      class="pointer-events-none absolute bottom-0 left-0 size-px opacity-0"
      @change="onNative"
    />
    <button
      v-if="!disabled && !readonly"
      type="button"
      class="absolute top-1/2 right-1 inline-flex size-7 -translate-y-1/2 items-center justify-center rounded text-muted hover:bg-bg-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus"
      :aria-label="pickerLabel"
      :title="pickerLabel"
      data-testid="date-picker-button"
      @click="openPicker"
    >
      <component :is="type === 'time' ? Clock : CalendarDays" class="size-4" aria-hidden="true" />
    </button>
  </div>
</template>
