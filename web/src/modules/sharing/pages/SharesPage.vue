<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Ban, Copy, History, Share2 } from '@lucide/vue'
import type { Share } from '@/shared/api/types'
import { api } from '@/shared/api/client'
import { useCursorList } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { useNow } from '@/shared/composables/dom'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import DataTable from '@/shared/ui/DataTable.vue'
import Button from '@/shared/ui/Button.vue'
import Badge from '@/shared/ui/Badge.vue'
import ActionMenu from '@/shared/ui/ActionMenu.vue'
import ReadonlyNotice from '@/shared/ui/ReadonlyNotice.vue'
import type { Column, MenuAction } from '@/shared/ui/types'
import { copyText } from '@/modules/account/clipboard'
import CreateShareDialog from '../components/CreateShareDialog.vue'
import AccessLogDialog from '../components/AccessLogDialog.vue'
import { normalizeShare, shareStatus, shareUrl, type ShareRecord } from '../shareUrl'

/** Location sharing (TC-24): list, create, revoke, access log. */
const { t } = useI18n()
const fmt = useFormat()
const now = useNow(30000)
const session = useSession()
const lookups = useLookups()
const canWrite = computed(() => session.can('write'))
const list = useCursorList<ShareRecord>('/shares', () => ({}), 200)
const { items, loading, loadingMore, error, hasMore } = list
const createOpen = ref(false)
const logOpen = ref(false)
const logShare = ref<ShareRecord | null>(null)
/** Links of shares created in this session (the token is only returned once). */
const fresh = ref<Record<string, string>>({})

onMounted(() => {
  void lookups.ensure('devices').catch(() => undefined)
  void lookups.ensure('groups').catch(() => undefined)
})

function targetName(s: ShareRecord): string {
  const parts = [
    ...(s.deviceIds ?? []).map((id) => lookups.name('devices', id) || id),
    ...(s.groupIds ?? []).map((id) => `${t('common.group')}: ${lookups.name('groups', id) || id}`),
  ]
  const targets = parts.length ? parts.join(', ') : '–'
  return s.name ? `${s.name} (${targets})` : targets
}
function asShare(r: unknown): ShareRecord {
  return r as ShareRecord
}
function linkOf(s: ShareRecord): string | null {
  return fresh.value[s.id] ?? shareUrl(s)
}
function tone(s: ShareRecord) {
  const st = shareStatus(s, now.value)
  return st === 'active' ? 'success' : st === 'revoked' ? 'danger' : 'neutral'
}

const columns = computed<Column<ShareRecord>[]>(() => [
  { key: 'target', label: t('sharing.target'), sortable: true, sortValue: (r) => targetName(r), format: (r) => targetName(r) },
  { key: 'createdAt', label: t('common.createdAt'), sortable: true, hideOnMobile: true, format: (r) => fmt.dateTime(r.createdAt) },
  { key: 'expiresAt', label: t('common.expires'), sortable: true, format: (r) => fmt.dateTime(r.expiresAt) },
  { key: 'status', label: t('common.status'), sortValue: (r) => shareStatus(r, now.value) },
  {
    key: 'accessCount',
    label: t('sharing.accesses'),
    align: 'right',
    hideOnMobile: true,
    format: (r) => `${r.accessCount ?? 0}${r.lastAccessAt ? ` · ${fmt.relative(r.lastAccessAt, now.value)}` : ''}`,
  },
  { key: 'link', label: t('sharing.link'), hideOnMobile: true },
])

async function revoke(s: ShareRecord) {
  const ok = await confirm({ title: t('sharing.revokeTitle'), message: t('sharing.revokeMessage', { name: targetName(s) }), danger: true, confirmLabel: t('common.revoke') })
  if (!ok) return
  try {
    await api.delete(`/shares/${s.id}`)
    list.upsert({ ...s, status: 'revoked', revokedAt: new Date().toISOString() })
    toast.success(t('sharing.revoked'))
  } catch (e) {
    toast.fromError(e)
  }
}

function actions(s: ShareRecord): MenuAction[] {
  const url = linkOf(s)
  return [
    { label: t('sharing.copyLink'), icon: Copy, hidden: !url || shareStatus(s, now.value) !== 'active', onSelect: () => void copyText(url!) },
    {
      label: t('sharing.accessLog'),
      icon: History,
      onSelect: () => {
        logShare.value = s
        logOpen.value = true
      },
    },
    // Revoking only reduces exposure, so read-only accounts may revoke the shares
    // they can see (server: sharing.Service.Revoke uses auth.Require, not RequireWrite).
    { label: t('common.revoke'), icon: Ban, danger: true, hidden: shareStatus(s, now.value) !== 'active', onSelect: () => void revoke(s) },
  ]
}

function onCreated(raw: Share) {
  const s = normalizeShare(raw)
  const url = shareUrl(s)
  if (url) fresh.value = { ...fresh.value, [s.id]: url }
  list.upsert({ createdAt: new Date().toISOString(), ...s, token: undefined, url: undefined })
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport v-if="canWrite" defer to="#page-actions">
      <Button variant="primary" :icon="Share2" data-testid="create-share" @click="createOpen = true">{{ t('sharing.create') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('sharing.intro') }}</p>
    <ReadonlyNotice v-if="!canWrite" />
    <DataTable
      :columns="columns"
      :rows="items"
      :caption="t('table.caption', { title: t('sharing.title') })"
      :loading="loading"
      :error="error"
      :has-more="hasMore"
      :loading-more="loadingMore"
      :empty-title="t('sharing.empty')"
      :empty-hint="t('sharing.emptyHint')"
      @retry="list.reload()"
      @load-more="list.loadMore()"
    >
      <template #cell-status="{ row }">
        <Badge :tone="tone(asShare(row))">{{ t(`sharing.status.${shareStatus(asShare(row), now)}`) }}</Badge>
      </template>
      <template #cell-link="{ row }">
        <button
          v-if="linkOf(asShare(row)) && shareStatus(asShare(row), now) === 'active'"
          type="button"
          class="inline-flex max-w-56 items-center gap-1 truncate rounded text-xs text-info hover:underline"
          :aria-label="`${t('sharing.copyLink')}: ${targetName(asShare(row))}`"
          @click="copyText(linkOf(asShare(row))!)"
        >
          <Copy class="size-3 shrink-0" aria-hidden="true" /><span class="truncate font-mono">{{ linkOf(asShare(row)) }}</span>
        </button>
        <span v-else class="text-xs text-muted" :title="t('sharing.linkOnce')">{{ t('sharing.linkHidden') }}</span>
      </template>
      <template #actions="{ row }">
        <ActionMenu :actions="actions(asShare(row))" :label="t('table.rowActions', { name: targetName(asShare(row)) })" />
      </template>
      <template v-if="canWrite" #emptyAction>
        <Button variant="primary" :icon="Share2" @click="createOpen = true">{{ t('sharing.create') }}</Button>
      </template>
    </DataTable>
    <CreateShareDialog v-model:open="createOpen" @created="onCreated" />
    <AccessLogDialog v-model:open="logOpen" :share="logShare" :name="logShare ? targetName(logShare) : ''" />
  </div>
</template>
