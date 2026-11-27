import { describe, expect, it } from 'vitest'
import type { Group, ImportReport, Principal } from '@/shared/api/types'
import { buildGroupTree, countDevicesByGroup, descendantIds, groupPath, parentCandidates, visibleNodes } from './groupTree'
import { checkCsvHeader, csvTemplate, sortImportRows, summarizeImport } from './importReport'
import { ACCUMULATORS_CAP, fromPosition, toAccumulatorPayload } from './accumulators'
import { can } from '@/shared/session/permissions'
import { deviceDefaults, deviceFromItem, devicePayload, isExpired } from './deviceForm'

const g = (id: string, name: string, parentId: string | null = null): Group => ({ id, name, parentId, attributes: {} })

describe('group tree', () => {
  const groups = [g('a', 'Alpha'), g('b', 'Beta', 'a'), g('c', 'Charlie', 'b'), g('d', 'Delta'), g('e', 'Echo', 'missing')]

  it('builds nested roots sorted by name with device totals', () => {
    const roots = buildGroupTree(groups, { a: 1, b: 2, c: 3 })
    expect(roots.map((r) => r.group.id)).toEqual(['a', 'd', 'e'])
    const a = roots[0]
    expect(a.children[0].group.id).toBe('b')
    expect(a.children[0].children[0].depth).toBe(2)
    expect(a.totalDevices).toBe(6)
    expect(a.deviceCount).toBe(1)
  })

  it('treats orphans as roots and breaks cycles', () => {
    const cyc = [g('x', 'X', 'y'), g('y', 'Y', 'x')]
    const roots = buildGroupTree(cyc)
    const ids = new Set<string>()
    const walk = (ns: ReturnType<typeof buildGroupTree>) => ns.forEach((n) => (ids.add(n.group.id), walk(n.children)))
    walk(roots)
    expect([...ids].sort()).toEqual(['x', 'y'])
  })

  it('excludes self and descendants from parent candidates', () => {
    expect([...descendantIds(groups, 'a')].sort()).toEqual(['a', 'b', 'c'])
    expect(parentCandidates(groups, 'b').map((x) => x.id)).toEqual(['a', 'd', 'e'])
    expect(parentCandidates(groups, null)).toHaveLength(5)
  })

  it('builds paths and visible order', () => {
    expect(groupPath(groups, 'c')).toBe('Alpha / Beta / Charlie')
    const roots = buildGroupTree(groups)
    expect(visibleNodes(roots, new Set()).map((n) => n.group.id)).toEqual(['a', 'd', 'e'])
    expect(visibleNodes(roots, new Set(['a', 'b'])).map((n) => n.group.id)).toEqual(['a', 'b', 'c', 'd', 'e'])
  })

  it('counts devices per group', () => {
    expect(countDevicesByGroup([{ groupId: 'a' }, { groupId: 'a' }, { groupId: null }, {}])).toEqual({ a: 2 })
  })
})

describe('import report', () => {
  const rep: ImportReport = {
    dryRun: true,
    created: 1,
    updated: 1,
    errors: 1,
    rows: [
      { row: 2, uniqueId: '1', status: 'created' },
      { row: 3, uniqueId: '2', status: 'updated' },
      { row: 4, uniqueId: '3', status: 'unchanged' },
      { row: 5, uniqueId: '', status: 'error', message: 'uniqueId: required' },
    ],
  }
  it('summarises counts', () => {
    expect(summarizeImport(rep)).toEqual({ total: 4, created: 1, updated: 1, unchanged: 1, errors: 1, hasChanges: true })
    expect(summarizeImport(null)).toMatchObject({ total: 0, hasChanges: false })
    // the server count wins (rows may be filtered/truncated client-side)
    expect(summarizeImport({ ...rep, unchanged: 7 }).unchanged).toBe(7)
  })
  it('sorts errors first', () => {
    expect(sortImportRows(rep.rows).map((r) => r.row)).toEqual([5, 2, 3, 4])
  })
  it('checks the CSV header', () => {
    expect(checkCsvHeader('﻿uniqueId,name,foo\n1,a,b')).toEqual({ ok: true, columns: ['uniqueId', 'name', 'foo'], unknown: ['foo'] })
    expect(checkCsvHeader('name\nx').ok).toBe(false)
    expect(checkCsvHeader(csvTemplate()).ok).toBe(true)
  })
})

describe('accumulators', () => {
  it('requires device write access like the backend (CanWriteDevice)', () => {
    const base = { id: 'u', email: 'a@b', name: 'A', role: 'operator', readonly: false, deviceReadonly: false, limitCommands: false, serverAdmin: false } as unknown as Principal
    expect(can(base, ACCUMULATORS_CAP)).toBe(true)
    expect(can({ ...base, deviceReadonly: true }, ACCUMULATORS_CAP)).toBe(false)
    expect(can({ ...base, readonly: true }, ACCUMULATORS_CAP)).toBe(false)
    expect(can({ ...base, role: 'viewer' } as Principal, ACCUMULATORS_CAP)).toBe(false)
  })
  it('converts user units to SI', () => {
    expect(toAccumulatorPayload({ distance: 12.5, hours: 2 }, 'km')).toEqual({ totalDistance: 12500, hours: 7_200_000 })
    expect(toAccumulatorPayload({ distance: 1, hours: 0.5 }, 'mi').totalDistance).toBeCloseTo(1609.344, 2)
  })
  it('prefills from position', () => {
    expect(fromPosition(120000, 36_000_000, 'km')).toEqual({ distance: 120, hours: 10 })
    // seeded GT06 positions report attributes.hours = 48 720 000 ms
    expect(fromPosition(476983.45, 48_720_000, 'km')).toEqual({ distance: 476.98, hours: 13.53 })
    expect(fromPosition(undefined, 'x', 'km')).toEqual({ distance: 0, hours: 0 })
  })
})

describe('device form', () => {
  it('round-trips a device into a DeviceInput payload', () => {
    const f = deviceFromItem({ id: '1', uniqueId: ' 123 ', name: ' Truck ', disabled: false, status: 'online', attributes: { a: 1 }, groupId: undefined, category: '' })
    expect(devicePayload(f)).toEqual({
      uniqueId: '123',
      name: 'Truck',
      groupId: null,
      calendarId: null,
      phone: '',
      model: '',
      contact: '',
      category: 'default',
      disabled: false,
      expirationTime: null,
      attributes: { a: 1 },
    })
    expect(devicePayload(deviceDefaults()).groupId).toBeNull()
  })
  it('detects expiry', () => {
    expect(isExpired({ expirationTime: '2000-01-01T00:00:00Z' })).toBe(true)
    expect(isExpired({ expirationTime: null })).toBe(false)
  })
})
