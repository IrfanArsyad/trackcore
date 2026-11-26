/**
 * Server settings schema helpers (TC-26-001).
 *
 * Real contract (internal/modules/admin, WIRING.md):
 *  - `GET /admin/settings/schema` → `{items:[{key,type,group,description,scope,default,
 *    enum?,min?,max?,maxLength?,maxItems?,maxBytes?,format?,secret?}]}` with
 *    `type ∈ bool|int|number|string|enum|object|stringList`.
 *  - `GET /admin/settings` → `{values:{key:value}, overrides:{key:{updatedAt,updatedBy}}}`;
 *    secret keys read back as `"set"` or `""` (write-only).
 *  - `PUT /admin/settings` takes a partial flat map; `null` resets a key to its default.
 * JSON-Schema-like shapes (`{properties}`) are still accepted for robustness.
 */

export type SettingType = 'string' | 'number' | 'integer' | 'boolean' | 'array' | 'object' | 'list'
export type EditValue = string | number | boolean | null

export interface SettingField {
  key: string
  type: SettingType
  title: string
  description?: string
  enum?: (string | number)[]
  default?: unknown
  minimum?: number
  maximum?: number
  maxLength?: number
  format?: string
  secret: boolean
  required: boolean
  group: string
}

export interface SettingOverride {
  updatedAt?: string
  updatedBy?: string
}

/** Marker returned by GET /admin/settings for a stored secret. */
export const SECRET_SET = 'set'

interface RawProp {
  key?: string
  name?: string
  type?: string | string[]
  title?: string
  description?: string
  enum?: unknown[]
  default?: unknown
  minimum?: number
  maximum?: number
  min?: number
  max?: number
  maxLength?: number
  format?: string
  secret?: boolean
  writeOnly?: boolean
  sensitive?: boolean
  group?: string
  required?: boolean
  properties?: Record<string, RawProp>
}

const TYPES: SettingType[] = ['string', 'number', 'integer', 'boolean', 'array', 'object', 'list']
/** Backend type names → form types. */
const ALIASES: Record<string, SettingType> = { bool: 'boolean', int: 'integer', stringList: 'list', enum: 'string' }

function typeOf(p: RawProp): SettingType {
  const raw = Array.isArray(p.type) ? p.type.find((x) => x !== 'null') : p.type
  if (raw && ALIASES[raw]) return raw === 'enum' && typeof p.enum?.[0] === 'number' ? 'number' : ALIASES[raw]
  if (raw && (TYPES as string[]).includes(raw)) return raw as SettingType
  if (p.enum?.length) return typeof p.enum[0] === 'number' ? 'number' : 'string'
  if (typeof p.default === 'boolean') return 'boolean'
  if (typeof p.default === 'number') return 'number'
  return 'string'
}

export function humanize(key: string): string {
  const last = key.split('.').pop() ?? key
  const words = last
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/[_-]+/g, ' ')
    .trim()
    .toLowerCase()
  return words ? words[0].toUpperCase() + words.slice(1) : key
}

function toField(key: string, p: RawProp, requiredSet: Set<string>, parentGroup?: string): SettingField {
  const dot = key.indexOf('.')
  const group = p.group ?? parentGroup ?? (dot > 0 ? key.slice(0, dot) : 'general')
  const secret = !!(p.secret || p.writeOnly || p.sensitive || p.format === 'password')
  return {
    key,
    type: typeOf(p),
    title: p.title || humanize(key),
    description: p.description,
    enum: Array.isArray(p.enum) ? (p.enum.filter((x) => typeof x === 'string' || typeof x === 'number') as (string | number)[]) : undefined,
    default: p.default,
    minimum: typeof p.minimum === 'number' ? p.minimum : typeof p.min === 'number' ? p.min : undefined,
    maximum: typeof p.maximum === 'number' ? p.maximum : typeof p.max === 'number' ? p.max : undefined,
    maxLength: typeof p.maxLength === 'number' && p.maxLength > 0 ? p.maxLength : undefined,
    format: p.format,
    secret,
    required: !!p.required || requiredSet.has(key),
    group,
  }
}

