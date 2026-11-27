/**
 * Safe Markdown subset for assistant answers.
 *
 * The model's output is parsed into a small AST and rendered with Vue render
 * functions (MarkdownView.ts) — never through `v-html` — so any HTML in the
 * text is shown literally and cannot execute. Supported: paragraphs (single
 * newlines become line breaks), ATX headings, bold/italic/strikethrough,
 * inline code, fenced code blocks, ordered/unordered (nested) lists, block
 * quotes, horizontal rules, GFM pipe tables, and links/autolinks restricted
 * to http(s), mailto and same-origin paths. Partial input (while streaming)
 * degrades to plain text instead of failing.
 */

export type Inline =
  | { t: 'text'; v: string }
  | { t: 'strong' | 'em' | 'del'; c: Inline[] }
  | { t: 'code'; v: string }
  | { t: 'link'; href: string; internal: boolean; c: Inline[] }
  | { t: 'br' }

export type Align = 'left' | 'right' | 'center' | null

export type Block =
  | { t: 'p'; c: Inline[] }
  | { t: 'h'; level: number; c: Inline[] }
  | { t: 'pre'; lang: string; v: string }
  | { t: 'ul'; items: Block[][] }
  | { t: 'ol'; start: number; items: Block[][] }
  | { t: 'quote'; c: Block[] }
  | { t: 'hr' }
  | { t: 'table'; align: Align[]; head: Inline[][]; rows: Inline[][][] }

const MAX_DEPTH = 6

