import { computed } from 'vue'
import { usePreferences } from '@/shared/session/preferences'
import { intlLocale } from '@/shared/i18n'
import * as u from '@/shared/format/units'
import * as tm from '@/shared/format/time'

/** Locale-, timezone- and unit-aware formatters bound to user preferences. */
export function useFormat() {
  const prefs = usePreferences()
  const loc = computed(() => intlLocale(prefs.locale))
  return {
    locale: loc,
    timeZone: computed(() => prefs.timeZone),
    speedUnit: computed(() => prefs.speedUnit),
    distanceUnit: computed(() => prefs.distanceUnit),
    speed: (ms: number | null | undefined) => u.formatSpeed(ms, prefs.speedUnit, loc.value),
    speedValue: (ms: number) => u.convertSpeed(ms, prefs.speedUnit),
    speedLabel: () => u.SPEED_LABEL[prefs.speedUnit],
    distance: (m: number | null | undefined) => u.formatDistance(m, prefs.distanceUnit, loc.value),
    volume: (l: number | null | undefined) => u.formatVolume(l, prefs.volumeUnit, loc.value),
    number: (v: number | null | undefined, digits = 2) => u.formatNumber(v, loc.value, digits),
    bytes: (b: number) => u.formatBytes(b, loc.value),
    coords: (lat: number, lon: number) => u.formatCoordinates(lat, lon, prefs.coordinateFormat),
    dateTime: (v: string | number | Date | null | undefined) => tm.formatDateTime(v, loc.value, prefs.timeZone),
    date: (v: string | number | Date | null | undefined) => tm.formatDate(v, loc.value, prefs.timeZone),
    time: (v: string | number | Date | null | undefined) => tm.formatTime(v, loc.value, prefs.timeZone),
    relative: (v: string | number | Date | null | undefined, now?: number) => tm.formatRelative(v, loc.value, now),
    duration: (s: number | null | undefined) => tm.formatDuration(s, loc.value),
  }
}

export type Formatter = ReturnType<typeof useFormat>
