<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, isApiError } from '@/shared/api/client'
import type { Account } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import SettingsSection from './SettingsSection.vue'

const { t } = useI18n()
const session = useSession()
const name = ref('')
const phone = ref('')
const errors = ref<Record<string, string>>({})
const saving = ref(false)

watch(
  () => session.account,
  (a) => {
    name.value = a?.name ?? session.principal?.name ?? ''
    phone.value = a?.phone ?? ''
  },
  { immediate: true },
)

async function save() {
  errors.value = {}
  if (!name.value.trim()) {
    errors.value.name = t('validation.required')
    return
  }
  saving.value = true
  try {
    // PUT /account is a partial update: only send the profile fields.
    const body = { name: name.value.trim(), phone: phone.value.trim() }
    const saved = await api.put<Account>('/account', body)
    session.account = saved && typeof saved === 'object' ? saved : { ...(session.account as Account), ...body }
    toast.success(t('common.saved'))
  } catch (e) {
    if (isApiError(e)) errors.value = e.fieldErrors
    toast.fromError(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <SettingsSection :title="t('account.profile')" :description="t('account.profileHint')" heading-id="acc-profile">
    <form class="grid gap-4 md:grid-cols-2" novalidate @submit.prevent="save">
      <TextField v-model="name" :label="t('common.name')" required autocomplete="name" :error="errors.name" />
      <TextField v-model="phone" :label="t('common.phone')" type="tel" autocomplete="tel" :error="errors.phone" />
      <TextField
        class="md:col-span-2"
        :model-value="session.account?.email ?? session.principal?.email ?? ''"
        :label="t('common.email')"
        readonly
        :hint="t('account.emailReadonly')"
      />
      <div class="md:col-span-2">
        <Button type="submit" variant="primary" :loading="saving" data-testid="profile-save">{{ t('common.save') }}</Button>
      </div>
    </form>
  </SettingsSection>
</template>
