import type { Attributes, Poi } from '@/shared/api/types'
import type { FormModel } from '@/shared/crud/types'

// ---------------------------------------------------------------- POI form

/** Deep plain copy (FormDialog structuredClone()s `initial`; reactive proxies are not cloneable). */
export function toPlain<T>(v: T): T {
  return v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T)
}

export function poiDefaults(): FormModel {
  return { name: '', category: '', description: '', latitude: null, longitude: null, attributes: {} }
}

export function poiFromItem(p: Poi): FormModel {
  return { name: p.name, category: p.category ?? '', description: p.description ?? '', latitude: p.latitude, longitude: p.longitude, attributes: { ...(p.attributes ?? {}) } }
}

export function poiPayload(f: FormModel) {
  return {
    name: String(f.name ?? '').trim(),
    category: String(f.category ?? '').trim(),
    description: String(f.description ?? '').trim(),
    latitude: Number(f.latitude),
    longitude: Number(f.longitude),
    attributes: (f.attributes as Attributes) ?? {},
  }
}

export const validLat = (v: unknown) => typeof v === 'number' && Number.isFinite(v) && v >= -90 && v <= 90
export const validLon = (v: unknown) => typeof v === 'number' && Number.isFinite(v) && v >= -180 && v <= 180

export function roundCoord(v: number): number {
  return Math.round(v * 1e6) / 1e6
}

// ---------------------------------------------------------------- GeoJSON import

export interface GeoJsonCheck {
  ok: boolean
  points: number
  skipped: number
}

/** Client-side check before `POST /poi/import` (FeatureCollection of Points). */
export function inspectGeoJson(text: string): GeoJsonCheck {
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch {
    return { ok: false, points: 0, skipped: 0 }
  }
  const fc = data as { type?: string; features?: { geometry?: { type?: string } | null }[] }
  if (!fc || fc.type !== 'FeatureCollection' || !Array.isArray(fc.features)) return { ok: false, points: 0, skipped: 0 }
  const points = fc.features.filter((f) => f?.geometry?.type === 'Point').length
  return { ok: points > 0, points, skipped: fc.features.length - points }
}

/** One row of the server import report (`POST /poi/import?dryRun=`). */
export interface ImportRow {
  index: number
  name?: string
  status: string
  message?: string
  id?: string
}

/** `{dryRun, created, errors, rows:[{index, name?, status, message?, id?}]}` (poi ImportReport). */
export interface ImportReport {
  dryRun: boolean
  created: number
  errors: number
  rows: ImportRow[]
}

export function normalizeImportReport(res: unknown): ImportReport {
  const r = (res ?? {}) as Partial<ImportReport>
  const rows = Array.isArray(r.rows) ? r.rows : []
  return {
    dryRun: !!r.dryRun,
    created: typeof r.created === 'number' ? r.created : rows.filter((x) => x.status === 'created').length,
    errors: typeof r.errors === 'number' ? r.errors : rows.filter((x) => x.status === 'error').length,
    rows,
  }
}

// ---------------------------------------------------------------- external map layers

/**
 * Tenant overlay layers (`GET/PUT /map/layers`, poi module):
 * `{layers:[{id, name, type: xyz|wms, urlTemplate, attribution, minZoom,
 * maxZoom, opacity, enabled, position, updatedAt}]}`. PUT replaces the list
 * and accepts exactly what GET returns (`id`/`updatedAt` are ignored,
 * `position` orders the layers). Enabled layers also appear in
 * `/tracking/map-config` as `overlay:<id>`.
 */
export type LayerType = 'xyz' | 'wms'

export interface MapLayer {
  id?: string
  name: string
  type: LayerType
  urlTemplate: string
  attribution?: string
  minZoom?: number
  maxZoom?: number
  opacity?: number
  enabled?: boolean
  position?: number
  updatedAt?: string
}

export interface LayerDraft {
  key: number
  id?: string
  name: string
  type: LayerType
  urlTemplate: string
  attribution: string
  opacity: number | null
  minZoom: number | null
  maxZoom: number | null
  enabled: boolean
}