function walk(props: Record<string, RawProp>, prefix: string, required: string[], out: SettingField[], group?: string) {
  const req = new Set(required.map((r) => (prefix ? `${prefix}.${r}` : r)))
  for (const [k, p] of Object.entries(props ?? {})) {
    if (!p || typeof p !== 'object') continue
    const key = prefix ? `${prefix}.${k}` : k
    if (p.properties && typeof p.properties === 'object' && (p.type === 'object' || p.type === undefined)) {
      walk(p.properties, key, (p as { required?: string[] }).required ?? [], out, p.group ?? group ?? (prefix ? undefined : k))
    } else {
      out.push(toField(key, p, req, group))
    }
  }
}

export function normalizeSchema(raw: unknown): SettingField[] {
  if (!raw || typeof raw !== 'object') return []
  const r = raw as Record<string, unknown>
  const list = Array.isArray(raw) ? raw : Array.isArray(r.items) ? r.items : Array.isArray(r.fields) ? r.fields : null
  const out: SettingField[] = []
  if (list) {
    for (const p of list as RawProp[]) {
      const key = p?.key ?? p?.name
      if (typeof key === 'string' && key) out.push(toField(key, p, new Set()))
    }
  } else if (r.properties && typeof r.properties === 'object') {
    walk(r.properties as Record<string, RawProp>, '', Array.isArray(r.required) ? (r.required as string[]) : [], out)
  }
  return out.sort((a, b) => (a.group === b.group ? a.key.localeCompare(b.key) : a.group.localeCompare(b.group)))
}

export interface SettingGroup {
  id: string
  fields: SettingField[]
}

export function groupFields(fields: SettingField[]): SettingGroup[] {
  const map = new Map<string, SettingField[]>()
  for (const f of fields) {
    const g = map.get(f.group) ?? []
    g.push(f)
    map.set(f.group, g)
  }
  const ids = [...map.keys()].sort((a, b) => (a === 'general' ? -1 : b === 'general' ? 1 : a.localeCompare(b)))
  return ids.map((id) => ({ id, fields: map.get(id)! }))
}

export function filterFields(fields: SettingField[], query: string): SettingField[] {
  const q = query.trim().toLowerCase()
  if (!q) return fields
  return fields.filter((f) => [f.key, f.title, f.description ?? '', f.group].some((s) => s.toLowerCase().includes(q)))
}

/** Values may be flat (`{"a.b":1}`), nested (`{a:{b:1}}`) or wrapped (`{settings|values:{...}}`). */
export function readValue(values: Record<string, unknown>, key: string): unknown {
  if (Object.prototype.hasOwnProperty.call(values, key)) return values[key]
  let cur: unknown = values
  for (const part of key.split('.')) {
    if (!cur || typeof cur !== 'object' || Array.isArray(cur)) return undefined
    cur = (cur as Record<string, unknown>)[part]
  }
  return cur
}

/** `overrides` map of `GET /admin/settings` (keys stored in the database). */
export function readOverrides(raw: unknown): Record<string, SettingOverride> {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const o = (raw as Record<string, unknown>).overrides
  return o && typeof o === 'object' && !Array.isArray(o) ? (o as Record<string, SettingOverride>) : {}
}

/** Whether a write-only secret currently has a stored value. */
export function secretIsSet(v: unknown): boolean {
  return v === SECRET_SET || (typeof v === 'string' && v !== '')
}

export function unwrapValues(raw: unknown): Record<string, unknown> {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const r = raw as Record<string, unknown>
  for (const k of ['settings', 'values']) {
    const v = r[k]
    if (v && typeof v === 'object' && !Array.isArray(v)) return v as Record<string, unknown>
  }
  return r
}

