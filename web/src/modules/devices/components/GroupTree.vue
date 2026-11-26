<script setup lang="ts">
import { computed, defineComponent, h, nextTick, ref, watch, type PropType, type VNode } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronRight, Folder, FolderOpen } from '@lucide/vue'
import { visibleNodes, type GroupNode } from '../groupTree'

/**
 * WAI-ARIA tree view (role=tree/treeitem/group) with roving tabindex:
 * Up/Down move, Right expands / enters, Left collapses / goes to parent,
 * Home/End jump, Enter/Space activates (selects + `activate` event).
 */
const props = defineProps<{ roots: GroupNode[]; selectedId: string | null; label: string }>()
const emit = defineEmits<{ select: [id: string]; activate: [id: string] }>()
const { t } = useI18n()

const expanded = ref<Set<string>>(new Set())
const focusId = ref<string | null>(null)
const root = ref<HTMLElement | null>(null)

// Expand everything initially (trees are usually shallow).
watch(
  () => props.roots,
  (r) => {
    if (expanded.value.size) return
    const all = new Set<string>()
    const walk = (ns: GroupNode[]) => ns.forEach((n) => (n.children.length ? (all.add(n.group.id), walk(n.children)) : undefined))
    walk(r)
    expanded.value = all
  },
  { immediate: true },
)

const flat = computed(() => visibleNodes(props.roots, expanded.value))
const tabId = computed(() => {
  const ids = flat.value.map((n) => n.group.id)
  if (focusId.value && ids.includes(focusId.value)) return focusId.value
  if (props.selectedId && ids.includes(props.selectedId)) return props.selectedId
  return ids[0] ?? null
})

function toggle(id: string, open?: boolean) {
  const next = new Set(expanded.value)
  const want = open ?? !next.has(id)
  if (want) next.add(id)
  else next.delete(id)
  expanded.value = next
}

async function focus(id: string) {
  focusId.value = id
  await nextTick()
  root.value?.querySelector<HTMLElement>(`[data-node-id="${id}"]`)?.focus()
}

function onKey(e: KeyboardEvent, n: GroupNode) {
  const list = flat.value
  const i = list.findIndex((x) => x.group.id === n.group.id)
  const id = n.group.id
  switch (e.key) {
    case 'ArrowDown':
      if (i < list.length - 1) void focus(list[i + 1].group.id)
      break
    case 'ArrowUp':
      if (i > 0) void focus(list[i - 1].group.id)
      break
    case 'ArrowRight':
      if (n.children.length && !expanded.value.has(id)) toggle(id, true)
      else if (n.children.length) void focus(n.children[0].group.id)
      break
    case 'ArrowLeft':
      if (n.children.length && expanded.value.has(id)) toggle(id, false)
      else if (n.parentId) void focus(n.parentId)
      break
    case 'Home':
      if (list.length) void focus(list[0].group.id)
      break
    case 'End':
      if (list.length) void focus(list[list.length - 1].group.id)
      break
    case 'Enter':
      emit('select', id)
      emit('activate', id)
      break
    case ' ':
      emit('select', id)
      break
    default:
      return
  }
  e.preventDefault()
}

// Recursive item rendered via a local component (one roving tabindex across all levels).

const TreeItem = defineComponent({
  name: 'GroupTreeItem',
  props: { node: { type: Object as PropType<GroupNode>, required: true } },
  setup(p): () => VNode {
    return () => renderNode(p.node)
  },
})

function renderNode(n: GroupNode): VNode {
  const id = n.group.id
  const hasKids = n.children.length > 0
  const isOpen = expanded.value.has(id)
  const selected = props.selectedId === id
  const row = h(
    'div',
    {
      class: ['flex items-center gap-1.5 rounded-md py-1.5 pr-2', selected ? 'bg-primary-soft' : 'hover:bg-bg-hover'],
      style: { paddingLeft: `${8 + n.depth * 18}px` },
    },
    [
      hasKids
        ? h(
            'span',
            {
              class: 'inline-flex size-5 items-center justify-center rounded text-muted',
              'aria-hidden': 'true',
              onClick: (e: MouseEvent) => {
                e.stopPropagation()
                toggle(id)
              },
            },
            [h(ChevronRight, { class: ['size-3.5 transition-transform', isOpen ? 'rotate-90' : ''] })],
          )
        : h('span', { class: 'inline-block size-5', 'aria-hidden': 'true' }),
      h(isOpen && hasKids ? FolderOpen : Folder, { class: 'size-4 shrink-0 text-muted', 'aria-hidden': 'true' }),
      h('span', { class: 'min-w-0 flex-1 truncate font-medium' }, n.group.name),
      h('span', { class: 'shrink-0 text-xs text-muted tabular-nums' }, t('devices.groups.devices', { count: n.totalDevices })),
    ],
  )
  return h(
    'li',
    {
      role: 'treeitem',
      'aria-level': n.depth + 1,
      'aria-selected': selected,
      'aria-expanded': hasKids ? isOpen : undefined,
      tabindex: tabId.value === id ? 0 : -1,
      'data-node-id': id,
      class: 'rounded-md outline-none focus-visible:ring-2 focus-visible:ring-focus',
      onKeydown: (e: KeyboardEvent) => {
        e.stopPropagation()
        onKey(e, n)
      },
      onClick: (e: MouseEvent) => {
        e.stopPropagation()
        focusId.value = id
        emit('select', id)
      },
      onDblclick: (e: MouseEvent) => {
        e.stopPropagation()
        emit('activate', id)
      },
      onFocus: () => (focusId.value = id),
    },
    [row, hasKids && isOpen ? h('ul', { role: 'group' }, n.children.map((c) => renderNode(c))) : null],
  )
}
</script>

<template>
  <ul ref="root" role="tree" :aria-label="label" class="text-[13px]" data-testid="group-tree">
    <template v-for="n in roots" :key="n.group.id">
      <TreeItem :node="n" />
    </template>
  </ul>
</template>
