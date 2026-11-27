/**
 * TrackCore vehicle icon set — original top-down silhouettes (designed for
 * this project, not derived from any third-party icon set).
 *
 * Geometry: SVG path `d` strings in a `0 0 32 32` viewBox with the front of
 * the vehicle pointing UP (north), so a marker rotated by the position course
 * points in the direction of travel.
 *
 * `paths[0]` is the silhouette: filled with the status colour and outlined in
 * white. `paths[1…]` are detail overlays (windows, beds, hatches) painted on
 * top in translucent white (`DETAIL_OPACITY`), so they read as "glass"
 * on every status colour.
 */

export const VEHICLE_CATEGORIES = [
  'default',
  'animal',
  'bicycle',
  'boat',
  'bus',
  'car',
  'camper',
  'crane',
  'helicopter',
  'motorcycle',
  'offroad',
  'person',
  'pickup',
  'plane',
  'ship',
  'tractor',
  'train',
  'tram',
  'trolleybus',
  'truck',
  'van',
  'scooter',
] as const

export type VehicleCategory = (typeof VEHICLE_CATEGORIES)[number]

export interface VehicleIconDef {
  /** `paths[0]` = silhouette (status fill + white outline); the rest = detail overlays. */
  paths: string[]
}

/** Opacity of the white detail overlays. */
export const DETAIL_OPACITY = 0.55

export function isVehicleCategory(c: unknown): c is VehicleCategory {
  return typeof c === 'string' && (VEHICLE_CATEGORIES as readonly string[]).includes(c)
}

/** Normalises a device `category`; unknown or empty → 'default'. */
export function vehicleCategory(c?: string | null): VehicleCategory {
  const v = (c ?? '').trim()
  return isVehicleCategory(v) ? v : 'default'
}

/**
 * i18n key of a category label: the single source of truth for category
 * names (icon picker, device table, filters). Empty → default; unknown → null.
 */
export function categoryLabelKey(c?: string | null): string | null {
  const v = (c ?? '').trim() || 'default'
  return isVehicleCategory(v) ? `vehicles.categories.${v}` : null
}

const windscreen = 'M11.2 10.2q4.8-2 9.6 0l-1 4h-7.6z'