/** Converts a stored value to the form representation. Secrets start empty. */
export function toEdit(f: SettingField, v: unknown): EditValue {
  if (f.secret) return ''
  const val = v === undefined ? f.default : v
  if (val === undefined || val === null) return f.type === 'boolean' ? false : f.type === 'number' || f.type === 'integer' ? null : ''
  if (f.type === 'boolean') return val === true || val === 'true'
  if (f.type === 'number' || f.type === 'integer') {
    const n = typeof val === 'number' ? val : Number(val)
    return Number.isFinite(n) ? n : null
  }
  if (f.type === 'list') return Array.isArray(val) ? val.map(String).join('\n') : String(val)
  if (f.type === 'array' || f.type === 'object') return JSON.stringify(val, null, 2)
  return String(val)
}

/** Converts a form value back to the API value; throws on invalid JSON. */
export function fromEdit(f: SettingField, v: EditValue): unknown {
  if (f.type === 'boolean') return !!v
  if (f.type === 'number' || f.type === 'integer') return v === '' || v === null ? null : Number(v)
  if (f.type === 'list')
    return String(v ?? '')
      .split(/\r?\n/)
      .map((x) => x.trim())
      .filter(Boolean)
  if (f.type === 'array' || f.type === 'object') {
    const s = String(v ?? '').trim()
    if (!s) return f.type === 'array' ? [] : {}
    return JSON.parse(s)
  }
  if (f.enum?.length && typeof f.enum[0] === 'number' && v !== null && v !== '') return Number(v)
  return v ?? ''
}

export type ValidationCode = 'required' | 'number' | 'integer' | 'min' | 'max' | 'json' | 'maxLength'

export function validateSetting(f: SettingField, v: EditValue, secretTouched = false): { code: ValidationCode; value?: number } | null {
  if (f.secret && !secretTouched) return null
  const empty = v === null || v === ''
  if (f.required && empty && f.type !== 'boolean' && !f.secret) return { code: 'required' }
  if (empty) return null
  if (f.type === 'number' || f.type === 'integer') {
    const n = Number(v)
    if (!Number.isFinite(n)) return { code: 'number' }
    if (f.type === 'integer' && !Number.isInteger(n)) return { code: 'integer' }
    if (f.minimum !== undefined && n < f.minimum) return { code: 'min', value: f.minimum }
    if (f.maximum !== undefined && n > f.maximum) return { code: 'max', value: f.maximum }
  }
  if ((f.type === 'string' || f.secret) && f.maxLength !== undefined && String(v).length > f.maxLength) return { code: 'maxLength', value: f.maxLength }
  if (f.type === 'array' || f.type === 'object') {
    try {
      const parsed = JSON.parse(String(v))
      if (f.type === 'array' && !Array.isArray(parsed)) return { code: 'json' }
      if (f.type === 'object' && (typeof parsed !== 'object' || Array.isArray(parsed) || parsed === null)) return { code: 'json' }
    } catch {
      return { code: 'json' }
    }
  }
  return null
}

/**
 * Keys whose value changed. Secrets are included only when the user typed a
 * new non-empty value (they are write-only and never echoed back). Keys in
 * `resetKeys` are sent as `null` (server resets them to the default).
 */
export function diffSettings(
  fields: SettingField[],
  original: Record<string, EditValue>,
  current: Record<string, EditValue>,
  touchedSecrets: Set<string>,
  resetKeys: Set<string> = new Set(),
): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const f of fields) {
    if (resetKeys.has(f.key)) {
      out[f.key] = null
      continue
    }
    const cur = current[f.key]
    if (f.secret) {
      if (touchedSecrets.has(f.key) && cur !== '' && cur !== null) out[f.key] = cur
      continue
    }
    let a: unknown
    let b: unknown
    try {
      a = fromEdit(f, original[f.key] ?? null)
      b = fromEdit(f, cur ?? null)
    } catch {
      out[f.key] = cur
      continue
    }
    if (JSON.stringify(a) !== JSON.stringify(b)) out[f.key] = b
  }
  return out
}
