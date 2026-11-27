<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from 'reka-ui'
import { Bell, BellOff, Trash2, X } from '@lucide/vue'
import { useFormat } from '@/shared/composables/useFormat'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { useTracking } from '@/modules/tracking/store'
import { eventTypeLabel } from '@/modules/events/eventTypes'
import { useNotificationInbox, type InboxItem } from '../inbox'

/**
 * Header notification list (upstream web EventsDrawer): web notifications
 * received in this tab, newest first, with an unread count. Toasts still
 * announce new notifications; this keeps them readable afterwards.
 */
const { t, te } = useI18n()
const fmt = useFormat()
const router = useRouter()
const session = useSession()
const lookups = useLookups()
const tracking = useTracking()
const inbox = useNotificationInbox()
const open = ref(false)
const now = ref(Date.now())
let off: (() => void) | null = null
let timer: ReturnType<typeof setInterval> | null = null

watch(
  () => session.principal?.userId,
  (u) => inbox.bind(u),
  { immediate: true },
)
onMounted(() => {
  off = tracking.onNotification((n) => inbox.add(n))
  void lookups.ensure('devices').catch(() => undefined)
})
onBeforeUnmount(() => {
  off?.()
  if (timer) clearInterval(timer)
})
watch(open, (o) => {
  if (o) {
    now.value = Date.now()
    timer = setInterval(() => (now.value = Date.now()), 30_000)
  } else {
    if (timer) clearInterval(timer)
    timer = null
    inbox.markAllRead() // read once the list was seen
  }
})

const badge = computed(() => (inbox.unread > 99 ? '99+' : String(inbox.unread)))
const label = computed(() => (inbox.unread ? t('notifications.inbox.labelUnread', { count: inbox.unread }) : t('notifications.inbox.label')))
const typeLabel = (type: string) => eventTypeLabel(type, { t, te })
const deviceName = (i: InboxItem) => (i.deviceId ? lookups.name('devices', i.deviceId) : '')

function show(i: InboxItem) {
  open.value = false
  if (i.deviceId) void router.push({ name: 'fleet', query: { device: i.deviceId } })
}
</script>

<template>
  <PopoverRoot v-model:open="open">
    <PopoverTrigger
      class="relative inline-flex size-9 shrink-0 items-center justify-center rounded-md border border-border-strong bg-surface text-fg transition-colors hover:border-border-hover hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
      :aria-label="label"
      :title="label"
      data-testid="notifications-open"
    >
      <Bell class="size-4" aria-hidden="true" />
      <span
        v-if="inbox.unread"
        class="absolute -right-1.5 -top-1.5 min-w-[18px] rounded-full border border-surface bg-danger-solid px-1 text-center text-[10px] font-semibold leading-4 text-white tabular-nums"
        aria-hidden="true"
        data-testid="notifications-unread"
        >{{ badge }}</span
      >
    </PopoverTrigger>
    <PopoverPortal>
      <PopoverContent
        align="end"
        :side-offset="6"
        class="z-50 flex max-h-[min(70vh,32rem)] w-[min(380px,calc(100vw-32px))] flex-col overflow-hidden rounded-xl border border-border bg-surface-raised shadow-pop"
        data-testid="notifications-panel"
      >
        <header class="flex items-center gap-2 border-b border-border px-3 py-2">
          <h2 class="text-[13px] font-semibold">{{ t('notifications.inbox.title') }}</h2>
          <span class="text-xs text-muted tabular-nums">{{ inbox.items.length }}</span>
          <button
            v-if="inbox.items.length"
            type="button"
            class="ml-auto inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs text-muted hover:bg-bg-hover hover:text-fg"
            data-testid="notifications-clear"
            @click="inbox.clear()"
          >
            <Trash2 class="size-3.5" aria-hidden="true" />{{ t('notifications.inbox.clear') }}
          </button>
        </header>
        <div v-if="!inbox.items.length" class="flex flex-col items-center gap-1 px-6 py-8 text-center" data-testid="notifications-empty">
          <BellOff class="size-5 text-muted" aria-hidden="true" />
          <p class="text-[13px] font-medium">{{ t('notifications.inbox.empty') }}</p>
          <p class="text-xs text-muted">{{ t('notifications.inbox.emptyHint') }}</p>
        </div>
        <ul v-else class="tc-scroll min-h-0 flex-1 overflow-y-auto" :aria-label="t('notifications.inbox.title')">
          <li v-for="i in inbox.items" :key="i.id" class="group flex items-start gap-2 border-b border-border px-3 py-2 last:border-b-0" :class="i.read ? '' : 'bg-info-soft/40'" data-testid="notification-item">
            <span class="mt-1.5 size-2 shrink-0 rounded-full" :class="i.read ? 'bg-transparent' : 'bg-info'" aria-hidden="true" />
            <button type="button" class="min-w-0 flex-1 text-left" :disabled="!i.deviceId" @click="show(i)">
              <span class="flex items-baseline gap-2">
                <span class="truncate text-[13px] font-medium">{{ i.title || typeLabel(i.type) }}</span>
                <time class="ml-auto shrink-0 text-[11px] text-muted tabular-nums" :datetime="i.receivedAt" :title="fmt.dateTime(i.receivedAt)">{{ fmt.relative(i.receivedAt, now) }}</time>
              </span>
              <span v-if="i.message" class="mt-0.5 line-clamp-2 block text-xs text-muted">{{ i.message }}</span>
              <span class="mt-0.5 block text-[11px] text-muted">
                {{ typeLabel(i.type) }}<template v-if="deviceName(i)"> · {{ deviceName(i) }}</template>
                <span v-if="!i.read" class="sr-only">, {{ t('notifications.inbox.unread') }}</span>
              </span>
            </button>
            <button
              type="button"
              class="inline-flex size-6 shrink-0 items-center justify-center rounded text-muted opacity-70 hover:bg-bg-hover hover:text-fg group-hover:opacity-100"
              :aria-label="t('notifications.inbox.dismiss')"
              @click="inbox.remove(i.id)"
            >
              <X class="size-3.5" aria-hidden="true" />
            </button>
          </li>
        </ul>
        <footer class="border-t border-border bg-surface-muted px-3 py-2 text-xs">
          <RouterLink :to="{ name: 'activity' }" class="font-medium text-info hover:underline" @click="open = false">{{ t('notifications.inbox.allActivity') }}</RouterLink>
          <span class="text-muted"> · {{ t('notifications.inbox.sessionHint') }}</span>
        </footer>
      </PopoverContent>
    </PopoverPortal>
  </PopoverRoot>
</template>
