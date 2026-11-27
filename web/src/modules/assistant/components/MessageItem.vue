<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert, Copy, RotateCcw, Sparkles, TriangleAlert } from '@lucide/vue'
import IconButton from '@/shared/ui/IconButton.vue'
import Button from '@/shared/ui/Button.vue'
import { toast } from '@/shared/composables/toast'
import MarkdownView from '../MarkdownView'
import ToolChip from './ToolChip.vue'
import type { ChatMessage } from '../types'

const props = defineProps<{ message: ChatMessage; canRetry?: boolean }>()
const emit = defineEmits<{ retry: [] }>()
const { t, te } = useI18n()

const errorText = computed(() => {
  const e = props.message.error
  if (!e) return ''
  if (e.code === 'chat_in_progress') return t('assistant.errors.chat_in_progress')
  if (e.code === 'rate_limited' || e.status === 429) return t('assistant.errors.rate_limited')
  if (e.code === 'interrupted') return t('assistant.errors.interrupted')
  if (e.status === 403) return t('assistant.errors.forbidden')
  if (e.status === 503) return t('assistant.errors.unavailable')
  if (e.status === 422) return t('assistant.errors.validation', { message: e.message })
  if (e.code === 'network' || e.status === 0) return t('assistant.errors.network')
  if (!e.status) return e.message || t('assistant.errors.provider')
  return t('assistant.errors.generic', { message: e.message })
})
const rateLimited = computed(() => props.message.error?.code === 'rate_limited' || props.message.error?.status === 429)
const stopNote = computed(() => {
  const r = props.message.stopReason
  return r && te(`assistant.stopReasons.${r}`) ? t(`assistant.stopReasons.${r}`) : ''
})

async function copy() {
  const text = props.message.text
  try {
    if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(text)
    else {
      // http:// deployments have no async clipboard API
      const ta = document.createElement('textarea')
      ta.value = text
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      const ok = document.execCommand('copy')
      ta.remove()
      if (!ok) throw new Error('copy failed')
    }
    toast.success(t('assistant.copied'))
  } catch {
    toast.error(t('assistant.copyFailed'))
  }
}
</script>

<template>
  <div v-if="message.role === 'user'" class="flex justify-end" data-testid="assistant-message" data-role="user">
    <div class="max-w-[88%] rounded-2xl rounded-br-md bg-neutral-soft px-3.5 py-2 text-[13.5px] leading-relaxed break-words whitespace-pre-wrap">
      <span class="sr-only">{{ t('assistant.you') }}: </span>{{ message.text }}
    </div>
  </div>
  <article v-else class="group/msg" data-testid="assistant-message" data-role="assistant" :data-status="message.status" :aria-busy="message.status === 'streaming' || undefined">
    <h3 class="sr-only">{{ t('assistant.assistant') }}</h3>
    <ul v-if="message.tools.length" class="mb-2 flex flex-wrap gap-1.5" :aria-label="t('assistant.tools.label')">
      <ToolChip v-for="(tool, i) in message.tools" :key="tool.id ?? `${tool.name}-${i}`" :tool="tool" />
    </ul>
    <MarkdownView v-if="message.text" :source="message.text" data-testid="assistant-answer" />
    <p v-else-if="message.status === 'streaming'" class="inline-flex items-center gap-2 text-[13px] text-muted">
      <Sparkles class="size-3.5 animate-pulse text-violet-text" aria-hidden="true" />{{ t('assistant.thinking') }}
    </p>
    <p v-if="message.status === 'stopped'" class="mt-2 text-xs text-muted" data-testid="assistant-stopped">{{ t('assistant.stopped') }}</p>
    <p v-if="stopNote" class="mt-2 text-xs text-muted">{{ stopNote }}</p>
    <div
      v-if="message.status === 'error'"
      class="mt-2 flex items-start gap-2 rounded-lg border px-3 py-2 text-[13px]"
      :class="rateLimited ? 'border-warning-border bg-warning-soft text-warning' : 'border-danger-border bg-danger-soft text-danger'"
      role="alert"
      data-testid="assistant-error"
    >
      <component :is="rateLimited ? TriangleAlert : CircleAlert" class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
      <div class="min-w-0 flex-1">
        <p>{{ errorText }}</p>
        <p v-if="message.error?.requestId" class="mt-0.5 font-mono text-[11px] opacity-80 select-all">{{ t('states.requestId', { id: message.error.requestId }) }}</p>
      </div>
    </div>
    <div v-if="message.status !== 'streaming'" class="mt-1.5 flex items-center gap-1">
      <IconButton v-if="message.text" :icon="Copy" :label="t('assistant.copy')" size="sm" data-testid="assistant-copy" @click="copy" />
      <Button v-if="canRetry && (message.status === 'error' || message.status === 'stopped')" size="xs" variant="ghost" :icon="RotateCcw" data-testid="assistant-retry" @click="emit('retry')">
        {{ t('assistant.retry') }}
      </Button>
    </div>
  </article>
</template>
