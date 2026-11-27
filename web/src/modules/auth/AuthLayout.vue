<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useSession } from '@/shared/session/session'
import { SUPPORTED_LOCALES } from '@/shared/i18n'
import PoweredBy from '@/app/layout/PoweredBy.vue'

/** Centered card layout for login / setup / reset / register. */
defineProps<{ title: string; subtitle?: string }>()
const { t } = useI18n()
const session = useSession()

function setLanguage(l: string) {
  void session.updatePreferences({ language: l })
}
</script>

<template>
  <div class="tc-scroll relative isolate flex min-h-dvh flex-col items-center overflow-y-auto bg-bg px-4 py-10">
    <!-- faint dot grid, fading out from the card: texture without colour -->
    <div class="tc-auth-pattern pointer-events-none absolute inset-0 -z-10" aria-hidden="true" />
    <main id="main" class="my-auto w-full max-w-[380px]">
      <div class="mb-6 flex flex-col items-center gap-2.5 text-center">
        <svg viewBox="0 0 32 32" class="size-10" aria-hidden="true">
          <circle cx="16" cy="16" r="15" fill="var(--tc-primary)" />
          <path d="M10 22 16 8l6 14-6-3.5z" fill="#202124" />
        </svg>
        <div>
          <div class="text-lg leading-tight font-bold tracking-[-0.01em]">
            {{ t('app.name') }}
          </div>
          <div class="mt-0.5 text-[13px] text-muted">
            {{ t('auth.tagline') }}
          </div>
        </div>
      </div>
      <div class="tc-card p-6 shadow-sm sm:p-7">
        <h1 id="page-title" class="text-lg font-semibold tracking-[-0.01em]">
          {{ title }}
        </h1>
        <p v-if="subtitle" class="mt-1 text-[13px] text-muted">
          {{ subtitle }}
        </p>
        <div class="mt-5"><slot /></div>
      </div>
      <div class="mt-4 flex items-center justify-between gap-3 px-1 text-xs text-muted">
        <span>{{ session.serverInfo?.version ? t('app.version', { version: session.serverInfo.version }) : '' }}</span>
        <label class="inline-flex items-center gap-1.5">
          <span class="sr-only">{{ t('auth.language') }}</span>
          <select class="tc-input !min-h-7 !w-auto !py-0.5 !text-xs" :value="$i18n.locale" :aria-label="t('auth.language')" @change="setLanguage(($event.target as HTMLSelectElement).value)">
            <option v-for="l in SUPPORTED_LOCALES" :key="l" :value="l" :lang="l">
              {{ t(`languages.${l}`) }}
            </option>
          </select>
        </label>
      </div>
    </main>
    <footer class="pt-10">
      <PoweredBy />
    </footer>
  </div>
</template>
