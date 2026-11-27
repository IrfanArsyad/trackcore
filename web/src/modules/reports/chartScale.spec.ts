import { describe, expect, it } from 'vitest'
import { chartAxes, chartScale, unitsFromRegistry, type UnitPrefs } from './chartScale'
import { chartKeysFromRegistry } from './sensors'

const kmh: UnitPrefs = { speedUnit: 'kmh', distanceUnit: 'km', volumeUnit: 'ltr', speedLabel: 'km/h' }
const imperial: UnitPrefs = { speedUnit: 'mph', distanceUnit: 'mi', volumeUnit: 'usGal', speedLabel: 'mph' }

describe('chart scales', () => {
  it('converts SI speed (m/s) and km/h sensors to the user speed unit', () => {
    const s = chartScale('speed', undefined, kmh)
    expect(s.quantity).toBe('speed')
    expect(s.unit).toBe('km/h')
    expect(s.convert(10)).toBeCloseTo(36)
    expect(chartScale('speed', 'm/s', imperial).convert(10)).toBeCloseTo(22.369, 2)
    expect(chartScale('obdSpeed', 'km/h', kmh).convert(36)).toBeCloseTo(36)
    expect(chartScale('obdSpeed', 'km/h', imperial).convert(36)).toBeCloseTo(22.369, 2)
  })

  it('converts travelled distance but keeps altitude and accuracy in metres', () => {
    expect(chartScale('odometer', 'm', kmh)).toMatchObject({ quantity: 'distance', unit: 'km' })
    expect(chartScale('odometer', 'm', kmh).convert(12345)).toBeCloseTo(12.345)
    expect(chartScale('totalDistance', undefined, imperial).unit).toBe('mi')
    expect(chartScale('altitude', 'm', imperial)).toMatchObject({ quantity: 'altitude', unit: 'm' })
    expect(chartScale('altitude', 'm', imperial).convert(100)).toBe(100)
    expect(chartScale('accuracy', undefined, kmh).unit).toBe('m')
  })

  it('converts volume, engine hours and keeps other units', () => {
    expect(chartScale('fuelUsed', 'l', imperial).convert(10)).toBeCloseTo(2.6417, 3)
    expect(chartScale('hours', 'ms', kmh)).toMatchObject({ quantity: 'duration', unit: 'h' })
    expect(chartScale('hours', 'ms', kmh).convert(7_200_000)).toBe(2)
    expect(chartScale('power', 'V', kmh)).toMatchObject({ quantity: 'other', unit: 'V' })
    expect(chartScale('custom', undefined, kmh)).toMatchObject({ quantity: 'other', unit: '' })
  })

  it('reads units from the sensor registry', () => {
    const raw = { sensors: [{ key: 'power', valueType: 'number', unit: 'V' }, { key: 'sat', valueType: 'integer' }, { key: 'ignition', valueType: 'boolean' }] }
    expect(unitsFromRegistry(raw)).toEqual({ power: 'V' })
    expect(chartKeysFromRegistry(raw)).toContain('power')
    expect(chartKeysFromRegistry(raw)).not.toContain('ignition')
  })

  it('builds one named axis per unit (max two), else a shared axis', () => {
    const label = (q: string, k: string) => (q === 'speed' ? 'Speed' : k)
    const speed = { key: 'speed', scale: chartScale('speed', undefined, kmh) }
    const power = { key: 'power', scale: chartScale('power', 'V', kmh) }
    const odo = { key: 'odometer', scale: chartScale('odometer', 'm', kmh) }
    const two = chartAxes([speed, power, speed], label)
    expect(two.axes.map((a) => a.name)).toEqual(['Speed (km/h)', 'power (V)'])
    expect(two.index).toEqual([0, 1, 0])
    const three = chartAxes([speed, power, odo], label)
    expect(three.axes).toHaveLength(1)
    expect(three.index).toEqual([0, 0, 0])
  })
})
