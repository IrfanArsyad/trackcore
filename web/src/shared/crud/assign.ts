import { api, itemsOf } from '@/shared/api/client'
import type { PermissionLink } from '@/shared/api/types'
import type { PropertyType } from './types'

/** `device:<id>` / `group:<id>` keys of owners linked to one property. */
export type OwnerKey = `${'device' | 'group' | 'user'}:${string}`

export function ownerKey(l: Pick<PermissionLink, 'ownerType' | 'ownerId'>): OwnerKey {
  return `${l.ownerType}:${l.ownerId}` as OwnerKey
}

/**
 * Current owners of a property in one request:
 * `GET /permissions?propertyType=&propertyId=[&ownerType=]` (identity module).
 */
export async function loadOwners(propertyType: PropertyType, propertyId: string, ownerTypes: string[]): Promise<Set<OwnerKey>> {
  const links = itemsOf(await api.get<PermissionLink[] | { items: PermissionLink[] }>('/permissions', { propertyType, propertyId }))
  return new Set(links.filter((l) => l.propertyType === propertyType && l.propertyId === propertyId && ownerTypes.includes(l.ownerType)).map(ownerKey))
}

/** Bulk changes between the loaded and the checked owner sets. */
export function diffOwners(initial: Set<OwnerKey>, checked: Set<OwnerKey>, propertyType: PropertyType, propertyId: string): { add: PermissionLink[]; remove: PermissionLink[] } {
  const link = (k: OwnerKey): PermissionLink => {
    const i = k.indexOf(':')
    return { ownerType: k.slice(0, i), ownerId: k.slice(i + 1), propertyType, propertyId }
  }
  return {
    add: [...checked].filter((k) => !initial.has(k)).map(link),
    remove: [...initial].filter((k) => !checked.has(k)).map(link),
  }
}

/** Applies the diff with `POST|DELETE /permissions/bulk` (≤ 1000 entries per call, atomic). */
export async function saveOwners(add: PermissionLink[], remove: PermissionLink[]): Promise<void> {
  for (let i = 0; i < add.length; i += 1000) await api.post('/permissions/bulk', add.slice(i, i + 1000))
  for (let i = 0; i < remove.length; i += 1000) await api.delete('/permissions/bulk', { body: remove.slice(i, i + 1000) })
}
