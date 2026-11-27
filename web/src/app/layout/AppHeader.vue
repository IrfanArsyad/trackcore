<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { History, Menu, Radio } from '@lucide/vue'
import AssistantButton from '@/modules/assistant/components/AssistantButton.vue'
import NotificationBell from '@/modules/notifications/components/NotificationBell.vue'

/**
 * 60px page header: title, optional Live/History toggle, and the
 * `#page-actions` teleport target for page-level primary actions.
 */
defineEmits<{ openMenu: [] }>()
const { t, te } = useI18n()
const route = useRoute()

const title = computed(() => {
  const key = [...route.matched].reverse().find((r) => r.meta.titleKey)?.meta.titleKey
  return key && te(key) ? t(key) : ''
})
const showToggle = computed(() => !!route.meta.liveToggle)
const isLive = computed(() => route.name === 'fleet')
const historyLink = computed(() => ({ name: 'history', query: route.query.device ? { deviceId: route.query.device } : {} }))
</script>

<template>
  <header class="@container flex h-[60px] shrink-0 items-center gap-3 border-b border-border px-3 md:px-6">
    <button
      type="button"
      class="inline-flex size-9 items-center justify-center rounded-md hover:bg-bg-hover md:hidden"
      :aria-label="t('nav.openMenu')"
      data-testid="open-nav"
      @click="$emit('openMenu')"
    >
      <Menu class="size-5" aria-hidden="true" />
    </button>
    <h1 id="page-title" class="min-w-0 truncate text-lg font-semibold md:text-xl" tabindex="-1">{{ title }}</h1>
    <div class="ml-auto flex items-center gap-2">
      <nav v-if="showToggle" class="inline-flex rounded-lg border border-border bg-surface-muted p-0.5" :aria-label="t('header.mode')">
        <RouterLink
          :to="{ name: 'fleet' }"
          class="inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-medium transition-colors"
          :class="isLive ? 'bg-moving-soft text-moving-text ring-1 ring-moving-border' : 'text-muted hover:text-fg'"
          :aria-current="isLive ? 'page' : undefined"
        >
          <Radio class="size-4" aria-hidden="true" /><span class="max-sm:sr-only">{{ t('header.live') }}</span>
        </RouterLink>
        <RouterLink
          :to="historyLink"
          class="inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-medium transition-colors"
          :class="!isLive ? 'bg-surface text-fg ring-1 ring-border' : 'text-muted hover:text-fg'"
          :aria-current="!isLive ? 'page' : undefined"
        >
          <History class="size-4" aria-hidden="true" /><span class="max-sm:sr-only">{{ t('header.history') }}</span>
        </RouterLink>
      </nav>
      <div id="page-actions" class="flex items-center gap-2" />
      <NotificationBell />
      <AssistantButton />
    </div>
  </header>
</template>
