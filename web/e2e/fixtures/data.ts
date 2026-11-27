/**
 * Synthetic fixture data (no real GPS payloads). Shapes mirror the real
 * backend responses (internal/modules/<m>/WIRING.md, verified against a
 * running server): TrackedDevice snapshot, `{user,csrfToken,...}` session,
 * `/tracking/map-config`, `/history/route` with bands.
 */

export const TENANT = '00000000-0000-4000-8000-000000000001'
export const USER_ID = '00000000-0000-4000-8000-0000000000aa'

export const ids = {
  dev1: '11111111-1111-4111-8111-000000000001',
  dev2: '11111111-1111-4111-8111-000000000002',
  dev3: '11111111-1111-4111-8111-000000000003',
  dev4: '11111111-1111-4111-8111-000000000004',
  grp1: '22222222-2222-4222-8222-000000000001',
  grp2: '22222222-2222-4222-8222-000000000002',
  geo1: '33333333-3333-4333-8333-000000000001',
}

const now = () => new Date().toISOString()
const ago = (s: number) => new Date(Date.now() - s * 1000).toISOString()

export function principal(over: Record<string, unknown> = {}) {
  return {
    userId: USER_ID,
    tenantId: TENANT,
    email: 'admin@example.test',
    name: 'Ayu Admin',
    role: 'admin',
    serverAdmin: true,
    readonly: false,
    deviceReadonly: false,
    limitCommands: false,
    deviceLimit: -1,
    userLimit: -1,
    method: 'session',
    tenantName: 'Demo Logistics',
    ...over,
  }
}

export function devices() {
  return [
    { id: ids.dev1, uniqueId: '860000000000001', name: 'Toyota Hilux', groupId: ids.grp1, model: 'Hilux', contact: 'Budi', category: 'pickup', phone: '', disabled: false, status: 'online', lastUpdate: ago(10), attributes: {}, protocol: 'gt06' },
    { id: ids.dev2, uniqueId: '860000000000002', name: 'Mitsubishi Fuso', groupId: ids.grp1, model: 'Fuso', contact: 'Sari', category: 'truck', phone: '', disabled: false, status: 'online', lastUpdate: ago(20), attributes: {}, protocol: 'teltonika' },
    { id: ids.dev3, uniqueId: '860000000000003', name: 'Daihatsu Granmax', groupId: ids.grp2, model: 'Granmax', contact: '', category: 'van', phone: '', disabled: false, status: 'offline', lastUpdate: ago(3600), attributes: {}, protocol: 'osmand' },
    { id: ids.dev4, uniqueId: '860000000000004', name: 'Isuzu ELF', groupId: null, model: 'ELF', contact: 'Rudi', category: 'truck', phone: '', disabled: false, status: 'online', lastUpdate: ago(120), attributes: {}, protocol: 'gt06' },
  ]
}

function pos(id: number, deviceId: string, lat: number, lon: number, speed: number, course: number, attrs: Record<string, unknown> = {}, age = 10) {
  const t = ago(age)
  return {
    id,
    deviceId,
    protocol: 'gt06',
    serverTime: t,
    deviceTime: t,
    fixTime: t,
    valid: true,
    outdated: false,
    latitude: lat,
    longitude: lon,
    altitude: 20,
    speed,
    course,
    accuracy: 5,
    address: 'Jl. Sudirman, Jakarta',
    // engine `hours` is milliseconds (upstream convention)
    attributes: { ignition: speed > 0, batteryLevel: 87, sat: 9, hours: 48_720_000, motion: speed > 0, ...attrs },
    distance: 12,
    totalDistance: 120000,
  }
}

export function positions() {
  return [
    pos(1, ids.dev1, -6.2, 106.82, 17.8, 45),
    pos(2, ids.dev2, -6.22, 106.85, 13.3, 120),
    pos(3, ids.dev3, -6.25, 106.8, 0, 0, { ignition: false }, 3600),
    pos(4, ids.dev4, -6.18, 106.83, 0, 270, { ignition: true }, 120),
  ]
}

/** `/tracking/snapshot` + WebSocket device shape (DeviceInfo + live fields). */
export function trackedDevices() {
  const pos = positions()
  return devices().map((d) => {
    const p = pos.find((x) => x.deviceId === d.id)!
    const a = p.attributes as Record<string, unknown>
    // like the server: an offline device / a fix older than tracking.offlineTimeout is stale (motion unknown)
    const stale = d.status === 'offline' || Date.now() - Date.parse(p.fixTime) > 600_000
    const motion = stale ? 'unknown' : p.speed > 0.5 ? 'moving' : a.ignition ? 'idle' : 'stopped'
    return {
      ...d,
      connection: d.status,
      motion,
      stale,
      favorite: false,
      positionId: p.id,
      fixTime: p.fixTime,
      latitude: p.latitude,
      longitude: p.longitude,
      speed: p.speed,
      course: p.course,
      valid: true,
      address: p.address,
      sensors: a,
    }
  })
}

/** `POST/GET /session` body. */
export function sessionBody(p: Record<string, unknown>, csrfToken: string) {
  const { userId, ...rest } = p
  return {
    user: { id: userId, legacyId: 1, phone: '', disabled: false, expirationTime: null, attributes: {}, preferences: {}, totpEnabled: false, hasPassword: true, ...rest },
    csrfToken,
    method: 'password',
    expiresAt: new Date(Date.now() + 30 * 86400_000).toISOString(),
  }
}

export function groups() {
  return [
    { id: ids.grp1, name: 'Jakarta Fleet', parentId: null, attributes: {} },
    { id: ids.grp2, name: 'Vans', parentId: ids.grp1, attributes: {} },
  ]
}

