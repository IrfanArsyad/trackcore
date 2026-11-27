import type { MarkerState } from '@/shared/status/status'
import { DETAIL_OPACITY, VEHICLE_ICONS, isVehicleCategory, vehicleCategory, type VehicleCategory } from './icons'

/**
 * Raster vehicle marker images for MapLibre (`map.addImage`), generated from
 * the SVG silhouettes with Canvas 2D + Path2D. Images point north; symbol
 * layers rotate them with `icon-rotate: ['get', 'course']`.
 */
export interface DrawOptions {
  /** CSS pixel size of the square image (default 34). */
  size?: number
  /** Orange selection halo (like the arrow markers). */
  selected?: boolean
  /** Offline: white fill, status-colour outline. */
  hollow?: boolean
  /** Dark basemap: thicker white outline + soft dark shadow. */
  dark?: boolean
  /** Device pixel ratio of the bitmap (default 2). */
  pixelRatio?: number
}

const MARKER_STATES: readonly MarkerState[] = ['moving', 'idle', 'stationary', 'alarm', 'offline']

export function drawVehicleImage(category: string | null | undefined, fill: string, opts: DrawOptions = {}): ImageData | null {
  if (typeof document === 'undefined' || typeof Path2D === 'undefined') return null
  const ratio = opts.pixelRatio ?? 2
  const size = opts.size ?? 34
  const px = Math.round(size * ratio)
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = px
  let ctx: CanvasRenderingContext2D | null = null
  try {
    ctx = canvas.getContext('2d')
  } catch {
    return null
  }
  if (!ctx) return null
  const c = px / 2

  if (opts.selected) {
    ctx.beginPath()
    ctx.arc(c, c, px / 2 - 0.5, 0, Math.PI * 2)
    ctx.fillStyle = 'rgba(255,145,77,0.35)'
    ctx.fill()
  }

  const icon = VEHICLE_ICONS[vehicleCategory(category)]
  // the 32-unit icon fills ~78 % of the image (room for halo / outline)
  const scale = (px * (opts.selected ? 0.66 : 0.8)) / 32
  ctx.save()
  ctx.translate(c - 16 * scale, c - 16 * scale)
  ctx.scale(scale, scale)
  const body = new Path2D(icon.paths[0])
  ctx.lineJoin = 'round'
  ctx.lineCap = 'round'

  if (!opts.dark) {
    // subtle dark halo keeps the white outline visible on light maps
    ctx.strokeStyle = 'rgba(32,33,36,0.28)'
    ctx.lineWidth = (3.6 * ratio) / scale
    ctx.stroke(body)
  } else {
    ctx.shadowColor = 'rgba(0,0,0,0.6)'
    ctx.shadowBlur = 4 * ratio
  }
  ctx.strokeStyle = opts.hollow ? fill : '#ffffff'
  ctx.lineWidth = ((opts.dark ? 2.6 : 2) * ratio) / scale
  ctx.stroke(body)
  ctx.shadowBlur = 0
  ctx.shadowColor = 'transparent'
  if (opts.hollow) {
    // white ring outside the coloured outline, then white fill
    ctx.fillStyle = '#ffffff'
    ctx.fill(body)
  } else {
    ctx.fillStyle = fill
    ctx.fill(body)
  }
  ctx.fillStyle = opts.hollow ? fill : '#ffffff'
  ctx.globalAlpha = opts.hollow ? 0.5 : DETAIL_OPACITY
  for (const d of icon.paths.slice(1)) ctx.fill(new Path2D(d))
  ctx.globalAlpha = 1
  ctx.restore()
  return ctx.getImageData(0, 0, px, px)
}

/** Map image id: `vehicle-<category>-<state>[-selected]`. */
export function vehicleImageId(category: string | null | undefined, state: MarkerState, selected = false): string {
  return `vehicle-${vehicleCategory(category)}-${state}${selected ? '-selected' : ''}`
}

export function parseVehicleImageId(id: string): { category: VehicleCategory; state: MarkerState; selected: boolean } | null {
  const m = /^vehicle-([a-z]+)-([a-z]+)(-selected)?$/.exec(id)
  if (!m || !isVehicleCategory(m[1]) || !(MARKER_STATES as readonly string[]).includes(m[2])) return null
  return { category: m[1], state: m[2] as MarkerState, selected: !!m[3] }
}
