import { config } from '@vue/test-utils'
import { i18n } from '@/shared/i18n'

// Components under test use vue-i18n; install it globally (English).
i18n.global.locale.value = 'en'
config.global.plugins = [i18n]

// Node >= 22 exposes an experimental global `localStorage` that is undefined
// without --localstorage-file and shadows jsdom's; install an in-memory Storage.
function memoryStorage(): Storage {
  let data = new Map<string, string>()
  return {
    get length() {
      return data.size
    },
    clear: () => {
      data = new Map()
    },
    getItem: (k: string) => (data.has(k) ? (data.get(k) as string) : null),
    key: (i: number) => [...data.keys()][i] ?? null,
    removeItem: (k: string) => void data.delete(k),
    setItem: (k: string, v: string) => void data.set(k, String(v)),
  }
}
for (const name of ['localStorage', 'sessionStorage'] as const) {
  let ok = false
  try {
    ok = typeof globalThis[name]?.getItem === 'function'
  } catch {
    ok = false
  }
  if (!ok) {
    const store = memoryStorage()
    Object.defineProperty(globalThis, name, { value: store, configurable: true, writable: true })
    Object.defineProperty(window, name, { value: store, configurable: true, writable: true })
  }
}

// jsdom lacks matchMedia / ResizeObserver / scrollIntoView.
if (!window.matchMedia) {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    }),
  })
}
if (!('ResizeObserver' in window)) {
  class RO {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  ;(window as unknown as { ResizeObserver: typeof RO }).ResizeObserver = RO
}
if (!Element.prototype.scrollIntoView) Element.prototype.scrollIntoView = () => {}
if (!Element.prototype.hasPointerCapture) {
  Element.prototype.hasPointerCapture = () => false
  Element.prototype.setPointerCapture = () => {}
  Element.prototype.releasePointerCapture = () => {}
}
