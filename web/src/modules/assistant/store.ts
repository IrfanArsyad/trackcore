import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'
import { ApiError, api, isApiError } from '@/shared/api/client'
import { parseData, readSse } from './sse'
import {
  MAX_MESSAGE_LENGTH,
  type AssistantInfo,
  type ChatError,
  type ChatMessage,
  type ChatRequest,
  type ConversationDetail,
  type ConversationSummary,
  type ToolActivity,
} from './types'

const PROVIDER_KEY = 'tc.assistant.provider'
const NOTICE_KEY = 'tc.assistant.noticeAck'

function read(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}
function write(key: string, v: string | null): void {
  try {
    if (v === null) localStorage.removeItem(key)
    else localStorage.setItem(key, v)
  } catch {
    /* storage unavailable */
  }
}

/** Stable short fingerprint of the notice text: a changed notice must be acknowledged again. */
export function noticeFingerprint(text: string): string {
  let h = 5381
  for (let i = 0; i < text.length; i++) h = ((h << 5) + h + text.charCodeAt(i)) | 0
  return `${text.length}:${(h >>> 0).toString(36)}`
}

let seq = 0
const localId = () => `m${Date.now().toString(36)}${(++seq).toString(36)}`

function toChatError(e: unknown): ChatError {
  if (isApiError(e))
    return { code: e.status === 429 && e.code !== 'chat_in_progress' ? 'rate_limited' : e.code, message: e.message, status: e.status, requestId: e.requestId }
  return { code: 'network', message: e instanceof Error ? e.message : String(e) }
}

/**
 * Optional AI assistant (ADR-015): availability from `GET /assistant/info`,
 * conversation history, and streaming chat turns over SSE. Every entry point
 * is hidden unless the server reports `enabled: true` with a provider.
 */
