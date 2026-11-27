import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { ApiError, api } from '@/shared/api/client'
import { noticeFingerprint, useAssistant } from './store'

const INFO = {
  enabled: true,
  providers: [
    { id: 'claude', name: 'Claude', type: 'anthropic', model: 'claude-opus-5-5' },
    { id: 'local', name: 'Ollama', type: 'openai', model: 'llama3' },
  ],
  defaultProvider: 'local',
  dataNotice: 'Conversation and tool results are sent to the provider.',
  maxToolCalls: 8,
}

function sse(events: [string, unknown][], chunkSize = 7): Response {
  // the server interleaves `: ping` heartbeat comments (every 15 s)
  const text = events.map(([e, d]) => `: ping\n\nevent: ${e}\ndata: ${JSON.stringify(d)}\n\n`).join('') + ': ping\n\n'
  const bytes = new TextEncoder().encode(text)
  const body = new ReadableStream<Uint8Array>({
    start(c) {
      for (let i = 0; i < bytes.length; i += chunkSize) c.enqueue(bytes.slice(i, i + chunkSize))
      c.close()
    },
  })
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
}

async function ready() {
  vi.spyOn(api, 'get').mockResolvedValueOnce(INFO)
  const s = useAssistant()
  await s.loadInfo()
  s.acknowledgeNotice()
  return s
}

