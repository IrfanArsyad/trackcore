<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUp, History, MessageSquare, Plus, ShieldCheck, Sparkles, Square, Trash2, X } from '@lucide/vue'
import IconButton from '@/shared/ui/IconButton.vue'
import Button from '@/shared/ui/Button.vue'
import States from '@/shared/ui/States.vue'
import { confirm } from '@/shared/composables/confirm'
import { toast } from '@/shared/composables/toast'
import { useFormat } from '@/shared/composables/useFormat'
import { usePreferences } from '@/shared/session/preferences'
import { useAssistant } from '../store'
import { MAX_MESSAGE_LENGTH } from '../types'
import MessageItem from './MessageItem.vue'

/**
 * Assistant panel content (desktop side panel and mobile bottom sheet share it).
 * Streaming answers are announced politely: the log is aria-busy while a turn
 * streams and a status line reports start/finish instead of every delta.
 */
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const fmt = useFormat()
const prefs = usePreferences()
const a = useAssistant()

const draft = ref('')
const composer = ref<HTMLTextAreaElement | null>(null)
const logEl = ref<HTMLElement | null>(null)
const liveStatus = ref('')

const language = computed(() => (prefs.locale === 'id' ? 'id' : 'en') as 'id' | 'en')
const tooLong = computed(() => draft.value.length > MAX_MESSAGE_LENGTH)
const canSend = computed(() => !!draft.value.trim() && !tooLong.value && !a.streaming && a.noticeAcknowledged && a.available)
const starters = computed(() => (['moving', 'trips', 'alarms', 'offline'] as const).map((k) => t(`assistant.starters.${k}`)))
const lastAssistantId = computed(() => [...a.messages].reverse().find((m) => m.role === 'assistant')?.localId)

function focusComposer() {
  void nextTick(() => composer.value?.focus())
}
defineExpose({ focusComposer })

