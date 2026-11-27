/**
 * Wire types for the native TrackCore API (apps/trackcore/docs/API-ROUTES.md).
 * JSON camelCase, UUID ids, ISO-8601 UTC strings, SI units (speed m/s,
 * distance m, durations s). Shapes mirror internal/core/contracts and the
 * module DTOs; fields not pinned by the backend are optional.
 */

export type UUID = string
export type ISODate = string
export type Attributes = Record<string, unknown>

export interface ListResponse<T> {
  items: T[]
  nextCursor?: string
  total?: number
}

export interface ErrorEnvelope {
  error: { code: string; message: string; requestId?: string; details?: unknown }
}

export interface FieldError {
  field: string
  message: string
}

// ------------------------------------------------------------ identity

export type Role = 'admin' | 'manager' | 'operator' | 'viewer'

export interface Principal {
  userId: UUID
  tenantId: UUID
  email: string
  name: string
  role: Role
  serverAdmin: boolean
  readonly: boolean
  deviceReadonly: boolean
  limitCommands: boolean
  deviceLimit: number
  userLimit: number
  language?: string
  timezone?: string
  method?: 'session' | 'token' | 'system'
  tenantName?: string
}

export interface SessionResponse {
  principal: Principal
  csrfToken: string
  /** Restricted session: TOTP enrolment required (security.totpEnforce). */
  totpSetupRequired?: boolean
}

/** Public map block of `GET /server/info`. */
export interface ServerMapInfo {
  attribution?: string
  defaultLatitude?: number
  defaultLongitude?: number
  defaultZoom?: number
  styleUrl?: string
  tileUrl?: string
}

export interface ServerInfo {
  version: string
  setupRequired: boolean
  registration: boolean
  oidcEnabled: boolean
  oidcForce: boolean
  totpEnforce?: boolean
  passwordMinLength?: number
  map?: ServerMapInfo
  languages?: string[]
}

export type SpeedUnit = 'kmh' | 'mph' | 'kn'
export type DistanceUnit = 'km' | 'mi' | 'nmi'
export type VolumeUnit = 'ltr' | 'usGal' | 'impGal'
export type CoordinateFormat = 'dd' | 'ddm' | 'dms'
export type ThemePref = 'system' | 'light' | 'dark'

export interface Preferences {
  language?: string
  timezone?: string
  speedUnit?: SpeedUnit
  distanceUnit?: DistanceUnit
  volumeUnit?: VolumeUnit
  coordinateFormat?: CoordinateFormat
  /** Basemap id from the `/tracking/map-config` catalogue. */
  mapLayer?: string
  theme?: ThemePref
  /** Map markers: directional arrow or vehicle icon from the device category. */
  markerStyle?: MarkerStylePref
  /** Desaturate raster basemaps (design default: on). */
  mapGrayscale?: boolean
}

export type MarkerStylePref = 'arrow' | 'icon'

export interface Account {
  id?: UUID
  email: string
  name: string
  phone?: string
  preferences: Preferences
  totpEnabled?: boolean
  role?: Role
}

export interface ApiToken {
  id: UUID
  name: string
  prefix?: string
  expiresAt?: ISODate | null
  createdAt?: ISODate
  lastUsedAt?: ISODate | null
  token?: string
}

export interface UserSession {
  id: string
  current?: boolean
  createdAt?: ISODate
  lastSeenAt?: ISODate
  expiresAt?: ISODate
  remoteAddr?: string
  userAgent?: string
}

export interface User {
  id: UUID
  serverAdmin?: boolean
  hasPassword?: boolean
  preferences?: Preferences
  lastLoginAt?: ISODate | null
  email: string
  name: string
  phone?: string
  role: Role
  readonly: boolean
  deviceReadonly: boolean
  limitCommands: boolean
  disabled: boolean
  expirationTime?: ISODate | null
  deviceLimit: number
  userLimit: number
  attributes: Attributes
  totpEnabled?: boolean
  createdAt?: ISODate
}

export interface Tenant {
  id: UUID
  name: string
  disabled?: boolean
  attributes?: Attributes
  createdAt?: ISODate
}

export interface PermissionLink {
  ownerType: string
  ownerId: UUID
  propertyType: string
  propertyId: UUID
}

// ------------------------------------------------------------ devices

export type ConnectionStatus = 'online' | 'offline' | 'unknown'

export interface Device {
  id: UUID
  legacyId?: number
  tenantId?: UUID
  uniqueId: string
  name: string
  groupId?: UUID | null
  calendarId?: UUID | null
  protocol?: string | null
  phone?: string
  model?: string
  contact?: string
  category?: string
  disabled: boolean
  expirationTime?: ISODate | null
  status: ConnectionStatus | string
  lastUpdate?: ISODate | null
  attributes: Attributes
  createdAt?: ISODate
  updatedAt?: ISODate
  // TrackedDevice extras (`/tracking/snapshot`, WebSocket):
  /** online | offline | unknown */
  connection?: ConnectionStatus | string
  /** Server-computed motion: moving | idle | stopped | unknown. */
  motion?: string
  favorite?: boolean
  positionId?: number
  fixTime?: ISODate
  latitude?: number
  longitude?: number
  speed?: number
  course?: number
  valid?: boolean
  address?: string | null
  sensors?: Attributes
}

