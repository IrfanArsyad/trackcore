<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useSession } from '@/shared/session/session'
import { SUPPORTED_LOCALES } from '@/shared/i18n'

/** Centered card layout for login / setup / reset / register. */
defineProps<{ title: string; subtitle?: string }>()
const { t } = useI18n()
const session = useSession()

function setLanguage(l: string) {
  void session.updatePreferences({ language: l })
}
</script>

<template>
  <div class="tc-scroll flex min-h-dvh flex-col items-center overflow-y-auto bg-bg px-4 py-10">
    <main id="main" class="w-full max-w-[400px]">
      <div class="mb-6 flex items-center gap-2 text-xl font-bold">
        <svg viewBox="0 0 32 32" class="size-8" aria-hidden="true"><circle cx="16" cy="16" r="15" fill="var(--tc-primary)" /><path d="M10 22 16 8l6 14-6-3.5z" fill="#202124" /></svg>
        {{ t('app.name') }}
      </div>
      <div class="tc-card p-6 shadow-sm">
        <h1 id="page-title" class="text-xl font-semibold">{{ title }}</h1>
        <p v-if="subtitle" class="mt-1 text-[13px] text-muted">{{ subtitle }}</p>
        <div class="mt-5"><slot /></div>
      </div>
      <div class="mt-4 flex items-center justify-between text-xs text-muted">
        <span>{{ session.serverInfo?.version ? t('app.version', { version: session.serverInfo.version }) : t('auth.tagline') }}</span>
        <label class="inline-flex items-center gap-1.5">
          <span class="sr-only">{{ t('auth.language') }}</span>
          <select class="rounded-md border border-border bg-surface px-2 py-1 text-xs" :value="$i18n.locale" :aria-label="t('auth.language')" @change="setLanguage(($event.target as HTMLSelectElement).value)">
            <option v-for="l in SUPPORTED_LOCALES" :key="l" :value="l" :lang="l">{{ t(`languages.${l}`) }}</option>
          </select>
        </label>
      </div>
    </main>
  </div>
</template>