describe('assistant store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('hides itself when the module is disabled or the info call fails', async () => {
    vi.spyOn(api, 'get').mockResolvedValueOnce({ enabled: false, providers: [] })
    const s = useAssistant()
    await s.loadInfo()
    expect(s.available).toBe(false)
    s.openPanel()
    expect(s.open).toBe(false)

    vi.spyOn(api, 'get').mockRejectedValueOnce(new ApiError(404, 'not_found', 'route not found'))
    await s.loadInfo()
    expect(s.available).toBe(false)
    expect(s.infoLoaded).toBe(true)
  })

  it('selects the default provider and remembers a user choice', async () => {
    const s = await ready()
    expect(s.providerId).toBe('local')
    s.setProvider('claude')
    expect(s.providerId).toBe('claude')
    expect(localStorage.getItem('tc.assistant.provider')).toBe('claude')
  })

  it('requires acknowledging the data notice once per notice text', async () => {
    vi.spyOn(api, 'get').mockResolvedValueOnce(INFO)
    const s = useAssistant()
    await s.loadInfo()
    expect(s.noticeAcknowledged).toBe(false)
    const req = vi.spyOn(api, 'request')
    await s.send('hello')
    expect(req).not.toHaveBeenCalled()
    s.acknowledgeNotice()
    expect(s.noticeAcknowledged).toBe(true)
    expect(localStorage.getItem('tc.assistant.noticeAck')).toBe(noticeFingerprint(INFO.dataNotice))
    expect(noticeFingerprint('a')).not.toBe(noticeFingerprint('b'))
  })

  it('streams a turn: conversation, tool activity, text deltas and done', async () => {
    const s = await ready()
    const req = vi.spyOn(api, 'request').mockResolvedValueOnce(
      sse([
        ['conversation', { id: 'c1', title: 'Moving vehicles' }],
        ['tool', { id: 't1', name: 'list_devices', status: 'started', summary: 'Listing devices' }],
        ['tool', { id: 't1', name: 'list_devices', status: 'done', summary: 'Listed 6 devices' }],
        ['text', { delta: 'Two vehicles ' }],
        ['text', { delta: 'are moving → ✓' }],
        ['done', { usage: { inputTokens: 12, outputTokens: 5 }, stopReason: 'end_turn' }],
      ]),
    )
    await s.send('  Which vehicles are moving?  ', 'en')
    expect(req).toHaveBeenCalledWith(
      'POST',
      '/assistant/chat',
      expect.objectContaining({ raw: true, body: { message: 'Which vehicles are moving?', providerId: 'local', language: 'en' }, headers: { Accept: 'text/event-stream' } }),
    )
    expect(s.conversationId).toBe('c1')
    expect(s.conversations[0]).toMatchObject({ id: 'c1', title: 'Moving vehicles' })
    const answer = s.messages[1]
    expect(answer).toMatchObject({ role: 'assistant', status: 'done', text: 'Two vehicles are moving → ✓', stopReason: 'end_turn' })
    expect(answer.tools).toEqual([{ id: 't1', name: 'list_devices', status: 'done', summary: 'Listed 6 devices' }])
    expect(s.streaming).toBe(false)

    // the next turn continues the conversation
    req.mockResolvedValueOnce(sse([['text', { delta: 'ok' }], ['done', {}]]))
    await s.send('thanks')
    expect((req.mock.calls[1][2] as { body: { conversationId?: string } }).body.conversationId).toBe('c1')
  })

  it('reports provider errors, rate limits and dropped streams', async () => {
    const s = await ready()
    const req = vi.spyOn(api, 'request')
    req.mockResolvedValueOnce(sse([['text', { delta: 'par' }], ['error', { code: 'provider_unavailable', message: 'upstream 503' }]]))
    await s.send('a')
    expect(s.messages[1]).toMatchObject({ status: 'error', text: 'par', error: { code: 'provider_unavailable' } })

    req.mockRejectedValueOnce(new ApiError(429, 'rate_limited', 'slow down', 'req-1'))
    await s.send('b')
    expect(s.messages[3].error).toMatchObject({ code: 'rate_limited', status: 429, requestId: 'req-1' })

    req.mockResolvedValueOnce(sse([['tool', { id: 't', name: 'get_events', status: 'started' }], ['text', { delta: 'x' }]]))
    await s.send('c')
    expect(s.messages[5]).toMatchObject({ status: 'error', error: { code: 'interrupted' } })
    expect(s.messages[5].tools[0].status).toBe('error')

    req.mockRejectedValueOnce(new ApiError(429, 'chat_in_progress', 'busy'))
    await s.send('d')
    expect(s.messages[7].error).toMatchObject({ code: 'chat_in_progress', status: 429 })

    // assistant disabled after the panel opened: chat answers 503 before streaming
    req.mockRejectedValueOnce(new ApiError(503, 'unavailable', 'assistant disabled'))
    await s.send('e')
    expect(s.messages[9].error).toMatchObject({ code: 'unavailable', status: 503 })
  })

  it('rejects empty and over-long messages without calling the API', async () => {
    const s = await ready()
    const req = vi.spyOn(api, 'request')
    await s.send('   ')
    await s.send('x'.repeat(4001))
    expect(req).not.toHaveBeenCalled()
  })

  it('stops a running turn and keeps the partial answer', async () => {
    const s = await ready()
    let push: (t: string) => void = () => {}
    const body = new ReadableStream<Uint8Array>({
      start(c) {
        push = (t) => c.enqueue(new TextEncoder().encode(t))
      },
    })
    vi.spyOn(api, 'request').mockResolvedValueOnce(new Response(body, { headers: { 'Content-Type': 'text/event-stream' } }))
    const p = s.send('long question')
    await vi.waitFor(() => expect(s.streaming).toBe(true))
    push('event: text\ndata: {"delta":"Partial"}\n\n')
    await vi.waitFor(() => expect(s.messages[1].text).toBe('Partial'))
    s.stop()
    await p
    expect(s.messages[1].status).toBe('stopped')
    expect(s.streaming).toBe(false)
  })

  it('retries the last question, replacing the failed answer', async () => {
    const s = await ready()
    const req = vi.spyOn(api, 'request').mockRejectedValueOnce(new ApiError(503, 'unavailable', 'down'))
    await s.send('status?')
    expect(s.messages).toHaveLength(2)
    req.mockResolvedValueOnce(sse([['text', { delta: 'All good' }], ['done', {}]]))
    await s.retry()
    expect(s.messages.map((m) => [m.role, m.text])).toEqual([
      ['user', 'status?'],
      ['assistant', 'All good'],
    ])
  })

  it('loads, opens and deletes conversations', async () => {
    const s = await ready()
    const get = vi.spyOn(api, 'get')
    get.mockResolvedValueOnce({ items: [{ id: 'c1', title: 'Alarms today', providerId: 'claude', createdAt: '2026-11-27T01:00:00Z', updatedAt: '2026-11-27T01:00:00Z' }], nextCursor: null })
    await s.loadConversations()
    expect(s.conversations).toHaveLength(1)
    get.mockResolvedValueOnce({
      id: 'c1',
      title: 'Alarms today',
      providerId: 'claude',
      messages: [
        { role: 'user', text: 'Any alarms?', tools: [], createdAt: '2026-11-27T01:00:00Z' },
        { role: 'assistant', text: 'None.', tools: [{ name: 'get_events', summary: 'Checked events', status: 'done' }], createdAt: '2026-11-27T01:00:01Z' },
      ],
    })
    await s.openConversation('c1')
    expect(s.conversationId).toBe('c1')
    expect(s.providerId).toBe('claude')
    expect(s.messages.map((m) => m.text)).toEqual(['Any alarms?', 'None.'])
    const del = vi.spyOn(api, 'delete').mockResolvedValueOnce(undefined)
    await s.deleteConversation('c1')
    expect(del).toHaveBeenCalledWith('/assistant/conversations/c1')
    expect(s.conversations).toHaveLength(0)
    expect(s.conversationId).toBeNull()
    expect(s.messages).toHaveLength(0)
  })
})
