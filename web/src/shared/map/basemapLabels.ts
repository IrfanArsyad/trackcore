import type { MapLayerConfig } from '@/shared/api/types'

/** Built-in catalogue ids with localized names (`basemaps.<id>`); others use the server name. */
export const KNOWN_BASEMAPS = ['osm', 'voyager', 'positron', 'dark', 'liberty', 'bright', 'vivid', 'satellite', 'topo', 'tiles', 'style'] as const

export function basemapLabel(l: Pick<MapLayerConfig, 'id' | 'name'>, i18n: { t: (k: string) => string; te: (k: string) => boolean }): string {
  const key = `basemaps.${l.id}`
  return (KNOWN_BASEMAPS as readonly string[]).includes(l.id) && i18n.te(key) ? i18n.t(key) : l.name || l.id
}
