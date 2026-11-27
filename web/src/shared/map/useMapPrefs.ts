import type { MarkerStylePref, Preferences } from '@/shared/api/types'
import { usePreferences } from '@/shared/session/preferences'
import { useSession } from '@/shared/session/session'
import { toast } from '@/shared/composables/toast'

/**
 * Map display preferences (`mapLayer`, `markerStyle`, `mapGrayscale`):
 * applied optimistically, persisted with `PUT /account` and rolled back when
 * the request fails. Anonymous pages (public share) keep the choice in
 * localStorage only (the preferences store mirrors itself there).
 */
export function useMapPrefs() {
  const prefs = usePreferences()
  const session = useSession()

  async function update(p: Partial<Preferences>): Promise<boolean> {
    const prev: Partial<Preferences> = {}
    for (const k of Object.keys(p) as (keyof Preferences)[]) (prev as Record<string, unknown>)[k] = prefs.prefs[k]
    prefs.apply(p)
    if (!session.isAuthenticated) return true
    try {
      await session.updatePreferences(p)
      return true
    } catch (e) {
      prefs.apply(prev)
      toast.fromError(e)
      return false
    }
  }

  return {
    update,
    setBasemap: (id: string) => update({ mapLayer: id }),
    setMarkerStyle: (s: MarkerStylePref) => update({ markerStyle: s }),
    setGrayscale: (on: boolean) => update({ mapGrayscale: on }),
  }
}
