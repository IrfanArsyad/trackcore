<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Copy, Play, RefreshCw, Search } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import DataTable from '@/shared/ui/DataTable.vue'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import TextField from '@/shared/ui/TextField.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import Badge from '@/shared/ui/Badge.vue'
import type { Column } from '@/shared/ui/types'
import JsonBlock from '../components/JsonBlock.vue'
import { hexDump, isValidHex, normalizeHex, normalizePacket, normalizeProtocol, summarizeReplay, type Packet } from '../helpers'

/**
 * Packet inspector (TC-26-003 / TC-03): `GET /admin/packets?protocol=&uniqueId=&limit=&cursor=`
 * (newest first, keyset cursor = packet id, redacted hex), hex dump details, and isolated
 * decode via `POST /admin/packets/replay {protocol, hex}` → `{protocol,transport,frames[],remainder?,error?}`.
 */
const { t } = useI18n()
const fmt = useFormat()

const protocolsQ = useQuery(
  (signal) => api.get<unknown>('/admin/protocols', undefined, { signal }).then((r) => itemsOf(r as { items: Record<string, unknown>[] }).map(normalizeProtocol)),
  { initial: [] },
)
const protocolOptions = computed(() =>
  (protocolsQ.data.value ?? [])
    .filter((p) => p.status !== 'candidate')
    .map((p) => ({ value: p.id, label: p.name }))
    .sort((a, b) => a.label.localeCompare(b.label)),
)

const filters = ref({ protocol: null as string | null, uniqueId: '', limit: '100' })
const applied = ref({ ...filters.value })
const limitOptions = ['50', '100', '500'].map((v) => ({ value: v, label: v }))

const nextCursor = ref<string | undefined>()
const loadingMore = ref(false)
const moreError = ref<unknown>(null)
function packetQuery(cursor?: string) {
  return { protocol: applied.value.protocol ?? undefined, uniqueId: applied.value.uniqueId.trim() || undefined, limit: Number(applied.value.limit), cursor }
}
const q = useQuery(
  async (signal) => {
    const r = await api.get<{ items: Record<string, unknown>[]; nextCursor?: string }>('/admin/packets', packetQuery(), { signal })
    nextCursor.value = r && !Array.isArray(r) ? r.nextCursor || undefined : undefined
    return itemsOf(r).map(normalizePacket)
  },
  { initial: [] as Packet[], sources: [applied] },
)
async function loadMore() {
  if (!nextCursor.value || loadingMore.value) return
  loadingMore.value = true
  moreError.value = null
  try {
    const r = await api.get<{ items: Record<string, unknown>[]; nextCursor?: string }>('/admin/packets', packetQuery(nextCursor.value))
    const offset = (q.data.value ?? []).length
    q.data.value = [...(q.data.value ?? []), ...itemsOf(r).map((x, i) => normalizePacket(x, offset + i))]
    nextCursor.value = r && !Array.isArray(r) ? r.nextCursor || undefined : undefined
  } catch (e) {
    moreError.value = e
  } finally {
    loadingMore.value = false
  }
}

function applyFilters() {
  applied.value = { ...filters.value }
}

const columns = computed<Column<Packet>[]>(() => [
  { key: 'time', label: t('admin.packets.time'), sortable: true },
  { key: 'protocol', label: t('admin.packets.protocol'), sortable: true },
  { key: 'uniqueId', label: t('admin.packets.uniqueId'), sortable: true },
  { key: 'direction', label: t('admin.packets.direction'), hideOnMobile: true },
  { key: 'transport', label: t('admin.packets.transport'), hideOnMobile: true, format: (r) => (r.transport ?? '–').toUpperCase() },
  { key: 'remote', label: t('admin.packets.remote'), hideOnMobile: true },
  { key: 'length', label: t('admin.packets.length'), align: 'right', sortable: true },
])

function directionLabel(d?: string) {
  const s = (d ?? '').toLowerCase()
  if (['in', 'rx', 'inbound', 'received'].includes(s)) return t('admin.packets.in')
  if (['out', 'tx', 'outbound', 'sent'].includes(s)) return t('admin.packets.out')
  return d || '–'
}

const detail = ref<Packet | null>(null)
const detailOpen = ref(false)
function openDetail(p: Packet) {
  detail.value = p
  detailOpen.value = true
}

async function copyHex(hex: string) {
  try {
    await navigator.clipboard.writeText(hex)
    toast.success(t('common.copied'))
  } catch (e) {
    toast.fromError(e)
  }
}

