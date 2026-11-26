<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/shared/api/client'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import Dialog from '@/shared/ui/Dialog.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import Badge from '@/shared/ui/Badge.vue'
import { channelLabel } from '../labels'
import { normalizeTestResults, usableChannels, type ChannelInfo, type TestResult } from '../normalize'

/**
 * `POST /notifications/test {channel?, webhookUrl?}` → `{items:[{channel, status, recipient?, error?}]}`
 * (status sent|failed|skipped per channel).
 */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ channels: ChannelInfo[] }>()
const { t, te } = useI18n()
const channel = ref<string | null>(null)
const webhookUrl = ref('')
const sending = ref(false)
const error = ref<unknown>(null)
const results = ref<TestResult[] | null>(null)
const options = computed(() => usableChannels(props.channels).map((c) => ({ value: c, label: channelLabel(c) })))

watch(open, (o) => {
  if (o) {
    channel.value = null
    webhookUrl.value = ''
    error.value = null
    results.value = null
  }
})

function statusLabel(s: string): string {
  return te(`notifications.testStatus.${s}`) ? t(`notifications.testStatus.${s}`) : s
}
function tone(s: string) {
  return s === 'sent' ? 'success' : s === 'failed' ? 'danger' : 'neutral'
}

async function send() {
  sending.value = true
  error.value = null
  results.value = null
  try {
    const body: Record<string, string> = {}
    if (channel.value) body.channel = channel.value
    if (channel.value === 'webhook' && webhookUrl.value.trim()) body.webhookUrl = webhookUrl.value.trim()
    results.value = normalizeTestResults(await api.post<unknown>('/notifications/test', body))
  } catch (e) {
    error.value = e
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('notifications.testTitle')" :description="t('notifications.testHint')" size="sm">
    <div class="space-y-3">
      <SelectField v-model="channel" :label="t('notifications.channel')" :options="options" :placeholder="t('notifications.allChannels')" />
      <TextField v-if="channel === 'webhook'" v-model="webhookUrl" type="url" :label="t('notifications.testWebhookUrl')" placeholder="https://" />
      <p v-if="error" class="text-[13px] text-danger" role="alert">
        {{ errorMessage(error) }} <span v-if="errorRequestId(error)" class="font-mono text-[11px]">({{ errorRequestId(error) }})</span>
      </p>
      <div v-if="results" aria-live="polite" data-testid="test-results">
        <p class="mb-1 text-xs font-semibold text-muted">{{ t('notifications.testResults') }}</p>
        <ul class="divide-y divide-border rounded-lg border border-border text-[13px]">
          <li v-for="r in results" :key="r.channel + (r.recipient ?? '')" class="flex flex-wrap items-center gap-2 px-3 py-2">
            <span class="min-w-0 flex-1">{{ channelLabel(r.channel) }}<span v-if="r.recipient" class="text-muted"> · {{ r.recipient }}</span></span>
            <Badge :tone="tone(r.status)">{{ statusLabel(r.status) }}</Badge>
            <p v-if="r.error" class="w-full text-xs text-danger">{{ r.error }}</p>
          </li>
        </ul>
      </div>
    </div>
    <template #footer>
      <Button @click="open = false">{{ t('common.close') }}</Button>
      <Button variant="primary" :loading="sending" data-testid="send-test" @click="send">{{ t('notifications.test') }}</Button>
    </template>
  </Dialog>
</template>
