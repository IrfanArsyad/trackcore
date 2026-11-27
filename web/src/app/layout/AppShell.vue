<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { WifiOff } from '@lucide/vue'
import Sidebar from './Sidebar.vue'
import AppHeader from './AppHeader.vue'
import Dialog from '@/shared/ui/Dialog.vue'
import AssistantHost from '@/modules/assistant/components/AssistantHost.vue'
import { useAssistant } from '@/modules/assistant/store'
import { useTracking } from '@/modules/tracking/store'
import { useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'
import { useOnline } from '@/shared/composables/dom'

/**
 * Authenticated application shell (TC-28-001): 232px collapsible warm
 * sidebar, white content surface with 60px header, mobile navigation drawer,
 * skip link, focus management on route change, app-wide live connection.
 */
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const tracking = useTracking()
const session = useSession()
const online = useOnline()
const assistant = useAssistant()

const COLLAPSE_KEY = 'tc.sidebar.collapsed'
const collapsed = ref(false)
try {
  collapsed.value = localStorage.getItem(COLLAPSE_KEY) === '1'
} catch {
  /* ignore */
}
watch(collapsed, (v) => {
  try {
    localStorage.setItem(COLLAPSE_KEY, v ? '1' : '0')
  } catch {
    /* ignore */
  }
})
const mobileNav = ref(false)
const fullBleed = computed(() => !!route.meta.fullBleed)

let offNotif: (() => void) | null = null
onMounted(() => {
  tracking.start()
  void assistant.loadInfo()
  offNotif = tracking.onNotification((n) => toast.info(n.title || n.message, n.title ? n.message : undefined))
})
onBeforeUnmount(() => {
  offNotif?.()
  tracking.reset()
  assistant.reset()
})

watch(
  () => tracking.unauthorized,
  async (u) => {
    if (!u) return
    session.markExpired()
    await router.push({ name: 'login', query: { redirect: route.fullPath } })
  },
)

// Move focus to the page title after navigation so screen readers announce it.
watch(
  () => route.fullPath,
  async (n, o) => {
    mobileNav.value = false
    if (!o || n.split('?')[0] === o.split('?')[0]) return
    await nextTick()
    document.getElementById('page-title')?.focus({ preventScroll: true })
  },
)
</script>

<template>
  <div class="flex h-dvh overflow-hidden bg-bg">
    <a href="#main" class="sr-only-focusable fixed top-2 left-2 z-[70] rounded-md bg-surface px-3 py-2 text-[13px] font-medium shadow-pop">{{ t('app.skipToContent') }}</a>
    <aside class="hidden shrink-0 md:block" :aria-label="t('nav.main')">
      <Sidebar :collapsed="collapsed" @toggle-collapse="collapsed = !collapsed" />
    </aside>
    <Dialog v-model:open="mobileNav" :title="t('app.name')" side="left" hide-close>
      <div class="-mx-5 -my-4 h-[calc(100dvh-60px)]">
        <Sidebar mobile @navigate="mobileNav = false" />
      </div>
    </Dialog>
    <main id="main" class="flex min-w-0 flex-1 flex-col md:py-3 md:pr-3" tabindex="-1">
      <div class="flex min-h-0 flex-1 flex-col overflow-hidden bg-surface md:rounded-xl md:border md:border-border md:shadow-xs">
        <AppHeader @open-menu="mobileNav = true" />
        <div v-if="!online" class="flex items-center gap-2 border-b border-border bg-warning-soft px-4 py-2 text-[13px] text-warning" role="status">
          <WifiOff class="size-4" aria-hidden="true" />{{ t('states.offline') }}
        </div>
        <div class="min-h-0 flex-1" :class="fullBleed ? 'relative flex flex-col overflow-hidden' : 'tc-scroll overflow-y-auto p-4 md:p-6'">
          <RouterView />
        </div>
      </div>
    </main>
    <AssistantHost />
  </div>
</template>
