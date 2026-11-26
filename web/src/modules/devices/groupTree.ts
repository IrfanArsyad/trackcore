import type { Group } from '@/shared/api/types'

/**
 * Nested group tree helpers (TC-05). Groups reference their parent by
 * `parentId`; orphans (missing parent) become roots and accidental cycles in
 * server data are broken so rendering never loops.
 */
export interface GroupNode {
  group: Group
  children: GroupNode[]
  depth: number
  parentId: string | null
  /** Devices directly in this group. */
  deviceCount: number
  /** Devices in this group and all descendants. */
  totalDevices: number
}

export function buildGroupTree(groups: Group[], deviceCounts: Record<string, number> = {}): GroupNode[] {
  const byId = new Map(groups.map((g) => [g.id, g]))
  const children = new Map<string | null, Group[]>()
  for (const g of groups) {
    const parent = g.parentId && byId.has(g.parentId) && g.parentId !== g.id ? g.parentId : null
    const list = children.get(parent) ?? []
    list.push(g)
    children.set(parent, list)
  }
  const visited = new Set<string>()
  const sortByName = (a: Group, b: Group) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base', numeric: true })

  function build(g: Group, depth: number, parentId: string | null): GroupNode {
    visited.add(g.id)
    const kids = (children.get(g.id) ?? []).filter((c) => !visited.has(c.id)).sort(sortByName)
    const nodes = kids.map((c) => build(c, depth + 1, g.id))
    const direct = deviceCounts[g.id] ?? 0
    return { group: g, children: nodes, depth, parentId, deviceCount: direct, totalDevices: direct + nodes.reduce((s, n) => s + n.totalDevices, 0) }
  }

  const roots = (children.get(null) ?? []).sort(sortByName).map((g) => build(g, 0, null))
  // Groups only reachable through a cycle: surface them as roots.
  for (const g of [...groups].sort(sortByName)) if (!visited.has(g.id)) roots.push(build(g, 0, null))
  return roots
}

/** `id` and all of its descendants (cycle-safe). */
export function descendantIds(groups: Pick<Group, 'id' | 'parentId'>[], id: string): Set<string> {
  const out = new Set<string>([id])
  let grew = true
  while (grew) {
    grew = false
    for (const g of groups) {
      if (g.parentId && out.has(g.parentId) && !out.has(g.id)) {
        out.add(g.id)
        grew = true
      }
    }
  }
  return out
}

/** Valid parents for `editingId`: everything except itself and its descendants (prevents cycles). */
export function parentCandidates(groups: Group[], editingId?: string | null): Group[] {
  if (!editingId) return groups
  const banned = descendantIds(groups, editingId)
  return groups.filter((g) => !banned.has(g.id))
}

/** Human readable path "Root / Child / Leaf" for select labels. */
export function groupPath(groups: Pick<Group, 'id' | 'parentId' | 'name'>[], id: string): string {
  const byId = new Map(groups.map((g) => [g.id, g]))
  const parts: string[] = []
  const seen = new Set<string>()
  let cur = byId.get(id)
  while (cur && !seen.has(cur.id)) {
    seen.add(cur.id)
    parts.unshift(cur.name)
    cur = cur.parentId ? byId.get(cur.parentId) : undefined
  }
  return parts.join(' / ')
}

/** Depth-first list of nodes whose ancestors are all expanded (keyboard order). */
export function visibleNodes(roots: GroupNode[], expanded: Set<string>): GroupNode[] {
  const out: GroupNode[] = []
  const walk = (nodes: GroupNode[]) => {
    for (const n of nodes) {
      out.push(n)
      if (n.children.length && expanded.has(n.group.id)) walk(n.children)
    }
  }
  walk(roots)
  return out
}

export function countDevicesByGroup(devices: { groupId?: string | null }[]): Record<string, number> {
  const out: Record<string, number> = {}
  for (const d of devices) if (d.groupId) out[d.groupId] = (out[d.groupId] ?? 0) + 1
  return out
}
