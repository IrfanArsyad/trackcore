<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ShieldCheck, ShieldOff } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import type { Account, SessionResponse } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import SettingsSection from './SettingsSection.vue'
import TotpEnrollForm from './TotpEnrollForm.vue'

/**
 * TOTP: enrolment via TotpEnrollForm (`POST`/`PUT /account/totp`, QR code +
 * manual secret); `DELETE /account/totp {code}` disables (a current one-time
 * code is required). Disabling is hidden when the server enforces 2FA
 * (`server/info.totpEnforce`; the server answers 403 anyway).
 */
const { t } = useI18n()
const session = useSession()
const enabled = computed(() => !!session.account?.totpEnabled)
const enforced = computed(() => !!session.serverInfo?.totpEnforce)
const busy = ref(false)

function setEnabled(v: boolean) {
  if (session.account) session.account = { ...(session.account as Account), totpEnabled: v }
}

function onEnabled(rotated: SessionResponse | null) {
  if (rotated) session.setSession(rotated)
  setEnabled(true)
  toast.success(t('account.totpEnabledToast'))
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
      <p v-if="enforced" class="text-[13px] text-muted" data-testid="totp-enforced">{{ t('account.totpEnforced') }}</p>
      <template v-else>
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
    </template>
    <TotpEnrollForm v-else @enabled="onEnabled" />
  </SettingsSection>
</template>
