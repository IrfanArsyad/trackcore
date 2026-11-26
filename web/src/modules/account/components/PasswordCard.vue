<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { computed } from 'vue'
import { api, isApiError } from '@/shared/api/client'
import { normalizeSession, useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import SettingsSection from './SettingsSection.vue'

/**
 * `PUT /account/password {currentPassword, newPassword}` → `{user, csrfToken, ...}`.
 * The server rotates the session (other sessions are revoked), so the new
 * CSRF token is installed from the response.
 */
const { t } = useI18n()
const session = useSession()
const minLength = computed(() => {
  const n = (session.serverInfo as { passwordMinLength?: number } | null)?.passwordMinLength
  return typeof n === 'number' && n > 0 ? n : 8
})
const form = reactive({ currentPassword: '', password: '', confirm: '' })
const errors = ref<Record<string, string>>({})
const saving = ref(false)

async function submit() {
  const e: Record<string, string> = {}
  if (!form.currentPassword) e.currentPassword = t('validation.required')
  if (form.password.length < minLength.value) e.password = t('validation.minLength', { min: minLength.value })
  if (form.password !== form.confirm) e.confirm = t('validation.passwordsMismatch')
  errors.value = e
  if (Object.keys(e).length) return
  saving.value = true
  try {
    const res = await api.put<unknown>('/account/password', { currentPassword: form.currentPassword, newPassword: form.password })
    const rotated = normalizeSession(res)
    if (rotated) session.setSession(rotated)
    form.currentPassword = form.password = form.confirm = ''
    toast.success(t('account.passwordChanged'))
  } catch (err) {
    if (isApiError(err)) {
      const fe = err.fieldErrors
      errors.value = { currentPassword: fe.currentPassword ?? '', password: fe.newPassword ?? fe.password ?? '' }
    }
    toast.fromError(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <SettingsSection :title="t('account.password')" :description="t('account.passwordHint', { min: minLength })" heading-id="acc-password">
    <form class="grid gap-4 md:grid-cols-3" novalidate @submit.prevent="submit">
      <input type="text" name="username" autocomplete="username" class="hidden" aria-hidden="true" tabindex="-1" />
      <TextField v-model="form.currentPassword" :label="t('account.currentPassword')" type="password" autocomplete="current-password" required :error="errors.currentPassword" />
      <TextField v-model="form.password" :label="t('account.newPassword')" type="password" autocomplete="new-password" required :error="errors.password" />
      <TextField v-model="form.confirm" :label="t('account.confirmPassword')" type="password" autocomplete="new-password" required :error="errors.confirm" />
      <div class="md:col-span-3">
        <Button type="submit" :loading="saving">{{ t('account.changePassword') }}</Button>
      </div>
    </form>
  </SettingsSection>
</template>
