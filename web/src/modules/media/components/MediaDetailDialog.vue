<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, Trash2 } from '@lucide/vue'
import type { MediaItem } from '@/shared/api/types'
import { useFormat } from '@/shared/composables/useFormat'
import { useLookups } from '@/shared/session/lookups'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import { contentUrl, downloadUrl, mediaKind, mediaTime } from '../media'

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ item: MediaItem | null; canDelete: boolean }>()
const emit = defineEmits<{ delete: [m: MediaItem] }>()
const { t } = useI18n()
const fmt = useFormat()
const lookups = useLookups()
const kind = computed(() => (props.item ? mediaKind(props.item) : 'file'))
const device = computed(() => (props.item ? lookups.name('devices', props.item.deviceId) || props.item.deviceId : ''))
</script>

<template>
  <Dialog v-model:open="open" :title="item?.name || t('media.details')" size="xl">
    <div v-if="item" class="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
      <div class="flex min-h-48 items-center justify-center overflow-hidden rounded-lg bg-surface-muted">
        <img v-if="kind === 'image'" :src="contentUrl(item)" :alt="t('media.imageAlt', { device, time: fmt.dateTime(mediaTime(item)) })" class="max-h-[60vh] w-auto object-contain" />
        <video v-else-if="kind === 'video'" :src="contentUrl(item)" controls preload="metadata" class="max-h-[60vh] w-full" :aria-label="item.name" />
        <audio v-else-if="kind === 'audio'" :src="contentUrl(item)" controls class="w-full" :aria-label="item.name" />
        <p v-else class="p-6 text-[13px] text-muted">{{ t('media.noPreview') }}</p>
      </div>
      <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5 text-[13px]">
        <dt class="text-muted">{{ t('common.device') }}</dt>
        <dd class="break-words">{{ device }}</dd>
        <dt class="text-muted">{{ t('media.received') }}</dt>
        <dd>{{ fmt.dateTime(mediaTime(item)) }}</dd>
        <dt class="text-muted">{{ t('media.contentType') }}</dt>
        <dd>{{ item.contentType }}</dd>
        <dt class="text-muted">{{ t('media.size') }}</dt>
        <dd>{{ fmt.bytes(item.size) }}</dd>
        <template v-if="item.positionId">
          <dt class="text-muted">{{ t('media.position') }}</dt>
          <dd>{{ item.positionId }}</dd>
        </template>
        <template v-if="item.sha256">
          <dt class="text-muted">{{ t('media.checksum') }}</dt>
          <dd class="font-mono text-[11px] break-all">{{ item.sha256 }}</dd>
        </template>
      </dl>
    </div>
    <template #footer>
      <Button v-if="item && canDelete" variant="danger" :icon="Trash2" @click="emit('delete', item)">{{ t('common.delete') }}</Button>
      <a
        v-if="item"
        :href="downloadUrl(item)"
        :download="item.name"
        class="inline-flex h-8 items-center gap-1.5 rounded-md border border-border px-3.5 text-[13px] font-medium hover:bg-bg-hover"
      >
        <Download class="size-4" aria-hidden="true" />{{ t('common.download') }}
      </a>
      <Button variant="primary" @click="open = false">{{ t('common.close') }}</Button>
    </template>
  </Dialog>
</template>
