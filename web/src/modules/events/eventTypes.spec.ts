import { describe, expect, it } from 'vitest'
import { i18n } from '@/shared/i18n'
import { EVENT_TYPES, describeEvent, eventSeverity, eventTypeLabel, historyWindow, matchesFilter, eventTone } from './eventTypes'

const t = (k: string, n?: Record<string, unknown>) => (n ? i18n.global.t(k, n) : i18n.global.t(k))
const te = (k: string) => i18n.global.te(k)
const deps = { t, te, speed: (v: number) => `${Math.round(v * 3.6)} km/h`, geofenceName: (id: string) => (id === 'g1' ? 'Depot' : ''), maintenanceName: () => 'Oil' }

describe('event types', () => {
  it('has a label for every type in both languages', () => {
    for (const l of ['en', 'id'] as const) {
      i18n.global.locale.value = l
      for (const ty of EVENT_TYPES) expect(eventTypeLabel(ty, { t, te })).not.toBe(ty)
    }
    i18n.global.locale.value = 'en'
  })

  it('falls back to the raw type for unknown values', () => {
    expect(eventTypeLabel('weirdType', { t, te })).toBe('weirdType')
  })

  it('classifies severity', () => {
    expect(eventSeverity('alarm')).toBe('alarm')
    expect(eventSeverity('deviceOverspeed')).toBe('warning')
    expect(eventSeverity('deviceOnline')).toBe('info')
  })

  it('describes alarms, geofences and speed', () => {
    expect(describeEvent({ type: 'alarm', attributes: { alarm: 'sos' } }, deps)).toBe('SOS')
    expect(describeEvent({ type: 'geofenceEnter', geofenceId: 'g1', attributes: {} }, deps)).toBe('Depot')
    expect(describeEvent({ type: 'geofenceExit', geofenceId: 'gone', attributes: {} }, deps)).toBe('Deleted geofence')
    expect(describeEvent({ type: 'deviceOverspeed', attributes: { speed: 25, speedLimit: 20 } }, deps)).toBe('Speed: 90 km/h · Limit: 72 km/h')
    expect(describeEvent({ type: 'deviceInactive', attributes: { reason: 'noData' } }, deps)).toBe('No data received')
  })

  it('matches live events against filters', () => {
    const now = Date.parse('2026-01-01T12:00:00Z')
    const e = { deviceId: 'd1', type: 'alarm', eventTime: '2026-01-01T11:59:00Z' }
    expect(matchesFilter(e, { deviceId: 'd1' }, now)).toBe(true)
    expect(matchesFilter(e, { deviceId: 'd2' }, now)).toBe(false)
    expect(matchesFilter(e, { type: 'deviceOnline' }, now)).toBe(false)
    expect(matchesFilter(e, { from: '2026-01-01T12:00:00Z' }, now)).toBe(false)
    // range ending "now-ish" still accepts new arrivals
    expect(matchesFilter(e, { to: '2026-01-01T11:58:00Z' }, now)).toBe(true)
    // range that ended long ago rejects
    expect(matchesFilter(e, { to: '2026-01-01T09:00:00Z' }, now)).toBe(false)
  })

  it('builds a playback window around the event', () => {
    expect(historyWindow('2026-01-01T12:00:00Z', 10)).toEqual({ from: '2026-01-01T11:50:00.000Z', to: '2026-01-01T12:10:00.000Z' })
  })

  it('maps event types to badge tones by severity, then category', () => {
    expect(eventTone('alarm')).toBe('danger')
    expect(eventTone('deviceOverspeed')).toBe('warning')
    expect(eventTone('deviceMoving')).toBe('success')
    expect(eventTone('ignitionOn')).toBe('success')
    expect(eventTone('geofenceEnter')).toBe('info')
    expect(eventTone('commandResult')).toBe('info')
    expect(eventTone('deviceStopped')).toBe('neutral')
    expect(eventTone('somethingNew')).toBe('neutral')
  })
})
