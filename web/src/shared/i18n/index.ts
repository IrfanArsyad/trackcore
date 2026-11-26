import { createI18n } from 'vue-i18n'
import en from './locales/en'
import id from './locales/id'

/**
 * Indonesian + English localization (TC-28-012).
 *
 * Shared strings live in ./locales/{en,id}.ts. Each domain module may add a
 * `src/modules/<module>/locales.ts` exporting `{ en: {...}, id: {...} }`; it
 * is merged under the `<module>` namespace (e.g. `devices.title`). A unit test
 * enforces identical key sets for both languages.
 */

export const SUPPORTED_LOCALES = ['en', 'id'] as const
export type AppLocale = (typeof SUPPORTED_LOCALES)[number]

export type MessageTree = { [key: string]: string | MessageTree }
export interface ModuleLocales {
  en: MessageTree
  id: MessageTree
}

const moduleFiles = import.meta.glob<{ default: ModuleLocales }>('../../modules/*/locales.ts', { eager: true })

export function moduleMessages(): Record<AppLocale, MessageTree> {
  const out: Record<AppLocale, MessageTree> = { en: {}, id: {} }
  for (const [path, mod] of Object.entries(moduleFiles)) {
    const name = path.split('/').slice(-2, -1)[0]
    out.en[name] = mod.default.en
    out.id[name] = mod.default.id
  }
  return out
}

export function buildMessages(): Record<AppLocale, MessageTree> {
  const mods = moduleMessages()
  return { en: { ...en, ...mods.en }, id: { ...id, ...mods.id } }
}

export function normalizeLocale(tag: string | null | undefined): AppLocale | null {
  if (!tag) return null
  const base = tag.toLowerCase().split(/[-_]/)[0]
  if (base === 'in') return 'id' // legacy Java/Android tag
  return (SUPPORTED_LOCALES as readonly string[]).includes(base) ? (base as AppLocale) : null
}

const STORAGE_KEY = 'tc.locale'

export function storedLocale(): AppLocale | null {
  try {
    return normalizeLocale(localStorage.getItem(STORAGE_KEY))
  } catch {
    return null
  }
}

export function detectLocale(preference?: string | null, navLanguages: readonly string[] = navigator.languages ?? []): AppLocale {
  const pref = normalizeLocale(preference)
  if (pref) return pref
  const stored = storedLocale()
  if (stored) return stored
  for (const l of navLanguages) {
    const n = normalizeLocale(l)
    if (n) return n
  }
  return 'en'
}

export const i18n = createI18n({
  legacy: false,
  globalInjection: true,
  locale: detectLocale(),
  fallbackLocale: 'en',
  messages: buildMessages(),
  missingWarn: false,
  fallbackWarn: false,
})

export function setLocale(l: AppLocale): void {
  i18n.global.locale.value = l
  document.documentElement.lang = l
  try {
    localStorage.setItem(STORAGE_KEY, l)
  } catch {
    /* storage unavailable */
  }
}

/** BCP-47 tag used for Intl formatters. */
export function intlLocale(l: string): string {
  return l === 'id' ? 'id-ID' : 'en-GB'
}

/** Translate helper usable outside components (stores, router). */
export function t(key: string, named?: Record<string, unknown>): string {
  return named ? i18n.global.t(key, named) : i18n.global.t(key)
}

export function te(key: string): boolean {
  return i18n.global.te(key)
}
