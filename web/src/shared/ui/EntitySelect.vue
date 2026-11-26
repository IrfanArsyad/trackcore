<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useLookups, type LookupKind } from '@/shared/session/lookups'
import SelectField from './SelectField.vue'

/** Select bound to a cached lookup list (devices, groups, calendars, …). */
const model = defineModel<string | null | undefined>()
const props = withDefaults(
  defineProps<{
    kind: LookupKind
    label: string
    required?: boolean
    error?: string
    hint?: string
    disabled?: boolean
    /** Text for the empty option; pass `false` to hide it. */
    placeholder?: string | false
    exclude?: string[]
    srOnlyLabel?: boolean
  }>(),
  { placeholder: undefined },
)
const { t } = useI18n()
const lookups = useLookups()
const failed = ref(false)

onMounted(async () => {
  try {
    await lookups.ensure(props.kind)
  } catch {
    failed.value = true
  }
})

const options = computed(() =>
  lookups
    .list<{ id: string; name?: string; description?: string }>(props.kind)
    .filter((x) => !props.exclude?.includes(x.id))
    .map((x) => ({ value: x.id, label: x.name || x.description || x.id }))
    .sort((a, b) => a.label.localeCompare(b.label)),
)
const placeholderText = computed(() => (props.placeholder === false ? undefined : (props.placeholder ?? t('common.none'))))
</script>

<template>
  <SelectField
    v-model="model"
    :label="label"
    :options="options"
    :required="required"
    :error="error ?? (failed ? t('errors.network') : undefined)"
    :hint="hint"
    :disabled="disabled"
    :placeholder="placeholderText"
    :sr-only-label="srOnlyLabel"
  />
</template>
