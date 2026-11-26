import { defineStore } from 'pinia'
import { shallowRef, triggerRef } from 'vue'
import { api } from '@/shared/api/client'
import type { Calendar, Device, Driver, Geofence, Group, User } from '@/shared/api/types'

/**
 * Cached reference lists used by selects and id→name resolution across
 * pages (devices, groups, calendars, drivers, geofences, users).
 * Lists are fetched lazily, at most once per TTL, and invalidated after
 * mutations through `invalidate()`.
 */
export type LookupKind =
  | 'devices'
  | 'groups'
  | 'calendars'
  | 'drivers'
  | 'geofences'
  | 'users'
  | 'notifications'
  | 'computed'
  | 'savedCommands'
  | 'maintenance'
  | 'orders'
  | 'poi'
  | 'forwarders'

const PATHS: Record<LookupKind, string> = {
  devices: '/devices',
  groups: '/groups',
  calendars: '/calendars',
  drivers: '/drivers',
  geofences: '/geofences',
  users: '/users',
  notifications: '/notifications',
  computed: '/attributes/computed',
  savedCommands: '/commands/saved',
  maintenance: '/maintenance',
  orders: '/orders',
  poi: '/poi',
  forwarders: '/forwarders',
}

const TTL = 60_000

interface Entry {
  items: { id: string; name?: string; description?: string }[]
  at: number
  promise?: Promise<unknown[]>
  error?: unknown
}

export const useLookups = defineStore('lookups', () => {
  const cache = shallowRef<Partial<Record<LookupKind, Entry>>>({})

  async function ensure<T = unknown>(kind: LookupKind, force = false): Promise<T[]> {
    const e = cache.value[kind]
    if (!force && e && Date.now() - e.at < TTL && !e.error) return e.items as T[]
    if (e?.promise) return e.promise as Promise<T[]>
    const promise = api
      .listAll<{ id: string; name?: string }>(PATHS[kind], {}, 20)
      .then((items) => {
        cache.value = { ...cache.value, [kind]: { items, at: Date.now() } }
        return items as T[]
      })
      .catch((err) => {
        cache.value = { ...cache.value, [kind]: { items: e?.items ?? [], at: 0, error: err } }
        throw err
      })
    cache.value = { ...cache.value, [kind]: { items: e?.items ?? [], at: e?.at ?? 0, promise } }
    return promise
  }

  function list<T = unknown>(kind: LookupKind): T[] {
    return (cache.value[kind]?.items ?? []) as T[]
  }

  function name(kind: LookupKind, id: string | null | undefined): string {
    if (!id) return ''
    const it = cache.value[kind]?.items.find((x) => x.id === id)
    return it?.name ?? it?.description ?? ''
  }

  function invalidate(kind?: LookupKind): void {
    if (!kind) cache.value = {}
    else {
      const next = { ...cache.value }
      delete next[kind]
      cache.value = next
    }
    triggerRef(cache)
  }

  /** Seeds the device list from the tracking snapshot to avoid a fetch. */
  function seed(kind: LookupKind, items: { id: string; name?: string }[]): void {
    cache.value = { ...cache.value, [kind]: { items, at: Date.now() } }
  }

  return {
    cache,
    ensure,
    list,
    name,
    invalidate,
    seed,
    devices: () => list<Device>('devices'),
    groups: () => list<Group>('groups'),
    calendars: () => list<Calendar>('calendars'),
    drivers: () => list<Driver>('drivers'),
    geofences: () => list<Geofence>('geofences'),
    users: () => list<User>('users'),
  }
})
