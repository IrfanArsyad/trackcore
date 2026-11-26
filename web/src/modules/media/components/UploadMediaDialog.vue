<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, isApiError } from '@/shared/api/client'
import type { MediaItem } from '@/shared/api/types'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import { toast } from '@/shared/composables/toast'
import { uid } from '@/shared/composables/dom'
import Dialog from '@/shared/ui/Dialog.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import Button from '@/shared/ui/Button.vue'
import { useFormat } from '@/shared/composables/useFormat'
import { acceptAttr, checkFile, fetchLimits, type MediaLimits } from '../limits'

/** `POST /media` (multipart: deviceId + file), pre-validated with `GET /media/limits`. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ deviceId?: string | null }>()
const emit = defineEmits<{ uploaded: [m: MediaItem] }>()
const { t } = useI18n()
const fileId = uid('media-file')
const device = ref<string | null>(null)
const file = ref<File | null>(null)
const errors = ref<Record<string, string>>({})
const error = ref<unknown>(null)
const saving = ref(false)
const fmt = useFormat()
const limits = ref<MediaLimits | null>(null)
const accept = computed(() => acceptAttr(limits.value))
const hint = computed(() =>
  limits.value?.maxFileBytes
    ? t('media.limitsHint', { max: fmt.bytes(limits.value.maxFileBytes), types: limits.value.extensions.join(', ') || '–' })
    : t('media.fileHint'),
)

function problemText(f: File): string | undefined {
  const p = checkFile(f, limits.value)
  if (!p) return undefined
  return p.kind === 'tooLarge' ? t('media.fileTooLarge', { max: fmt.bytes(p.max) }) : t('media.fileTypeNotAllowed', { types: p.allowed.join(', ') })
}

function onFile(e: Event) {
  file.value = (e.target as HTMLInputElement).files?.[0] ?? null
  const next = { ...errors.value }
  delete next.file
  const msg = file.value ? problemText(file.value) : undefined
  if (msg) next.file = msg
  errors.value = next
}

watch(open, (o) => {
  if (o) {
    device.value = props.deviceId ?? null
    file.value = null
    errors.value = {}
    error.value = null
    fetchLimits()
      .then((l) => (limits.value = l))
      .catch(() => (limits.value = null))
  }
})

async function submit() {
  errors.value = {}
  error.value = null
  if (!device.value) errors.value.deviceId = t('validation.required')
  if (!file.value) errors.value.file = t('validation.required')
  else {
    const msg = problemText(file.value)
    if (msg) errors.value.file = msg
  }
  if (Object.keys(errors.value).length) return
  saving.value = true
  try {
    const fd = new FormData()
    fd.append('deviceId', device.value!)
    fd.append('file', file.value!, file.value!.name)
    const m = await api.post<MediaItem>('/media', fd)
    toast.success(t('media.uploaded'))
    emit('uploaded', m)
    open.value = false
  } catch (e) {
    error.value = e
    if (isApiError(e)) errors.value = e.fieldErrors
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('media.uploadTitle')" size="md">
    <form class="space-y-4" novalidate @submit.prevent="submit">
      <p v-if="error && !Object.keys(errors).length" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">
        {{ errorMessage(error) }} <span v-if="errorRequestId(error)" class="font-mono text-[11px]">({{ errorRequestId(error) }})</span>
      </p>
      <EntitySelect v-model="device" kind="devices" :label="t('common.device')" required :placeholder="t('common.select')" :error="errors.deviceId" />
      <div>
        <label :for="fileId" class="tc-label">{{ t('media.file') }}<span class="text-danger" aria-hidden="true"> *</span></label>
        <input
          :id="fileId"
          type="file"
          :accept="accept"
          class="tc-input file:mr-3 file:rounded file:border-0 file:bg-bg-active file:px-2 file:py-1"
          :aria-invalid="errors.file ? 'true' : undefined"
          :aria-describedby="`${fileId}-hint`"
          @change="onFile"
        />
        <p v-if="errors.file" class="mt-1 text-xs text-danger" role="alert">{{ errors.file }}</p>
        <p :id="`${fileId}-hint`" class="mt-1 text-xs text-muted">{{ hint }}</p>
      </div>
    </form>
    <template #footer>
      <Button @click="open = false">{{ t('common.cancel') }}</Button>
      <Button variant="primary" :loading="saving" @click="submit">{{ t('media.upload') }}</Button>
    </template>
  </Dialog>
</template>
