<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { FileAudio, FileIcon, FileVideo, Upload } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { MediaItem } from '@/shared/api/types'
import { useCursorList, useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { usePreferences } from '@/shared/session/preferences'
import { presetRange } from '@/shared/format/time'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import DateRangePicker from '@/shared/ui/DateRangePicker.vue'
import UploadMediaDialog from '../components/UploadMediaDialog.vue'
import MediaDetailDialog from '../components/MediaDetailDialog.vue'
import { contentUrl, mediaKind, mediaTime, normalizeUsage } from '../media'

/** Media gallery (TC-25): filter, preview, download, delete, upload, usage. */
const { t } = useI18n()
const fmt = useFormat()
const session = useSession()
const lookups = useLookups()
const prefs = usePreferences()
const canWrite = computed(() => session.can('write'))
// Deleting device media needs device write access (server: CanWriteDevice), so
// device-read-only accounts may upload but not delete.
const canDelete = computed(() => session.can('writeDevices'))

const deviceId = ref<string | null>(null)
const initial = presetRange('last7d', prefs.timeZone)
const from = ref(initial.from)
const to = ref(initial.to)
const valid = computed(() => new Date(from.value) < new Date(to.value))

const list = useCursorList<MediaItem>('/media', () => (valid.value ? { deviceId: deviceId.value ?? undefined, from: from.value, to: to.value } : { deviceId: deviceId.value ?? undefined }), 60)
const { items, loading, loadingMore, error, hasMore } = list
// Usage is tenant-admin only (403 otherwise), so only admins request it.
const usage = useQuery(async () => (session.can('admin') ? normalizeUsage(await api.get('/media/usage')) : undefined))

const uploadOpen = ref(false)
const detailOpen = ref(false)
const current = ref<MediaItem | null>(null)

onMounted(() => void lookups.ensure('devices').catch(() => undefined))

function deviceName(id: string) {
  return lookups.name('devices', id) || id
}
function open(m: MediaItem) {
  current.value = m
  detailOpen.value = true
}

async function remove(m: MediaItem) {
  const ok = await confirm({ title: t('media.deleteTitle'), message: t('media.deleteMessage', { name: m.name }), danger: true, confirmLabel: t('common.delete') })
  if (!ok) return
  try {
    await api.delete(`/media/${m.id}`)
    list.remove(m.id)
    detailOpen.value = false
    toast.success(t('common.deleted'))
    void usage.reload()
  } catch (e) {
    toast.fromError(e)
  }
}

function onUploaded(m: MediaItem) {
  if (m && typeof m === 'object' && m.id) list.upsert(m)
  else void list.reload()
  void usage.reload()
}
const icons = { video: FileVideo, audio: FileAudio, file: FileIcon, image: FileIcon }
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport v-if="canWrite" defer to="#page-actions">
      <Button variant="primary" :icon="Upload" data-testid="media-upload" @click="uploadOpen = true">{{ t('media.upload') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('media.intro') }}</p>
    <div class="flex flex-wrap items-end gap-3">
      <EntitySelect v-model="deviceId" class="w-full sm:w-60" kind="devices" :label="t('common.device')" :placeholder="t('common.all')" />
      <DateRangePicker v-model:from="from" v-model:to="to" initial-preset="last7d" class="min-w-0 flex-1" />
    </div>
    <div v-if="usage.data.value" class="text-[13px] text-muted" data-testid="media-usage">
      <span class="font-medium text-fg">{{ t('media.usage') }}:</span>
      {{ usage.data.value.quota ? t('media.usageOf', { used: fmt.bytes(usage.data.value.used), quota: fmt.bytes(usage.data.value.quota) }) : fmt.bytes(usage.data.value.used) }}
      <template v-if="usage.data.value.count !== null"> · {{ t('media.items', { count: usage.data.value.count }) }}</template>
      <template v-if="usage.data.value.retentionDays"> · {{ t('media.retention', { days: usage.data.value.retentionDays }) }}</template>
      <div v-if="usage.data.value.quota" class="mt-1 h-1.5 w-full max-w-sm overflow-hidden rounded-full bg-bg-active" role="progressbar" :aria-valuenow="Math.round((usage.data.value.used / usage.data.value.quota) * 100)" aria-valuemin="0" aria-valuemax="100" :aria-label="t('media.usage')">
        <div class="h-full bg-primary" :style="{ width: `${Math.min(100, (usage.data.value.used / usage.data.value.quota) * 100)}%` }" />
      </div>
    </div>
    <States :loading="loading && !items.length" :error="!items.length ? error : null" :empty="!loading && !error && !items.length" :empty-title="t('media.empty')" :empty-hint="t('media.emptyHint')" @retry="list.reload()">
      <ul class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5" data-testid="media-grid">
        <li v-for="m in items" :key="m.id">
          <button
            type="button"
            class="group flex w-full flex-col overflow-hidden rounded-lg border border-border bg-surface text-left hover:border-border-strong"
            :aria-label="t('media.open', { name: m.name })"
            @click="open(m)"
          >
            <span class="flex aspect-[4/3] w-full items-center justify-center overflow-hidden bg-surface-muted">
              <img v-if="mediaKind(m) === 'image'" :src="contentUrl(m)" :alt="t('media.imageAlt', { device: deviceName(m.deviceId), time: fmt.dateTime(mediaTime(m)) })" loading="lazy" class="size-full object-cover" />
              <component :is="icons[mediaKind(m)]" v-else class="size-8 text-muted" aria-hidden="true" />
            </span>
            <span class="block min-w-0 px-2 py-1.5">
              <span class="block truncate text-[13px] font-medium">{{ deviceName(m.deviceId) }}</span>
              <span class="block truncate text-xs text-muted">{{ fmt.dateTime(mediaTime(m)) }} · {{ fmt.bytes(m.size) }}</span>
            </span>
          </button>
        </li>
      </ul>
      <div v-if="hasMore" class="mt-3 flex justify-center">
        <Button size="sm" :loading="loadingMore" @click="list.loadMore()">{{ t('common.loadMore') }}</Button>
      </div>
    </States>
    <UploadMediaDialog v-model:open="uploadOpen" :device-id="deviceId" @uploaded="onUploaded" />
    <MediaDetailDialog v-model:open="detailOpen" :item="current" :can-delete="canDelete" @delete="remove" />
  </div>
</template>
