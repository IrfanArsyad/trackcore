<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, isApiError } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import AuthLayout from '../AuthLayout.vue'
import ErrorAlert from '../ErrorAlert.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'

/** First-run wizard: `POST /setup {setupToken,email,name,password,tenantName}`. */
const { t } = useI18n()
const session = useSession()
const router = useRouter()
const route = useRoute()

const form = reactive({
  setupToken: typeof route.query.token === 'string' ? route.query.token : '',
  tenantName: '',
  name: '',
  email: '',
  password: '',
  confirm: '',
})
const errors = ref<Record<string, string>>({})
const error = ref<unknown>(null)
const done = ref(false)
const loading = ref(false)

function validate(): boolean {
  const e: Record<string, string> = {}
  for (const k of ['setupToken', 'tenantName', 'name', 'email', 'password'] as const) if (!form[k].trim()) e[k] = t('validation.required')
  if (form.email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email)) e.email = t('validation.email')
  if (form.password && form.password.length < 8) e.password = t('validation.minLength', { min: 8 })
  if (form.password !== form.confirm) e.confirm = t('validation.passwordsMismatch')
  errors.value = e
  return !Object.keys(e).length
}

async function submit() {
  error.value = null
  if (!validate()) return
  loading.value = true
  try {
    await api.post('/setup', {
      setupToken: form.setupToken.trim(),
      email: form.email.trim(),
      name: form.name.trim(),
      password: form.password,
      tenantName: form.tenantName.trim(),
    })
    await session.loadServerInfo(true)
    await session.login(form.email.trim(), form.password)
    await router.replace('/fleet')
  } catch (e) {
    if (isApiError(e) && e.status === 409) {
      done.value = true
      await session.loadServerInfo(true)
    } else {
      error.value = e
      if (isApiError(e)) errors.value = { ...errors.value, ...e.fieldErrors }
    }
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <AuthLayout :title="t('auth.setupTitle')" :subtitle="t('auth.setupIntro')">
    <div v-if="done" class="space-y-4" role="status">
      <p class="text-[13px]">{{ t('auth.setupDone') }}</p>
      <RouterLink :to="{ name: 'login' }" class="inline-flex h-9 items-center rounded-md bg-primary px-3.5 text-[13px] font-medium text-on-primary">{{ t('auth.signIn') }}</RouterLink>
    </div>
    <form v-else class="space-y-4" novalidate data-testid="setup-form" @submit.prevent="submit">
      <ErrorAlert :error="error" />
      <TextField v-model="form.setupToken" :label="t('auth.setupToken')" required autocomplete="off" :error="errors.setupToken" name="setupToken" />
      <TextField v-model="form.tenantName" :label="t('auth.tenantName')" required autocomplete="organization" :error="errors.tenantName" name="tenantName" />
      <TextField v-model="form.name" :label="t('auth.name')" required autocomplete="name" :error="errors.name" name="name" />
      <TextField v-model="form.email" :label="t('auth.email')" type="email" required autocomplete="email" :error="errors.email" name="email" />
      <TextField v-model="form.password" :label="t('auth.password')" type="password" required autocomplete="new-password" :hint="t('auth.passwordHint')" :error="errors.password" name="password" />
      <TextField v-model="form.confirm" :label="t('auth.confirmPassword')" type="password" required autocomplete="new-password" :error="errors.confirm" name="confirm" />
      <Button type="submit" variant="primary" block :loading="loading">{{ t('auth.setupSubmit') }}</Button>
    </form>
  </AuthLayout>
</template>
