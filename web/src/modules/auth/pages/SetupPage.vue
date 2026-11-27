<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, isApiError } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import AuthLayout from '../AuthLayout.vue'
import ErrorAlert from '../ErrorAlert.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'

/**
 * First-run wizard: `POST /setup {setupToken,email,name,password,tenantName}`.
 * Shows an "already set up" state as soon as `GET /server/info` reports
 * `setupRequired: false` (also for anonymous visitors), not only after a 409.
 */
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
const conflict = ref(false)
// set while this page completes setup itself (no "already set up" flash)
const completing = ref(false)
const done = computed(() => conflict.value || (!completing.value && session.serverInfo?.setupRequired === false))
const loading = ref(false)

function validate(): boolean {
  const e: Record<string, string> = {}
  for (const k of ['setupToken', 'tenantName', 'name', 'email', 'password'] as const) if (!form[k].trim()) e[k] = t('validation.required')
  if (form.email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email)) e.email = t('validation.email')
  if (form.password && form.password.length < session.minPasswordLength) e.password = t('validation.minLength', { min: session.minPasswordLength })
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
    completing.value = true
    await session.loadServerInfo(true)
    await session.login(form.email.trim(), form.password)
    await router.replace('/fleet')
  } catch (e) {
    if (isApiError(e) && e.status === 409) {
      conflict.value = true
      await session.loadServerInfo(true)
    } else {
      error.value = e
      if (isApiError(e)) errors.value = { ...errors.value, ...e.fieldErrors }
    }
  } finally {
    loading.value = false
  }
}
onMounted(() => {
  // fresh state: another administrator may have completed setup meanwhile
  void session.loadServerInfo(true)
})
</script>

<template>
  <AuthLayout :title="done ? t('auth.setupDoneTitle') : t('auth.setupTitle')" :subtitle="done ? undefined : t('auth.setupIntro')">
    <div v-if="done" class="space-y-4" role="status" data-testid="setup-done">
      <p class="text-[13px]">{{ t('auth.setupDone') }}</p>
      <RouterLink :to="{ name: 'login' }" class="inline-flex h-8 items-center rounded-md bg-primary px-3.5 text-[13px] font-medium text-on-primary">{{ t('auth.signIn') }}</RouterLink>
    </div>
    <form v-else class="space-y-4" novalidate data-testid="setup-form" @submit.prevent="submit">
      <ErrorAlert :error="error" />
      <TextField v-model="form.setupToken" :label="t('auth.setupToken')" required autocomplete="off" :hint="t('auth.setupTokenHint')" :error="errors.setupToken" name="setupToken" />
      <TextField v-model="form.tenantName" :label="t('auth.tenantName')" required autocomplete="organization" :error="errors.tenantName" name="tenantName" />
      <TextField v-model="form.name" :label="t('auth.name')" required autocomplete="name" :error="errors.name" name="name" />
      <TextField v-model="form.email" :label="t('auth.email')" type="email" required autocomplete="email" :error="errors.email" name="email" />
      <TextField v-model="form.password" :label="t('auth.password')" type="password" required autocomplete="new-password" :hint="t('auth.passwordHint', { min: session.minPasswordLength })" :error="errors.password" name="password" />
      <TextField v-model="form.confirm" :label="t('auth.confirmPassword')" type="password" required autocomplete="new-password" :error="errors.confirm" name="confirm" />
      <Button type="submit" variant="primary" block :loading="loading">{{ t('auth.setupSubmit') }}</Button>
    </form>
  </AuthLayout>
</template>