/** Returns a safe href, or null when the URL scheme is not allowed. */
export function safeHref(raw: string): { href: string; internal: boolean } | null {
  const url = raw.trim()
  if (!url) return null
  if (url.startsWith('/') && !url.startsWith('//') && !url.startsWith('/\\')) return { href: url, internal: true }
  // Strip control characters/whitespace that browsers ignore inside schemes (e.g. "java\tscript:").
  const probe = url.replace(/[\u0000-\u001f\u007f\s]/g, '').toLowerCase()
  if (/^(https?:\/\/|mailto:)/.test(probe)) {
    if (/[<>"'`]/.test(url)) return null
    return { href: url, internal: false }
  }
  return null
}

// ------------------------------------------------------------------ inline

const ESCAPABLE = '\\`*_{}[]()#+-.!|~<>'

function findClosing(s: string, from: number, delim: string): number {
  let i = from
  while (i < s.length) {
    const ch = s[i]
    if (ch === '\\') {
      i += 2
      continue
    }
    if (ch === '`') {
      // skip code spans so delimiters inside them do not close
      const run = s.slice(i).match(/^`+/)![0]
      const end = s.indexOf(run, i + run.length)
      if (end < 0) return -1
      i = end + run.length
      continue
    }
    if (s.startsWith(delim, i)) {
      if (delim.length === 1 && s[i + 1] === delim) {
        // a double delimiter is not the closer of a single one
        i += 2
        continue
      }
      if (i > from && s[i - 1] !== ' ') return i
    }
    i++
  }
  return -1
}

const URL_RE = /^(https?:\/\/[^\s<>"'`]+)/i

function trimUrl(u: string): string {
  let out = u
  while (/[.,;:!?)\]'"]$/.test(out)) {
    if (out.endsWith(')') && (out.match(/\(/g)?.length ?? 0) >= (out.match(/\)/g)?.length ?? 0)) break
    out = out.slice(0, -1)
  }
  return out
}

export function parseInline(src: string, depth = 0): Inline[] {
  const out: Inline[] = []
  let text = ''
  const flush = () => {
    if (text) out.push({ t: 'text', v: text })
    text = ''
  }
  const wordChar = (c: string | undefined) => !!c && /[\p{L}\p{N}]/u.test(c)
  let i = 0
  while (i < src.length) {
    const ch = src[i]
    if (ch === '\\' && i + 1 < src.length && ESCAPABLE.includes(src[i + 1])) {
      text += src[i + 1]
      i += 2
      continue
    }
    if (ch === '\n') {
      flush()
      out.push({ t: 'br' })
      i++
      continue
    }
    if (ch === '`') {
      const run = src.slice(i).match(/^`+/)![0]
      const end = src.indexOf(run, i + run.length)
      if (end > 0) {
        flush()
        let code = src.slice(i + run.length, end)
        if (code.startsWith(' ') && code.endsWith(' ') && code.trim()) code = code.slice(1, -1)
        out.push({ t: 'code', v: code })
        i = end + run.length
        continue
      }
      text += run
      i += run.length
      continue
    }
    if (depth < MAX_DEPTH) {
      // strong / strikethrough (double delimiters)
      let matched = false
      for (const [delim, kind] of [
        ['**', 'strong'],
        ['__', 'strong'],
        ['~~', 'del'],
      ] as const) {
        if (!src.startsWith(delim, i) || !src[i + 2] || src[i + 2] === ' ') continue
        if (delim === '__' && wordChar(src[i - 1])) continue
        const end = findClosing(src, i + 2, delim)
        if (end > i + 2) {
          flush()
          out.push({ t: kind, c: parseInline(src.slice(i + 2, end), depth + 1) })
          i = end + 2
          matched = true
          break
        }
      }
      if (matched) continue
      if ((ch === '*' || ch === '_') && src[i + 1] !== ch && src[i + 1] && src[i + 1] !== ' ' && !(ch === '_' && wordChar(src[i - 1]))) {
        const end = findClosing(src, i + 1, ch)
        if (end > i + 1 && !(ch === '_' && wordChar(src[end + 1]))) {
          flush()
          out.push({ t: 'em', c: parseInline(src.slice(i + 1, end), depth + 1) })
          i = end + 1
          continue
        }
      }
      // [label](url)
      if (ch === '[') {
        const close = src.indexOf('](', i + 1)
        const end = close >= 0 ? src.indexOf(')', close + 2) : -1
        if (close > i && end > close && !src.slice(i + 1, close).includes('\n')) {
          const label = src.slice(i + 1, close)
          const target = src.slice(close + 2, end).trim().split(/\s+/)[0] ?? ''
          const href = safeHref(target.replace(/^<|>$/g, ''))
          flush()
          if (href) out.push({ t: 'link', ...href, c: parseInline(label, depth + 1) })
          else out.push(...parseInline(label, depth + 1))
          i = end + 1
          continue
        }
      }
    }
    // <https://autolink>
    if (ch === '<') {
      const end = src.indexOf('>', i + 1)
      if (end > i) {
        const href = safeHref(src.slice(i + 1, end))
        if (href && !href.internal) {
          flush()
          out.push({ t: 'link', ...href, c: [{ t: 'text', v: href.href.replace(/^mailto:/i, '') }] })
          i = end + 1
          continue
        }
      }
    }
    // bare URL
    if ((ch === 'h' || ch === 'H') && !wordChar(src[i - 1])) {
      const m = src.slice(i).match(URL_RE)
      if (m) {
        const url = trimUrl(m[1])
        const href = safeHref(url)
        if (href) {
          flush()
          out.push({ t: 'link', ...href, c: [{ t: 'text', v: url }] })
          i += url.length
          continue
        }
      }
    }
    text += ch
    i++
  }
  flush()
  return out
}

// ------------------------------------------------------------------- block

const FENCE_RE = /^ {0,3}(`{3,}|~{3,})\s*([\w+-]*)/
const HEADING_RE = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/
const HR_RE = /^ {0,3}([-*_])(\s*\1){2,}\s*$/
const LIST_RE = /^( {0,3})([-*+]|(\d{1,9})[.)])\s+(.*)$/
const QUOTE_RE = /^ {0,3}>\s?(.*)$/
const TABLE_SEP_RE = /^\s*\|?\s*:?-{1,}:?\s*(\|\s*:?-{1,}:?\s*)*\|?\s*$/

function splitRow(line: string): string[] {
  let s = line.trim()
  if (s.startsWith('|')) s = s.slice(1)
  if (s.endsWith('|') && !s.endsWith('\\|')) s = s.slice(0, -1)
  const cells: string[] = []
  let cur = ''
  for (let i = 0; i < s.length; i++) {
    if (s[i] === '\\' && s[i + 1] === '|') {
      cur += '|'
      i++
    } else if (s[i] === '|') {
      cells.push(cur.trim())
      cur = ''
    } else cur += s[i]
  }
  cells.push(cur.trim())
  return cells
}

function isTableStart(lines: string[], i: number): boolean {
  return lines[i].includes('|') && i + 1 < lines.length && TABLE_SEP_RE.test(lines[i + 1]) && lines[i + 1].includes('-')
}

function startsBlock(lines: string[], i: number): boolean {
  const l = lines[i]
  return FENCE_RE.test(l) || HEADING_RE.test(l) || HR_RE.test(l) || LIST_RE.test(l) || QUOTE_RE.test(l) || isTableStart(lines, i)
}

export function parseMarkdown(src: string, depth = 0): Block[] {
  const lines = src.replace(/\r\n?/g, '\n').split('\n')
  const out: Block[] = []
  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    if (!line.trim()) {
      i++
      continue
    }
    const fence = line.match(FENCE_RE)
    if (fence) {
      const marker = fence[1]
      const body: string[] = []
      i++
      while (i < lines.length && !lines[i].trimStart().startsWith(marker)) body.push(lines[i++])
      i++ // closing fence (or EOF while streaming)
      out.push({ t: 'pre', lang: fence[2] ?? '', v: body.join('\n') })
      continue
    }
    const h = line.match(HEADING_RE)
    if (h) {
      out.push({ t: 'h', level: h[1].length, c: parseInline(h[2]) })
      i++
      continue
    }
    if (HR_RE.test(line)) {
      out.push({ t: 'hr' })
      i++
      continue
    }
    if (isTableStart(lines, i)) {
      const head = splitRow(line)
      const align: Align[] = splitRow(lines[i + 1]).map((c) => (c.startsWith(':') && c.endsWith(':') ? 'center' : c.endsWith(':') ? 'right' : c.startsWith(':') ? 'left' : null))
      i += 2
      const rows: Inline[][][] = []
      while (i < lines.length && lines[i].trim() && lines[i].includes('|')) {
        const cells = splitRow(lines[i++])
        rows.push(head.map((_, ci) => parseInline(cells[ci] ?? '')))
      }
      out.push({ t: 'table', align: head.map((_, ci) => align[ci] ?? null), head: head.map((c) => parseInline(c)), rows })
      continue
    }
    if (QUOTE_RE.test(line)) {
      const body: string[] = []
      while (i < lines.length && lines[i].trim()) {
        const m = lines[i].match(QUOTE_RE)
        body.push(m ? m[1] : lines[i])
        i++
      }
      out.push({ t: 'quote', c: depth < MAX_DEPTH ? parseMarkdown(body.join('\n'), depth + 1) : [{ t: 'p', c: [{ t: 'text', v: body.join('\n') }] }] })
      continue
    }
    const li = line.match(LIST_RE)
    if (li) {
      const ordered = li[3] !== undefined
      const indent = li[1].length
      const items: string[][] = []
      while (i < lines.length) {
        const cur = lines[i]
        const m = cur.match(LIST_RE)
        if (m && m[1].length <= indent + 1 && m[3] !== undefined === ordered) {
          items.push([m[4]])
          i++
          continue
        }
        if (!cur.trim()) {
          // a blank line ends the list unless an indented continuation follows
          const next = lines[i + 1]
          if (next !== undefined && /^\s{2,}\S/.test(next) && items.length) {
            items[items.length - 1].push('')
            i++
            continue
          }
          break
        }
        if (/^\s{2,}\S/.test(cur) && items.length) {
          items[items.length - 1].push(cur.replace(/^\s{2,4}/, ''))
          i++
          continue
        }
        if (m || startsBlock(lines, i)) break
        // lazy continuation of the item paragraph
        if (items.length) {
          items[items.length - 1].push(cur)
          i++
          continue
        }
        break
      }
      const parsed = items.map((it) => (depth < MAX_DEPTH ? parseMarkdown(it.join('\n'), depth + 1) : [{ t: 'p' as const, c: parseInline(it.join(' ')) }]))
      out.push(ordered ? { t: 'ol', start: Number(li[3]), items: parsed } : { t: 'ul', items: parsed })
      continue
    }
    // paragraph
    const para: string[] = [line.trim()]
    i++
    while (i < lines.length && lines[i].trim() && !startsBlock(lines, i)) para.push(lines[i++].trim())
    out.push({ t: 'p', c: parseInline(para.join('\n')) })
  }
  return out
}

/** Plain-text rendering (used for copy-to-clipboard fallbacks and tests). */
export function inlineText(c: Inline[]): string {
  return c.map((n) => (n.t === 'text' || n.t === 'code' ? n.v : n.t === 'br' ? '\n' : inlineText(n.c))).join('')
}
