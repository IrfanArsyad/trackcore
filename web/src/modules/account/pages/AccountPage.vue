<script setup lang="ts">
import ProfileCard from '../components/ProfileCard.vue'
import PreferencesCard from '../components/PreferencesCard.vue'
import PasswordCard from '../components/PasswordCard.vue'
import TotpCard from '../components/TotpCard.vue'
import TokensCard from '../components/TokensCard.vue'
import SessionsCard from '../components/SessionsCard.vue'
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="account-page">
    <ProfileCard />
    <PreferencesCard />
    <PasswordCard />
    <TotpCard />
    <TokensCard />
    <SessionsCard />
  </div>
</template>
