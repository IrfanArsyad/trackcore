import { isApiError } from '@/shared/api/client'

// ------------------------------------------------------------ hex

/** Strips whitespace, `0x` prefixes and common byte separators. */
export function normalizeHex(input: string): string {
  return input.replace(/0x/gi, '').replace(/[\s:,-]/g, '').toLowerCase()
}

export function isValidHex(hex: string): boolean {
  return hex.length > 0 && hex.length % 2 === 0 && /^[0-9a-f]+$/i.test(hex)
}

export function hexToBytes(hex: string): Uint8Array {
  const h = normalizeHex(hex)
  const out = new Uint8Array(Math.floor(h.length / 2))
  for (let i = 0; i < out.length; i++) out[i] = parseInt(h.slice(i * 2, i * 2 + 2), 16)
  return out
}

export function base64ToHex(b64: string): string {
  try {
    const bin = atob(b64)
    let s = ''
    for (let i = 0; i < bin.length; i++) s += bin.charCodeAt(i).toString(16).padStart(2, '0')
    return s
  } catch {
    return ''
  }
}

/**
 * Classic hex dump: `00000000  01 02 … 08  09 … 10  |ascii...........|`,
 * 16 bytes per line, non-printable bytes shown as `.`.
 */
export function hexDump(input: string | Uint8Array): string {
  const bytes = typeof input === 'string' ? hexToBytes(input) : input
  const lines: string[] = []
  for (let off = 0; off < bytes.length; off += 16) {
    const chunk = bytes.subarray(off, off + 16)
    const hex: string[] = []
    for (let i = 0; i < 16; i++) {
      hex.push(i < chunk.length ? chunk[i].toString(16).padStart(2, '0') : '  ')
      if (i === 7) hex.push('')
    }
    const ascii = Array.from(chunk, (b) => (b >= 0x20 && b < 0x7f ? String.fromCharCode(b) : '.')).join('')
    lines.push(`${off.toString(16).padStart(8, '0')}  ${hex.join(' ')}  |${ascii}|`)
  }
  return lines.join('\n')
}

// ------------------------------------------------------------ packets

/**
 * `GET /admin/packets` item: `{id,time,protocol,transport,direction:in|out,remote,
 * uniqueId?,length,truncated,note?,hex}` (redacted hex, keyset cursor = packet id).
 */
export interface Packet {
  id: string
  time?: string
  protocol: string
  transport?: string
  uniqueId?: string
  direction?: string
  remote?: string
  length: number
  truncated?: boolean
  note?: string
  hex: string
}

export function normalizePacket(raw: Record<string, unknown>, index: number): Packet {
  const hexRaw =
    typeof raw.hex === 'string' ? raw.hex : typeof raw.data === 'string' && /^[0-9a-f\s]*$/i.test(raw.data) ? raw.data : typeof raw.base64 === 'string' ? base64ToHex(raw.base64) : ''
  const hex = normalizeHex(hexRaw)
  const time = (raw.time ?? raw.timestamp ?? raw.capturedAt ?? raw.createdAt) as string | undefined
  return {
    id: String(raw.id ?? `${time ?? ''}-${index}`),
    time,
    protocol: String(raw.protocol ?? ''),
    transport: (raw.transport as string | undefined) ?? undefined,
    truncated: raw.truncated === true,
    note: (raw.note as string | undefined) || undefined,
    uniqueId: (raw.uniqueId as string | undefined) || undefined,
    direction: (raw.direction as string | undefined) ?? undefined,
    remote: (raw.remote ?? raw.remoteAddress) as string | undefined,
    length: typeof raw.length === 'number' ? raw.length : typeof raw.size === 'number' ? raw.size : hex.length / 2,
    hex,
  }
}

// ------------------------------------------------------------ modules

/**
 * `GET /admin/modules` item: `{id,version,description,required,dependencies,dependents,
 * enabled (effective now),running,startedAt,error,desiredEnabled (persisted),pinnedByConfig,
 * restartRequired}`. The switch reflects `desiredEnabled`.
 */
export interface ModuleInfo {
  id: string
  name: string
  version?: string
  description?: string
  required: boolean
  /** Effective state of the running process. */
  enabled: boolean
  /** Persisted state applied after restart. */
  desiredEnabled: boolean
  running: boolean
  error?: string
  pinned: boolean
  dependencies: string[]
  dependents: string[]
  restartRequired: boolean
}

function strList(v: unknown): string[] {
  return Array.isArray(v) ? v.map((x) => (typeof x === 'string' ? x : String((x as { id?: unknown })?.id ?? x))) : []
}

