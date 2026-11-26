<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, itemsOf } from '@/shared/api/client'
import type { ShareRecord } from '../shareUrl'
import { useFormat } from '@/shared/composables/useFormat'
import Dialog from '@/shared/ui/Dialog.vue'
import DataTable from '@/shared/ui/DataTable.vue'
import type { Column } from '@/shared/ui/types'

/** `GET /shares/{id}/access-log` → `{items:[{id, accessedAt, ip, userAgent, outcome}]}`. */
interface Access {
  id?: number | string
  accessedAt?: string
  ip?: string
  userAgent?: string
  outcome?: string
}

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ share: ShareRecord | null; name: string }>()
const { t, te } = useI18n()
const fmt = useFormat()
const rows = ref<(Access & { _k: number })[]>([])
const loading = ref(false)
const error = ref<unknown>(null)

async function load() {
  if (!props.share) return
  loading.value = true
  error.value = null
  try {
    rows.value = itemsOf(await api.get<{ items: Access[] } | Access[]>(`/shares/${props.share.id}/access-log`)).map((r, i) => ({ ...r, _k: i }))
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}
watch(open, (o) => {
  if (o) void load()
})

const columns = computed<Column<Access & { _k: number }>[]>(() => [
  { key: 'accessedAt', label: t('sharing.accessedAt'), sortable: true, format: (r) => fmt.dateTime(r.accessedAt) },
  { key: 'ip', label: t('sharing.address'), format: (r) => r.ip || '–' },
  { key: 'outcome', label: t('sharing.outcome'), format: (r) => (r.outcome ? (te(`sharing.outcomes.${r.outcome}`) ? t(`sharing.outcomes.${r.outcome}`) : r.outcome) : '–') },
  { key: 'userAgent', label: t('sharing.client'), hideOnMobile: true },
])
</script>

<template>
  <Dialog v-model:open="open" :title="t('sharing.accessLogTitle', { name })" size="lg">
    <DataTable
      :columns="columns"
      :rows="rows"
      row-key="_k"
      :caption="t('sharing.accessLog')"
      :loading="loading"
      :error="error"
      :empty-title="t('sharing.accessEmpty')"
      :empty-hint="' '"
      dense
      @retry="load"
    />
  </Dialog>
</template>
