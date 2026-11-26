import { onBeforeUnmount, onMounted, watch, type Ref } from 'vue'

/**
 * Calls `fn` every `ms` while `enabled` is true and the tab is visible;
 * refreshes immediately when the tab becomes visible again.
 */
export function useAutoRefresh(fn: () => unknown, ms: number, enabled: Ref<boolean>): void {
  let h: ReturnType<typeof setInterval> | null = null
  const visible = () => typeof document === 'undefined' || document.visibilityState !== 'hidden'

  function stop() {
    if (h) clearInterval(h)
    h = null
  }
  function start() {
    stop()
    if (enabled.value && visible()) h = setInterval(() => void fn(), ms)
  }
  function onVisibility() {
    if (visible() && enabled.value) void fn()
    start()
  }

  watch(enabled, start)
  onMounted(() => {
    document.addEventListener('visibilitychange', onVisibility)
    start()
  })
  onBeforeUnmount(() => {
    stop()
    document.removeEventListener('visibilitychange', onVisibility)
  })
}
