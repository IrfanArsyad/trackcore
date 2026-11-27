<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useSession } from '@/shared/session/session'
import { canAll } from '@/shared/session/permissions'
import { ADMIN_NAV, SETTINGS_NAV } from '../nav'

/** Settings / Admin area with permission-filtered sub navigation. */
const props = defineProps<{ section: 'settings' | 'admin' }>()
const { t } = useI18n()
const session = useSession()
const route = useRoute()
const router = useRouter()

const links = computed(() => (props.section === 'settings' ? SETTINGS_NAV : ADMIN_NAV).filter((l) => canAll(session.principal, l.caps)))
const label = computed(() => t(props.section === 'settings' ? 'nav.settings' : 'nav.admin'))
</script>

<template>
  <div class="flex flex-col gap-4 md:flex-row md:gap-8">
    <nav class="shrink-0 md:w-52" :aria-label="label">
      <label class="sr-only" for="section-select">{{ label }}</label>
      <select
        id="section-select"
        class="tc-input md:hidden"
        :value="String(route.name)"
        @change="router.push({ name: ($event.target as HTMLSelectElement).value })"
      >
        <option v-for="l in links" :key="l.name" :value="l.name">{{ t(l.labelKey) }}</option>
      </select>
      <ul class="hidden space-y-0.5 md:block">
        <li v-for="l in links" :key="l.name">
          <RouterLink
            :to="{ name: l.name }"
            class="block rounded-md px-2.5 py-1.5 text-[13px] font-medium transition-colors"
            :class="route.name === l.name ? 'bg-primary-soft font-semibold text-primary-text' : 'text-muted hover:bg-bg-hover hover:text-fg'"
            :aria-current="route.name === l.name ? 'page' : undefined"
            >{{ t(l.labelKey) }}</RouterLink
          >
        </li>
      </ul>
    </nav>
    <section class="min-w-0 flex-1">
      <RouterView />
    </section>
  </div>
</template>
