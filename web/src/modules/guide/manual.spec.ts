import { describe, expect, it } from 'vitest'
import { INDEX_SLUG, chapters, guidePath, images, neighbours, plainText, readingOrder, renderChapter, search, slugify, tableOfContents } from './manual'

describe('user manual bundle', () => {
  it('bundles the README, every chapter and the screenshots', () => {
    expect(chapters.has(INDEX_SLUG)).toBe(true)
    expect(chapters.size).toBeGreaterThan(25)
    expect(images.size).toBeGreaterThan(100)
    expect(chapters.get('01-instalasi')?.title).toBe('Bab 01 — Instalasi & setup awal')
  })

  it('takes groups and order from the README and reaches every chapter', () => {
    const toc = tableOfContents()
    expect(toc[0].title).toBe('Bagian 1 — Mengenal dan memasang')
    expect(toc[0].slugs[0]).toBe('00-pendahuluan')
    expect(toc.at(-1)?.title).toBe('Lampiran')
    expect(toc.map((g) => g.title)).not.toContain('Lainnya')
    expect(new Set(readingOrder())).toEqual(new Set(chapters.keys()))
  })

  it('links every chapter to its neighbours', () => {
    expect(neighbours(INDEX_SLUG).prev).toBeUndefined()
    expect(neighbours(INDEX_SLUG).next?.slug).toBe('00-pendahuluan')
    expect(neighbours('01-instalasi').prev?.slug).toBe('00-pendahuluan')
    expect(neighbours('01-instalasi').next?.slug).toBe('02-akun-preferensi')
  })

  it('has no broken chapter links, anchors or images', () => {
    const anchors = new Map<string, Set<string>>()
    for (const slug of chapters.keys()) anchors.set(slug, new Set(renderChapter(slug)!.headings.map((h) => h.id)))
    const broken: string[] = []
    for (const [slug, c] of chapters) {
      const html = renderChapter(slug)!.html
      if (html.includes('tc-manual-missing')) broken.push(`${slug}: image not found`)
      if (html.includes('tc-manual-ref')) broken.push(`${slug}: link outside the manual`)
      for (const m of html.matchAll(/href="\/guide(?:\/([\w.-]+))?(?:#([^"]*))?"/g)) {
        const target = m[1] ?? INDEX_SLUG
        if (!chapters.has(target)) broken.push(`${slug}: chapter ${target}`)
        else if (m[2] && !anchors.get(target)!.has(decodeURIComponent(m[2]))) broken.push(`${slug}: anchor ${target}#${m[2]}`)
      }
      for (const m of c.source.matchAll(/!\[[^\]]*\]\((img\/[^)\s]+)\)/g)) if (!images.has(m[1].slice(4))) broken.push(`${slug}: ${m[1]}`)
    }
    expect(broken).toEqual([])
  })
})

describe('renderChapter', () => {
  const html = (slug: string) => renderChapter(slug)!.html

  it('shows placeholders such as <nama kendaraan> as text', () => {
    const out = html('11-perintah')
    expect(out).toContain('&lt;nama kendaraan&gt;')
    expect(out).not.toMatch(/<nama[\s>]/)
  })

  it('rewrites chapter links and anchors to guide routes', () => {
    expect(html(INDEX_SLUG)).toContain('href="/guide/00-pendahuluan"')
    expect(html(INDEX_SLUG)).toContain('href="/guide/00-pendahuluan#peran-pengguna-dan-hak-akses"')
    expect(html(INDEX_SLUG)).not.toContain('.md"')
  })

  it('serves screenshots from the bundle and gives headings GitHub-style ids', () => {
    const r = renderChapter('01-instalasi')!
    expect(r.html).toMatch(/<img src="[^"]*01-setup-form[^"]*\.png" alt="Halaman penyiapan Siapkan TrackCore" loading="lazy"/)
    expect(r.headings[0]).toMatchObject({ depth: 1, text: 'Bab 01 — Instalasi & setup awal' })
    expect(r.headings.some((h) => h.id === 'langkah-5--buat-administrator-pertama')).toBe(true)
  })

  it('wraps tables for horizontal scrolling', () => {
    expect(html(INDEX_SLUG)).toContain('<div class="tc-manual-table"><table>')
  })
})

describe('helpers', () => {
  it('slugify matches GitHub anchors and numbers duplicates', () => {
    const seen = new Map<string, number>()
    expect(slugify('Bagian 1 — Mengenal dan memasang', seen)).toBe('bagian-1--mengenal-dan-memasang')
    expect(slugify('Geofence & POI', seen)).toBe('geofence--poi')
    expect(slugify('Langkah-langkah', seen)).toBe('langkah-langkah')
    expect(slugify('Langkah-langkah', seen)).toBe('langkah-langkah-1')
  })

  it('plainText strips Markdown syntax', () => {
    expect(plainText('**Simpan** di [Bab 02](02-akun.md) `kode` ![alt](img/x.png)')).toBe('Simpan di Bab 02 kode alt')
  })

  it('guidePath maps the README to the landing page', () => {
    expect(guidePath(INDEX_SLUG)).toBe('/guide')
    expect(guidePath('10-notifikasi', '#kanal')).toBe('/guide/10-notifikasi#kanal')
  })
})

describe('search', () => {
  it('needs two characters', () => {
    expect(search('a')).toEqual([])
  })

  it('ranks title matches first and returns a snippet around the match', () => {
    const hits = search('telegram')
    expect(hits.length).toBeGreaterThan(1)
    expect(hits[0].count).toBeGreaterThan(0)
    expect(hits.every((h) => h.snippet.toLowerCase().includes('telegram'))).toBe(true)
    expect(search('notifikasi')[0].slug).toBe('10-notifikasi')
  })
})
