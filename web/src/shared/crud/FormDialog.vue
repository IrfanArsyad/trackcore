<script setup lang="ts">
import { computed, ref, useSlots, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { isApiError } from '@/shared/api/client'
import { errorDetail, errorMessage, errorRequestId } from '@/shared/composables/errors'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import FormRenderer from './FormRenderer.vue'
import { validateForm, type FieldDef, type FormModel } from './types'

/**
 * Create/edit dialog for schema-driven forms. Runs client validation, calls
 * `submit`, and maps API `validation_failed` details onto fields; other
 * errors are shown inline with their request id.
 */
const open = defineModel<boolean>('open', { default: false })
const props = withDefaults(
  defineProps<{
    title: string
    description?: string
    fields: FieldDef[]
    initial: FormModel
    mode?: 'create' | 'edit'
    readonly?: boolean
    size?: 'sm' | 'md' | 'lg' | 'xl'
    submitLabel?: string
    submit: (form: FormModel) => Promise<unknown>
  }>(),
  { mode: 'create', size: 'lg' },
)
const emit = defineEmits<{ saved: [result: unknown] }>()
defineSlots<{
  default?: (p: { form: FormModel; set: (k: string, v: unknown) => void }) => unknown
  footer?: () => unknown
  /** Content rendered right below the field `<key>` (e.g. `#field-uniqueId`). */
  [field: `field-${string}`]: ((p: { value: unknown; form: FormModel }) => unknown) | undefined
}>()
const slots = useSlots()
const fieldSlots = computed(() => Object.keys(slots).filter((n) => n.startsWith('field-')) as `field-${string}`[])
const { t } = useI18n()

const form = ref<FormModel>({ ...props.initial })
const errors = ref<Record<string, string>>({})
const formError = ref<unknown>(null)
const saving = ref(false)
/** Server field errors without a matching form field (e.g. `attributes.webhookSecret`). */
const otherFieldErrors = ref<{ field: string; message: string }[]>([])

watch(
  () => [open.value, props.initial] as const,
  ([o]) => {
    if (o) {
      // JSON round-trip: `initial` may hold reactive proxies, which structuredClone rejects.
      form.value = JSON.parse(JSON.stringify(props.initial ?? {})) as FormModel
      errors.value = {}
      formError.value = null
      otherFieldErrors.value = []
    }
  },
)

function set(k: string, v: unknown) {
  form.value = { ...form.value, [k]: v }
}

async function onSubmit() {
  if (props.readonly) return
  errors.value = validateForm(props.fields, form.value, t)
  if (Object.keys(errors.value).length) return
  saving.value = true
  formError.value = null
  otherFieldErrors.value = []
  try {
    const res = await props.submit(form.value)
    emit('saved', res)
    open.value = false
  } catch (e) {
    if (isApiError(e) && Object.keys(e.fieldErrors).length) {
      errors.value = { ...e.fieldErrors }
      const unknownFields = Object.keys(e.fieldErrors).filter((k) => !props.fields.some((f) => f.key === k))
      // map nested `attributes.x` onto a top-level `x` field when the form has one
      for (const k of unknownFields) {
        const short = k.split('.').pop() ?? k
        if (short !== k && props.fields.some((f) => f.key === short)) errors.value = { ...errors.value, [short]: e.fieldErrors[k] }
      }
      const rest = unknownFields.filter((k) => !props.fields.some((f) => f.key === (k.split('.').pop() ?? k)))
      otherFieldErrors.value = rest.map((k) => ({ field: k, message: e.fieldErrors[k] }))
      if (rest.length) formError.value = e
    } else {
      formError.value = e
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="title" :description="description" :size="size" persistent>
    <form id="tc-form-dialog" novalidate @submit.prevent="onSubmit">
      <div v-if="formError" class="mb-4 rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert" data-testid="form-error">
        <p>{{ errorMessage(formError) }}</p>
        <p v-if="errorDetail(formError)" class="mt-0.5 text-[12px] opacity-80">{{ errorDetail(formError) }}</p>
        <ul v-if="otherFieldErrors.length" class="mt-1 list-disc pl-4">
          <li v-for="fe in otherFieldErrors" :key="fe.field"><span class="font-mono text-[11px]">{{ fe.field }}</span>: {{ fe.message }}</li>
        </ul>
        <p v-if="errorRequestId(formError)" class="mt-0.5 font-mono text-[11px] opacity-80">{{ t('states.requestId', { id: errorRequestId(formError) }) }}</p>
      </div>
      <FormRenderer v-model="form" :fields="fields" :errors="errors" :mode="mode" :readonly="readonly">
        <slot :form="form" :set="set" />
        <template v-for="name in fieldSlots" :key="name" #[name]="p">
          <slot :name="name" v-bind="p" />
        </template>
      </FormRenderer>
      <button type="submit" class="hidden" tabindex="-1" aria-hidden="true" />
    </form>
    <template #footer>
      <slot name="footer" />
      <Button @click="open = false">{{ readonly ? t('common.close') : t('common.cancel') }}</Button>
      <Button v-if="!readonly" variant="primary" :loading="saving" data-testid="form-submit" @click="onSubmit">
        {{ submitLabel ?? t('common.save') }}
      </Button>
    </template>
  </Dialog>
</template>
