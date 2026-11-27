<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api, isApiError } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import AuthLayout from '../AuthLayout.vue'
import ErrorAlert from '../ErrorAlert.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'

/** `POST /register` (only when server info reports `registration: true`). */
const { t } = useI18n()
const session = useSession()
const router = useRouter()
const form = reactive({ name: '', email: '', password: '', confirm: '' })
const errors = ref<Record<string, string>>({})
const error = ref<unknown>(null)
const loading = ref(false)
const done = ref(false)

async function submit() {
  error.value = null
  const e: Record<string, string> = {}
  if (!form.name.trim()) e.name = t('validation.required')
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email)) e.email = t('validation.email')
  if (form.password.length < session.minPasswordLength) e.password = t('validation.minLength', { min: session.minPasswordLength })
  if (form.password !== form.confirm) e.confirm = t('validation.passwordsMismatch')
  errors.value = e
  if (Object.keys(e).length) return
  loading.value = true
  try {
    await api.post('/register', { name: form.name.trim(), email: form.email.trim(), password: form.password })
    try {
      await session.login(form.email.trim(), form.password)
      await router.replace('/fleet')
    } catch {
      done.value = true
    }
  } catch (err) {
    error.value = err
    if (isApiError(err)) errors.value = err.fieldErrors
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <AuthLayout :title="t('auth.registerTitle')">
    <p v-if="session.serverInfo && !session.serverInfo.registration" class="text-[13px]" role="status">{{ t('auth.registrationClosed') }}</p>
    <div v-else-if="done" role="status" class="text-[13px]">{{ t('auth.registerDone') }}</div>
    <form v-else class="space-y-4" novalidate @submit.prevent="submit">
      <ErrorAlert :error="error" />
      <TextField v-model="form.name" :label="t('auth.name')" autocomplete="name" required :error="errors.name" />
      <TextField v-model="form.email" :label="t('auth.email')" type="email" autocomplete="email" required :error="errors.email" />
      <TextField v-model="form.password" :label="t('auth.password')" type="password" autocomplete="new-password" required :hint="t('auth.passwordHint', { min: session.minPasswordLength })" :error="errors.password" />
      <TextField v-model="form.confirm" :label="t('auth.confirmPassword')" type="password" autocomplete="new-password" required :error="errors.confirm" />
      <Button type="submit" variant="primary" block :loading="loading">{{ t('auth.registerSubmit') }}</Button>
    </form>
    <p class="mt-5 text-center text-[13px] text-muted">
      {{ t('auth.haveAccount') }}
      <RouterLink :to="{ name: 'login' }" class="font-medium text-fg underline-offset-2 hover:underline">{{ t('auth.signIn') }}</RouterLink>
    </p>
  </AuthLayout>
</template>
