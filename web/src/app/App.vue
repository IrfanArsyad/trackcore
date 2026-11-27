<script setup lang="ts">
import { onMounted } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { TooltipProvider } from 'reka-ui'
import { api } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import { usePreferences } from '@/shared/session/preferences'
import { toast } from '@/shared/composables/toast'
import Toaster from '@/shared/ui/Toaster.vue'
import ConfirmHost from '@/shared/ui/ConfirmHost.vue'

const router = useRouter()
const route = useRoute()
const session = useSession()
const { t } = useI18n()
usePreferences() // applies theme + locale

onMounted(() => {
  // Any 401 from a data request means the session ended (expired/revoked).
  api.onUnauthenticated = () => {
    if (!session.isAuthenticated) return
    session.markExpired()
    toast.warning(t('app.sessionExpired'))
    void router.push({ name: 'login', query: { redirect: route.fullPath } })
  }
  // security.totpEnforce: a restricted session gets 403 totp_setup_required
  // everywhere except enrolment; route it to the enrolment page.
  api.onTotpSetupRequired = () => {
    if (!session.isAuthenticated) return
    session.totpSetupRequired = true
    if (route.name !== 'totp-enroll') void router.push({ name: 'totp-enroll' })
  }
})
</script>

<template>
  <TooltipProvider :delay-duration="400">
    <RouterView />
    <Toaster />
    <ConfirmHost />
  </TooltipProvider>
</template>
