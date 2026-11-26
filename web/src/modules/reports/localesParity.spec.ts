import { describe, expect, it } from 'vitest'
import trips from '@/modules/trips/locales'
import events from '@/modules/events/locales'
import reports from '@/modules/reports/locales'
import maintenance from '@/modules/maintenance/locales'
import orders from '@/modules/orders/locales'
import drivers from '@/modules/drivers/locales'

type Tree = { [k: string]: string | Tree }
function keys(t: Tree, p = ''): string[] {
  return Object.entries(t).flatMap(([k, v]) => (typeof v === 'string' ? [`${p}${k}`] : keys(v, `${p}${k}.`)))
}

describe('module locales (trips, events, reports, maintenance, orders, drivers)', () => {
  for (const [name, mod] of Object.entries({ trips, events, reports, maintenance, orders, drivers })) {
    it(`${name}: en and id have identical keys and non-empty values`, () => {
      const en = keys(mod.en as Tree).sort()
      const id = keys(mod.id as Tree).sort()
      expect(id).toEqual(en)
      for (const k of en) {
        const get = (t: Tree) => k.split('.').reduce<string | Tree>((a, s) => (a as Tree)[s], t) as string
        expect(get(mod.en as Tree).trim()).not.toBe('')
        expect(get(mod.id as Tree).trim()).not.toBe('')
      }
    })
  }
})
