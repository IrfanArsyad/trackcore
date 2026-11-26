<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { KeyRound } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import AuthLayout from '../AuthLayout.vue'
import ErrorAlert from '../ErrorAlert.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'

const { t } = useI18n()
const session = useSession()
const route = useRoute()
const router = useRouter()

const email = ref('')
const password = ref('')
const totp = ref('')
const step = ref<'credentials' | 'totp'>('credentials')
const loading = ref(false)
const error = ref<unknown>(null)
const errorText = ref<string | undefined>()
const fieldErrors = ref<Record<string, string>>({})

const info = computed(() => session.serverInfo)
const oidc = computed(() => !!info.value?.oidcEnabled)
const passwordAllowed = computed(() => !(info.value?.oidcEnabled && info.value?.oidcForce))
const oidcError = computed(() => (typeof route.query.error === 'string' ? t('auth.oidcError', { error: route.query.error }) : undefined))
const oidcHref = computed(() => api.url('/session/oidc/login', typeof route.query.redirect === 'string' ? { redirect: route.query.redirect } : undefined))

async function submit() {
  error.value = null
  errorText.value = undefined
  fieldErrors.value = {}
  if (step.value === 'credentials') {
    if (!email.value) fieldErrors.value.email = t('validation.required')
    if (!password.value) fieldErrors.value.password = t('validation.required')
  } else if (!/^\d{6,8}$/.test(totp.value.trim())) {
    fieldErrors.value.totp = t('validation.required')
  }
  if (Object.keys(fieldErrors.value).length) return
  loading.value = true
  try {
    const res = await session.login(email.value.trim(), password.value, step.value === 'totp' ? totp.value.trim() : undefined)
    if (res === 'totp') {
      step.value = 'totp'
      await nextTick()
      document.getElementById('totp-code')?.focus()
      return
    }
    const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') && !route.query.redirect.startsWith('//') ? route.query.redirect : '/fleet'
    await router.replace(redirect)
  } catch (e) {
    error.value = e
    if (isApiError(e) && (e.status === 401 || e.code === 'unauthenticated' || e.code === 'invalid_credentials')) errorText.value = t('auth.invalidCredentials')
    else if (isApiError(e) && e.isNetwork) errorText.value = t('auth.serverUnavailable')
  } finally {
    loading.value = false
  }
}

function back() {
  step.value = 'credentials'
  totp.value = ''
  error.value = null
  errorText.value = undefined
}
</script>

<template>
  <AuthLayout :title="step === 'totp' ? t('auth.totpTitle') : t('auth.signIn')" :subtitle="step === 'totp' ? t('auth.totpHint') : undefined">
    <div v-if="session.expired && step === 'credentials'" class="mb-4 rounded-lg border border-border bg-warning-soft px-3 py-2 text-[13px] text-warning" role="status">
      {{ t('auth.sessionExpired') }}
    </div>
    <ErrorAlert v-if="oidcError" :error="null" :message="oidcError" />
    <ErrorAlert :error="error" :message="errorText" />
    <ErrorAlert v-if="session.serverInfoError && !error" :error="session.serverInfoError" :message="t('auth.serverUnavailable')" />

    <form v-if="passwordAllowed" class="space-y-4" novalidate data-testid="login-form" @submit.prevent="submit">
      <template v-if="step === 'credentials'">
        <TextField v-model="email" :label="t('auth.email')" type="email" autocomplete="username" required :error="fieldErrors.email" inputmode="email" name="email" />
        <TextField v-model="password" :label="t('auth.password')" type="password" autocomplete="current-password" required :error="fieldErrors.password" name="password" />
      </template>
      <TextField
        v-else
        id="totp-code"
        v-model="totp"
        :label="t('auth.totpCode')"
        autocomplete="one-time-code"
        inputmode="numeric"
        required
        maxlength="8"
        :error="fieldErrors.totp"
        name="totp"
      />
      <Button type="submit" variant="primary" block :loading="loading" data-testid="login-submit">
        {{ step === 'totp' ? t('auth.verify') : loading ? t('auth.signingIn') : t('auth.signIn') }}
      </Button>
      <div class="flex items-center justify-between text-[13px]">
        <button v-if="step === 'totp'" type="button" class="text-muted underline-offset-2 hover:underline" @click="back">{{ t('common.back') }}</button>
        <RouterLink v-else :to="{ name: 'reset-password' }" class="text-muted underline-offset-2 hover:underline">{{ t('auth.forgot') }}</RouterLink>
      </div>
    </form>

    <template v-if="oidc">
      <div v-if="passwordAllowed" class="my-4 flex items-center gap-3 text-xs text-muted">
        <span class="h-px flex-1 bg-border" />{{ t('auth.or') }}<span class="h-px flex-1 bg-border" />
      </div>
      <a :href="oidcHref" class="inline-flex h-9 w-full items-center justify-center gap-2 rounded-md border border-border text-[13px] font-medium hover:bg-bg-hover" data-testid="oidc-login">
        <KeyRound class="size-4" aria-hidden="true" />{{ t('auth.signInSso') }}
      </a>
    </template>

    <p v-if="info?.registration && step === 'credentials'" class="mt-5 text-center text-[13px] text-muted">
      {{ t('auth.noAccount') }}
      <RouterLink :to="{ name: 'register' }" class="font-medium text-fg underline-offset-2 hover:underline">{{ t('auth.createAccount') }}</RouterLink>
    </p>
  </AuthLayout>
</template>
