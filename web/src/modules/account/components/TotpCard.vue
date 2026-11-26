<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ShieldCheck, ShieldOff } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import type { Account } from '@/shared/api/types'
import { normalizeSession, useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import SettingsSection from './SettingsSection.vue'
import CopyField from './CopyField.vue'

/**
 * TOTP: `POST /account/totp` → `{secret, url}` (otpauth URI); `PUT /account/totp {code}`
 * enables and rotates the session (`{user, csrfToken, ...}`); `DELETE /account/totp {code}`
 * disables (a current one-time code is required).
 */
const { t } = useI18n()
const session = useSession()
const enabled = computed(() => !!session.account?.totpEnabled)
const setup = ref<{ secret: string; uri: string } | null>(null)
const code = ref('')
const codeError = ref<string | undefined>()
const busy = ref(false)

async function start() {
  busy.value = true
  try {
    const res = await api.post<{ secret?: string; url?: string }>('/account/totp')
    setup.value = { secret: res?.secret ?? '', uri: res?.url ?? '' }
    code.value = ''
  } catch (e) {
    toast.fromError(e)
  } finally {
    busy.value = false
  }
}

function setEnabled(v: boolean) {
  if (session.account) session.account = { ...(session.account as Account), totpEnabled: v }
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
    const rotated = normalizeSession(res)
    if (rotated) session.setSession(rotated)
    setEnabled(true)
    setup.value = null
    toast.success(t('account.totpEnabledToast'))
  } catch (e) {
    codeError.value = isApiError(e) ? e.fieldErrors.code : undefined
    if (!codeError.value) toast.fromError(e)
  } finally {
    busy.value = false
  }
}

const disabling = ref(false)
const disableCode = ref('')
const disableError = ref<string | undefined>()

async function disable() {
  disableError.value = undefined
  if (!/^\d{6,8}$/.test(disableCode.value.trim())) {
    disableError.value = t('validation.required')
    return
  }
  busy.value = true
  try {
    await api.delete('/account/totp', { body: { code: disableCode.value.trim() } })
    setEnabled(false)
    disabling.value = false
    disableCode.value = ''
    toast.success(t('account.totpDisabledToast'))
  } catch (e) {
    disableError.value = isApiError(e) ? e.fieldErrors.code : undefined
    if (!disableError.value) toast.fromError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <SettingsSection :title="t('account.totp')" :description="t('account.totpHint')" heading-id="acc-totp">
    <p class="mb-3 flex items-center gap-2 text-[13px]" role="status">
      <component :is="enabled ? ShieldCheck : ShieldOff" class="size-4" :class="enabled ? 'text-success' : 'text-muted'" aria-hidden="true" />
      {{ enabled ? t('account.totpEnabled') : t('account.totpDisabled') }}
    </p>
    <template v-if="enabled">
      <Button v-if="!disabling" variant="danger" size="sm" data-testid="totp-disable" @click="disabling = true">{{ t('account.totpDisable') }}</Button>
      <form v-else class="space-y-3" novalidate @submit.prevent="disable">
        <p class="text-[13px] text-muted">{{ t('account.totpDisableConfirm') }}</p>
        <div class="flex flex-wrap items-end gap-2">
          <TextField v-model="disableCode" class="w-48" :label="t('account.totpCode')" inputmode="numeric" autocomplete="one-time-code" maxlength="8" :error="disableError" />
          <Button type="submit" variant="danger" :loading="busy">{{ t('account.totpDisable') }}</Button>
          <Button @click="disabling = false">{{ t('common.cancel') }}</Button>
        </div>
      </form>
    </template>
    <template v-else>
      <Button v-if="!setup" size="sm" :loading="busy" data-testid="totp-setup" @click="start">{{ t('account.totpSetup') }}</Button>
      <form v-else class="space-y-3" novalidate @submit.prevent="enable">
        <p class="text-[13px] text-muted">{{ t('account.totpScan') }}</p>
        <CopyField :label="t('account.totpSecret')" :value="setup.secret" />
        <CopyField v-if="setup.uri" :label="t('account.totpUri')" :value="setup.uri" />
        <div class="flex flex-wrap items-end gap-2">
          <TextField v-model="code" class="w-48" :label="t('account.totpCode')" inputmode="numeric" autocomplete="one-time-code" maxlength="8" :error="codeError" />
          <Button type="submit" variant="primary" :loading="busy">{{ t('account.totpEnable') }}</Button>
          <Button @click="setup = null">{{ t('common.cancel') }}</Button>
        </div>
      </form>
    </template>
  </SettingsSection>
</template>
