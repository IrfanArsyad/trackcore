<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, isApiError } from '@/shared/api/client'
import type { Share } from '@/shared/api/types'
import { usePreferences } from '@/shared/session/preferences'
import { useLookups } from '@/shared/session/lookups'
import { localInputToIso } from '@/shared/format/time'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import { toast } from '@/shared/composables/toast'
import Dialog from '@/shared/ui/Dialog.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import CopyField from '@/modules/account/components/CopyField.vue'
import { EXPIRY_PRESETS, expiryFromPreset, normalizeShare, shareBody, shareUrl, type ExpiryPreset, type ShareRecord } from '../shareUrl'

/**
 * Create an expiring public share link
 * (`POST /shares {name?, deviceIds[], groupIds[], expiresAt}` → share + `token` + `url`, shown once).
 * Interface: v-model:open, props deviceId?, groupId?, name?, emits created(share).
 */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ deviceId?: string; groupId?: string; name?: string }>()
const emit = defineEmits<{ created: [share: Share] }>()
const { t } = useI18n()
const prefs = usePreferences()
const lookups = useLookups()

const target = ref<'device' | 'group'>('device')
const targetId = ref<string | null>(null)
const preset = ref<ExpiryPreset>('24h')
const custom = ref('')
const errors = ref<Record<string, string>>({})
const error = ref<unknown>(null)
const saving = ref(false)
const created = ref<ShareRecord | null>(null)
const label = ref('')
const fixed = computed(() => !!(props.deviceId || props.groupId))
const fixedName = computed(() => props.name || (props.deviceId ? lookups.name('devices', props.deviceId) : lookups.name('groups', props.groupId)) || '')
const link = computed(() => (created.value ? shareUrl(created.value) : null))

watch(open, (o) => {
  if (!o) return
  target.value = props.groupId ? 'group' : 'device'
  targetId.value = props.deviceId ?? props.groupId ?? null
  preset.value = '24h'
  custom.value = ''
  label.value = props.name ?? ''
  errors.value = {}
  error.value = null
  created.value = null
})
watch(target, () => {
  if (!fixed.value) targetId.value = null
})

const targetOptions = computed(() => [
  { value: 'device', label: t('sharing.targetDevice') },
  { value: 'group', label: t('sharing.targetGroup') },
])
const presetOptions = computed(() => EXPIRY_PRESETS.map((p) => ({ value: p, label: t(`sharing.expiryPresets.${p}`) })))

async function submit() {
  errors.value = {}
  error.value = null
  if (!targetId.value) errors.value.target = t('validation.required')
  let expiresAt = ''
  if (preset.value === 'custom') {
    if (!custom.value) errors.value.expiresAt = t('validation.required')
    else {
      expiresAt = localInputToIso(custom.value, prefs.timeZone)
      if (Date.parse(expiresAt) <= Date.now()) errors.value.expiresAt = t('sharing.expiryPast')
    }
  } else {
    expiresAt = expiryFromPreset(preset.value)
  }
  if (Object.keys(errors.value).length) return
  saving.value = true
  try {
    const id = targetId.value as string
    const body = shareBody(target.value === 'device' ? { name: label.value, deviceIds: [id], expiresAt } : { name: label.value, groupIds: [id], expiresAt })
    const share = normalizeShare(await api.post<unknown>('/shares', body))
    created.value = share
    toast.success(t('sharing.created'))
    emit('created', share as unknown as Share)
  } catch (e) {
    error.value = e
    if (isApiError(e)) {
      const fe = e.fieldErrors
      errors.value = { ...fe, target: fe.deviceIds ?? fe.groupIds ?? fe.target ?? '' }
      if (!errors.value.target) delete errors.value.target
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="fixedName ? `${t('sharing.createTitle')}: ${fixedName}` : t('sharing.createTitle')" size="md">
    <div v-if="created" class="space-y-3" data-testid="share-created">
      <template v-if="link">
        <CopyField :label="t('sharing.link')" :value="link" testid="share-link" />
        <p class="text-xs text-muted">{{ t('sharing.linkHint') }}</p>
      </template>
      <p v-else class="text-[13px] text-warning" role="status">{{ t('sharing.noLink') }}</p>
    </div>
    <form v-else class="space-y-4" novalidate @submit.prevent="submit">
      <div v-if="error && !Object.keys(errors).length" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">
        {{ errorMessage(error) }} <span v-if="errorRequestId(error)" class="font-mono text-[11px]">({{ errorRequestId(error) }})</span>
      </div>
      <template v-if="!fixed">
        <SelectField v-model="target" :label="t('sharing.target')" :options="targetOptions" />
        <EntitySelect :key="target" v-model="targetId" :kind="target === 'device' ? 'devices' : 'groups'" :label="target === 'device' ? t('common.device') : t('common.group')" required :placeholder="t('common.select')" :error="errors.target ?? errors.deviceId ?? errors.groupId" />
      </template>
      <TextField v-model="label" :label="t('sharing.name')" :hint="t('sharing.nameHint')" maxlength="200" autocomplete="off" :error="errors.name" />
      <SelectField v-model="preset" :label="t('sharing.expiry')" :options="presetOptions" />
      <TextField v-if="preset === 'custom'" v-model="custom" type="datetime-local" :label="t('sharing.expiresAt')" required :error="errors.expiresAt" />
      <p v-else-if="errors.expiresAt" class="text-xs text-danger" role="alert">{{ errors.expiresAt }}</p>
    </form>
    <template #footer>
      <Button @click="open = false">{{ created ? t('common.close') : t('common.cancel') }}</Button>
      <Button v-if="!created" variant="primary" :loading="saving" data-testid="share-submit" @click="submit">{{ t('sharing.create') }}</Button>
    </template>
  </Dialog>
</template>
