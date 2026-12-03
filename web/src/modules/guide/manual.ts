import { Marked, Renderer, type Tokens } from 'marked'

/**
 * The user manual (docs/manual) bundled into the UI at build time, so every
 * binary ships the manual of its own version and works offline. The chapter
 * order and grouping come from the README table of contents; links between
 * chapters, anchors and images are rewritten for the in-app reader.
 *
 * Raw HTML in the Markdown is shown as text, never interpreted: the manual
 * writes placeholders such as `<nama kendaraan>` literally.
 */

const sources = import.meta.glob<string>('../../../../docs/manual/*.md', { query: '?raw', import: 'default', eager: true })
const imageFiles = import.meta.glob<string>('../../../../docs/manual/img/*', { query: '?url', import: 'default', eager: true })

export const INDEX_SLUG = 'README'

export interface Chapter {
  slug: string
  title: string
  source: string
  /** Lower-cased plain text for search. */
  plain: string
}

export interface ChapterGroup {
  title: string
  slugs: string[]
}

export interface Heading {
  id: string
  text: string
  depth: number
}

export interface Rendered {
  html: string
  headings: Heading[]
}

export interface SearchHit {
  slug: string
  title: string
  count: number
  snippet: string
}

const basename = (p: string) => p.slice(p.lastIndexOf('/') + 1)