export interface Group {
  id: UUID
  legacyId?: number
  name: string
  parentId?: UUID | null
  attributes: Attributes
  createdAt?: ISODate
  updatedAt?: ISODate
}

export interface ImportRow {
  row: number
  uniqueId: string
  status: 'created' | 'updated' | 'unchanged' | 'error'
  /** English server text (field errors joined as "field: message; …"). */
  message?: string
  /** Error code of the failed row (`validation_failed`, `conflict`, `quota_exceeded`, …). */
  code?: string
  /** Field errors of a `validation_failed` row (CSV column + message). */
  fields?: { field: string; message: string }[]
  /** Other error details (e.g. `{ deviceLimit }` for `quota_exceeded`). */
  details?: unknown
  deviceId?: UUID
}

export interface ImportReport {
  dryRun: boolean
  created: number
  updated: number
  /** Rows matching an existing device without any change (not written). */
  unchanged?: number
  errors: number
  rows: ImportRow[]
}

export const DEVICE_CATEGORIES = [
  'default', 'animal', 'bicycle', 'boat', 'bus', 'car', 'camper', 'crane', 'helicopter', 'motorcycle', 'offroad',
  'person', 'pickup', 'plane', 'ship', 'tractor', 'train', 'tram', 'trolleybus', 'truck', 'van', 'scooter',
] as const

// ------------------------------------------------------------ positions / tracking

export interface Network {
  [key: string]: unknown
}

export interface Position {
  id: number
  tenantId?: UUID
  deviceId: UUID
  protocol?: string
  serverTime: ISODate
  deviceTime: ISODate
  fixTime: ISODate
  valid: boolean
  outdated?: boolean
  latitude: number
  longitude: number
  altitude: number
  speed: number
  course: number
  accuracy: number
  address?: string | null
  network?: Network | null
  attributes: Attributes
  distance?: number
  totalDistance?: number
  geofenceIds?: UUID[]
}

export interface TrackingSnapshot {
  devices: Device[]
  positions: Position[]
  serverTime: ISODate
  /** Seconds after which a fix is stale (tracking.offlineTimeout). */
  staleAfter?: number
}

export interface MapLayerConfig {
  id: string
  name: string
  type?: 'raster' | 'vector' | 'geojson' | 'xyz' | 'wms'
  tiles?: string[]
  /** TileJSON URL, or a `{z}/{x}/{y}` template (as `/tracking/map-config` sends). */
  url?: string
  urlTemplate?: string
  default?: boolean
  enabled?: boolean
  /** Selectable basemap from the catalogue. */
  basemap?: boolean
  /** Dark basemap (light marker outlines). */
  dark?: boolean
  /** CSS colour for the picker swatch. */
  preview?: string
  tileSize?: number
  minZoom?: number
  maxZoom?: number
  attribution?: string
  grayscale?: boolean
  overlay?: boolean
  opacity?: number
  visible?: boolean
}

export interface MapConfig {
  layers: MapLayerConfig[]
  defaultLayer?: string
  attribution?: string
  center?: [number, number] | { latitude: number; longitude: number }
  zoom?: number
  glyphs?: string
  clustering?: { enabled?: boolean; maxZoom?: number; radius?: number }
}

export interface Event {
  id: UUID
  legacyId?: number
  deviceId: UUID
  type: string
  eventTime: ISODate
  positionId?: number | null
  geofenceId?: UUID | null
  maintenanceId?: UUID | null
  attributes: Attributes
}

export interface CommandUpdate {
  commandId: UUID
  deviceId: UUID
  state: string
  result?: string
}

export interface WebNotification {
  userId?: UUID
  eventId?: UUID
  type: string
  title: string
  message: string
  deviceId?: UUID
}

// ------------------------------------------------------------ history

export interface RoutePoint {
  id: number
  t: ISODate
  lat: number
  lon: number
  speed: number
  course: number
  stop?: boolean
  event?: string
}

export interface RouteSegment {
  fromIndex: number
  toIndex: number
  /** Label such as "20-60" (or legacy 1..5). */
  speedBand: number | string
  /** 0-based index into `HistoryRoute.bands`. */
  band?: number
}

/** Stop as embedded in `/history/route` (not the full trips Stop). */
export interface HistoryStop {
  startTime: ISODate
  endTime: ISODate
  duration: number
  latitude: number
  longitude: number
  positionId?: number
  pointIndex?: number
  source?: string
  address?: string | null
  idle?: boolean
}

