import { describe, expect, it } from 'vitest'
import { ApiError } from '@/shared/api/client'
import { displayValue, expressionErrors, normalizeConvertResult, normalizeTestResult } from './expressionTools'
import { mediaKind, normalizeUsage } from '@/modules/media/media'

describe('computed attribute tools', () => {
  it('normalizes real test results', () => {
    expect(normalizeTestResult({ result: 0, type: 'number', outputType: 'double', costUsed: 2, durationMs: 0.05, positionId: 5888 })).toEqual({
      ok: true,
      value: 0,
      outputType: 'double',
      costUsed: 2,
      durationMs: 0.05,
      positionId: 5888,
    })
    expect(normalizeTestResult({ result: null, error: 'no such key: fuel' })).toMatchObject({ ok: false, error: 'no such key: fuel' })
  })
  it('normalizes JEXL conversion output', () => {
    expect(
      normalizeConvertResult({ cel: 'attributes.ignition ? (speed * 1.852) : 0.0', diagnostics: [{ severity: 'info', message: 'speed is in m/s', position: 11 }], supported: true }),
    ).toEqual({ expression: 'attributes.ignition ? (speed * 1.852) : 0.0', supported: true, diagnostics: [{ severity: 'info', message: 'speed is in m/s', position: 11 }] })
    expect(normalizeConvertResult({ cel: '', diagnostics: [{ severity: 'error', message: 'math:pow is not available', position: 0 }], supported: false }).supported).toBe(false)
  })
  it('extracts compile error locations', () => {
    const e = new ApiError(422, 'validation_failed', 'x', 'r', [{ field: 'expression', message: 'Syntax error', line: 1, column: 8, offset: 7 }])
    expect(expressionErrors(e)).toEqual(['1:8 Syntax error'])
    expect(expressionErrors(new Error('x'))).toEqual([])
  })
  it('displays values', () => {
    expect(displayValue(null)).toBe('')
    expect(displayValue({ a: 1 })).toBe('{"a":1}')
  })
})

describe('media helpers', () => {
  it('classifies content types and usage payloads', () => {
    expect(mediaKind({ contentType: 'image/jpeg' })).toBe('image')
    expect(mediaKind({ contentType: 'video/mp4' })).toBe('video')
    expect(mediaKind({ contentType: 'application/pdf' })).toBe('file')
    expect(normalizeUsage({ bytes: 10, files: 2, quotaBytes: 100, maxFileBytes: 20, retentionDays: 90 })).toEqual({ used: 10, quota: 100, count: 2, maxFileBytes: 20, retentionDays: 90 })
    expect(normalizeUsage({ bytes: 1, files: 1, quotaBytes: 0 }).quota).toBeNull()
  })
})
