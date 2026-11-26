import { computed, onBeforeUnmount, ref, watch, type Ref } from 'vue'

/**
 * Fixed-row-height list virtualization (TC-28-014). Only the rows inside the
 * viewport (plus `overscan`) are rendered; a spacer keeps the scroll height.
 * Works for 10k+ rows with O(visible) DOM nodes.
 */
export interface VirtualRange {
  start: number
  end: number // exclusive
}

/** Pure range computation (unit tested). */
export function computeRange(scrollTop: number, viewport: number, itemHeight: number, count: number, overscan = 4): VirtualRange {
  if (count <= 0 || itemHeight <= 0) return { start: 0, end: 0 }
  const first = Math.floor(Math.max(0, scrollTop) / itemHeight)
  const visible = Math.ceil(Math.max(0, viewport) / itemHeight) + 1
  const start = Math.max(0, Math.min(count - 1, first - overscan))
  const end = Math.min(count, first + visible + overscan)
  return { start, end: Math.max(start, end) }
}

/** scrollTop needed to make row `index` fully visible (or null when it already is). */
export function scrollTopFor(index: number, scrollTop: number, viewport: number, itemHeight: number): number | null {
  const top = index * itemHeight
  const bottom = top + itemHeight
  if (top < scrollTop) return top
  if (bottom > scrollTop + viewport) return Math.max(0, bottom - viewport)
  return null
}

export interface VirtualListOptions {
  count: Ref<number>
  itemHeight: number
  overscan?: number
  container: Ref<HTMLElement | null>
}

export function useVirtualList(opts: VirtualListOptions) {
  const scrollTop = ref(0)
  const viewport = ref(0)
  let ro: ResizeObserver | null = null
  let el: HTMLElement | null = null

  const onScroll = () => {
    if (el) scrollTop.value = el.scrollTop
  }
  const measure = () => {
    if (el) viewport.value = el.clientHeight
  }

  function attach(next: HTMLElement | null) {
    if (el) {
      el.removeEventListener('scroll', onScroll)
      ro?.disconnect()
    }
    el = next
    if (!el) return
    el.addEventListener('scroll', onScroll, { passive: true })
    measure()
    scrollTop.value = el.scrollTop
    if (typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver(measure)
      ro.observe(el)
    }
  }

  watch(opts.container, attach, { immediate: true, flush: 'post' })
  onBeforeUnmount(() => attach(null))

  // Keep scroll in range when the list shrinks (filters).
  watch(opts.count, (n) => {
    const max = Math.max(0, n * opts.itemHeight - viewport.value)
    if (el && el.scrollTop > max) {
      el.scrollTop = max
      scrollTop.value = max
    }
  })

  const range = computed(() => computeRange(scrollTop.value, viewport.value || 600, opts.itemHeight, opts.count.value, opts.overscan ?? 4))
  const totalHeight = computed(() => opts.count.value * opts.itemHeight)
  const offsetTop = computed(() => range.value.start * opts.itemHeight)
  const pageSize = computed(() => Math.max(1, Math.floor((viewport.value || 600) / opts.itemHeight)))

  function scrollToIndex(index: number) {
    if (!el) return
    const next = scrollTopFor(index, el.scrollTop, el.clientHeight || viewport.value, opts.itemHeight)
    if (next !== null) {
      el.scrollTop = next
      scrollTop.value = next
    }
  }

  return { range, totalHeight, offsetTop, pageSize, scrollToIndex, scrollTop, viewport }
}
