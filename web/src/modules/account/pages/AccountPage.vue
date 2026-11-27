<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Tabs from '@/shared/ui/Tabs.vue'
import ProfileCard from '../components/ProfileCard.vue'
import PreferencesCard from '../components/PreferencesCard.vue'
import PasswordCard from '../components/PasswordCard.vue'
import TotpCard from '../components/TotpCard.vue'
import TokensCard from '../components/TokensCard.vue'
import SessionsCard from '../components/SessionsCard.vue'

/**
 * Account settings split into tabs (one topic per view instead of one long
 * scroll). The open tab is kept in `?tab=` so links, reloads and the back
 * button land on the same section.
 */
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const TABS = ['profile', 'preferences', 'security', 'tokens', 'sessions'] as const
type Tab = (typeof TABS)[number]

const tabs = computed(() => [
  { value: 'profile', label: t('account.profile') },
  { value: 'preferences', label: t('account.preferences') },
  { value: 'security', label: t('account.security') },
  { value: 'tokens', label: t('account.tokens') },
  { value: 'sessions', label: t('account.sessions') },
])

const tab = computed<string>({
  get: () => {
    const q = route.query.tab
    return typeof q === 'string' && (TABS as readonly string[]).includes(q) ? q : 'profile'
  },
  set: (v) => {
    void router.replace({ query: { ...route.query, tab: v === 'profile' ? undefined : (v as Tab) } })
  },
})
</script>

<template>
  <div data-testid="account-page">
    <Tabs v-model="tab" :tabs="tabs" :label="t('account.sections')">
      <template #profile><ProfileCard /></template>
      <template #preferences><PreferencesCard /></template>
      <template #security>
        <div class="flex flex-col gap-4">
          <PasswordCard />
          <TotpCard />
        </div>
      </template>
      <template #tokens><TokensCard /></template>
      <template #sessions><SessionsCard /></template>
    </Tabs>
  </div>
</template>
