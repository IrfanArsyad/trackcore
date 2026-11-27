import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import type { WebNotification } from '@/shared/api/types'

/**
 * Recent web notifications (upstream web EventsDrawer): the `notifications`
 * of the live socket are kept per browser tab — newest first, at most
 * {@link MAX_ITEMS}, unread until the list is opened — so a notification
 * missed while its toast was visible can still be read. Kept in
 * sessionStorage per user (survives reloads, never shared across users).
 */
export const MAX_ITEMS = 50

export interface InboxItem extends WebNotification {
  id: string
  receivedAt: string
  read: boolean
}

const storageKey = (user: string) => `tc.notifications.inbox.${user}`

function load(user: string): InboxItem[] {
  try {
    const raw = sessionStorage.getItem(storageKey(user))
    const v = raw ? (JSON.parse(raw) as unknown) : []
    return Array.isArray(v) ? (v as InboxItem[]).filter((x) => x && typeof x.id === 'string').slice(0, MAX_ITEMS) : []
  } catch {
    return []
  }
}

let seq = 0

export const useNotificationInbox = defineStore('notificationInbox', () => {
  const user = ref('')
  const items = ref<InboxItem[]>([])
  const unread = computed(() => items.value.filter((i) => !i.read).length)

  function save() {
    if (!user.value) return
    try {
      sessionStorage.setItem(storageKey(user.value), JSON.stringify(items.value))
    } catch {
      /* storage unavailable (private mode, quota): keep in memory */
    }
  }

  /** Switches to the given user's list (call on login / user change). */
  function bind(userId: string | null | undefined) {
    const u = userId ?? ''
    if (u === user.value) return
    user.value = u
    items.value = u ? load(u) : []
  }

  function add(n: WebNotification, now: Date = new Date()) {
    const id = n.eventId ? `${n.eventId}|${n.type}` : `local-${now.getTime()}-${++seq}`
    if (n.eventId && items.value.some((i) => i.id === id)) return // same event delivered again (resync)
    items.value = [{ ...n, id, receivedAt: now.toISOString(), read: false }, ...items.value].slice(0, MAX_ITEMS)
    save()
  }

  function markAllRead() {
    if (!unread.value) return
    items.value = items.value.map((i) => (i.read ? i : { ...i, read: true }))
    save()
  }

  function remove(id: string) {
    items.value = items.value.filter((i) => i.id !== id)
    save()
  }

  function clear() {
    items.value = []
    save()
  }

  return { user, items, unread, bind, add, markAllRead, remove, clear }
})
