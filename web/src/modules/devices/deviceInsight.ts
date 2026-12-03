import type { Network } from '@/shared/api/types'

/**
 * Helpers for the device detail panel of the device form (ImeiDetails):
 * mobile operator names and GSM signal quality from the reported cell tower.
 */

/** Indonesian mobile network codes (MCC 510) seen in trackers' SIM cards. */
const OPERATORS_510: Record<number, string> = {
  1: 'Indosat Ooredoo',
  8: 'XL Axiata (Axis)',
  9: 'Smartfren',
  10: 'Telkomsel',
  11: 'XL Axiata',
  21: 'Indosat Ooredoo (IM3)',
  28: 'Smartfren',
  89: 'Indosat Ooredoo Hutchison (Tri)',
}

export function operatorName(mcc?: number, mnc?: number): string | null {
  if (mcc === 510 && mnc !== undefined && OPERATORS_510[mnc]) return OPERATORS_510[mnc]
  return null
}

export interface CellInfo {
  mcc: number
  mnc: number
  lac: number
  cid: number
  operator: string | null
  signal: SignalInfo | null
}

export interface SignalInfo {
  /** 0–4 bars. */
  bars: number
  /** Approximate dBm. */
  dbm: number
  /** Raw CSQ (0–31) when the tracker reported one. */
  csq: number | null
}

/**
 * Signal quality from CellTower.signalStrength. Trackers report either a
 * GSM CSQ value (0–31, stored negated by the decoder) or dBm.
 */
export function signalInfo(strength: number | null | undefined): SignalInfo | null {
  if (strength === null || strength === undefined || !Number.isFinite(strength) || strength === 0) return null
  const v = Math.abs(strength)
  let csq: number | null = null
  let dbm: number
  if (v <= 31) {
    csq = v
    dbm = -113 + 2 * v
  } else {
    dbm = -v
  }
  const bars = dbm >= -70 ? 4 : dbm >= -85 ? 3 : dbm >= -100 ? 2 : dbm >= -110 ? 1 : 0
  return { bars, dbm, csq }
}

export function cellInfo(network: Network | null | undefined): CellInfo | null {
  const towers = network?.cellTowers
  const c = Array.isArray(towers) ? (towers[0] as Record<string, unknown> | undefined) : undefined
  if (!c || typeof c !== 'object') return null
  const mcc = num(c.mobileCountryCode) ?? 0
  const mnc = num(c.mobileNetworkCode) ?? 0
  return {
    mcc,
    mnc,
    lac: num(c.locationAreaCode) ?? 0,
    cid: num(c.cellId) ?? 0,
    operator: operatorName(mcc, mnc),
    signal: signalInfo(num(c.signalStrength)),
  }
}

/** Number attribute or null. */
export function num(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}
