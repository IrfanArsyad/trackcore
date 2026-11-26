import { describe, expect, it } from 'vitest'
import account from './locales'
import commands from '@/modules/commands/locales'
import attributes from '@/modules/attributes/locales'
import calendars from '@/modules/calendars/locales'
import notifications from '@/modules/notifications/locales'
import users from '@/modules/users/locales'
import sharing from '@/modules/sharing/locales'
import forwarders from '@/modules/forwarders/locales'
import media from '@/modules/media/locales'

type Tree = { [k: string]: string | Tree }

function keys(t: Tree, prefix = ''): string[] {
  return Object.entries(t).flatMap(([k, v]) => (typeof v === 'string' ? [`${prefix}${k}`] : keys(v, `${prefix}${k}.`)))
}
function values(t: Tree): string[] {
  return Object.values(t).flatMap((v) => (typeof v === 'string' ? [v] : values(v)))
}

const modules = { account, commands, attributes, calendars, notifications, users, sharing, forwarders, media }

describe('settings module locales', () => {
  for (const [name, m] of Object.entries(modules)) {
    it(`${name}: en and id have identical keys and no empty strings`, () => {
      expect(keys(m.id as Tree).sort()).toEqual(keys(m.en as Tree).sort())
      for (const v of [...values(m.en as Tree), ...values(m.id as Tree)]) expect(v.trim()).not.toBe('')
    })
  }
  it('defines the public share route title', () => {
    expect(sharing.en.publicTitle).toBe('Shared location')
    expect(sharing.id.publicTitle).toBe('Lokasi yang dibagikan')
  })
})
