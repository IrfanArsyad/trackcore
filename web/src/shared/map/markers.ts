import type { ExpressionSpecification, Map as MlMap } from 'maplibre-gl'
import type { MarkerStylePref } from '@/shared/api/types'
import type { MarkerState } from '@/shared/status/status'
import { drawVehicleImage, parseVehicleImageId } from '@/modules/vehicles/draw'

/**
 * Vehicle marker images for symbol layers (TC-07-005), rotated by
 * `icon-rotate: ['get','course']`:
 *
 * - `markerStyle=arrow`: status-coloured circle with a white arrow,
 *   `marker-<state>[-selected]` (all registered at once);
 * - `markerStyle=icon`: top-down vehicle silhouette for the device category,
 *   `vehicle-<category>-<state>[-selected]`, generated lazily on
 *   MapLibre `styleimagemissing` (22 categories × 5 states × 2).
 *
 * Images are drawn with light outlines and a stronger halo on dark basemaps.
 */
export const MARKER_STATES: MarkerState[] = ['moving', 'idle', 'stationary', 'alarm', 'offline']

export function markerColors(): Record<MarkerState, string> {
  const css = getComputedStyle(document.documentElement)
  const v = (n: string, fb: string) => css.getPropertyValue(n).trim() || fb
  return {
    moving: v('--tc-moving', '#008567'),
    idle: v('--tc-idle', '#F59E0B'),
    stationary: v('--tc-stationary', '#929292'),
    alarm: v('--tc-alarm', '#DC2626'),
    offline: v('--tc-stationary', '#929292'),
  }
}

export function drawMarker(color: string, size: number, opts: { selected?: boolean; hollow?: boolean; dark?: boolean } = {}): ImageData | null {
  const ratio = 2
  const px = size * ratio
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = px
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  const c = px / 2
  const r = px / 2 - 3 * ratio
  if (opts.selected) {
    ctx.beginPath()
    ctx.arc(c, c, px / 2 - 0.5, 0, Math.PI * 2)
    ctx.fillStyle = 'rgba(255,145,77,0.35)'
    ctx.fill()
  }
  if (opts.dark) {
    // soft dark halo keeps the white outline readable on dark/satellite maps
    ctx.beginPath()
    ctx.arc(c, c, r + 1.5 * ratio, 0, Math.PI * 2)
    ctx.fillStyle = 'rgba(0,0,0,0.45)'
    ctx.fill()
  }
  ctx.beginPath()
  ctx.arc(c, c, r, 0, Math.PI * 2)
  ctx.fillStyle = opts.hollow ? '#ffffff' : color
  ctx.fill()
  ctx.lineWidth = (opts.dark ? 2.6 : 2) * ratio
  ctx.strokeStyle = opts.hollow ? color : '#ffffff'
  ctx.stroke()
  // arrow pointing north (rotated by the map)
  const s = r * 0.62
  ctx.beginPath()
  ctx.moveTo(c, c - s)
  ctx.lineTo(c + s * 0.62, c + s * 0.72)
  ctx.lineTo(c, c + s * 0.35)
  ctx.lineTo(c - s * 0.62, c + s * 0.72)
  ctx.closePath()
  ctx.fillStyle = opts.hollow ? color : '#ffffff'
  ctx.fill()
  return ctx.getImageData(0, 0, px, px)
}

function putImage(map: MlMap, name: string, img: ImageData) {
  if (map.hasImage(name)) map.updateImage(name, img)
  else map.addImage(name, img, { pixelRatio: 2 })
}

export function registerMarkerImages(map: MlMap, dark = false, size = 30): void {
  const colors = markerColors()
  for (const s of MARKER_STATES) {
    for (const selected of [false, true]) {
      const img = drawMarker(colors[s], selected ? size + 12 : size, { selected, hollow: s === 'offline', dark })
      if (img) putImage(map, `marker-${s}${selected ? '-selected' : ''}`, img)
    }
  }
}

/** Draws and registers one `vehicle-…` image; returns false for foreign ids. */
export function ensureVehicleImage(map: MlMap, id: string, dark = false): boolean {
  const p = parseVehicleImageId(id)
  if (!p) return false
  const img = drawVehicleImage(p.category, markerColors()[p.state], { selected: p.selected, hollow: p.state === 'offline', dark })
  if (img) putImage(map, id, img)
  return true
}

/** `styleimagemissing` handler: arrow images at once, vehicle images on demand. */
export function onMissingImage(map: MlMap, id: string, dark: boolean): void {
  if (id.startsWith('vehicle-')) ensureVehicleImage(map, id, dark)
  else if (id.startsWith('marker-')) registerMarkerImages(map, dark)
}

/** Re-draws every registered marker image (theme, basemap darkness or colour changes). */
export function refreshMarkerImages(map: MlMap, dark: boolean): void {
  // during a style reload images are dropped anyway and come back via styleimagemissing
  if (typeof map.isStyleLoaded === 'function' && !map.isStyleLoaded()) return
  registerMarkerImages(map, dark)
  const list = typeof map.listImages === 'function' ? map.listImages() : []
  for (const id of list) if (id.startsWith('vehicle-')) ensureVehicleImage(map, id, dark)
}

/**
 * `icon-image` expression for features with `state`, `selected` and (for
 * icons) `category` properties.
 */
export function markerImageExpression(style: MarkerStylePref): ExpressionSpecification {
  const suffix: ExpressionSpecification = ['case', ['to-boolean', ['get', 'selected']], '-selected', '']
  if (style === 'icon') return ['concat', 'vehicle-', ['coalesce', ['get', 'category'], 'default'], '-', ['get', 'state'], suffix]
  return ['concat', 'marker-', ['get', 'state'], suffix]
}
