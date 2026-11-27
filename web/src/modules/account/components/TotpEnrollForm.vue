<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, isApiError } from '@/shared/api/client'
import type { SessionResponse } from '@/shared/api/types'
import { normalizeSession } from '@/shared/session/session'
import { errorMessage } from '@/shared/composables/errors'
import { toast } from '@/shared/composables/toast'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import CopyField from './CopyField.vue'

/**
 * TOTP enrolment shared by the account page and the enforced enrolment page:
 * `POST /account/totp` → `{secret, url, qrCode}` (qrCode = PNG data URI rendered
 * by the server; secret and otpauth URI stay the manual fallback), then
 * `PUT /account/totp {code}` enables it and rotates the session.
 */
const props = withDefaults(defineProps<{ autoStart?: boolean; cancellable?: boolean }>(), { autoStart: false, cancellable: true })
const emit = defineEmits<{ enabled: [session: SessionResponse | null] }>()
const { t } = useI18n()

const setup = ref<{ secret: string; uri: string; qr: string } | null>(null)
const code = ref('')
const codeError = ref<string | undefined>()
const busy = ref(false)

async function start() {
  busy.value = true
  try {
    const res = await api.post<{ secret?: string; url?: string; qrCode?: string }>('/account/totp')
    const qr = typeof res?.qrCode === 'string' && res.qrCode.startsWith('data:image/png;base64,') ? res.qrCode : ''
    setup.value = { secret: res?.secret ?? '', uri: res?.url ?? '', qr }
    code.value = ''
  } catch (e) {
    toast.fromError(e)
  } finally {
    busy.value = false
  }
}

async function enable() {
  codeError.value = undefined
  if (!/^\d{6,8}$/.test(code.value.trim())) {
    codeError.value = t('validation.required')
    return
  }
  busy.value = true
  try {
    const res = await api.put<unknown>('/account/totp', { code: code.value.trim() })
    setup.value = null
    emit('enabled', normalizeSession(res))
  } catch (e) {
    codeError.value = isApiError(e) ? e.fieldErrors.code : undefined
    if (!codeError.value && isApiError(e) && e.code === 'conflict') codeError.value = errorMessage(e)
    if (!codeError.value) toast.fromError(e)
  } finally {
    busy.value = false
  }
}

if (props.autoStart) void start()
</script>

<template>
  <Button v-if="!setup" size="sm" :loading="busy" data-testid="totp-setup" @click="start">{{ t('account.totpSetup') }}</Button>
  <form v-else class="space-y-3" novalidate data-testid="totp-enroll-form" @submit.prevent="enable">
    <p class="text-[13px] text-muted">{{ setup.qr ? t('account.totpScanQr') : t('account.totpScan') }}</p>
    <img
      v-if="setup.qr"
      :src="setup.qr"
      :alt="t('account.totpQrAlt')"
      width="200"
      height="200"
      class="size-[200px] rounded-md border border-border bg-white p-2 [image-rendering:pixelated]"
      data-testid="totp-qr"
    />
    <details class="text-[13px]" :open="!setup.qr">
      <summary class="cursor-pointer text-muted">{{ t('account.totpManual') }}</summary>
      <div class="mt-2 space-y-2">
        <CopyField :label="t('account.totpSecret')" :value="setup.secret" />
        <CopyField v-if="setup.uri" :label="t('account.totpUri')" :value="setup.uri" />
      </div>
    </details>
    <div class="flex flex-wrap items-end gap-2">
      <TextField v-model="code" class="w-48" :label="t('account.totpCode')" inputmode="numeric" autocomplete="one-time-code" maxlength="8" :error="codeError" name="totp-code" />
      <Button type="submit" variant="primary" :loading="busy" data-testid="totp-enable">{{ t('account.totpEnable') }}</Button>
      <Button v-if="cancellable" @click="setup = null">{{ t('common.cancel') }}</Button>
    </div>
  </form>
</template>
