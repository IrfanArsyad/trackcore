/*
 * TrackCore service worker: Web Push only (no offline caching, no fetch
 * handler, so every request still goes to the network). The server sends
 * {title, body, type, eventId, deviceId, url} (internal/modules/notifications/push.go).
 */
'use strict'

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

function sameOriginPath(url) {
  try {
    const u = new URL(url, self.location.origin)
    if (u.origin === self.location.origin) return u.pathname + u.search + u.hash
  } catch {
    // malformed URL: fall through
  }
  return '/activity'
}

self.addEventListener('push', (event) => {
  let msg = {}
  try {
    msg = event.data ? event.data.json() : {}
  } catch {
    msg = { body: event.data ? event.data.text() : '' }
  }
  const title = typeof msg.title === 'string' && msg.title ? msg.title : 'TrackCore'
  event.waitUntil(
    self.registration.showNotification(title, {
      body: typeof msg.body === 'string' ? msg.body : '',
      icon: '/favicon.svg',
      tag: msg.eventId || undefined,
      data: { path: sameOriginPath(msg.url || (msg.eventId ? '/event/' + msg.eventId : '/activity')) },
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const path = (event.notification.data && event.notification.data.path) || '/activity'
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((wins) => {
      for (const w of wins) {
        if (new URL(w.url).origin === self.location.origin && 'navigate' in w) {
          return w.focus().then(() => w.navigate(path))
        }
      }
      return self.clients.openWindow(path)
    }),
  )
})
