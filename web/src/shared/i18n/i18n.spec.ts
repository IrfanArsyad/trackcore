import { describe, expect, it } from 'vitest'
import en from './locales/en'
import id from './locales/id'
import { buildMessages, detectLocale, intlLocale, moduleMessages, normalizeLocale, type MessageTree } from './index'

function keys(tree: MessageTree, prefix = ''): string[] {
  return Object.entries(tree).flatMap(([k, v]) => (typeof v === 'string' ? [`${prefix}${k}`] : keys(v, `${prefix}${k}.`)))
}

function emptyValues(tree: MessageTree, prefix = ''): string[] {
  return Object.entries(tree).flatMap(([k, v]) => (typeof v === 'string' ? (v.trim() ? [] : [`${prefix}${k}`]) : emptyValues(v, `${prefix}${k}.`)))
}

function placeholders(s: string): string[] {
  return [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort()
}

function flat(tree: MessageTree, prefix = '', out: Record<string, string> = {}): Record<string, string> {
  for (const [k, v] of Object.entries(tree)) {
    if (typeof v === 'string') out[`${prefix}${k}`] = v
    else flat(v, `${prefix}${k}.`, out)
  }
  return out
}

describe('localization coverage (TC-28-012)', () => {
  const all = buildMessages()

  it('shared English and Indonesian catalogs have identical keys', () => {
    expect(keys(id as MessageTree).sort()).toEqual(keys(en as MessageTree).sort())
  })

  it('every module catalog has identical keys in both languages', () => {
    const mods = moduleMessages()
    expect(Object.keys(mods.en).length).toBeGreaterThan(10)
    for (const name of Object.keys(mods.en)) {
      expect(keys(mods.id[name] as MessageTree).sort(), `module ${name}`).toEqual(keys(mods.en[name] as MessageTree).sort())
    }
  })

  it('has no empty translations and keeps interpolation placeholders aligned', () => {
    expect(emptyValues(all.en)).toEqual([])
    expect(emptyValues(all.id)).toEqual([])
    const fe = flat(all.en)
    const fi = flat(all.id)
    const mismatched = Object.keys(fe).filter((k) => JSON.stringify(placeholders(fe[k])) !== JSON.stringify(placeholders(fi[k] ?? '')))
    expect(mismatched).toEqual([])
  })

  it('module namespaces do not shadow shared namespaces', () => {
    const shared = new Set(Object.keys(en))
    for (const name of Object.keys(moduleMessages().en)) expect(shared.has(name), name).toBe(false)
  })
})

describe('locale detection', () => {
  it('normalises tags', () => {
    expect(normalizeLocale('id-ID')).toBe('id')
    expect(normalizeLocale('in')).toBe('id')
    expect(normalizeLocale('en_US')).toBe('en')
    expect(normalizeLocale('fr')).toBeNull()
  })
  it('prefers the user preference, then the browser, then English', () => {
    localStorage.removeItem('tc.locale')
    expect(detectLocale('id', ['en-US'])).toBe('id')
    expect(detectLocale(undefined, ['fr-FR', 'id-ID'])).toBe('id')
    expect(detectLocale(undefined, ['fr-FR'])).toBe('en')
  })
  it('maps to Intl locales', () => {
    expect(intlLocale('id')).toBe('id-ID')
    expect(intlLocale('en')).toBe('en-GB')
  })
})
