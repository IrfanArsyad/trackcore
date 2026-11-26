import { t, te } from '@/shared/i18n'

/** Localised command type label (falls back to the raw protocol type). */
export function commandTypeLabel(type: string | undefined): string {
  if (!type) return '–'
  const k = `commands.types.${type}`
  return te(k) ? t(k) : type
}

export function commandStateLabel(state: string | undefined): string {
  if (!state) return '–'
  const k = `commands.states.${state}`
  return te(k) ? t(k) : state
}
