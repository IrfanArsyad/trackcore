import { describe, expect, it, vi } from 'vitest'
import { api } from '@/shared/api/client'
import { diffOwners, loadOwners, saveOwners, type OwnerKey } from './assign'

describe('property-side assignment', () => {
  it('lists owners of a property with one request', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({
      items: [
        { ownerType: 'device', ownerId: 'd1', propertyType: 'geofence', propertyId: 'g' },
        { ownerType: 'group', ownerId: 'g1', propertyType: 'geofence', propertyId: 'g' },
        { ownerType: 'user', ownerId: 'u1', propertyType: 'geofence', propertyId: 'g' },
      ],
    })
    const owners = await loadOwners('geofence', 'g', ['device', 'group'])
    expect(get).toHaveBeenCalledTimes(1)
    expect(get).toHaveBeenCalledWith('/permissions', { propertyType: 'geofence', propertyId: 'g' })
    expect([...owners].sort()).toEqual(['device:d1', 'group:g1'])
  })

  it('computes bulk additions and removals', () => {
    const initial = new Set<OwnerKey>(['device:a', 'group:x'])
    const checked = new Set<OwnerKey>(['device:a', 'device:b'])
    expect(diffOwners(initial, checked, 'driver', 'drv')).toEqual({
      add: [{ ownerType: 'device', ownerId: 'b', propertyType: 'driver', propertyId: 'drv' }],
      remove: [{ ownerType: 'group', ownerId: 'x', propertyType: 'driver', propertyId: 'drv' }],
    })
  })

  it('saves in chunks of at most 1000 links', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue(undefined)
    const del = vi.spyOn(api, 'delete').mockResolvedValue(undefined)
    const link = (i: number) => ({ ownerType: 'device', ownerId: `d${i}`, propertyType: 'geofence', propertyId: 'g' })
    await saveOwners(Array.from({ length: 1500 }, (_, i) => link(i)), [link(1)])
    expect(post).toHaveBeenCalledTimes(2)
    expect((post.mock.calls[0][1] as unknown[]).length).toBe(1000)
    expect(del).toHaveBeenCalledWith('/permissions/bulk', { body: [link(1)] })
  })
})