export function geofences() {
  return [
    {
      id: ids.geo1,
      name: 'Depot',
      description: 'Main depot',
      type: 'circle',
      geometry: { type: 'Point', coordinates: [106.82, -6.2] },
      radius: 300,
      width: null,
      calendarId: null,
      speedLimit: null,
      attributes: {},
    },
  ]
}

export function serverInfo(over: Record<string, unknown> = {}) {
  return {
    version: '0.1.0-test',
    setupRequired: false,
    registration: false,
    oidcEnabled: false,
    oidcForce: false,
    totpEnforce: false,
    passwordMinLength: 10,
    map: { attribution: '© OpenStreetMap contributors', defaultLatitude: -6.21, defaultLongitude: 106.83, defaultZoom: 11, styleUrl: '', tileUrl: '/test-tiles/{z}/{x}/{y}.png' },
    languages: ['en', 'id'],
    ...over,
  }
}

/**
 * `GET /tracking/map-config`: basemap catalogue (`basemap: true`, raster tile
 * templates or vector style URLs, `dark`, `preview`) + tenant overlays.
 * Tiles point at the local test tile handler; the vector entry uses the
 * real same-origin `/map-styles/vivid.json` (its remote tiles are blocked).
 */
export function mapConfig() {
  const tiles = '/test-tiles/{z}/{x}/{y}.png'
  const osm = '© OpenStreetMap contributors'
  return {
    defaults: { latitude: -6.21, longitude: 106.83, zoom: 11 },
    tileUrl: tiles,
    attribution: osm,
    layers: [
      { id: 'osm', name: 'Standard', type: 'raster', url: tiles, attribution: osm, maxZoom: 19, basemap: true, preview: '#e8e4d8', default: true },
      { id: 'voyager', name: 'Classic', type: 'raster', url: tiles, attribution: `${osm} © CARTO`, maxZoom: 20, basemap: true, preview: '#f2efe9' },
      { id: 'dark', name: 'Dark', type: 'raster', url: tiles, attribution: `${osm} © CARTO`, maxZoom: 20, basemap: true, dark: true, preview: '#262626' },
      { id: 'vivid', name: 'Vivid navigation', type: 'vector', url: '/map-styles/vivid.json', attribution: `${osm} · OpenFreeMap · OpenMapTiles`, maxZoom: 20, basemap: true, preview: '#5ec8f2' },
      { id: 'satellite', name: 'Satellite', type: 'raster', url: tiles, attribution: 'Imagery © Esri', maxZoom: 19, basemap: true, dark: true, preview: '#3d4b2f' },
      // enabled tenant overlays from /map/layers are appended as `overlay:<id>`
      { id: 'overlay:sea', name: 'Sea marks', type: 'raster', source: 'xyz', url: tiles, attribution: 'OpenSeaMap', minZoom: 0, maxZoom: 18, overlay: true, opacity: 0.8, position: 0 },
    ],
    clustering: { enabled: true, maxZoom: 14, radius: 50 },
  }
}

/** `GET /history/route` (real shape: label bands, 0-based `band`, stops without ids). */
export function historyRoute() {
  const base = Date.now() - 3600_000
  const points = Array.from({ length: 30 }, (_, i) => ({
    id: 1000 + i,
    t: new Date(base + i * 60_000).toISOString(),
    lat: -6.2 + i * 0.001,
    lon: 106.82 + i * 0.0015,
    speed: i % 10 === 0 ? 0 : 5 + (i % 7) * 3,
    course: 60,
    ...(i === 10 ? { stop: true } : {}),
    ...(i === 20 ? { event: 'deviceOverspeed' } : {}),
  }))
  const bands = [
    { index: 0, label: '0-20', minKmh: 0, maxKmh: 20, minMps: 0, maxMps: 5.555555555555555 },
    { index: 1, label: '20-60', minKmh: 20, maxKmh: 60, minMps: 5.555555555555555, maxMps: 16.666666666666668 },
    { index: 2, label: '60-90', minKmh: 60, maxKmh: 90, minMps: 16.666666666666668, maxMps: 25 },
    { index: 3, label: '90+', minKmh: 90, minMps: 25 },
  ]
  return {
    deviceId: ids.dev1,
    from: new Date(base).toISOString(),
    to: new Date().toISOString(),
    points,
    segments: [
      { fromIndex: 0, toIndex: 10, speedBand: '0-20', band: 0 },
      { fromIndex: 10, toIndex: 20, speedBand: '20-60', band: 1 },
      { fromIndex: 20, toIndex: 29, speedBand: '60-90', band: 2 },
    ],
    bands,
    stops: [{ startTime: points[10].t, endTime: points[11].t, duration: 60, latitude: points[10].lat, longitude: points[10].lon, positionId: points[10].id, pointIndex: 10, source: 'trips' }],
    events: [
      { id: 'e1', deviceId: ids.dev1, type: 'deviceOverspeed', eventTime: points[20].t, positionId: points[20].id, attributes: { speed: 25, speedLimit: 22 }, pointIndex: 20, latitude: points[20].lat, longitude: points[20].lon },
    ],
    stats: { distance: 4200, duration: 1740, maxSpeed: 23, averageSpeed: 12, movingAverageSpeed: 14, points: 30, simplifiedPoints: 30, partial: false },
    timeline: [],
    simplified: false,
  }
}

/** `GET /media/limits` (any authenticated user). */
export function mediaLimits() {
  return {
    maxFileBytes: 20971520,
    contentTypes: ['audio/mpeg', 'image/jpeg', 'image/png', 'image/webp', 'video/mp4'],
    extensions: ['jpe', 'jpeg', 'jpg', 'mp3', 'mp4', 'png', 'webp'],
    retentionDays: 90,
    quotaLimited: true,
  }
}

export { now, ago }
