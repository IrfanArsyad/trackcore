<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/shared/api/client'
import type { Attributes } from '@/shared/api/types'
import Dialog from '@/shared/ui/Dialog.vue'
import States from '@/shared/ui/States.vue'

/** `GET /devices/{id}/effective-attributes` viewer (merged inheritance chain). */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ deviceId: string; deviceName: string }>()
const { t } = useI18n()

const attrs = ref<Attributes>({})
const loading = ref(false)
const error = ref<unknown>(null)

async function load() {
  loading.value = true
  error.value = null
  try {
    const res = await api.get<{ attributes?: Attributes }>(`/devices/${props.deviceId}/effective-attributes`)
    attrs.value = res?.attributes ?? {}
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}
watch(open, (o) => o && void load(), { immediate: true })

const entries = computed(() =>
  Object.entries(attrs.value)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => ({ key: k, value: typeof v === 'object' && v !== null ? JSON.stringify(v) : String(v) })),
)
</script>

<template>
  <Dialog v-model:open="open" :title="`${t('devices.effectiveAttributes')} · ${deviceName}`" :description="t('devices.effectiveHint')">
    <States :loading="loading" :error="error" :empty="!entries.length" :empty-title="t('devices.effectiveEmpty')" :empty-hint="' '" compact @retry="load">
      <dl class="divide-y divide-border rounded-lg border border-border text-[13px]" data-testid="effective-attributes">
        <div v-for="e in entries" :key="e.key" class="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3 px-3 py-2">
          <dt class="truncate font-mono text-xs" :title="e.key">{{ e.key }}</dt>
          <dd class="break-words">{{ e.value }}</dd>
        </div>
      </dl>
    </States>
  </Dialog>
</template>