export function normalizeModule(raw: Record<string, unknown>): ModuleInfo {
  return {
    id: String(raw.id ?? raw.name ?? ''),
    name: String(raw.name ?? raw.id ?? ''),
    version: raw.version as string | undefined,
    description: raw.description as string | undefined,
    required: !!raw.required,
    enabled: raw.enabled !== false,
    desiredEnabled: typeof raw.desiredEnabled === 'boolean' ? raw.desiredEnabled : raw.enabled !== false,
    running: raw.running === undefined ? raw.enabled !== false : !!raw.running,
    error: raw.error ? String(raw.error) : undefined,
    pinned: !!raw.pinnedByConfig,
    dependencies: strList(raw.dependencies),
    dependents: strList(raw.dependents),
    restartRequired: !!raw.restartRequired,
  }
}

/** Applies a `PUT /admin/modules/{id}` result `{id,enabled,restartRequired}` to a module. */
export function applyModuleChange(m: ModuleInfo, res: unknown, requested: boolean): ModuleInfo {
  const r = res && typeof res === 'object' ? (res as Record<string, unknown>) : {}
  return {
    ...m,
    desiredEnabled: typeof r.enabled === 'boolean' ? r.enabled : requested,
    restartRequired: typeof r.restartRequired === 'boolean' ? r.restartRequired : true,
  }
}

export interface DependencyProblem {
  message: string
  /** Modules blocking the change (dependents to disable or dependencies to enable). */
  dependents: string[]
  dependencies: string[]
  requestId?: string
}

/**
 * Extracts the blocking modules from a dependency error. The admin module
 * answers 409 with `{enabledDependents:[..]}` (disable blocked) or
 * `{disabledDependencies:[..]}` (enable blocked); other shapes
 * (`{dependents}`, `{dependencies}`, string lists, field errors) are accepted too.
 */
export function dependencyProblem(err: unknown, enabling: boolean): DependencyProblem | null {
  if (!isApiError(err)) return null
  const d = err.details
  let dependents: string[] = []
  let dependencies: string[] = []
  if (Array.isArray(d)) {
    for (const x of d) {
      if (typeof x === 'string') (enabling ? dependencies : dependents).push(x)
      else if (x && typeof x === 'object') {
        const f = String((x as { field?: unknown }).field ?? '')
        const items = String((x as { message?: unknown }).message ?? '')
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean)
        if (f.startsWith('dependent')) dependents.push(...items)
        else if (f.startsWith('dependenc') || f === 'missing') dependencies.push(...items)
      }
    }
  } else if (d && typeof d === 'object') {
    const o = d as Record<string, unknown>
    dependents = strList(o.enabledDependents ?? o.dependents)
    dependencies = strList(o.disabledDependencies ?? o.dependencies ?? o.missing)
  }
  return { message: err.message, dependents, dependencies, requestId: err.requestId }
}

// ------------------------------------------------------------ misc

export type Tone = 'ok' | 'warn' | 'bad' | 'neutral'

const OK = ['ok', 'healthy', 'up', 'pass', 'passing', 'ready', 'running', 'active', 'success', 'succeeded', 'completed', 'complete', 'done', 'enabled', 'listening', 'serving']
const WARN = ['degraded', 'warn', 'warning', 'pending', 'queued', 'retry', 'retrying', 'starting', 'stopping', 'restarting', 'in_progress', 'inprogress', 'scheduled']
const BAD = ['down', 'error', 'failed', 'fail', 'failure', 'unhealthy', 'critical', 'notready', 'not_ready', 'unavailable']

export function toneOf(status: string | null | undefined): Tone {
  const s = String(status ?? '').toLowerCase().replace(/[\s-]/g, '_')
  if (OK.includes(s)) return 'ok'
  if (WARN.includes(s)) return 'warn'
  if (BAD.includes(s)) return 'bad'
  return 'neutral'
}

/** Flattens nested statistics into `[label path, value]` pairs (numbers/strings/booleans). */
export function flattenStats(obj: unknown, prefix = ''): [string, string | number | boolean][] {
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) return []
  const out: [string, string | number | boolean][] = []
  for (const [k, v] of Object.entries(obj as Record<string, unknown>)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) out.push(...flattenStats(v, key))
    else if (typeof v === 'number' || typeof v === 'string' || typeof v === 'boolean') out.push([key, v])
  }
  return out
}

