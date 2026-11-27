import { describe, expect, it } from 'vitest'
import { acceptAttr, checkFile, normalizeLimits } from './limits'

const limits = normalizeLimits({
  maxFileBytes: 1000,
  contentTypes: ['image/jpeg', 'video/mp4'],
  extensions: ['jpg', '.mp4'],
  retentionDays: 90,
  quotaLimited: true,
})

describe('media upload limits', () => {
  it('normalises the /media/limits payload', () => {
    expect(limits.extensions).toEqual(['jpg', 'mp4'])
    expect(acceptAttr(limits)).toBe('image/jpeg,video/mp4,.jpg,.mp4')
    expect(acceptAttr(null)).toBe('image/*,video/*,audio/*')
  })

  it('rejects files that are too large or of a disallowed type', () => {
    expect(checkFile({ name: 'a.jpg', size: 500, type: 'image/jpeg' }, limits)).toBeNull()
    expect(checkFile({ name: 'a.jpg', size: 5000, type: 'image/jpeg' }, limits)).toEqual({ kind: 'tooLarge', max: 1000 })
    expect(checkFile({ name: 'a.png', size: 10, type: 'image/png' }, limits)).toEqual({ kind: 'type', allowed: ['jpg', 'mp4'] })
    expect(checkFile({ name: 'clip.mp4', size: 10, type: '' }, limits)).toBeNull()
    expect(checkFile({ name: 'clip.exe', size: 10, type: '' }, limits)?.kind).toBe('type')
    expect(checkFile({ name: 'x.bin', size: 1e9, type: '' }, null)).toBeNull()
  })

  it('accepts every extension the server allowlist lists (e.g. .jpeg next to .jpg)', () => {
    // GET /media/limits lists all accepted extensions per type (internal/modules/media/sniff.go).
    const server = normalizeLimits({ maxFileBytes: 1000, contentTypes: ['image/jpeg'], extensions: ['jpe', 'jpeg', 'jpg'] })
    expect(checkFile({ name: 'photo.jpeg', size: 10, type: 'image/jpeg' }, server)).toBeNull()
    expect(checkFile({ name: 'PHOTO.JPEG', size: 10, type: '' }, server)).toBeNull()
    expect(acceptAttr(server)).toContain('.jpeg')
  })
})
