/**
 * IMEI checks for the device identifier field. An IMEI is 14 digits plus a
 * Luhn check digit (3GPP TS 23.003). Trackers may also report their own ids
 * (e.g. 10–12 digit H02/TK103 ids, phone app ids), so only a 15-digit value
 * with a wrong check digit is flagged as a probable typo; nothing here blocks
 * saving.
 */

/** Luhn check digit for a digit string (the digit to append). */
export function luhnCheckDigit(digits: string): number {
  let sum = 0
  for (let i = 0; i < digits.length; i++) {
    // double every second digit from the right of the full number, i.e.
    // the last digit of the payload is doubled
    let d = digits.charCodeAt(digits.length - 1 - i) - 48
    if (i % 2 === 0) {
      d *= 2
      if (d > 9) d -= 9
    }
    sum += d
  }
  return (10 - (sum % 10)) % 10
}

export type ImeiCheck =
  | { kind: 'valid' }
  | { kind: 'checksum'; expected: string }
  | { kind: 'missingCheckDigit'; full: string }
  | { kind: 'notImei' }

/** Classifies an identifier; undefined for an empty value. */
export function checkImei(value: unknown): ImeiCheck | undefined {
  const v = typeof value === 'string' ? value.trim() : ''
  if (!v) return undefined
  if (!/^\d+$/.test(v)) return { kind: 'notImei' }
  if (v.length === 15) {
    const expected = luhnCheckDigit(v.slice(0, 14))
    return String(expected) === v[14] ? { kind: 'valid' } : { kind: 'checksum', expected: v.slice(0, 14) + expected }
  }
  if (v.length === 14) return { kind: 'missingCheckDigit', full: v + luhnCheckDigit(v) }
  return { kind: 'notImei' }
}

/** Structure of a 15-digit IMEI: type allocation code, serial, check digit. */
export function imeiParts(value: string): { tac: string; serial: string; check: string } | null {
  return /^\d{15}$/.test(value) ? { tac: value.slice(0, 8), serial: value.slice(8, 14), check: value[14] } : null
}
