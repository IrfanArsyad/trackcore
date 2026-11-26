import { onScopeDispose, ref, shallowRef, watch, type Ref, type WatchSource } from 'vue'
import { api, isApiError, itemsOf, type ApiError, type Query } from '@/shared/api/client'

export interface QueryState<T> {
  data: Ref<T | undefined>
  error: Ref<unknown>
  loading: Ref<boolean>
  reload: () => Promise<void>
}

/**
 * Runs an async loader with loading / error state. Re-runs when `sources`
 * change; stale responses are discarded.
 */
export function useQuery<T>(
  loader: (signal: AbortSignal) => Promise<T>,
  opts: { immediate?: boolean; sources?: WatchSource[]; initial?: T } = {},
): QueryState<T> {
  const data = shallowRef<T | undefined>(opts.initial) as Ref<T | undefined>
  const error = shallowRef<unknown>(null)
  const loading = ref(false)
  let ctrl: AbortController | null = null
  let gen = 0

  async function reload(): Promise<void> {
    ctrl?.abort()
    const c = new AbortController()
    ctrl = c
    const my = ++gen
    loading.value = true
    error.value = null
    try {
      const v = await loader(c.signal)
      if (my === gen) data.value = v
    } catch (e) {
      if (my === gen && !(e instanceof DOMException && e.name === 'AbortError')) error.value = e
    } finally {
      if (my === gen) loading.value = false
    }
  }

  if (opts.sources?.length) watch(opts.sources, () => void reload(), { deep: true })
  if (opts.immediate !== false) void reload()
  onScopeDispose(() => ctrl?.abort())
  return { data, error, loading, reload }
}

export interface CursorList<T> {
  items: Ref<T[]>
  loading: Ref<boolean>
  loadingMore: Ref<boolean>
  error: Ref<unknown>
  hasMore: Ref<boolean>
  reload: () => Promise<void>
  loadMore: () => Promise<void>
  /** Replace/insert/remove locally after mutations. */
  upsert: (item: T, key?: keyof T) => void
  remove: (id: unknown, key?: keyof T) => void
}

/** Cursor-paginated list (`{items,nextCursor}` with `?limit=&cursor=`). */
export function useCursorList<T>(path: Ref<string> | string, query: Ref<Query> | (() => Query) = () => ({}), pageSize = 100): CursorList<T> {
  const items = ref<T[]>([]) as Ref<T[]>
  const loading = ref(false)
  const loadingMore = ref(false)
  const error = shallowRef<unknown>(null)
  const cursor = ref<string | undefined>()
  const hasMore = ref(false)
  let gen = 0
  const q = () => (typeof query === 'function' ? query() : query.value)
  const p = () => (typeof path === 'string' ? path : path.value)

  async function fetchPage(more: boolean): Promise<void> {
    const my = more ? gen : ++gen
    if (more) loadingMore.value = true
    else loading.value = true
    error.value = null
    try {
      const res = await api.get<{ items: T[]; nextCursor?: string } | T[]>(p(), {
        ...q(),
        limit: pageSize,
        cursor: more ? cursor.value : undefined,
      })
      if (my !== gen) return
      const page = itemsOf(res)
      items.value = more ? [...items.value, ...page] : page
      cursor.value = Array.isArray(res) ? undefined : res.nextCursor || undefined
      hasMore.value = !!cursor.value
    } catch (e) {
      if (my === gen) error.value = e
    } finally {
      if (my === gen) {
        loading.value = false
        loadingMore.value = false
      }
    }
  }

  const reload = () => fetchPage(false)
  const loadMore = () => (hasMore.value && !loadingMore.value ? fetchPage(true) : Promise.resolve())

  function upsert(item: T, key: keyof T = 'id' as keyof T): void {
    const i = items.value.findIndex((x) => x[key] === item[key])
    if (i >= 0) items.value.splice(i, 1, item)
    else items.value = [item, ...items.value]
  }
  function remove(id: unknown, key: keyof T = 'id' as keyof T): void {
    items.value = items.value.filter((x) => x[key] !== id)
  }

  watch([() => p(), () => JSON.stringify(q())], () => void reload())
  void reload()
  return { items, loading, loadingMore, error, hasMore, reload, loadMore, upsert, remove }
}

export function asApiError(e: unknown): ApiError | null {
  return isApiError(e) ? e : null
}
