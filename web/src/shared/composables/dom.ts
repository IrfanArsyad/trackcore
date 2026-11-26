import { onBeforeUnmount, onMounted, ref, type Ref } from 'vue'

export function useMediaQuery(query: string): Ref<boolean> {
  const matches = ref(typeof window !== 'undefined' && !!window.matchMedia?.(query).matches)
  let mq: MediaQueryList | null = null
  const onChange = (e: MediaQueryListEvent) => (matches.value = e.matches)
  onMounted(() => {
    mq = window.matchMedia?.(query) ?? null
    if (!mq) return
    matches.value = mq.matches
    mq.addEventListener?.('change', onChange)
  })
  onBeforeUnmount(() => mq?.removeEventListener?.('change', onChange))
  return matches
}

/** True below the `md` breakpoint (768px): mobile layout with bottom sheet. */
export function useIsMobile(): Ref<boolean> {
  return useMediaQuery('(max-width: 767.98px)')
}

export function usePrefersReducedMotion(): Ref<boolean> {
  return useMediaQuery('(prefers-reduced-motion: reduce)')
}

/** Reactive clock for relative timestamps (updates every `ms`). */
export function useNow(ms = 15000): Ref<number> {
  const now = ref(Date.now())
  let h: ReturnType<typeof setInterval> | null = null
  onMounted(() => {
    h = setInterval(() => (now.value = Date.now()), ms)
  })
  onBeforeUnmount(() => {
    if (h) clearInterval(h)
  })
  return now
}

export function useOnline(): Ref<boolean> {
  const online = ref(typeof navigator === 'undefined' ? true : navigator.onLine)
  const up = () => (online.value = true)
  const down = () => (online.value = false)
  onMounted(() => {
    window.addEventListener('online', up)
    window.addEventListener('offline', down)
  })
  onBeforeUnmount(() => {
    window.removeEventListener('online', up)
    window.removeEventListener('offline', down)
  })
  return online
}

let idSeq = 0
export function uid(prefix = 'tc'): string {
  return `${prefix}-${++idSeq}`
}

/** Debounces a function call. */
export function debounce<A extends unknown[]>(fn: (...a: A) => void, ms: number): (...a: A) => void {
  let h: ReturnType<typeof setTimeout> | null = null
  return (...a: A) => {
    if (h) clearTimeout(h)
    h = setTimeout(() => fn(...a), ms)
  }
}

/** Coalesces work into one call per animation frame (TC-28-014). */
export function rafBatcher(flush: () => void, raf: (cb: FrameRequestCallback) => number = (cb) => requestAnimationFrame(cb)) {
  let scheduled = false
  return () => {
    if (scheduled) return
    scheduled = true
    raf(() => {
      scheduled = false
      flush()
    })
  }
}
