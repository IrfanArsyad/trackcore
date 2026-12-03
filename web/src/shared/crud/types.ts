import type { LookupKind } from '@/shared/session/lookups'
import type { SelectOption } from '@/shared/ui/types'

export type FieldType =
  | 'text'
  | 'email'
  | 'password'
  | 'number'
  | 'textarea'
  | 'code'
  | 'select'
  | 'checkbox'
  | 'switch'
  | 'datetime'
  | 'attributes'
  | 'json'
  | 'entity'
  | 'multiselect'

export type FormModel = Record<string, unknown>

/** Live, non-blocking feedback shown under a field while typing. */
export interface FieldStatus {
  tone: 'success' | 'warning' | 'info'
  text: string
}

export interface FieldDef {
  key: string
  label: string
  type: FieldType
  required?: boolean
  hint?: string
  placeholder?: string
  options?: SelectOption<string | number>[] | (() => SelectOption<string | number>[])
  /** For `entity` fields: which lookup list to use. */
  entity?: LookupKind
  min?: number
  max?: number
  step?: number
  rows?: number
  autocomplete?: string
  /** Spans the full form width. */
  full?: boolean
  /** `multiselect` only: compact popover checklist with search (long lists such as devices). */
  compact?: boolean
  visible?: (form: FormModel) => boolean
  disabled?: (form: FormModel, mode: 'create' | 'edit') => boolean
  /** Client-side validation; return a message for invalid values. */
  validate?: (value: unknown, form: FormModel) => string | undefined
  /** Also run `validate` for empty values (cross-field rules such as "device or group"). */
  validateEmpty?: boolean
  /** Live feedback for text fields (does not block saving; hidden while the field has an error). */
  status?: (value: unknown, form: FormModel) => FieldStatus | undefined
}

export function resolveOptions(f: FieldDef): SelectOption<string | number>[] {
  if (!f.options) return []
  return typeof f.options === 'function' ? f.options() : f.options
}

/** Required + basic type validation shared by every form. */
export function validateForm(fields: FieldDef[], form: FormModel, t: (k: string, n?: Record<string, unknown>) => string): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const f of fields) {
    if (f.visible && !f.visible(form)) continue
    const v = form[f.key]
    const empty = v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)
    if (f.required && empty && f.type !== 'checkbox' && f.type !== 'switch') {
      errors[f.key] = t('validation.required')
      continue
    }
    if (empty) {
      const custom = f.validateEmpty ? f.validate?.(v, form) : undefined
      if (custom) errors[f.key] = custom
      continue
    }
    if (f.type === 'email' && typeof v === 'string' && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v)) errors[f.key] = t('validation.email')
    if (f.type === 'number') {
      if (typeof v !== 'number' || Number.isNaN(v)) errors[f.key] = t('validation.number')
      else if (f.min !== undefined && v < f.min) errors[f.key] = t('validation.min', { min: f.min })
      else if (f.max !== undefined && v > f.max) errors[f.key] = t('validation.max', { max: f.max })
    }
    if (f.type === 'json' && typeof v === 'string') {
      try {
        JSON.parse(v)
      } catch {
        errors[f.key] = t('common.invalidJson')
      }
    }
    const custom = f.validate?.(v, form)
    if (custom) errors[f.key] = custom
  }
  return errors
}

/** Property types for owner → property permission links. */
export type PropertyType =
  | 'device'
  | 'group'
  | 'geofence'
  | 'notification'
  | 'calendar'
  | 'attribute'
  | 'driver'
  | 'command'
  | 'maintenance'
  | 'user'
  | 'order'
  | 'poi'
  | 'forwarder'
