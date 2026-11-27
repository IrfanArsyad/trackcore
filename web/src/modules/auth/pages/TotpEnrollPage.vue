<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { SessionResponse } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import TotpEnrollForm from '@/modules/account/components/TotpEnrollForm.vue'
import AuthLayout from '../AuthLayout.vue'

/**
 * Mandatory TOTP enrolment (security.totpEnforce). The server restricts the
 * session to `/session` and `/account/totp` (403 `totp_setup_required`
 * elsewhere); the router guard keeps the user here until enrolment rotates
 * the session into a normal one.
 */
const { t } = useI18n()
const session = useSession()
const router = useRouter()

async function onEnabled(rotated: SessionResponse | null) {
  if (rotated) session.setSession({ ...rotated, totpSetupRequired: false })
  else await session.restore()
  session.totpSetupRequired = false
  await session.loadAccount()
  toast.success(t('account.totpEnabledToast'))
  await router.replace('/fleet')
}

async function signOut() {
  await session.logout()
  await router.replace({ name: 'login' })
}
</script>

<template>
  <AuthLayout :title="t('auth.totpSetupTitle')" :subtitle="t('auth.totpSetupIntro')">
    <div class="space-y-4" data-testid="totp-enroll-page">
      <TotpEnrollForm auto-start :cancellable="false" @enabled="onEnabled" />
      <p class="text-center text-[13px]">
        <button type="button" class="text-muted underline-offset-2 hover:underline" data-testid="totp-enroll-signout" @click="signOut">{{ t('auth.signOut') }}</button>
      </p>
    </div>
  </AuthLayout>
</template>
