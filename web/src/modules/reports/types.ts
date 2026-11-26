import type { FiltersInput } from './reportDefs'

/** `GET /reports/schedules` item (internal/modules/reports/schedules.go). */
export interface ReportSchedule {
  id: string
  name: string
  kind: string
  every: string
  format: string
  timezone?: string
  calendarId?: string | null
  recipients?: string[]
  enabled?: boolean
  filters?: FiltersInput
  nextRunAt?: string
  lastRunAt?: string | null
  lastStatus?: string | null
  lastError?: string | null
}
