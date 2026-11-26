import { useI18n } from 'vue-i18n'
import { useFormat } from '@/shared/composables/useFormat'
import { kindOf } from './units'

/** Formats maintenance values according to the item type (distance m, hours ms, date epoch s). */
export function useMaintenanceFormat() {
  const { t, te } = useI18n()
  const fmt = useFormat()

  function typeLabel(type: string): string {
    const k = kindOf(type)
    if (k === 'custom') return type
    return te(`maintenance.types.${k}`) ? t(`maintenance.types.${k}`) : type
  }

  function value(type: string, field: 'start' | 'period' | 'value', v: number | null | undefined): string {
    if (v === null || v === undefined || !Number.isFinite(v)) return '–'
    switch (kindOf(type)) {
      case 'totalDistance':
        return fmt.distance(v)
      case 'hours':
        return t('maintenance.hoursValue', { value: fmt.number(v / 3_600_000, 1) })
      case 'date':
        return field === 'period' ? t('maintenance.daysValue', { value: fmt.number(v / 86400, 1) }) : fmt.date(v * 1000)
      default:
        return fmt.number(v, 2)
    }
  }

  return { typeLabel, value, fmt }
}
