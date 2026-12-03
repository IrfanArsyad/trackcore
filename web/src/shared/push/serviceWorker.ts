/**
 * Registers the Web Push service worker (`public/sw.js`). Browsers only
 * allow service workers in secure contexts (HTTPS or localhost); elsewhere
 * this is a no-op and the push card explains why push is unavailable.
 */
export function registerServiceWorker(nav: Navigator = navigator, secure = window.isSecureContext): Promise<ServiceWorkerRegistration | null> {
  if (!secure || !('serviceWorker' in nav)) return Promise.resolve(null)
  return nav.serviceWorker.register('/sw.js', { scope: '/' }).catch(() => null)
}

/** The registration once it exists, waiting at most `timeoutMs` for a first install. */
export async function pushRegistration(nav: Navigator = navigator, timeoutMs = 3000): Promise<ServiceWorkerRegistration | null> {
  if (!('serviceWorker' in nav)) return null
  const existing = await nav.serviceWorker.getRegistration()
  if (existing) return existing
  return Promise.race([nav.serviceWorker.ready, new Promise<null>((resolve) => setTimeout(() => resolve(null), timeoutMs))])
}