const ENTITIES: Record<string, string> = { '&amp;': '&', '&lt;': '<', '&gt;': '>', '&quot;': '"', '&#39;': "'" }
const decode = (s: string) => s.replace(/&(amp|lt|gt|quot|#39);/g, (m) => ENTITIES[m] ?? m)
const escapeHtml = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;')
const stripTags = (html: string) => decode(html.replace(/<[^>]*>/g, ''))

/** Markdown → approximate plain text (search and snippets). */
export function plainText(md: string): string {
  return md
    .replace(/```[\s\S]*?```/g, (m) => m.replace(/```\w*/g, ' '))
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[*_`>#|]+/g, ' ')
    .replace(/-{3,}/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

function titleOf(md: string, slug: string): string {
  const m = /^#\s+(.+)$/m.exec(md)
  return m ? plainText(m[1]) : slug
}

export const chapters = new Map<string, Chapter>()
for (const [path, source] of Object.entries(sources)) {
  const slug = basename(path).replace(/\.md$/, '')
  chapters.set(slug, { slug, title: titleOf(source, slug), source, plain: plainText(source).toLowerCase() })
}

/** Image file name → bundled URL. */
export const images = new Map<string, string>(Object.entries(imageFiles).map(([p, url]) => [basename(p), url]))

const chapterLink = /\]\((?:\.\/)?([\w.-]+)\.md(?:#[^)]*)?\)/

/**
 * Groups in README order: every `### …` heading of the README starts a group
 * and collects the chapters linked below it. Chapters the README does not
 * list end up in a trailing group so nothing is unreachable.
 */
export function tableOfContents(): ChapterGroup[] {
  const groups: ChapterGroup[] = []
  const seen = new Set<string>([INDEX_SLUG])
  let current: ChapterGroup | null = null
  for (const line of (chapters.get(INDEX_SLUG)?.source ?? '').split('\n')) {
    const h = /^###\s+(.+)$/.exec(line)
    if (h) {
      current = { title: plainText(h[1]), slugs: [] }
      groups.push(current)
      continue
    }
    if (/^##\s/.test(line)) current = null
    const m = chapterLink.exec(line)
    if (current && m && chapters.has(m[1]) && !seen.has(m[1])) {
      current.slugs.push(m[1])
      seen.add(m[1])
    }
  }
  const rest = [...chapters.keys()].filter((s) => !seen.has(s)).sort()
  if (rest.length) groups.push({ title: 'Lainnya', slugs: rest })
  return groups.filter((g) => g.slugs.length)
}

/** Reading order: the README first, then the table of contents. */
export function readingOrder(): string[] {
  return [INDEX_SLUG, ...tableOfContents().flatMap((g) => g.slugs)]
}

export function neighbours(slug: string): { prev?: Chapter; next?: Chapter } {
  const order = readingOrder()
  const i = order.indexOf(slug)
  if (i < 0) return {}
  return { prev: chapters.get(order[i - 1] ?? ''), next: chapters.get(order[i + 1] ?? '') }
}

/** Route of a chapter (the README is the guide's landing page). */
export function guidePath(slug: string, hash = ''): string {
  return (slug === INDEX_SLUG ? '/guide' : `/guide/${slug}`) + hash
}

/** GitHub-compatible heading anchors, so `chapter.md#anchor` links keep working. */
export function slugify(text: string, seen: Map<string, number>): string {
  const base = text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, '')
    .replace(/ /g, '-')
  const n = seen.get(base) ?? 0
  seen.set(base, n + 1)
  return n ? `${base}-${n}` : base
}

const cache = new Map<string, Rendered>()

export function renderChapter(slug: string): Rendered | null {
  const chapter = chapters.get(slug)
  if (!chapter) return null
  const hit = cache.get(slug)
  if (hit) return hit

  const headings: Heading[] = []
  const seen = new Map<string, number>()
  const md = new Marked({ gfm: true })
  md.use({
    renderer: {
      heading(this: Renderer, { tokens, depth }: Tokens.Heading) {
        const inner = this.parser.parseInline(tokens)
        const text = stripTags(inner)
        const id = slugify(text, seen)
        headings.push({ id, text, depth })
        return `<h${depth} id="${escapeHtml(id)}">${inner}</h${depth}>\n`
      },
      link(this: Renderer, { href, title, tokens }: Tokens.Link) {
        const inner = this.parser.parseInline(tokens)
        const t = title ? ` title="${escapeHtml(title)}"` : ''
        const m = /^(?:\.\/)?([\w.-]+)\.md(#.*)?$/.exec(href)
        if (m) return `<a href="${escapeHtml(guidePath(m[1], m[2] ?? ''))}"${t}>${inner}</a>`
        if (href.startsWith('#')) return `<a href="${escapeHtml(guidePath(slug, href))}"${t}>${inner}</a>`
        if (/^(https?:|mailto:)/i.test(href)) return `<a href="${escapeHtml(href)}"${t} target="_blank" rel="noopener noreferrer">${inner}</a>`
        // files outside the manual (repository paths) cannot be opened in the app
        return `<span class="tc-manual-ref">${inner}</span>`
      },
      image({ href, title, text }: Tokens.Image) {
        const url = href.startsWith('img/') ? images.get(basename(href)) : undefined
        if (!url) return `<span class="tc-manual-missing">[${escapeHtml(text)}]</span>`
        const t = title ? ` title="${escapeHtml(title)}"` : ''
        return `<a class="tc-manual-figure" href="${escapeHtml(url)}" target="_blank" rel="noopener"><img src="${escapeHtml(url)}" alt="${escapeHtml(text)}"${t} loading="lazy" decoding="async"></a>`
      },
      table(this: Renderer, token: Tokens.Table) {
        return `<div class="tc-manual-table">${Renderer.prototype.table.call(this, token)}</div>`
      },
      html({ text }: Tokens.HTML | Tokens.Tag) {
        return escapeHtml(text)
      },
    },
  })
  const out = { html: md.parse(chapter.source, { async: false }), headings }
  cache.set(slug, out)
  return out
}

/** Case-insensitive full-text search over every chapter (title matches first). */
export function search(query: string, limit = 40): SearchHit[] {
  const q = query.trim().toLowerCase()
  if (q.length < 2) return []
  const hits: (SearchHit & { inTitle: boolean; rank: number })[] = []
  readingOrder().forEach((slug, rank) => {
    const c = chapters.get(slug)
    if (!c) return
    let count = 0
    for (let i = c.plain.indexOf(q); i >= 0; i = c.plain.indexOf(q, i + q.length)) count++
    const inTitle = c.title.toLowerCase().includes(q)
    if (!count && !inTitle) return
    const at = c.plain.indexOf(q)
    const raw = plainText(c.source)
    const from = Math.max(0, at - 60)
    const snippet = at < 0 ? '' : (from ? '…' : '') + raw.slice(from, at + q.length + 80).trim() + (at + q.length + 80 < raw.length ? '…' : '')
    hits.push({ slug, title: c.title, count, snippet, inTitle, rank })
  })
  hits.sort((a, b) => Number(b.inTitle) - Number(a.inTitle) || b.count - a.count || a.rank - b.rank)
  return hits.slice(0, limit).map(({ slug, title, count, snippet }) => ({ slug, title, count, snippet }))
}