// ---------------------------------------------------------------- replay
const replay = ref({ protocol: null as string | null, hex: '' })
const replayErrors = ref<Record<string, string>>({})
const replayError = ref<unknown>(null)
const replayResult = ref<unknown>(undefined)
const replaying = ref(false)

async function replayThis(p: Packet) {
  replay.value = { protocol: p.protocol || null, hex: p.hex }
  detailOpen.value = false
  await nextTick()
  document.getElementById('replay-panel')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  document.getElementById('replay-hex')?.focus()
}

async function runReplay() {
  const hex = normalizeHex(replay.value.hex)
  const e: Record<string, string> = {}
  if (!replay.value.protocol) e.protocol = t('admin.packets.protocolRequired')
  if (!isValidHex(hex)) e.hex = t('admin.packets.invalidHex')
  replayErrors.value = e
  if (Object.keys(e).length) return
  replaying.value = true
  replayError.value = null
  replayResult.value = undefined
  try {
    const res = await api.post<unknown>('/admin/packets/replay', { protocol: replay.value.protocol, hex })
    replayResult.value = res ?? null
  } catch (err) {
    replayError.value = err
  } finally {
    replaying.value = false
  }
}
const replaySummary = computed(() => summarizeReplay(replayResult.value))
const resultEmpty = computed(() => {
  const r = replayResult.value
  return r === null || (Array.isArray(r) && !r.length) || (typeof r === 'object' && r !== null && !Array.isArray(r) && !Object.keys(r).length)
})
</script>

