import { describe, expect, it } from 'vitest'
import {
  compass,
  convertDistance,
  convertSpeed,
  distanceToSI,
  formatBytes,
  formatCoordinates,
  formatDistance,
  formatDistanceInUnit,
  formatOdometer,
  formatSpeed,
  formatVolume,
  speedLabel,
  speedToSI,
} from './units'
import {
  formatDateTime,
  formatDuration,
  formatRelative,
  isoToLocalInput,
  isValidTimeZone,
  localInputToIso,
  presetRange,
  startOfDay,
  timeZoneOffsetMs,
} from './time'

describe('units', () => {
  it('converts speed from m/s', () => {
    expect(convertSpeed(10, 'kmh')).toBeCloseTo(36)
    expect(convertSpeed(10, 'mph')).toBeCloseTo(22.369, 2)
    expect(convertSpeed(10, 'kn')).toBeCloseTo(19.438, 2)
    expect(speedToSI(36, 'kmh')).toBeCloseTo(10)
  })
  it('converts distance from metres', () => {
    expect(convertDistance(1609.344, 'mi')).toBeCloseTo(1, 5)
    expect(convertDistance(1852, 'nmi')).toBeCloseTo(1, 5)
    expect(distanceToSI(2, 'km')).toBe(2000)
  })
  it('formats with locale and unit labels', () => {
    expect(formatSpeed(17.8, 'kmh', 'en-GB')).toBe('64 km/h')
    expect(formatSpeed(1, 'kmh', 'en-GB')).toBe('3.6 km/h')
    expect(formatSpeed(null, 'kmh', 'en-GB')).toBe('–')
    // the unit symbol follows the UI language: Indonesian km/j (kilometer per jam)
    expect(formatSpeed(20.3, 'kmh', 'id-ID')).toBe('73 km/j')
    expect(formatSpeed(1, 'kmh', 'id')).toBe('3,6 km/j')
    expect(formatSpeed(10, 'mph', 'id-ID')).toBe('22 mph')
    expect(speedLabel('kmh', 'id-ID')).toBe('km/j')
    expect(speedLabel('kmh', 'en-GB')).toBe('km/h')
    expect(speedLabel('kmh', 'fr-FR')).toBe('km/h')
    expect(formatDistance(12345, 'km', 'id-ID')).toBe('12,35 km')
    expect(formatDistance(450, 'km', 'en-GB')).toBe('450 m')
    expect(formatDistance(1609.344, 'mi', 'en-GB')).toBe('1 mi')
    // side-by-side values (maintenance start/interval, odometers) never switch to metres
    expect(formatDistanceInUnit(0, 'km', 'id-ID')).toBe('0 km')
    expect(formatDistanceInUnit(5_000_000, 'km', 'id-ID')).toBe('5.000 km')
    expect(formatDistanceInUnit(450, 'km', 'en-GB')).toBe('0.45 km')
    expect(formatOdometer(0, 'km', 'id-ID')).toBe('–')
    expect(formatOdometer(undefined, 'km', 'id-ID')).toBe('–')
    expect(formatOdometer(123_456_000, 'km', 'id-ID')).toBe('123.456 km')
    expect(formatVolume(10, 'usGal', 'en-GB')).toBe('2.64 US gal')
    expect(formatBytes(1536, 'en-GB')).toBe('1.5 KB')
  })
  it('derives compass directions and coordinate formats', () => {
    expect(compass(0)).toBe('N')
    expect(compass(44)).toBe('NE')
    expect(compass(-90)).toBe('W')
    expect(compass(359)).toBe('N')
    expect(formatCoordinates(-6.2, 106.816666, 'dd')).toBe('-6.200000, 106.816666')
    expect(formatCoordinates(-6.5, 106.25, 'ddm')).toBe('6° 30.000′ S, 106° 15.000′ E')
    expect(formatCoordinates(-6.5, 106.25, 'dms')).toBe('6° 30′ 0.0″ S, 106° 15′ 0.0″ E')
  })
})

describe('time', () => {
  const iso = '2026-03-08T06:30:00Z'

  it('formats in the requested timezone and locale', () => {
    expect(formatDateTime(iso, 'en-GB', 'Asia/Jakarta', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })).toBe('13:30')
    expect(formatDateTime(iso, 'en-GB', 'UTC', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })).toBe('06:30')
    expect(formatDateTime(null, 'en-GB', 'UTC')).toBe('–')
    expect(formatDateTime(iso, 'en-GB', 'Invalid/Zone', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })).toBe('06:30')
  })

  it('validates timezones', () => {
    expect(isValidTimeZone('Asia/Makassar')).toBe(true)
    expect(isValidTimeZone('Mars/Olympus')).toBe(false)
    expect(isValidTimeZone(undefined)).toBe(false)
  })

  it('formats relative times', () => {
    const now = Date.parse('2026-03-08T06:30:00Z')
    expect(formatRelative(new Date(now - 2000), 'en-GB', now)).toBe('now')
    expect(formatRelative(new Date(now - 10_000), 'en-GB', now)).toMatch(/^10 sec\.? ago$/)
    expect(formatRelative(new Date(now - 3 * 3600_000), 'en-GB', now)).toMatch(/^3 hr\.? ago$/)
    expect(formatRelative(new Date(now - 10_000), 'id-ID', now)).toContain('10')
  })

  it('formats durations', () => {
    expect(formatDuration(45, 'en-GB')).toMatch(/^45 secs?$/)
    expect(formatDuration(3720, 'en-GB')).toMatch(/^1 hr 2 mins?$/)
    expect(formatDuration(90000, 'en-GB')).toMatch(/^1 day 1 hr$/)
    expect(formatDuration(null, 'en-GB')).toBe('–')
  })

  it('round-trips datetime-local values through a timezone, including DST', () => {
    expect(localInputToIso('2026-03-08T13:30', 'Asia/Jakarta')).toBe('2026-03-08T06:30:00.000Z')
    expect(isoToLocalInput('2026-03-08T06:30:00Z', 'Asia/Jakarta')).toBe('2026-03-08T13:30')
    // New York switches to DST on 2026-03-08 at 02:00 local (UTC-5 → UTC-4)
    expect(localInputToIso('2026-03-08T01:00', 'America/New_York')).toBe('2026-03-08T06:00:00.000Z')
    expect(localInputToIso('2026-03-08T12:00', 'America/New_York')).toBe('2026-03-08T16:00:00.000Z')
    expect(timeZoneOffsetMs(new Date('2026-07-01T00:00:00Z'), 'America/New_York')).toBe(-4 * 3600_000)
  })

  it('computes preset ranges in the user timezone', () => {
    const now = new Date('2026-03-11T02:00:00Z') // Wednesday 09:00 in Jakarta
    expect(startOfDay(now, 'Asia/Jakarta').toISOString()).toBe('2026-03-10T17:00:00.000Z')
    expect(presetRange('today', 'Asia/Jakarta', now)).toEqual({ from: '2026-03-10T17:00:00.000Z', to: now.toISOString() })
    expect(presetRange('yesterday', 'Asia/Jakarta', now)).toEqual({ from: '2026-03-09T17:00:00.000Z', to: '2026-03-10T17:00:00.000Z' })
    expect(presetRange('thisWeek', 'Asia/Jakarta', now).from).toBe('2026-03-08T17:00:00.000Z') // Monday 00:00 WIB
    expect(presetRange('thisMonth', 'Asia/Jakarta', now).from).toBe('2026-02-28T17:00:00.000Z')
    expect(presetRange('last24h', 'UTC', now).from).toBe('2026-03-10T02:00:00.000Z')
  })
})