export interface HealthComponent {
  name: string
  /** i18n key + params for the display name (falls back to `name`). */
  label?: { key: string; params?: Record<string, unknown> }
  status: string
  message?: string
  latencyMs?: number
}

export interface DiskInfo {
  purpose: string
  path: string
  freeBytes: number
  totalBytes: number
  freePercent: number
  error?: string
}

export interface AdminHealth {
  status: string
  time?: string
  problems: string[]
  components: HealthComponent[]
  database?: { ok: boolean; latencyMs?: number; maxConns?: number; acquiredConns?: number; idleConns?: number; error?: string }
  disks: DiskInfo[]
}

/**
 * `GET /admin/health` → `{status: ok|degraded|down, time, problems[], database{ok,latencyMs,
 * maxConns,acquiredConns,idleConns,error?}, outbox[], jobs[], modules[{manifest:{id},enabled,
 * running,error?}], disks[{purpose,path,freeBytes,totalBytes,freePercent,error?}]}`.
 */
export function normalizeAdminHealth(raw: unknown): AdminHealth {
  if (!raw || typeof raw !== 'object') return { status: 'unknown', problems: [], components: [], disks: [] }
  const r = raw as Record<string, unknown>
  const components: HealthComponent[] = []
  const db = r.database as AdminHealth['database'] | undefined
  if (db && typeof db === 'object') {
    components.push({ name: 'database', label: { key: 'admin.health.database' }, status: db.ok ? 'ok' : 'error', message: db.error, latencyMs: db.latencyMs })
  }
  if (Array.isArray(r.modules)) {
    for (const m of r.modules as Record<string, unknown>[]) {
      const man = (m.manifest ?? {}) as Record<string, unknown>
      const id = String(man.id ?? m.id ?? '')
      if (!id) continue
      const status = m.error ? 'error' : m.enabled === false ? 'disabled' : m.running ? 'running' : 'stopped'
      components.push({ name: id, label: { key: 'admin.health.module', params: { id } }, status, message: m.error ? String(m.error) : undefined })
    }
  }
  const disks = Array.isArray(r.disks)
    ? (r.disks as Record<string, unknown>[]).map((d) => ({
        purpose: String(d.purpose ?? ''),
        path: String(d.path ?? ''),
        freeBytes: Number(d.freeBytes ?? 0),
        totalBytes: Number(d.totalBytes ?? 0),
        freePercent: Number(d.freePercent ?? 0),
        error: d.error ? String(d.error) : undefined,
      }))
    : []
  if (!components.length) components.push(...normalizeHealth(raw).components)
  return {
    status: String(r.status ?? 'unknown'),
    time: r.time as string | undefined,
    problems: Array.isArray(r.problems) ? r.problems.map(String) : [],
    components,
    database: db,
    disks,
  }
}

/** Generic `{status, components|checks|details}` health/readiness payloads (e.g. `/readyz`). */
export function normalizeHealth(raw: unknown): { status: string; components: HealthComponent[] } {
  if (!raw || typeof raw !== 'object') return { status: 'unknown', components: [] }
  const r = raw as Record<string, unknown>
  const src = r.components ?? r.checks ?? r.details
  const components: HealthComponent[] = []
  const push = (name: string, v: unknown) => {
    if (v && typeof v === 'object') {
      const o = v as Record<string, unknown>
      components.push({
        name: String(o.name ?? name),
        status: String(o.status ?? (o.ok === true ? 'ok' : o.ok === false ? 'error' : 'unknown')),
        message: (o.message ?? o.error) as string | undefined,
        latencyMs: typeof o.latencyMs === 'number' ? o.latencyMs : undefined,
      })
    } else if (typeof v === 'string') components.push({ name, status: v })
    else if (typeof v === 'boolean') components.push({ name, status: v ? 'ok' : 'error' })
  }
  if (Array.isArray(src)) src.forEach((v, i) => push(String((v as { name?: unknown })?.name ?? i), v))
  else if (src && typeof src === 'object') for (const [k, v] of Object.entries(src)) push(k, v)
  const worst = components.some((c) => toneOf(c.status) === 'bad') ? 'error' : components.some((c) => toneOf(c.status) === 'warn') ? 'degraded' : 'ok'
  return { status: String(r.status ?? (components.length ? worst : 'unknown')), components }
}

// ------------------------------------------------------------ protocols

export const TRANSPORTS = ['tcp', 'udp', 'http'] as const

