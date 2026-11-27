import type { MapLayerConfig } from '@/shared/api/types'
import { isVector } from './style'

/** Pitch used by the 3D button (degrees); MapLibre allows up to 60 by default. */
export const TILT_3D_PITCH = 60

/**
 * Maximum camera pitch per basemap: vector styles can be tilted (extruded
 * buildings in "Liberty 3D"), raster tiles stay flat because tilted raster
 * tiles only blur. Every map stays 2D until the user tilts it.
 */
export function maxPitchFor(layer: MapLayerConfig | null | undefined): number {
  return isVector(layer) ? TILT_3D_PITCH : 0
}
