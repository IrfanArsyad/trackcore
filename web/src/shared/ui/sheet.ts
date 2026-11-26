/** Snap logic for the mobile bottom sheet (TC-28-011). Heights in px. */
export type SheetSnap = 'peek' | 'half' | 'full'
export const SNAP_ORDER: SheetSnap[] = ['peek', 'half', 'full']

export function snapHeights(viewport: number, peek = 132): Record<SheetSnap, number> {
  return {
    peek: Math.min(peek, viewport),
    half: Math.round(viewport * 0.5),
    full: Math.round(viewport * 0.92),
  }
}

/**
 * Chooses the snap point after a drag: a fast flick (|velocity| > 0.5 px/ms)
 * moves one step in the flick direction, otherwise the nearest snap wins.
 * `velocity` > 0 means the sheet is growing (dragging up).
 */
export function resolveSnap(height: number, velocity: number, heights: Record<SheetSnap, number>, current: SheetSnap): SheetSnap {
  const idx = SNAP_ORDER.indexOf(current)
  if (velocity > 0.5) return SNAP_ORDER[Math.min(SNAP_ORDER.length - 1, idx + 1)]
  if (velocity < -0.5) return SNAP_ORDER[Math.max(0, idx - 1)]
  let best: SheetSnap = 'peek'
  let dist = Infinity
  for (const s of SNAP_ORDER) {
    const d = Math.abs(heights[s] - height)
    if (d < dist) {
      dist = d
      best = s
    }
  }
  return best
}

export function stepSnap(current: SheetSnap, dir: 1 | -1): SheetSnap {
  const idx = SNAP_ORDER.indexOf(current) + dir
  return SNAP_ORDER[Math.min(SNAP_ORDER.length - 1, Math.max(0, idx))]
}
