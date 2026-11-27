import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import type { CoordinateFormat, DistanceUnit, MarkerStylePref, Preferences, SpeedUnit, ThemePref, VolumeUnit } from '@/shared/api/types'
import { browserTimeZone, isValidTimeZone } from '@/shared/format/time'
import { detectLocale, setLocale, type AppLocale } from '@/shared/i18n'

const STORAGE_KEY = 'tc.prefs'

function loadLocal(): Preferences {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    return raw ? (JSON.parse(raw) as Preferences) : {}
  } catch {
    return {}
  }
}

function saveLocal(p: Preferences): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(p))
  } catch {
    /* storage unavailable */
  }
}

export function systemPrefersDark(): boolean {
  return typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-color-scheme: dark)').matches
}

export function resolveTheme(pref: ThemePref | undefined, systemDark = systemPrefersDark()): 'light' | 'dark' {
  if (pref === 'light' || pref === 'dark') return pref
  return systemDark ? 'dark' : 'light'
}

/**
 * User display preferences: language, timezone, units, theme, map layer.
 * Source of truth is `GET/PUT /account` preferences; a local copy keeps the
 * login page and offline reloads consistent.
 */
export const usePreferences = defineStore('preferences', () => {
  const prefs = ref<Preferences>(loadLocal())
  const systemDark = ref(systemPrefersDark())

  const locale = computed<AppLocale>(() => detectLocale(prefs.value.language))
  const timeZone = computed(() => (isValidTimeZone(prefs.value.timezone) ? prefs.value.timezone : browserTimeZone()))
  const speedUnit = computed<SpeedUnit>(() => prefs.value.speedUnit ?? 'kmh')
  const distanceUnit = computed<DistanceUnit>(() => prefs.value.distanceUnit ?? 'km')
  const volumeUnit = computed<VolumeUnit>(() => prefs.value.volumeUnit ?? 'ltr')
  const coordinateFormat = computed<CoordinateFormat>(() => prefs.value.coordinateFormat ?? 'dd')
  const themePref = computed<ThemePref>(() => prefs.value.theme ?? 'system')
  const theme = computed(() => resolveTheme(themePref.value, systemDark.value))
  const mapLayer = computed(() => prefs.value.mapLayer)
  const markerStyle = computed<MarkerStylePref>(() => (prefs.value.markerStyle === 'icon' ? 'icon' : 'arrow'))
  /** Grayscale raster basemaps unless the user turned it off (approved design direction). */
  const mapGrayscale = computed(() => prefs.value.mapGrayscale !== false)

  function apply(p: Partial<Preferences>): void {
    prefs.value = { ...prefs.value, ...p }
    saveLocal(prefs.value)
  }

  function replace(p: Preferences | undefined): void {
    prefs.value = { ...loadLocal(), ...(p ?? {}) }
    saveLocal(prefs.value)
  }

  if (typeof window !== 'undefined' && window.matchMedia) {
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const onChange = (e: MediaQueryListEvent) => (systemDark.value = e.matches)
    mq.addEventListener?.('change', onChange)
  }

  watch(
    theme,
    (t) => {
      if (typeof document === 'undefined') return
      document.documentElement.dataset.theme = t
      document.querySelector('meta[name="theme-color"]')?.setAttribute('content', t === 'dark' ? '#161618' : '#F7F7F5')
    },
    { immediate: true },
  )
  watch(locale, (l) => setLocale(l), { immediate: true })

  return {
    prefs,
    locale,
    timeZone,
    speedUnit,
    distanceUnit,
    volumeUnit,
    coordinateFormat,
    themePref,
    theme,
    mapLayer,
    markerStyle,
    mapGrayscale,
    apply,
    replace,
  }
})
