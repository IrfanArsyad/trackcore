import { describe, expect, it } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { computeRange, scrollTopFor, useVirtualList } from './useVirtualList'

describe('computeRange', () => {
  it('returns empty range for empty lists', () => {
    expect(computeRange(0, 500, 80, 0)).toEqual({ start: 0, end: 0 })
  })
  it('renders only the viewport plus overscan', () => {
    const r = computeRange(0, 400, 80, 10000, 2)
    expect(r.start).toBe(0)
    expect(r.end).toBe(8) // 6 visible + 2 overscan
  })
  it('follows the scroll position', () => {
    const r = computeRange(8000, 400, 80, 10000, 2)
    expect(r.start).toBe(98)
    expect(r.end).toBe(108)
  })
  it('clamps at the end of the list', () => {
    const r = computeRange(1e9, 400, 80, 50, 2)
    expect(r.end).toBe(50)
    expect(r.start).toBeLessThanOrEqual(49)
  })
  it('never renders more than a page for 10k rows', () => {
    const r = computeRange(123456, 900, 84, 10000)
    expect(r.end - r.start).toBeLessThan(25)
  })
})

describe('scrollTopFor', () => {
  it('returns null when visible', () => expect(scrollTopFor(2, 0, 400, 80)).toBeNull())
  it('scrolls up to show rows above', () => expect(scrollTopFor(1, 400, 400, 80)).toBe(80))
  it('scrolls down to show rows below', () => expect(scrollTopFor(10, 0, 400, 80)).toBe(480))
})

describe('useVirtualList', () => {
  it('exposes total height and offset', async () => {
    const C = defineComponent({
      setup() {
        const el = ref<HTMLElement | null>(null)
        const count = ref(1000)
        const v = useVirtualList({ count, itemHeight: 50, container: el })
        return { el, v, count }
      },
      render() {
        return h('div', { ref: 'el', style: 'height:300px;overflow:auto' })
      },
    })
    const w = mount(C)
    await nextTick()
    expect(w.vm.v.totalHeight.value).toBe(50000)
    expect(w.vm.v.offsetTop.value).toBe(0)
    expect(w.vm.v.range.value.start).toBe(0)
    w.vm.count = 0
    await nextTick()
    expect(w.vm.v.range.value.end).toBe(0)
    w.unmount()
  })
})