export type LayerField = 'name' | 'urlTemplate' | 'attribution' | 'opacity' | 'zoom'
export type LayerErrorCode = 'required' | 'url' | 'xyz' | 'wms' | 'attribution' | 'opacity' | 'zoom'
export type LayerErrors = Partial<Record<LayerField, LayerErrorCode>>

export const MAX_LAYERS = 20

/** Absolute http(s) URL with the placeholders the server requires for the layer type. */
export function templateError(url: string, type: LayerType): LayerErrorCode | null {
  const u = url.trim()
  if (!u) return 'required'
  if (!/^https?:\/\/[^/]+/i.test(u)) return 'url'
  if (type === 'wms') return u.includes('{bbox-epsg-3857}') ? null : 'wms'
  const zxy = u.includes('{z}') && u.includes('{x}') && (u.includes('{y}') || u.includes('{-y}'))
  return zxy || u.includes('{quadkey}') ? null : 'xyz'
}

export function validateLayers(list: LayerDraft[]): Record<number, LayerErrors> {
  const out: Record<number, LayerErrors> = {}
  for (const l of list) {
    const e: LayerErrors = {}
    if (!l.name.trim()) e.name = 'required'
    const te = templateError(l.urlTemplate, l.type)
    if (te) e.urlTemplate = te
    if (/[<>]/.test(l.attribution) || l.attribution.length > 500) e.attribution = 'attribution'
    if (l.opacity !== null && (Number.isNaN(l.opacity) || l.opacity < 0 || l.opacity > 1)) e.opacity = 'opacity'
    const zOk = (z: number | null) => z === null || (Number.isInteger(z) && z >= 0 && z <= 24)
    if (!zOk(l.minZoom) || !zOk(l.maxZoom) || (l.minZoom !== null && l.maxZoom !== null && l.minZoom > l.maxZoom)) e.zoom = 'zoom'
    if (Object.keys(e).length) out[l.key] = e
  }
  return out
}

export function layerFromApi(l: MapLayer, key: number): LayerDraft {
  return {
    key,
    id: l.id,
    name: l.name ?? '',
    type: l.type === 'wms' ? 'wms' : 'xyz',
    urlTemplate: l.urlTemplate ?? '',
    attribution: l.attribution ?? '',
    opacity: typeof l.opacity === 'number' ? l.opacity : null,
    minZoom: typeof l.minZoom === 'number' ? l.minZoom : null,
    maxZoom: typeof l.maxZoom === 'number' ? l.maxZoom : null,
    enabled: l.enabled !== false,
  }
}

/** PUT item in list order (`position`); omitted numbers take server defaults (min 0, max 22, opacity 1). */
export function layerToApi(d: LayerDraft, position = 0): MapLayer {
  const out: MapLayer = { name: d.name.trim(), type: d.type, urlTemplate: d.urlTemplate.trim(), attribution: d.attribution.trim(), enabled: d.enabled, position }
  if (d.id) out.id = d.id
  if (d.opacity !== null) out.opacity = d.opacity
  if (d.minZoom !== null) out.minZoom = d.minZoom
  if (d.maxZoom !== null) out.maxZoom = d.maxZoom
  return out
}

/** Maps server field paths `layers[i].field` onto draft keys (by list position). */
export function serverLayerErrors(fieldErrors: Record<string, string>, drafts: LayerDraft[]): Record<number, Partial<Record<LayerField, string>>> {
  const out: Record<number, Partial<Record<LayerField, string>>> = {}
  for (const [path, msg] of Object.entries(fieldErrors)) {
    const m = /^layers\[(\d+)\]\.(\w+)$/.exec(path)
    if (!m) continue
    const d = drafts[Number(m[1])]
    if (!d) continue
    const f = (m[2] === 'minZoom' || m[2] === 'maxZoom' ? 'zoom' : m[2]) as LayerField
    out[d.key] = { ...(out[d.key] ?? {}), [f]: msg }
  }
  return out
}

export function slugify(s: string): string {
  return s
    .toLowerCase()
    .normalize('NFKD')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}
