import type { Driver } from '@/shared/api/types'

/** Driver as returned by the drivers module (adds RFID / iButton aliases). */
export interface DriverRow extends Driver {
  identifiers?: string[]
  legacyId?: number
  createdAt?: string
  updatedAt?: string
}