function autoGrow() {
  const el = composer.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.min(el.scrollHeight, 160)}px`
}

async function submit(text = draft.value) {
  if (!text.trim() || text.length > MAX_MESSAGE_LENGTH || a.streaming || !a.noticeAcknowledged) return
  draft.value = ''
  void nextTick(autoGrow)
  await a.send(text, language.value)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    void submit()
  }
}

function stop() {
  a.stop()
  focusComposer()
}

// keep the newest content in view unless the user scrolled up to read
let pinned = true
function onScroll() {
  const el = logEl.value
  if (el) pinned = el.scrollHeight - el.scrollTop - el.clientHeight < 48
}
watch(
  () => [a.messages.length, a.messages[a.messages.length - 1]?.text.length, a.messages[a.messages.length - 1]?.tools.length],
  () => {
    if (!pinned) return
    void nextTick(() => logEl.value?.scrollTo({ top: logEl.value.scrollHeight }))
  },
)
watch(
  () => a.streaming,
  (s, was) => {
    if (s) {
      pinned = true
      liveStatus.value = t('assistant.responding')
    } else if (was) {
      const last = [...a.messages].reverse().find((m) => m.role === 'assistant')
      liveStatus.value =
        last?.status === 'error' ? t('assistant.responseFailed') : last?.status === 'stopped' ? t('assistant.stopped') : t('assistant.responseDone')
    }
  },
)

function showHistory() {
  if (a.view === 'history') {
    a.view = 'chat'
    return
  }
  a.view = 'history'
  void a.loadConversations()
}
function newChat() {
  a.newChat()
  focusComposer()
}
async function openConv(id: string) {
  await a.openConversation(id)
  focusComposer()
}
async function removeConv(id: string, title: string) {
  const name = title || t('assistant.untitled')
  const ok = await confirm({ title: t('assistant.deleteTitle'), message: t('assistant.deleteMessage', { title: name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await a.deleteConversation(id)
    toast.success(t('assistant.deleted'))
  } catch (e) {
    toast.fromError(e)
  }
}
function acknowledge() {
  a.acknowledgeNotice()
  focusComposer()
}

onMounted(focusComposer)
</script>

<template>
  <section class="flex h-full min-h-0 flex-col bg-surface" aria-labelledby="assistant-title" data-testid="assistant-panel" @keydown.esc.stop="emit('close')">
    <header class="flex h-[60px] shrink-0 items-center gap-2 border-b border-border pr-2 pl-4">
      <span class="inline-flex size-7 shrink-0 items-center justify-center rounded-md border border-violet-border bg-violet-soft text-violet-text" aria-hidden="true">
        <Sparkles class="size-4" />
      </span>
      <div class="min-w-0 flex-1">
        <h2 id="assistant-title" class="truncate text-[15px] leading-tight font-semibold">{{ t('assistant.title') }}</h2>
        <p v-if="a.conversationTitle && a.view === 'chat'" class="truncate text-xs text-muted" data-testid="assistant-conversation-title">{{ a.conversationTitle }}</p>
      </div>
      <IconButton
        :icon="History"
        :label="a.view === 'history' ? t('assistant.backToChat') : t('assistant.history')"
        :pressed="a.view === 'history'"
        size="sm"
        data-testid="assistant-history"
        :disabled="!a.available"
        @click="showHistory"
      />
      <IconButton :icon="Plus" :label="t('assistant.newChat')" size="sm" data-testid="assistant-new" :disabled="!a.available" @click="newChat" />
      <IconButton :icon="X" :label="t('assistant.close')" size="sm" data-testid="assistant-close" @click="emit('close')" />
    </header>

    <div v-if="!a.available" class="flex flex-1 items-center justify-center p-6 text-center" data-testid="assistant-disabled">
      <div class="max-w-xs">
        <span class="mx-auto mb-3 inline-flex size-11 items-center justify-center rounded-full border border-neutral-border bg-neutral-soft text-muted" aria-hidden="true">
          <Sparkles class="size-5" />
        </span>
        <p class="text-[15px] font-semibold">{{ t('assistant.disabledTitle') }}</p>
        <p class="mt-1 text-[13px] text-muted">{{ t('assistant.disabledHint') }}</p>
      </div>
    </div>

    <!-- conversation history -->
    <div v-else-if="a.view === 'history'" class="tc-scroll min-h-0 flex-1 overflow-y-auto p-2" data-testid="assistant-conversations">
      <States
        :loading="a.conversationsLoading && !a.conversations.length"
        :error="!a.conversations.length ? a.conversationsError : null"
        :empty="!a.conversationsLoading && !a.conversationsError && !a.conversations.length"
        :empty-title="t('assistant.conversationsEmpty')"
        :empty-hint="t('assistant.conversationsEmptyHint')"
        compact
        @retry="a.loadConversations()"
      >
        <ul class="space-y-0.5">
          <li v-for="c in a.conversations" :key="c.id" class="group flex items-center gap-1 rounded-md hover:bg-bg-hover" :class="c.id === a.conversationId ? 'bg-primary-soft' : ''">
            <button
              type="button"
              class="flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2.5 py-2 text-left"
              :aria-label="t('assistant.openConversation', { title: c.title || t('assistant.untitled') })"
              :aria-current="c.id === a.conversationId ? 'true' : undefined"
              data-testid="assistant-conversation"
              @click="openConv(c.id)"
            >
              <MessageSquare class="size-4 shrink-0 text-subtle" aria-hidden="true" />
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[13px] font-medium">{{ c.title || t('assistant.untitled') }}</span>
                <span class="block text-xs text-muted">{{ fmt.relative(c.updatedAt) }}</span>
              </span>
            </button>
            <IconButton :icon="Trash2" :label="t('assistant.deleteConversation', { title: c.title || t('assistant.untitled') })" variant="danger" size="sm" class="mr-1" @click="removeConv(c.id, c.title)" />
          </li>
        </ul>
        <div v-if="a.conversationsCursor" class="mt-2 flex justify-center">
          <Button size="sm" :loading="a.conversationsLoading" @click="a.loadConversations(true)">{{ t('common.loadMore') }}</Button>
        </div>
      </States>
    </div>

    <!-- chat -->
    <template v-else>
      <div
        ref="logEl"
        class="tc-scroll min-h-0 flex-1 overflow-y-auto px-4 py-4"
        role="log"
        aria-live="polite"
        :aria-busy="a.streaming || undefined"
        :aria-label="t('assistant.title')"
        data-testid="assistant-log"
        @scroll.passive="onScroll"
      >
        <div v-if="a.dataNotice && !a.noticeAcknowledged" class="mb-4 rounded-lg border border-info-border bg-info-soft p-3.5 text-[13px]" data-testid="assistant-notice">
          <p class="flex items-center gap-2 font-semibold text-info">
            <ShieldCheck class="size-4 shrink-0" aria-hidden="true" />{{ t('assistant.noticeTitle') }}
          </p>
          <p class="mt-1.5 whitespace-pre-line text-fg">{{ a.dataNotice }}</p>
          <p class="mt-1.5 text-muted">{{ t('assistant.readOnly') }}</p>
          <Button class="mt-3" size="sm" variant="primary" data-testid="assistant-notice-accept" @click="acknowledge">{{ t('assistant.noticeAccept') }}</Button>
        </div>

        <States :loading="a.loadingConversation" :error="a.conversationError" compact @retry="a.conversationId && openConv(a.conversationId)">
          <div v-if="!a.messages.length" class="pt-2" data-testid="assistant-empty">
            <p class="text-[15px] font-semibold">{{ t('assistant.emptyTitle') }}</p>
            <p class="mt-1 text-[13px] text-muted">{{ t('assistant.emptyHint') }}</p>
            <p class="tc-overline mt-5 mb-2">{{ t('assistant.startersHeading') }}</p>
            <ul class="flex flex-col gap-1.5">
              <li v-for="s in starters" :key="s">
                <button
                  type="button"
                  class="w-full rounded-lg border border-border bg-surface px-3 py-2 text-left text-[13px] transition-colors hover:border-primary-border hover:bg-primary-soft disabled:opacity-50"
                  :disabled="!a.noticeAcknowledged || a.streaming"
                  data-testid="assistant-starter"
                  @click="submit(s)"
                >
                  {{ s }}
                </button>
              </li>
            </ul>
          </div>
          <div v-else class="space-y-5">
            <MessageItem v-for="m in a.messages" :key="m.localId" :message="m" :can-retry="m.localId === lastAssistantId && !a.streaming" @retry="a.retry(language)" />
          </div>
        </States>
      </div>
      <p class="sr-only" role="status" aria-live="polite" data-testid="assistant-live">{{ liveStatus }}</p>

      <form class="shrink-0 border-t border-border p-3" @submit.prevent="submit()">
        <div class="mb-2 flex items-center gap-2 text-xs text-muted">
          <label for="assistant-provider" class="shrink-0">{{ t('assistant.model') }}</label>
          <select
            v-if="a.providers.length > 1"
            id="assistant-provider"
            class="tc-input !min-h-7 !w-auto min-w-0 flex-1 !py-0.5 !text-xs"
            :value="a.providerId ?? ''"
            :disabled="a.streaming"
            data-testid="assistant-provider"
            @change="a.setProvider(($event.target as HTMLSelectElement).value)"
          >
            <option v-for="p in a.providers" :key="p.id" :value="p.id">{{ t('assistant.providerOption', { name: p.name, model: p.model }) }}</option>
          </select>
          <output v-else id="assistant-provider" class="truncate font-medium text-fg" data-testid="assistant-provider">
            {{ a.provider ? t('assistant.providerOption', { name: a.provider.name, model: a.provider.model }) : '' }}
          </output>
        </div>
        <div
          class="flex items-end gap-2 rounded-xl border border-border-strong bg-surface p-1.5 pl-3 shadow-xs transition-[border-color,box-shadow] focus-within:border-focus focus-within:shadow-[0_0_0_3px_color-mix(in_srgb,var(--tc-focus)_24%,transparent)]"
          :class="tooLong ? '!border-danger' : ''"
        >
          <textarea
            id="assistant-input"
            ref="composer"
            v-model="draft"
            rows="1"
            class="tc-scroll max-h-40 min-h-8 flex-1 resize-none bg-transparent py-1.5 text-[13.5px] leading-snug outline-none placeholder:text-subtle disabled:cursor-not-allowed"
            :placeholder="t('assistant.placeholder')"
            :aria-label="t('assistant.composerLabel')"
            aria-describedby="assistant-input-hint"
            :aria-invalid="tooLong || undefined"
            :disabled="!a.noticeAcknowledged"
            data-testid="assistant-input"
            @input="autoGrow"
            @keydown="onKeydown"
          />
          <button
            v-if="a.streaming"
            type="button"
            class="inline-flex size-8 shrink-0 items-center justify-center rounded-lg border border-border-strong bg-surface-muted text-fg hover:bg-neutral-soft"
            :aria-label="t('assistant.stop')"
            :title="t('assistant.stop')"
            data-testid="assistant-stop"
            @click="stop"
          >
            <Square class="size-3.5 fill-current" aria-hidden="true" />
          </button>
          <button
            v-else
            type="submit"
            class="inline-flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary text-on-primary shadow-xs hover:bg-primary-hover disabled:bg-bg-active disabled:text-subtle"
            :disabled="!canSend"
            :aria-label="t('assistant.send')"
            :title="t('assistant.send')"
            data-testid="assistant-send"
          >
            <ArrowUp class="size-4" aria-hidden="true" />
          </button>
        </div>
        <p id="assistant-input-hint" class="mt-1.5 flex justify-between gap-2 text-[11px] text-muted">
          <span v-if="!a.noticeAcknowledged && a.dataNotice">{{ t('assistant.noticeRequired') }}</span>
          <span v-else-if="tooLong" class="text-danger">{{ t('assistant.tooLong', { max: MAX_MESSAGE_LENGTH }) }}</span>
          <span v-else>{{ t('assistant.enterHint') }}</span>
          <span v-if="draft.length > MAX_MESSAGE_LENGTH - 500" class="tabular-nums" :class="tooLong ? 'text-danger' : ''">{{ t('assistant.charCount', { count: draft.length, max: MAX_MESSAGE_LENGTH }) }}</span>
        </p>
      </form>
    </template>
  </section>
</template>
