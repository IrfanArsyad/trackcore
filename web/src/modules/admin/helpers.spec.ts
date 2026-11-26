import { describe, expect, it } from 'vitest'
import { ApiError } from '@/shared/api/client'
import {
  base64ToHex,
  dependencyProblem,
  flattenStats,
  hexDump,
  hexToBytes,
  isValidHex,
  normalizeHealth,
  normalizeHex,
  normalizeModule,
  normalizePacket,
  normalizeProtocol,
  toneOf,
  validPort,
} from './helpers'

describe('hex helpers', () => {
  it('normalises separators and prefixes', () => {
    expect(normalizeHex('0x78 78:11-0D\n0a')).toBe('787811' + '0d0a')
  })
  it('validates hex', () => {
    expect(isValidHex('7878')).toBe(true)
    expect(isValidHex('787')).toBe(false)
    expect(isValidHex('zz')).toBe(false)
    expect(isValidHex('')).toBe(false)
  })
  it('converts hex and base64', () => {
    expect(Array.from(hexToBytes('00ff10'))).toEqual([0, 255, 16])
    expect(base64ToHex('AP8Q')).toBe('00ff10')
    expect(base64ToHex('%%%')).toBe('')
  })
  it('formats a 16-byte-per-line dump with ASCII column', () => {
    const hex = Array.from('Hello, TrackCore!', (c) => c.charCodeAt(0).toString(16).padStart(2, '0')).join('') + '00'
    const lines = hexDump(hex).split('\n')
    expect(lines).toHaveLength(2)
    expect(lines[0]).toBe('00000000  48 65 6c 6c 6f 2c 20 54  72 61 63 6b 43 6f 72 65  |Hello, TrackCore|')
    expect(lines[1].startsWith('00000010  21 00')).toBe(true)
    expect(lines[1].endsWith('|!.|')).toBe(true)
  })
  it('returns empty dump for empty input', () => {
    expect(hexDump('')).toBe('')
  })
})

describe('normalizers', () => {
  it('normalises packets from hex, data or base64', () => {
    expect(normalizePacket({ protocol: 'gt06', hex: '78 78' }, 0)).toMatchObject({ protocol: 'gt06', hex: '7878', length: 2 })
    expect(normalizePacket({ base64: 'AP8=', timestamp: 't' }, 3)).toMatchObject({ hex: '00ff', time: 't', id: 't-3' })
    expect(normalizePacket({ data: '0102', length: 99 }, 0).length).toBe(99)
  })
  it('normalises protocols', () => {
    expect(normalizeProtocol({ id: 'gt06', port: 5023, transports: ['TCP'], running: true })).toMatchObject({ name: 'gt06', transports: ['tcp'], state: 'running', enabled: true })
    expect(normalizeProtocol({ id: 'h02', enabled: false, transport: 'tcp,udp' })).toMatchObject({ state: 'disabled', transports: ['tcp', 'udp'] })
    expect(normalizeProtocol({ id: 'x', error: 'bind: address in use' }).state).toBe('error')
  })
  it('validates ports', () => {
    expect(validPort(5023)).toBe(true)
    expect(validPort(0)).toBe(false)
    expect(validPort(70000)).toBe(false)
    expect(validPort(1.5)).toBe(false)
    expect(validPort(null)).toBe(false)
  })
  it('normalises modules', () => {
    expect(normalizeModule({ id: 'reports', dependencies: ['trips', { id: 'events' }] })).toMatchObject({ name: 'reports', enabled: true, required: false, dependencies: ['trips', 'events'] })
  })
  it('normalises health from map or list', () => {
    const h = normalizeHealth({ components: { database: { status: 'ok', latencyMs: 2 }, gateway: 'degraded' } })
    expect(h.status).toBe('degraded')
    expect(h.components).toEqual([
      { name: 'database', status: 'ok', latencyMs: 2, message: undefined },
      { name: 'gateway', status: 'degraded' },
    ])
    expect(normalizeHealth({ status: 'ok', checks: [{ name: 'db', ok: false, error: 'down' }] }).components[0]).toMatchObject({ status: 'error', message: 'down' })
    expect(normalizeHealth(null).status).toBe('unknown')
  })
  it('flattens nested statistics', () => {
    expect(flattenStats({ devices: { online: 3, total: 5 }, uptime: 'x', list: [1], ok: true })).toEqual([
      ['devices.online', 3],
      ['devices.total', 5],
      ['uptime', 'x'],
      ['ok', true],
    ])
  })
  it('classifies status tones', () => {
    expect(toneOf('OK')).toBe('ok')
    expect(toneOf('degraded')).toBe('warn')
    expect(toneOf('not ready')).toBe('bad')
    expect(toneOf('weird')).toBe('neutral')
    expect(toneOf(undefined)).toBe('neutral')
  })
})

describe('dependencyProblem', () => {
  it('reads dependents/dependencies objects', () => {
    const e = new ApiError(409, 'conflict', 'module is required by others', 'r1', { dependents: ['reports', 'notifications'] })
    expect(dependencyProblem(e, false)).toEqual({ message: 'module is required by others', dependents: ['reports', 'notifications'], dependencies: [], requestId: 'r1' })
  })
  it('reads field error details', () => {
    const e = new ApiError(422, 'validation_failed', 'invalid', undefined, [
      { field: 'dependencies', message: 'trips, events' },
      { field: 'dependents', message: 'reports' },
    ])
    expect(dependencyProblem(e, true)).toMatchObject({ dependencies: ['trips', 'events'], dependents: ['reports'] })
  })
  it('assigns plain string lists by direction', () => {
    const e = new ApiError(409, 'conflict', 'x', undefined, ['trips'])
    expect(dependencyProblem(e, true)!.dependencies).toEqual(['trips'])
    expect(dependencyProblem(e, false)!.dependents).toEqual(['trips'])
  })
  it('ignores non-API errors', () => {
    expect(dependencyProblem(new Error('x'), true)).toBeNull()
  })
})