export interface HistoryRoute {
  deviceId?: UUID
  from?: ISODate
  to?: ISODate
  points: RoutePoint[]
  segments: RouteSegment[]
  bands?: unknown[]
  stops: HistoryStop[]
  events: (Event & { pointIndex?: number; latitude?: number; longitude?: number })[]
  stats: Record<string, number | string | boolean | null>
  simplified?: boolean
  nextCursor?: string
}

export interface Trip {
  id: UUID
  deviceId: UUID
  startTime: ISODate
  endTime: ISODate
  startPositionId?: number
  endPositionId?: number
  startLat: number
  startLon: number
  endLat: number
  endLon: number
  startAddress?: string | null
  endAddress?: string | null
  distance: number
  averageSpeed: number
  maxSpeed: number
  duration: number
  spentFuel: number
  startOdometer: number
  endOdometer: number
  engineHours: number
  driverUniqueId?: string
  driverName?: string
  version?: number
  /** Ongoing trip. */
  open?: boolean
}

export interface Stop {
  id: UUID
  deviceId: UUID
  startTime: ISODate
  endTime: ISODate
  positionId?: number
  latitude: number
  longitude: number
  address?: string | null
  duration: number
  engineHours: number
  idle: boolean
  spentFuel: number
  startOdometer?: number
  endOdometer?: number
}

// ------------------------------------------------------------ other domains

export type GeofenceType = 'circle' | 'polygon' | 'polyline' | 'corridor'

export interface Geofence {
  id: UUID
  name: string
  description?: string
  type: GeofenceType
  geometry: GeoJSON.Geometry
  radius?: number | null
  width?: number | null
  calendarId?: UUID | null
  speedLimit?: number | null
  attributes: Attributes
}

export interface Driver {
  id: UUID
  name: string
  uniqueId: string
  /** Additional identifiers (RFID/iButton aliases). */
  identifiers?: string[]
  attributes: Attributes
}

export interface Maintenance {
  id: UUID
  name: string
  type: string
  start: number
  period: number
  attributes: Attributes
}

export interface Order {
  id: UUID
  uniqueId?: string
  description?: string
  fromAddress?: string
  toAddress?: string
  status?: string
  deviceId?: UUID | null
  attributes: Attributes
  createdAt?: ISODate
  updatedAt?: ISODate
}

export interface Poi {
  id: UUID
  name: string
  description?: string
  category?: string
  latitude: number
  longitude: number
  attributes: Attributes
}

export interface Calendar {
  id: UUID
  name: string
  data: string
  attributes: Attributes
}

export interface ComputedAttribute {
  id: UUID
  description: string
  attribute: string
  expression: string
  type: 'number' | 'boolean' | 'string'
  priority?: number
  attributes?: Attributes
}

export interface NotificationRule {
  id: UUID
  type: string
  description?: string
  always: boolean
  channels: string[]
  calendarId?: UUID | null
  commandId?: UUID | null
  attributes: Attributes
}

export interface SavedCommand {
  id: UUID
  description: string
  type: string
  textChannel?: boolean
  attributes: Attributes
}

export interface CommandType {
  type: string
  risky?: boolean
  channels?: string[]
  attributes?: CommandParamDef[]
  /** Legacy alias of `attributes`. */
  parameters?: CommandParamDef[]
}

export interface CommandParamDef {
  key: string
  type?: string
  required?: boolean
  min?: number
  max?: number
  maxLength?: number
  integer?: boolean
}

export interface CommandRecord {
  id: UUID
  deviceId: UUID
  type: string
  state: string
  channel?: string
  attributes?: Attributes
  result?: string | null
  error?: string | null
  createdAt?: ISODate
  updatedAt?: ISODate
  requiresApproval?: boolean
  approvedBy?: UUID | null
  userId?: UUID
  risky?: boolean
  transitions?: unknown[]
}

export interface Share {
  id: UUID
  name?: string
  deviceIds?: UUID[]
  groupIds?: UUID[]
  status?: string
  accessCount?: number
  lastAccessAt?: ISODate | null
  token?: string
  url?: string
  expiresAt: ISODate
  revokedAt?: ISODate | null
  createdAt?: ISODate
}

export interface SharePublicDevice {
  name: string
  latitude: number
  longitude: number
  speed: number
  course: number
  fixTime: ISODate
  status: string
}

export interface MediaItem {
  id: UUID
  deviceId: UUID
  contentType: string
  name: string
  size: number
  sha256?: string
  positionId?: number | null
  createdAt: ISODate
}

export interface ReportJob {
  id: UUID
  kind: string
  format: string
  status: string
  filters?: Record<string, unknown>
  createdAt?: ISODate
  finishedAt?: ISODate | null
  error?: string | null
}