/**
 * `GET /admin/protocols` item (gateway ProtocolView): `{id,name,transports (supported),
 * defaultPort,commands,status: implemented|candidate,upstream,auth,notes,
 * config:{enabled,port,host?,transports,tls,source: default|config|override},
 * runtime:{running,listeners:[{transport,address}],startedAt?,error?,sessions,udp?}}`.
 */
export interface ProtocolInfo {
  id: string
  name: string
  /** implemented | candidate (inventory only, cannot be enabled). */
  status: string
  supportedTransports: string[]
  enabled: boolean
  port: number | null
  transports: string[]
  source?: string
  state: string
  error?: string
  connections?: number
  listeners: string[]
  notes?: string
}

function transportList(tr: unknown): string[] {
  if (Array.isArray(tr)) return tr.map((x) => String(x).toLowerCase())
  if (typeof tr === 'string')
    return tr
      .split(/[,\s]+/)
      .filter(Boolean)
      .map((x) => x.toLowerCase())
  return []
}

export function normalizeProtocol(raw: Record<string, unknown>): ProtocolInfo {
  const cfg = (raw.config && typeof raw.config === 'object' ? raw.config : raw) as Record<string, unknown>
  const rt = (raw.runtime && typeof raw.runtime === 'object' ? raw.runtime : raw) as Record<string, unknown>
  const supported = transportList(raw.transports ?? raw.transport)
  const transports = raw.config ? transportList(cfg.transports) : supported
  const enabled = cfg.enabled !== false
  const error = rt.error ? String(rt.error) : undefined
  let state: string
  if (typeof raw.state === 'string') state = raw.state
  else if (error) state = 'error'
  else if (!enabled) state = 'disabled'
  else if (rt.running === true) state = 'running'
  else if (rt.running === false) state = 'stopped'
  else state = 'unknown'
  const sessions = typeof rt.sessions === 'number' ? rt.sessions : typeof raw.connections === 'number' ? raw.connections : undefined
  const listeners = Array.isArray(rt.listeners)
    ? (rt.listeners as Record<string, unknown>[]).map((l) => `${String(l.transport ?? '').toUpperCase()} ${String(l.address ?? '')}`.trim())
    : []
  const port = typeof cfg.port === 'number' ? cfg.port : cfg.port ? Number(cfg.port) : typeof raw.defaultPort === 'number' ? raw.defaultPort : null
  return {
    id: String(raw.id ?? raw.name ?? ''),
    name: String(raw.name ?? raw.id ?? ''),
    status: String(raw.status ?? 'implemented'),
    supportedTransports: supported.length ? supported : transports,
    enabled,
    port,
    transports,
    source: cfg.source as string | undefined,
    state,
    error,
    connections: sessions,
    listeners,
    notes: (raw.notes as string | undefined) || undefined,
  }
}

/** Problem list of a 409 listener conflict (`details: string[]`). */
export function conflictProblems(err: unknown): string[] {
  if (!isApiError(err) || err.status !== 409) return []
  return Array.isArray(err.details) ? err.details.filter((x): x is string => typeof x === 'string') : []
}

// ------------------------------------------------------------ connections

/** `GET /admin/connections` → `{stats:{...}, sessions:[Snapshot]}`. */
export interface ConnectionSession {
  key: string
  deviceId?: string
  tenantId?: string
  uniqueId: string
  protocol: string
  transport?: string
  remote?: string
  state?: string
  connectedAt?: string
  lastSeen?: string
  bytesIn: number
  bytesOut: number
  framesIn: number
  framesOut: number
  errors: number
}

export interface GatewayStats {
  sessions: number
  devicesOnline: number
  quarantined: number
  ingestDepth: number
  ingestCapacity: number
  runningProtocols: string[]
}

const ZERO_UUID = '00000000-0000-0000-0000-000000000000'
const uuidOrUndef = (v: unknown) => (typeof v === 'string' && v && v !== ZERO_UUID ? v : undefined)

