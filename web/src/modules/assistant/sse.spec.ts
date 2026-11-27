import { describe, expect, it } from 'vitest'
import { SseParser, parseData, readSse, type SseEvent } from './sse'

function collect(chunks: string[]): SseEvent[] {
  const out: SseEvent[] = []
  const p = new SseParser((e) => out.push(e))
  for (const c of chunks) p.push(c)
  p.end()
  return out
}

function streamOf(parts: Uint8Array[]): ReadableStream<Uint8Array> {
  return new ReadableStream({
    start(ctrl) {
      for (const p of parts) ctrl.enqueue(p)
      ctrl.close()
    },
  })
}

const STREAM =
  'event: conversation\ndata: {"id":"c1","title":"Moving vehicles"}\n\n' +
  'event: tool\ndata: {"id":"t1","name":"list_devices","status":"started","summary":"Listing devices"}\n\n' +
  ': ping\n\n' +
  ': keep-alive comment\n\n' +
  'event: text\ndata: {"delta":"Two "}\n\n' +
  'event: text\ndata: {"delta":"vehicles."}\n\n' +
  'event: done\ndata: {"usage":{"inputTokens":10,"outputTokens":4},"stopReason":"end_turn"}\n\n'

describe('SseParser', () => {
  it('parses named events with JSON data and ignores comments', () => {
    const ev = collect([STREAM])
    expect(ev.map((e) => e.event)).toEqual(['conversation', 'tool', 'text', 'text', 'done'])
    expect(parseData<{ delta: string }>(ev[2])?.delta).toBe('Two ')
  })

  it('produces identical events for every possible chunk boundary', () => {
    const whole = collect([STREAM])
    for (let i = 1; i < STREAM.length; i++) {
      expect(collect([STREAM.slice(0, i), STREAM.slice(i)]), `split at ${i}`).toEqual(whole)
    }
    // one character at a time
    expect(collect(STREAM.split(''))).toEqual(whole)
  })

  it('accepts CRLF and CR line endings, including a CRLF split across chunks', () => {
    const crlf = STREAM.replace(/\n/g, '\r\n')
    const cr = STREAM.replace(/\n/g, '\r')
    const whole = collect([STREAM])
    expect(collect([crlf])).toEqual(whole)
    expect(collect([cr])).toEqual(whole)
    const at = crlf.indexOf('\r\n') + 1
    expect(collect([crlf.slice(0, at), crlf.slice(at)])).toEqual(whole)
  })

  it('joins multi-line data, strips one leading space, defaults the event name, keeps the id', () => {
    const ev = collect(['id: 7\ndata:  two spaces\ndata:line2\n\n'])
    expect(ev).toEqual([{ event: 'message', data: ' two spaces\nline2', id: '7' }])
  })

  it('skips events without data and drops an unterminated trailing event', () => {
    expect(collect(['event: ping\n\n'])).toEqual([])
    expect(collect(['event: text\ndata: {"delta":"partial"}'])).toEqual([])
  })

  it('strips a leading byte-order mark', () => {
    expect(collect(['﻿data: x\n\n'])).toEqual([{ event: 'message', data: 'x' }])
  })

  it('returns null for malformed JSON', () => {
    expect(parseData({ event: 'text', data: '{nope' })).toBeNull()
  })
})

describe('readSse', () => {
  it('decodes UTF-8 sequences split across network chunks', async () => {
    const bytes = new TextEncoder().encode('event: text\ndata: {"delta":"Kendaraan → bergerak ✓"}\n\n')
    const arrow = bytes.indexOf(0xe2) // first byte of "→"
    const parts = [bytes.slice(0, arrow + 1), bytes.slice(arrow + 1, arrow + 2), bytes.slice(arrow + 2)]
    const out: SseEvent[] = []
    await readSse(streamOf(parts), (e) => out.push(e))
    expect(parseData<{ delta: string }>(out[0])?.delta).toBe('Kendaraan → bergerak ✓')
  })

  it('rejects with AbortError when aborted mid-stream', async () => {
    const ctrl = new AbortController()
    let push: ((v: Uint8Array) => void) | null = null
    const body = new ReadableStream<Uint8Array>({
      start(c) {
        push = (v) => c.enqueue(v)
      },
    })
    const seen: SseEvent[] = []
    const p = readSse(body, (e) => seen.push(e), ctrl.signal)
    push!(new TextEncoder().encode('data: first\n\n'))
    await new Promise((r) => setTimeout(r, 5))
    ctrl.abort()
    await expect(p).rejects.toMatchObject({ name: 'AbortError' })
    expect(seen).toHaveLength(1)
  })
})