export const VEHICLE_ICONS: Record<VehicleCategory, VehicleIconDef> = {
  default: {
    // rounded arrow puck
    paths: ['M16 2.5c.9 0 1.6.6 2 1.5l8.2 20.6c.6 1.6-1 3-2.5 2.2L16 22.6l-7.7 4.2c-1.5.8-3.1-.6-2.5-2.2L14 4c.4-.9 1.1-1.5 2-1.5z', 'M16 8.5l4.2 11-4.2-2.3-4.2 2.3z'],
  },
  car: {
    paths: ['M12.5 3.5h7A3.5 3.5 0 0 1 23 7v18a3.5 3.5 0 0 1-3.5 3.5h-7A3.5 3.5 0 0 1 9 25V7a3.5 3.5 0 0 1 3.5-3.5z', windscreen, 'M12 22.2h8l.8 3.3q-4.8 1.4-9.6 0z'],
  },
  pickup: {
    paths: ['M12.5 2.5h7A3.5 3.5 0 0 1 23 6v21.5a2 2 0 0 1-2 2H11a2 2 0 0 1-2-2V6a3.5 3.5 0 0 1 3.5-3.5z', 'M11.2 8.8q4.8-2 9.6 0l-1 3.6h-7.6z', 'M11 17h10v10.5H11z'],
  },
  van: {
    paths: ['M11.8 2.5h8.4A2.8 2.8 0 0 1 23 5.3v21.4a2.8 2.8 0 0 1-2.8 2.8h-8.4A2.8 2.8 0 0 1 9 26.7V5.3a2.8 2.8 0 0 1 2.8-2.8z', 'M11 6.5q5-1.8 10 0l-.8 3.4h-8.4z', 'M12 25h8v2h-8z'],
  },
  truck: {
    paths: ['M12 1.5h8a2 2 0 0 1 2 2V9H10V3.5a2 2 0 0 1 2-2zM9.5 10.5h13v19.5h-13z', 'M11.5 3.2h9v3.3h-9z', 'M11.5 13h9v1.2h-9zM11.5 19h9v1.2h-9zM11.5 25h9v1.2h-9z'],
  },
  bus: {
    paths: ['M11.5 1.5h9A2.5 2.5 0 0 1 23 4v24a2.5 2.5 0 0 1-2.5 2.5h-9A2.5 2.5 0 0 1 9 28V4a2.5 2.5 0 0 1 2.5-2.5z', 'M11 3.8h10v3H11z', 'M13.5 11.5h5v3h-5zM13.5 19h5v3h-5z'],
  },
  camper: {
    paths: ['M12 2h8a3 3 0 0 1 3 3v22a3 3 0 0 1-3 3h-8a3 3 0 0 1-3-3V5a3 3 0 0 1 3-3z', 'M11 5.8q5-1.8 10 0l-.8 3.2h-8.4z', 'M13 13h6v4.5h-6z', 'M12.5 21h7v6h-7z'],
  },
  motorcycle: {
    paths: ['M15 2h2v6h5.5v2h-4.6l.9 7v8.2a2.8 2.8 0 0 1-5.6 0V17l.9-7H9.5V8H15z', 'M14.6 17.5h2.8v5.5h-2.8z'],
  },
  scooter: {
    paths: ['M15 2.5h2V7h4.5v2H18v4.4q2.2 1.2 2.2 4.3V25.5a4.2 4.2 0 0 1-8.4 0v-7.8q0-3.1 2.2-4.3V9h-3.5V7H15z', 'M14 18.5h4v5.5h-4z'],
  },
  bicycle: {
    paths: ['M15.1 2.5h1.8v27h-1.8zM9 8h14v1.9H9zM13.8 19.2h4.4v2.4h-4.4z'],
  },
  person: {
    paths: ['M16 4.5l3.2 5.2h-6.4zM8 16.5a8 4.6 0 1 0 16 0a8 4.6 0 1 0-16 0z', 'M12.6 16.5a3.4 3.4 0 1 0 6.8 0a3.4 3.4 0 1 0-6.8 0z'],
  },
  animal: {
    paths: [
      'M16 2.5c2 0 3.2 1.6 3.2 3.6S18 9.8 16 9.8s-3.2-1.7-3.2-3.7S14 2.5 16 2.5zM11 13c0-2 2-3.6 5-3.6s5 1.6 5 3.6v10c0 3-2 5-5 5s-5-2-5-5zM8.5 12.5h3v3.2h-3zM20.5 12.5h3v3.2h-3zM8.5 21.5h3v3.2h-3zM20.5 21.5h3v3.2h-3zM15.3 27.5h1.4v3.5h-1.4z',
    ],
  },
  boat: {
    paths: ['M16 2q6 7 6 15v10a3 3 0 0 1-3 3h-6a3 3 0 0 1-3-3V17q0-8 6-15z', 'M13 15.5h6v7.5h-6z'],
  },
  ship: {
    paths: ['M16 1q7.5 7 7.5 16v11.5A2.5 2.5 0 0 1 21 31H11a2.5 2.5 0 0 1-2.5-2.5V17Q8.5 8 16 1z', 'M12.5 10.5h7v2.6h-7zM12.5 14.6h7v2.6h-7z', 'M12 20h8v6.5h-8z'],
  },
  plane: {
    paths: [
      'M16 1.5c1 0 1.7 1 1.7 2.6v7.6L28 17.7v2.6l-10.3-3.1v6.6l3.5 2.6v2.1L16 27.3l-5.2 1.2v-2.1l3.5-2.6v-6.6L4 20.3v-2.6l10.3-6V4.1c0-1.6.7-2.6 1.7-2.6z',
    ],
  },
  helicopter: {
    paths: [
      'M16 6c2.5 0 4 2 4 5v4c0 2-1 3.5-2.5 4.2V28h2v1.8h-7V28h2v-8.8C13 18.5 12 17 12 15v-4c0-3 1.5-5 4-5zM4.6 6.9l1.3-1.3 21.5 19.6-1.3 1.3zM26.1 5.6l1.3 1.3L5.9 26.5l-1.3-1.3z',
      'M13.8 8.6q2.2-1.3 4.4 0v3h-4.4z',
    ],
  },
  tractor: {
    paths: ['M13 4h6v10h-6zM11 13.5h10v10H11zM8.8 5.5h3.2v5.5H8.8zM20 5.5h3.2v5.5H20zM5.5 15.5h5v11h-5zM21.5 15.5h5v11h-5z', 'M12.5 15h7v3.5h-7z'],
  },
  crane: {
    paths: ['M10.5 11.5h11v18h-11zM11 7.5h4.8v4H11zM16.8 1h2.6v17h-2.6z', 'M12.8 14h6.4v6h-6.4z', 'M11.8 8.6h2.8v1.8h-2.8z'],
  },
  offroad: {
    paths: ['M11 3.5h10a2 2 0 0 1 2 2V26a2 2 0 0 1-2 2H11a2 2 0 0 1-2-2V5.5a2 2 0 0 1 2-2zM7.4 6.5H9v5.5H7.4zM23 6.5h1.6v5.5H23zM7.4 19.5H9V25H7.4zM23 19.5h1.6V25H23zM13 28h6v2.6h-6z', 'M11 8.6q5-1.8 10 0l-.9 3.6h-8.2z', 'M12.5 15h7v8h-7z'],
  },
  train: {
    paths: ['M16 1.5q5 0 6 5V30.5H10V6.5q1-5 6-5z', 'M12 5.5h8l-.6 3h-6.8z', 'M12 13h8v2h-8zM12 18.5h8v2h-8zM12 24h8v2h-8z'],
  },
  tram: {
    paths: ['M12 1.5h8a2.2 2.2 0 0 1 2.2 2.2v24.6a2.2 2.2 0 0 1-2.2 2.2h-8a2.2 2.2 0 0 1-2.2-2.2V3.7A2.2 2.2 0 0 1 12 1.5z', 'M11.6 3.3h8.8v2.6h-8.8zM11.6 26.1h8.8v2.6h-8.8z', 'M13.8 14.4h4.4v1.4h-4.4z'],
  },
  trolleybus: {
    paths: ['M11.5 4h9A2.5 2.5 0 0 1 23 6.5v21a2.5 2.5 0 0 1-2.5 2.5h-9A2.5 2.5 0 0 1 9 27.5v-21A2.5 2.5 0 0 1 11.5 4z', 'M11 6.3h10v2.9H11z', 'M13 11h1.1v15.5H13zM17.9 11H19v15.5h-1.1z'],
  },
}
