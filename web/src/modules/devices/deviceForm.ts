import type { Attributes, Device } from '@/shared/api/types'
import type { FormModel } from '@/shared/crud/types'

/**
 * Deep plain copy. FormDialog structuredClone()s its `initial`; nested Vue
 * reactive proxies are not cloneable, so initial values must be plain data.
 */
export function toPlain<T>(v: T): T {
  return v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T)
}

/** Maps between the Device entity and the DeviceInput payload (internal/modules/devices/dto.go). */
export function deviceDefaults(): FormModel {
  return {
    uniqueId: '',
    name: '',
    groupId: null,
    calendarId: null,
    phone: '',
    model: '',
    contact: '',
    category: 'default',
    disabled: false,
    expirationTime: null,
    attributes: {},
  }
}

export function deviceFromItem(d: Device): FormModel {
  return {
    uniqueId: d.uniqueId,
    name: d.name,
    groupId: d.groupId ?? null,
    calendarId: d.calendarId ?? null,
    phone: d.phone ?? '',
    model: d.model ?? '',
    contact: d.contact ?? '',
    category: d.category || 'default',
    disabled: !!d.disabled,
    expirationTime: d.expirationTime ?? null,
    attributes: { ...(d.attributes ?? {}) },
  }
}

const str = (v: unknown) => (typeof v === 'string' ? v.trim() : '')
const idOrNull = (v: unknown) => (typeof v === 'string' && v ? v : null)

export interface DevicePayload {
  uniqueId: string
  name: string
  groupId: string | null
  calendarId: string | null
  phone: string
  model: string
  contact: string
  category: string
  disabled: boolean
  expirationTime: string | null
  attributes: Attributes
}

export function devicePayload(f: FormModel): DevicePayload {
  return {
    uniqueId: str(f.uniqueId),
    name: str(f.name),
    groupId: idOrNull(f.groupId),
    calendarId: idOrNull(f.calendarId),
    phone: str(f.phone),
    model: str(f.model),
    contact: str(f.contact),
    category: str(f.category),
    disabled: !!f.disabled,
    expirationTime: idOrNull(f.expirationTime),
    attributes: (f.attributes as Attributes) ?? {},
  }
}

export function isExpired(d: Pick<Device, 'expirationTime'>, now = Date.now()): boolean {
  if (!d.expirationTime) return false
  const t = Date.parse(d.expirationTime)
  return Number.isFinite(t) && t <= now
}