export function normalizeConnections(raw: unknown): { stats: GatewayStats | null; sessions: ConnectionSession[] } {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const list = Array.isArray(raw) ? raw : Array.isArray(r.sessions) ? r.sessions : Array.isArray(r.items) ? r.items : []
  const sessions = (list as Record<string, unknown>[]).map(
    (c, i): ConnectionSession => ({
      key: String(c.id ?? `${c.uniqueId ?? ''}-${c.remote ?? ''}-${i}`),
      deviceId: uuidOrUndef(c.deviceId),
      tenantId: uuidOrUndef(c.tenantId),
      uniqueId: String(c.uniqueId ?? ''),
      protocol: String(c.protocol ?? ''),
      transport: (c.transport as string | undefined) || undefined,
      remote: ((c.remote ?? c.remoteAddress) as string | undefined) || undefined,
      state: (c.state as string | undefined) || undefined,
      connectedAt: c.connectedAt as string | undefined,
      lastSeen: c.lastSeen as string | undefined,
      bytesIn: Number(c.bytesIn ?? 0),
      bytesOut: Number(c.bytesOut ?? 0),
      framesIn: Number(c.framesIn ?? 0),
      framesOut: Number(c.framesOut ?? 0),
      errors: Number(c.errors ?? 0),
    }),
  )
  const st = r.stats as Record<string, unknown> | undefined
  const ingest = (st?.ingest ?? {}) as Record<string, unknown>
  const stats: GatewayStats | null = st
    ? {
        sessions: Number(st.sessions ?? sessions.length),
        devicesOnline: Number(st.devicesOnline ?? 0),
        quarantined: Number(st.quarantined ?? 0),
        ingestDepth: Number(ingest.depth ?? 0),
        ingestCapacity: Number(ingest.capacity ?? 0),
        runningProtocols: Array.isArray(st.runningProtocols) ? st.runningProtocols.map(String) : [],
      }
    : null
  return { stats, sessions }
}

// ------------------------------------------------------------ replay

/** `POST /admin/packets/replay` → `{protocol,transport,frames:[{hex,error?,identify?,positions[],...}],remainder?,error?,...}`. */
export interface ReplaySummary {
  frames: number
  positions: number
  identify?: string
  errors: string[]
  remainder?: string
}

export function summarizeReplay(raw: unknown): ReplaySummary | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  const r = raw as Record<string, unknown>
  if (!Array.isArray(r.frames)) return null
  const frames = r.frames as Record<string, unknown>[]
  const errors = frames.map((f) => f.error).filter((e): e is string => typeof e === 'string' && !!e)
  if (typeof r.error === 'string' && r.error) errors.unshift(r.error)
  return {
    frames: frames.length,
    positions: frames.reduce((n, f) => n + (Array.isArray(f.positions) ? f.positions.length : 0), 0),
    identify: frames.map((f) => f.identify).find((x): x is string => typeof x === 'string' && !!x),
    errors,
    remainder: typeof r.remainder === 'string' && r.remainder ? r.remainder : undefined,
  }
}

/** Confirmation phrase the server requires for `POST /admin/backups/{name}/restore`. */
export function restorePhrase(name: string): string {
  return `RESTORE ${name}`
}

export function validPort(p: unknown): boolean {
  return typeof p === 'number' && Number.isInteger(p) && p >= 1 && p <= 65535
}

/**
 * Jobs that delete data when run (retention, purges, backup
 * rotation, position partition drops): "Run now" asks for a typed
 * confirmation of the job name.
 */
export function isDestructiveJob(name: string): boolean {
  return /(retention|purge|prune|backup|partitions)/i.test(name)
}

/** i18n key of a job's display name (`admin.jobNames.<name, . and - → _>`). */
export function jobNameKey(name: string): string {
  return `admin.jobNames.${name.replace(/[.-]/g, '_')}`
}

/**
 * Display label of an audit actor. Share links (actorType "share") show their
 * name (or short id) and creator, resolved by the server from the share's
 * share.create entry (`actorName`, `actorOwnerEmail`).
 */
export function auditActorLabel(
  e: { actorType?: string; actorId?: string; actorName?: string; actorEmail?: string; actorOwnerEmail?: string },
  t: (key: string, named?: Record<string, unknown>) => string,
  userName?: (id: string | undefined) => string | undefined,
): string {
  switch (e.actorType) {
    case 'share': {
      const base = e.actorName ? t('admin.audit.actorShare', { name: e.actorName }) : t('admin.audit.actorShareUnnamed', { id: (e.actorId ?? '').slice(0, 8) })
      return e.actorOwnerEmail ? `${base} (${t('admin.audit.actorShareBy', { email: e.actorOwnerEmail })})` : base
    }
    case 'system':
      return t('admin.audit.actorSystem')
    case 'anonymous':
      return t('admin.audit.actorAnonymous')
    case 'token': {
      const who = userName?.(e.actorId) || e.actorEmail || e.actorId || ''
      return t('admin.audit.actorToken', { name: who })
    }
  }
  return e.actorName || userName?.(e.actorId) || e.actorEmail || e.actorId || e.actorType || '–'
}
