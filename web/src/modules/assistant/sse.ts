/**
 * Minimal Server-Sent Events reader for `POST /assistant/chat`.
 *
 * EventSource cannot POST or send the CSRF header, so the response body is
 * read with fetch + ReadableStream and parsed here, following the WHATWG
 * "event stream interpretation" rules: CR, LF and CRLF line endings, `:`
 * comments, multi-line `data:` joined with "\n", one optional space after
 * the colon, dispatch on a blank line, and an unterminated trailing event is
 * discarded at end of stream. There is deliberately no reconnection: a chat
 * turn that drops is reported to the user, who can retry.
 */

export interface SseEvent {
  event: string
  data: string
  id?: string
}

export class SseParser {
  private buf = ''
  private eventType = ''
  private data: string[] = []
  private lastId: string | undefined
  private started = false

  constructor(private readonly onEvent: (e: SseEvent) => void) {}

  /** Feeds decoded text; any chunk boundary (mid-line, mid-CRLF) is fine. */
  push(chunk: string): void {
    if (!chunk) return
    if (!this.started) {
      this.started = true
      if (chunk.charCodeAt(0) === 0xfeff) chunk = chunk.slice(1)
    }
    this.buf += chunk
    let start = 0
    for (let i = 0; i < this.buf.length; i++) {
      const c = this.buf[i]
      if (c !== '\n' && c !== '\r') continue
      // A trailing CR may be the first half of a CRLF split across chunks.
      if (c === '\r' && i === this.buf.length - 1) break
      this.line(this.buf.slice(start, i))
      if (c === '\r' && this.buf[i + 1] === '\n') i++
      start = i + 1
    }
    this.buf = this.buf.slice(start)
  }

  /** End of stream: a final CR terminates its line; an incomplete event is dropped. */
  end(): void {
    if (this.buf.endsWith('\r')) this.line(this.buf.slice(0, -1))
    this.buf = ''
    this.eventType = ''
    this.data = []
  }

  private line(line: string): void {
    if (line === '') {
      this.dispatch()
      return
    }
    if (line.startsWith(':')) return
    const idx = line.indexOf(':')
    const field = idx < 0 ? line : line.slice(0, idx)
    let value = idx < 0 ? '' : line.slice(idx + 1)
    if (value.startsWith(' ')) value = value.slice(1)
    switch (field) {
      case 'event':
        this.eventType = value
        break
      case 'data':
        this.data.push(value)
        break
      case 'id':
        if (!value.includes('\0')) this.lastId = value
        break
      default:
        // `retry` and unknown fields are ignored (no reconnection).
        break
    }
  }

  private dispatch(): void {
    if (!this.data.length) {
      this.eventType = ''
      return
    }
    const e: SseEvent = { event: this.eventType || 'message', data: this.data.join('\n') }
    if (this.lastId !== undefined) e.id = this.lastId
    this.eventType = ''
    this.data = []
    this.onEvent(e)
  }
}

/**
 * Reads an SSE response body to the end, calling `onEvent` per event.
 * UTF-8 sequences split across network chunks are decoded correctly.
 * Rejects with an AbortError when `signal` aborts.
 */
export async function readSse(body: ReadableStream<Uint8Array>, onEvent: (e: SseEvent) => void, signal?: AbortSignal): Promise<void> {
  const reader = body.getReader()
  const decoder = new TextDecoder('utf-8')
  const parser = new SseParser(onEvent)
  const onAbort = () => {
    void reader.cancel().catch(() => undefined)
  }
  signal?.addEventListener('abort', onAbort, { once: true })
  try {
    for (;;) {
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
      const { done, value } = await reader.read()
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
      if (done) break
      parser.push(decoder.decode(value, { stream: true }))
    }
    parser.push(decoder.decode())
    parser.end()
  } finally {
    signal?.removeEventListener('abort', onAbort)
    try {
      reader.releaseLock()
    } catch {
      /* already released */
    }
  }
}

/** Parses an event's JSON payload; returns null for malformed data. */
export function parseData<T>(e: SseEvent): T | null {
  try {
    return JSON.parse(e.data) as T
  } catch {
    return null
  }
}