<template>
  <div class="flex flex-col gap-5">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" :loading="q.loading.value" @click="q.reload()">{{ t('common.refresh') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.packets.intro') }}</p>

    <form class="flex flex-wrap items-end gap-3" :aria-label="t('admin.packets.filters')" @submit.prevent="applyFilters">
      <SelectField v-model="filters.protocol" class="w-full sm:w-48" :label="t('admin.packets.protocol')" :options="protocolOptions" :placeholder="t('admin.packets.anyProtocol')" />
      <TextField v-model="filters.uniqueId" class="w-full sm:w-56" :label="t('admin.packets.uniqueId')" autocomplete="off" />
      <SelectField v-model="filters.limit" class="w-28" :label="t('admin.packets.limit')" :options="limitOptions" />
      <Button type="submit" :icon="Search">{{ t('admin.packets.search') }}</Button>
    </form>

    <DataTable
      density-toggle
      density-key="packets"
      :columns="columns"
      :rows="q.data.value ?? []"
      :caption="t('table.caption', { title: t('adminNav.packets') })"
      :loading="q.loading.value"
      :error="q.error.value"
      :empty-title="t('admin.packets.empty')"
      :empty-hint="t('admin.packets.emptyHint')"
      :has-more="!!nextCursor"
      :loading-more="loadingMore"
      clickable
      dense
      @retry="q.reload()"
      @load-more="loadMore"
      @row-click="openDetail"
    >
      <template #cell-time="{ row }">
        <time :datetime="row.time">{{ fmt.dateTime(row.time) }}</time>
      </template>
      <template #cell-uniqueId="{ row }"><span class="font-mono text-xs">{{ row.uniqueId ?? '–' }}</span></template>
      <template #cell-direction="{ row }">{{ directionLabel(row.direction) }}</template>
      <template #cell-length="{ row }">
        {{ row.length }}<Badge v-if="row.truncated" tone="warning" class="ml-1">{{ t('admin.packets.truncated') }}</Badge>
      </template>
      <template #cell-remote="{ row }"><span class="font-mono text-xs">{{ row.remote ?? '–' }}</span></template>
    </DataTable>
    <p v-if="moreError" class="text-[13px] text-danger" role="alert">{{ errorMessage(moreError) }}</p>

    <section id="replay-panel" class="tc-card scroll-mt-4 p-4 md:p-5" aria-labelledby="replay-title" data-testid="replay-panel">
      <h2 id="replay-title">{{ t('admin.packets.replayTitle') }}</h2>
      <p class="mt-1 mb-4 text-[13px] text-muted">{{ t('admin.packets.replayIntro') }}</p>
      <form class="flex flex-col gap-4" novalidate @submit.prevent="runReplay">
        <SelectField
          v-model="replay.protocol"
          class="w-full sm:w-64"
          :label="t('admin.packets.protocol')"
          :options="protocolOptions"
          :placeholder="t('common.select')"
          required
          :error="replayErrors.protocol"
        />
        <TextareaField
          id="replay-hex"
          v-model="replay.hex"
          :label="t('admin.packets.hex')"
          :placeholder="t('admin.packets.hexPlaceholder')"
          :rows="4"
          mono
          required
          :error="replayErrors.hex"
        />
        <div><Button type="submit" variant="primary" :icon="Play" :loading="replaying" data-testid="replay-submit">{{ t('admin.packets.replay') }}</Button></div>
      </form>
      <div v-if="replayError" class="mt-4 rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">
        <p>{{ errorMessage(replayError) }}</p>
        <p v-if="errorRequestId(replayError)" class="font-mono text-[11px] opacity-80">{{ t('states.requestId', { id: errorRequestId(replayError) }) }}</p>
      </div>
      <div v-if="replayResult !== undefined" class="mt-4" role="status" data-testid="replay-result">
        <h3 class="mb-2 text-[13px] font-semibold">{{ t('admin.packets.result') }}</h3>
        <p v-if="resultEmpty" class="text-[13px] text-muted">{{ t('admin.packets.noResult') }}</p>
        <template v-else>
          <ul v-if="replaySummary" class="mb-3 flex flex-col gap-1 text-[13px]" data-testid="replay-summary">
            <li>{{ t('admin.packets.frames', { count: replaySummary.frames }) }} · {{ t('admin.packets.positions', { count: replaySummary.positions }) }}</li>
            <li v-if="replaySummary.identify">{{ t('admin.packets.identify', { id: replaySummary.identify }) }}</li>
            <li v-for="(e, i) in replaySummary.errors" :key="i" class="text-danger">{{ t('admin.packets.decodeError', { error: e }) }}</li>
            <li v-if="replaySummary.remainder" class="font-mono text-xs break-all text-muted">{{ t('admin.packets.remainder', { hex: replaySummary.remainder }) }}</li>
          </ul>
          <JsonBlock :value="replayResult" :label="t('admin.packets.rawResult')" />
        </template>
      </div>
    </section>

    <Dialog v-model:open="detailOpen" :title="t('admin.packets.detail')" size="xl">
      <template v-if="detail">
        <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[13px] sm:grid-cols-[auto_1fr_auto_1fr]">
          <dt class="text-muted">{{ t('admin.packets.time') }}</dt>
          <dd>{{ fmt.dateTime(detail.time) }}</dd>
          <dt class="text-muted">{{ t('admin.packets.protocol') }}</dt>
          <dd>{{ detail.protocol || '–' }}</dd>
          <dt class="text-muted">{{ t('admin.packets.uniqueId') }}</dt>
          <dd class="font-mono">{{ detail.uniqueId ?? '–' }}</dd>
          <dt class="text-muted">{{ t('admin.packets.direction') }}</dt>
          <dd>{{ directionLabel(detail.direction) }}</dd>
          <dt class="text-muted">{{ t('admin.packets.transport') }}</dt>
          <dd>{{ (detail.transport ?? '–').toUpperCase() }}</dd>
          <dt class="text-muted">{{ t('admin.packets.remote') }}</dt>
          <dd class="font-mono">{{ detail.remote ?? '–' }}</dd>
          <dt class="text-muted">{{ t('admin.packets.length') }}</dt>
          <dd>
            <Badge>{{ t('admin.packets.bytes', { count: detail.length }) }}</Badge>
            <Badge v-if="detail.truncated" tone="warning" class="ml-1">{{ t('admin.packets.truncated') }}</Badge>
          </dd>
        </dl>
        <h3 class="mt-4 mb-2 text-[13px] font-semibold">{{ t('admin.packets.hexDump') }}</h3>
        <pre
          class="tc-scroll max-h-[45vh] overflow-auto rounded-lg border border-border bg-surface-muted p-3 font-mono text-xs leading-relaxed"
          tabindex="0"
          :aria-label="t('admin.packets.hexDump')"
          data-testid="hex-dump"
        >{{ hexDump(detail.hex) }}</pre>
      </template>
      <template #footer>
        <Button v-if="detail" :icon="Copy" @click="copyHex(detail.hex)">{{ t('admin.packets.copyHex') }}</Button>
        <Button v-if="detail" variant="primary" :icon="Play" @click="replayThis(detail)">{{ t('admin.packets.replayThis') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
