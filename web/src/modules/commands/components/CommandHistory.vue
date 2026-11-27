<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, X } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { CommandRecord } from '@/shared/api/types'
import { useCursorList } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { useTracking } from '@/modules/tracking/store'
import DataTable from '@/shared/ui/DataTable.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import Badge from '@/shared/ui/Badge.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import type { Column, MenuAction } from '@/shared/ui/types'
import { CANCELLABLE_STATES, COMMAND_STATES, describeUnsafeReason, isAwaitingApproval, stateTone, unsafeReasonDetails } from '../sendCommand'
import { commandStateLabel, commandTypeLabel } from '../labels'

/** Command history `GET /commands?deviceId=&state=` with approve/cancel and live state updates. */
const { t, te } = useI18n()
const fmt = useFormat()
const session = useSession()
const lookups = useLookups()
const tracking = useTracking()

const deviceId = ref<string | null>(null)
const state = ref<string | null>(null)
const list = useCursorList<CommandRecord>('/commands', () => ({ deviceId: deviceId.value ?? undefined, state: state.value ?? undefined }), 100)
const { items, loading, loadingMore, error, hasMore } = list

onMounted(() => void lookups.ensure('devices').catch(() => undefined))
const off = tracking.onCommand((c) => {
  const i = items.value.findIndex((x) => x.id === c.commandId)
  if (i >= 0) items.value.splice(i, 1, { ...items.value[i], state: c.state, result: c.result ?? items.value[i].result })
})
onBeforeUnmount(() => off())

defineExpose({ add: (c: CommandRecord) => list.upsert(c), reload: list.reload })

const stateOptions = computed(() =>
  COMMAND_STATES.map((s) => ({ value: s, label: commandStateLabel(s) })),
)

const columns = computed<Column<CommandRecord>[]>(() => [
  { key: 'createdAt', label: t('common.time'), sortable: true, format: (r) => fmt.dateTime(r.createdAt) },
  { key: 'deviceId', label: t('commands.device'), sortable: true, sortValue: (r) => lookups.name('devices', r.deviceId), format: (r) => lookups.name('devices', r.deviceId) || r.deviceId },
  { key: 'type', label: t('commands.type'), format: (r) => commandTypeLabel(r.type) },
  { key: 'channel', label: t('commands.channel'), hideOnMobile: true, format: (r) => (r.channel ? t(`commands.channels.${r.channel}`) : '–') },
  { key: 'state', label: t('commands.state'), sortable: true },
  { key: 'result', label: t('commands.result'), hideOnMobile: true, format: (r) => r.result || r.error || '–' },
])

async function approve(c: CommandRecord) {
  const ok = await confirm({
    title: t('commands.approve'),
    message: t('commands.approveConfirm', { type: commandTypeLabel(c.type), device: lookups.name('devices', c.deviceId) || c.deviceId }),
    confirmLabel: t('commands.approve'),
    danger: true,
  })
  if (!ok) return
  try {
    const res = await api.post<CommandRecord>(`/commands/${c.id}/approve`)
    list.upsert(res && typeof res === 'object' ? res : { ...c, state: 'authorized' })
    toast.success(t('commands.approved'))
  } catch (e) {
    // 409 unsafe_state: approved but rejected at dispatch (fail closed).
    const reasons = unsafeReasonDetails(e).map((r) => describeUnsafeReason(r, { t: (k, n) => t(k, n), te: (k) => te(k), speed: (v) => fmt.speed(v), duration: (v) => fmt.duration(v) }))
    if (reasons.length) {
      toast.error(t('commands.unsafeTitle'), reasons.join('; '))
      void list.reload()
    } else toast.fromError(e)
  }
}

async function cancel(c: CommandRecord) {
  const ok = await confirm({ title: t('commands.cancel'), message: t('commands.cancelConfirm'), confirmLabel: t('commands.cancel'), danger: true })
  if (!ok) return
  try {
    const res = await api.post<CommandRecord>(`/commands/${c.id}/cancel`)
    list.upsert(res && typeof res === 'object' ? res : { ...c, state: 'cancelled' })
    toast.success(t('commands.cancelled'))
  } catch (e) {
    toast.fromError(e)
  }
}

function requesterOf(c: CommandRecord): string | null {
  return (c as CommandRecord & { userId?: string | null }).userId ?? null
}

function actions(c: CommandRecord): MenuAction[] {
  return [
    // A different administrator must approve (self-approval is rejected with 403).
    { label: t('commands.approve'), icon: Check, hidden: !(session.can('admin') && isAwaitingApproval(c) && requesterOf(c) !== session.principal?.userId), onSelect: () => void approve(c) },
    { label: t('commands.cancel'), icon: X, danger: true, hidden: !(session.can('commands') && CANCELLABLE_STATES.has(c.state)), onSelect: () => void cancel(c) },
  ]
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <div class="grid gap-2 sm:grid-cols-2 md:max-w-xl">
      <EntitySelect v-model="deviceId" kind="devices" :label="t('commands.device')" :placeholder="t('common.all')" />
      <SelectField v-model="state" :label="t('commands.state')" :options="stateOptions" :placeholder="t('commands.allStates')" />
    </div>
    <DataTable
      :columns="columns"
      :rows="items"
      :caption="t('table.caption', { title: t('commands.history') })"
      :loading="loading"
      :error="error"
      :has-more="hasMore"
      :loading-more="loadingMore"
      :empty-title="t('commands.historyEmpty')"
      :empty-hint="' '"
      @retry="list.reload()"
      @load-more="list.loadMore()"
    >
      <template #cell-state="{ row }">
        <Badge :tone="stateTone((row as CommandRecord).state)">{{ commandStateLabel((row as CommandRecord).state) }}</Badge>
      </template>
      <template #actions="{ row }">
        <ActionMenu :actions="actions(row as CommandRecord)" :label="t('table.rowActions', { name: commandTypeLabel((row as CommandRecord).type) })" />
      </template>
    </DataTable>
  </div>
</template>
