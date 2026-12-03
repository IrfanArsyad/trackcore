import { describe, expect, it } from 'vitest'
import { cellInfo, operatorName, signalInfo } from './deviceInsight'

describe('device insight', () => {
  it('names Indonesian operators', () => {
    expect(operatorName(510, 10)).toBe('Telkomsel')
    expect(operatorName(510, 11)).toBe('XL Axiata')
    expect(operatorName(510, 99)).toBeNull()
    expect(operatorName(460, 0)).toBeNull()
  })

  it('reads CSQ and dBm signal strengths', () => {
    expect(signalInfo(-24)).toEqual({ bars: 4, dbm: -65, csq: 24 })
    expect(signalInfo(-5)).toEqual({ bars: 1, dbm: -103, csq: 5 })
    expect(signalInfo(-95)).toEqual({ bars: 2, dbm: -95, csq: null })
    expect(signalInfo(0)).toBeNull()
    expect(signalInfo(undefined)).toBeNull()
  })

  it('extracts the first cell tower', () => {
    expect(cellInfo({ cellTowers: [{ mobileCountryCode: 510, mobileNetworkCode: 10, locationAreaCode: 1207, cellId: 99, signalStrength: -24 }] })).toEqual({
      mcc: 510, mnc: 10, lac: 1207, cid: 99, operator: 'Telkomsel', signal: { bars: 4, dbm: -65, csq: 24 },
    })
    expect(cellInfo(null)).toBeNull()
    expect(cellInfo({ cellTowers: [] })).toBeNull()
  })
})
