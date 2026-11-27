import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { MAX_ITEMS, useNotificationInbox } from './inbox'

const n = (i: number) => ({ eventId: `e${i}`, type: 'alarm', title: `T${i}`, message: `M${i}`, deviceId: 'd1' })

describe('notification inbox', () => {
  beforeEach(() => {
    sessionStorage.clear()
    setActivePinia(createPinia())
  })

  it('keeps newest first, counts unread and ignores redelivered events', () => {
    const s = useNotificationInbox()
    s.bind('u1')
    s.add(n(1))
    s.add(n(2))
    s.add(n(2))
    expect(s.items.map((i) => i.title)).toEqual(['T2', 'T1'])
    expect(s.unread).toBe(2)
    s.markAllRead()
    expect(s.unread).toBe(0)
    s.remove(s.items[0].id)
    expect(s.items.map((i) => i.title)).toEqual(['T1'])
  })

  it('is bounded and stored per user in the tab', () => {
    const s = useNotificationInbox()
    s.bind('u1')
    for (let i = 0; i < MAX_ITEMS + 5; i++) s.add(n(i))
    expect(s.items).toHaveLength(MAX_ITEMS)
    s.bind('u2')
    expect(s.items).toHaveLength(0)
    s.add({ type: 'deviceOnline', title: '', message: 'online' })
    s.bind('u1')
    expect(s.items).toHaveLength(MAX_ITEMS)
    expect(s.items[0].title).toBe(`T${MAX_ITEMS + 4}`)
    s.clear()
    setActivePinia(createPinia())
    const again = useNotificationInbox()
    again.bind('u1')
    expect(again.items).toHaveLength(0)
    again.bind('u2')
    expect(again.items.map((i) => i.message)).toEqual(['online'])
  })
})
