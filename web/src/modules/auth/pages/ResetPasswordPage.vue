<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, isApiError } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import AuthLayout from '../AuthLayout.vue'
import ErrorAlert from '../ErrorAlert.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'

/** `POST /password/reset {email}` (always 202) and `POST /password/update {token,password}`. */
const { t } = useI18n()
const route = useRoute()
const session = useSession()
void session.loadServerInfo()
const token = computed(() => (typeof route.query.token === 'string' ? route.query.token : ''))

const email = ref('')
const password = ref('')
const confirm = ref('')
const errors = ref<Record<string, string>>({})
const error = ref<unknown>(null)
const loading = ref(false)
const done = ref(false)

async function submit() {
  error.value = null
  errors.value = {}
  if (token.value) {
    if (password.value.length < session.minPasswordLength) errors.value.password = t('validation.minLength', { min: session.minPasswordLength })
    if (password.value !== confirm.value) errors.value.confirm = t('validation.passwordsMismatch')
  } else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.value)) {
    errors.value.email = t('validation.email')
  }
  if (Object.keys(errors.value).length) return
  loading.value = true
  try {
    if (token.value) await api.post('/password/update', { token: token.value, password: password.value })
    else await api.post('/password/reset', { email: email.value.trim() })
    done.value = true
  } catch (e) {
    error.value = e
    if (isApiError(e)) errors.value = e.fieldErrors
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <AuthLayout :title="token ? t('auth.updateTitle') : t('auth.resetTitle')" :subtitle="token ? undefined : t('auth.resetIntro')">
    <div v-if="done" class="space-y-4" role="status" data-testid="reset-done">
      <p class="text-[13px]">{{ token ? t('auth.updateDone') : t('auth.resetSent') }}</p>
    </div>
    <form v-else class="space-y-4" novalidate @submit.prevent="submit">
      <ErrorAlert :error="error" />
      <template v-if="token">
        <TextField v-model="password" :label="t('auth.newPassword')" type="password" autocomplete="new-password" required :hint="t('auth.passwordHint', { min: session.minPasswordLength })" :error="errors.password" />
        <TextField v-model="confirm" :label="t('auth.confirmPassword')" type="password" autocomplete="new-password" required :error="errors.confirm" />
      </template>
      <TextField v-else v-model="email" :label="t('auth.email')" type="email" autocomplete="email" required :error="errors.email" />
      <Button type="submit" variant="primary" block :loading="loading">{{ token ? t('auth.updateSubmit') : t('auth.resetSend') }}</Button>
    </form>
    <p class="mt-5 text-center text-[13px]">
      <RouterLink :to="{ name: 'login' }" class="text-muted underline-offset-2 hover:underline">{{ t('auth.backToSignIn') }}</RouterLink>
    </p>
  </AuthLayout>
</template>
