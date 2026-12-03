import { describe, expect, it } from 'vitest'
import { checkImei, imeiParts, luhnCheckDigit } from './imei'

describe('imei', () => {
  it('computes the Luhn check digit', () => {
    // 3GPP TS 23.003 example IMEI 49015420323751(8)
    expect(luhnCheckDigit('49015420323751')).toBe(8)
    expect(luhnCheckDigit('86549106957314')).toBe(0)
  })

  it('classifies identifiers', () => {
    expect(checkImei('')).toBeUndefined()
    expect(checkImei('   ')).toBeUndefined()
    expect(checkImei(undefined)).toBeUndefined()
    expect(checkImei('490154203237518')).toEqual({ kind: 'valid' })
    expect(checkImei(' 865491069573140 ')).toEqual({ kind: 'valid' })
    expect(checkImei('490154203237519')).toEqual({ kind: 'checksum', expected: '490154203237518' })
    expect(checkImei('49015420323751')).toEqual({ kind: 'missingCheckDigit', full: '490154203237518' })
    expect(checkImei('4209000001')).toEqual({ kind: 'notImei' })
    expect(checkImei('phone-01')).toEqual({ kind: 'notImei' })
    expect(checkImei('49015420323751A')).toEqual({ kind: 'notImei' })
  })
})

describe('imeiParts', () => {
  it('splits a 15-digit IMEI', () => {
    expect(imeiParts('490154203237518')).toEqual({ tac: '49015420', serial: '323751', check: '8' })
    expect(imeiParts('49015420323751')).toBeNull()
    expect(imeiParts('49015420323751x')).toBeNull()
  })
})