export const useAssistant = defineStore('assistant', () => {
  const info = ref<AssistantInfo | null>(null)
  const infoLoaded = ref(false)
  const open = ref(false)
  const view = ref<'chat' | 'history'>('chat')

  const conversations = ref<ConversationSummary[]>([])
  const conversationsCursor = ref<string | null>(null)
  const conversationsLoading = ref(false)
  const conversationsError = ref<unknown>(null)

  const conversationId = ref<string | null>(null)
  const conversationTitle = ref('')
  const messages = ref<ChatMessage[]>([])
  const loadingConversation = ref(false)
  const conversationError = ref<unknown>(null)

  const streaming = ref(false)
  const controller = shallowRef<AbortController | null>(null)
  const providerPref = ref<string | null>(read(PROVIDER_KEY))
  const noticeAck = ref<string | null>(read(NOTICE_KEY))

  const providers = computed(() => info.value?.providers ?? [])
  const available = computed(() => !!info.value?.enabled && providers.value.length > 0)
  const providerId = computed<string | null>(() => {
    const ids = providers.value.map((p) => p.id)
    if (providerPref.value && ids.includes(providerPref.value)) return providerPref.value
    if (info.value?.defaultProvider && ids.includes(info.value.defaultProvider)) return info.value.defaultProvider
    return ids[0] ?? null
  })
  const provider = computed(() => providers.value.find((p) => p.id === providerId.value) ?? null)
  const dataNotice = computed(() => info.value?.dataNotice?.trim() || '')
  const noticeAcknowledged = computed(() => !dataNotice.value || noticeAck.value === noticeFingerprint(dataNotice.value))

  async function loadInfo(): Promise<void> {
    try {
      const res = await api.get<AssistantInfo>('/assistant/info', undefined, { skipAuthRedirect: true })
      info.value = res && typeof res === 'object' ? { ...res, enabled: res.enabled === true, providers: Array.isArray(res.providers) ? res.providers : [] } : null
    } catch {
      // module disabled, not deployed (404) or no permission: hide every entry point
      info.value = { enabled: false, providers: [] }
    } finally {
      infoLoaded.value = true
      if (!available.value) open.value = false
    }
  }

  function setProvider(id: string): void {
    providerPref.value = id
    write(PROVIDER_KEY, id)
  }

  function acknowledgeNotice(): void {
    if (!dataNotice.value) return
    noticeAck.value = noticeFingerprint(dataNotice.value)
    write(NOTICE_KEY, noticeAck.value)
  }

  function openPanel(): void {
    if (!available.value) return
    open.value = true
  }
  function closePanel(): void {
    open.value = false
  }
  function toggle(): void {
    if (open.value) closePanel()
    else openPanel()
  }

  async function loadConversations(more = false): Promise<void> {
    if (conversationsLoading.value) return
    conversationsLoading.value = true
    conversationsError.value = null
    try {
      const res = await api.get<{ items: ConversationSummary[]; nextCursor?: string | null }>('/assistant/conversations', {
        cursor: more ? conversationsCursor.value : undefined,
      })
      const items = res?.items ?? []
      conversations.value = more ? [...conversations.value, ...items.filter((i) => !conversations.value.some((c) => c.id === i.id))] : items
      conversationsCursor.value = res?.nextCursor ?? null
    } catch (e) {
      conversationsError.value = e
    } finally {
      conversationsLoading.value = false
    }
  }

  function newChat(): void {
    stop()
    conversationId.value = null
    conversationTitle.value = ''
    messages.value = []
    conversationError.value = null
    view.value = 'chat'
  }

  async function openConversation(id: string): Promise<void> {
    stop()
    view.value = 'chat'
    loadingConversation.value = true
    conversationError.value = null
    conversationId.value = id
    messages.value = []
    try {
      const c = await api.get<ConversationDetail>(`/assistant/conversations/${encodeURIComponent(id)}`)
      conversationTitle.value = c.title ?? ''
      if (c.providerId && providers.value.some((p) => p.id === c.providerId)) setProvider(c.providerId)
      messages.value = (c.messages ?? []).map((m) => ({
        localId: localId(),
        role: m.role,
        text: m.text ?? '',
        tools: (m.tools ?? []).map((t) => ({ ...t })),
        createdAt: m.createdAt,
        status: 'done',
      }))
    } catch (e) {
      conversationError.value = e
    } finally {
      loadingConversation.value = false
    }
  }

  async function deleteConversation(id: string): Promise<void> {
    await api.delete(`/assistant/conversations/${encodeURIComponent(id)}`)
    conversations.value = conversations.value.filter((c) => c.id !== id)
    if (conversationId.value === id) newChat()
  }

  function upsertTool(msg: ChatMessage, t: ToolActivity): void {
    const idx = msg.tools.findIndex((x) => (t.id ? x.id === t.id : !x.id && x.name === t.name && x.status === 'started'))
    if (idx >= 0) msg.tools.splice(idx, 1, { ...msg.tools[idx], ...t, summary: t.summary || msg.tools[idx].summary })
    else msg.tools.push({ ...t })
  }

  function rememberConversation(id: string, title: string): void {
    const now = new Date().toISOString()
    const existing = conversations.value.find((c) => c.id === id)
    const entry: ConversationSummary = existing ? { ...existing, title: title || existing.title, updatedAt: now } : { id, title, providerId: providerId.value, createdAt: now, updatedAt: now }
    conversations.value = [entry, ...conversations.value.filter((c) => c.id !== id)]
  }

  /** Sends one chat turn and streams the answer. Resolves when the turn ends. */
  async function send(text: string, language?: 'id' | 'en'): Promise<void> {
    const message = text.trim()
    if (!message || message.length > MAX_MESSAGE_LENGTH || streaming.value || !available.value || !noticeAcknowledged.value) return
    view.value = 'chat'
    const now = new Date().toISOString()
    messages.value.push({ localId: localId(), role: 'user', text: message, tools: [], createdAt: now, status: 'done' })
    messages.value.push({ localId: localId(), role: 'assistant', text: '', tools: [], createdAt: now, status: 'streaming' })
    // operate on the reactive proxy so the UI tracks every delta
    const answer = messages.value[messages.value.length - 1]
    const ctrl = new AbortController()
    controller.value = ctrl
    streaming.value = true
    const body: ChatRequest = { message }
    if (conversationId.value) body.conversationId = conversationId.value
    if (providerId.value) body.providerId = providerId.value
    if (language) body.language = language
    let finished = false
    try {
      const res = await api.request<Response>('POST', '/assistant/chat', {
        body,
        raw: true,
        signal: ctrl.signal,
        headers: { Accept: 'text/event-stream' },
      })
      if (!res.body) throw new ApiError(0, 'network', 'empty response')
      await readSse(
        res.body,
        (ev) => {
          switch (ev.event) {
            case 'conversation': {
              const d = parseData<{ id: string; title?: string }>(ev)
              if (!d?.id) return
              conversationId.value = d.id
              conversationTitle.value = d.title ?? conversationTitle.value
              rememberConversation(d.id, d.title ?? '')
              return
            }
            case 'text': {
              const d = parseData<{ delta?: string }>(ev)
              if (d?.delta) answer.text += d.delta
              return
            }
            case 'tool': {
              const d = parseData<ToolActivity>(ev)
              if (d?.name) upsertTool(answer, { id: d.id, name: d.name, summary: d.summary, status: d.status ?? 'started' })
              return
            }
            case 'done': {
              const d = parseData<{ usage?: ChatMessage['usage']; stopReason?: string }>(ev)
              answer.status = 'done'
              answer.usage = d?.usage
              answer.stopReason = d?.stopReason
              finished = true
              return
            }
            case 'error': {
              const d = parseData<{ code?: string; message?: string }>(ev)
              answer.status = 'error'
              answer.error = { code: d?.code || 'provider_error', message: d?.message || '' }
              finished = true
              return
            }
          }
        },
        ctrl.signal,
      )
      if (!finished) {
        answer.status = 'error'
        answer.error = { code: 'interrupted', message: '' }
      }
    } catch (e) {
      if ((e instanceof DOMException && e.name === 'AbortError') || ctrl.signal.aborted) {
        answer.status = 'stopped'
      } else {
        answer.status = 'error'
        answer.error = toChatError(e)
      }
    } finally {
      // tools still running when the turn ended did not complete
      for (const t of answer.tools) if (t.status === 'started' && answer.status !== 'done') t.status = 'error'
      if (controller.value === ctrl) controller.value = null
      streaming.value = false
    }
  }

  function stop(): void {
    controller.value?.abort()
  }

  /** Re-sends the last user message after a failed or stopped answer. */
  async function retry(language?: 'id' | 'en'): Promise<void> {
    if (streaming.value) return
    const lastUser = [...messages.value].reverse().find((m) => m.role === 'user')
    if (!lastUser) return
    const idx = messages.value.lastIndexOf(lastUser)
    messages.value.splice(idx)
    await send(lastUser.text, language)
  }

  function reset(): void {
    stop()
    info.value = null
    infoLoaded.value = false
    open.value = false
    conversations.value = []
    conversationsCursor.value = null
    newChat()
  }

  return {
    info,
    infoLoaded,
    open,
    view,
    conversations,
    conversationsCursor,
    conversationsLoading,
    conversationsError,
    conversationId,
    conversationTitle,
    messages,
    loadingConversation,
    conversationError,
    streaming,
    providers,
    available,
    providerId,
    provider,
    dataNotice,
    noticeAcknowledged,
    loadInfo,
    setProvider,
    acknowledgeNotice,
    openPanel,
    closePanel,
    toggle,
    loadConversations,
    newChat,
    openConversation,
    deleteConversation,
    send,
    stop,
    retry,
    reset,
  }
})
