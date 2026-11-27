import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { inlineText, parseInline, parseMarkdown, safeHref } from './markdown'
import MarkdownView from './MarkdownView'

describe('safeHref', () => {
  it('allows http(s), mailto and same-origin paths only', () => {
    expect(safeHref('https://studiolab.id')).toEqual({ href: 'https://studiolab.id', internal: false })
    expect(safeHref('mailto:ops@example.test')?.internal).toBe(false)
    expect(safeHref('/history?deviceId=1')).toEqual({ href: '/history?deviceId=1', internal: true })
    for (const bad of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'java\tscript:alert(1)', ' javascript:x', 'data:text/html,<b>x</b>', 'vbscript:x', '//evil.test/x', '/\\evil.test', 'file:///etc/passwd', 'https://x.test/"onmouseover="x'])
      expect(safeHref(bad), bad).toBeNull()
  })
})

describe('parseInline', () => {
  it('parses emphasis, code and links', () => {
    expect(parseInline('**Truck** is *idle* with `code` and ~~old~~')).toEqual([
      { t: 'strong', c: [{ t: 'text', v: 'Truck' }] },
      { t: 'text', v: ' is ' },
      { t: 'em', c: [{ t: 'text', v: 'idle' }] },
      { t: 'text', v: ' with ' },
      { t: 'code', v: 'code' },
      { t: 'text', v: ' and ' },
      { t: 'del', c: [{ t: 'text', v: 'old' }] },
    ])
    expect(parseInline('[open](/devices)')).toEqual([{ t: 'link', href: '/devices', internal: true, c: [{ t: 'text', v: 'open' }] }])
  })

  it('keeps snake_case identifiers and unterminated delimiters as text', () => {
    expect(inlineText(parseInline('call list_devices_now'))).toBe('call list_devices_now')
    expect(parseInline('list_devices_now')).toEqual([{ t: 'text', v: 'list_devices_now' }])
    expect(parseInline('**still streaming')).toEqual([{ t: 'text', v: '**still streaming' }])
  })

  it('drops unsafe link targets but keeps the label', () => {
    expect(parseInline('[click](javascript:alert(1))')).toEqual([{ t: 'text', v: 'click' }, { t: 'text', v: ')' }])
  })

  it('autolinks bare URLs without trailing punctuation', () => {
    const r = parseInline('See https://studiolab.id/docs.')
    expect(r[1]).toMatchObject({ t: 'link', href: 'https://studiolab.id/docs' })
    expect(r[2]).toEqual({ t: 'text', v: '.' })
  })
})

describe('parseMarkdown', () => {
  it('parses headings, lists, code, quotes and rules', () => {
    const b = parseMarkdown('## Summary\n\n- one\n- two\n  - nested\n\n1. first\n2. second\n\n```sql\nselect 1;\n```\n\n> note\n\n---')
    expect(b.map((x) => x.t)).toEqual(['h', 'ul', 'ol', 'pre', 'quote', 'hr'])
    const ul = b[1] as Extract<(typeof b)[number], { t: 'ul' }>
    expect(ul.items).toHaveLength(2)
    expect(ul.items[1].map((x) => x.t)).toEqual(['p', 'ul'])
    expect(b[3]).toEqual({ t: 'pre', lang: 'sql', v: 'select 1;' })
  })

  it('parses GFM tables with alignment', () => {
    const b = parseMarkdown('| Vehicle | Speed |\n|:--|--:|\n| Truck BSD 01 | 54 km/h |\n| Van | 0 |')
    expect(b).toHaveLength(1)
    const tb = b[0] as Extract<(typeof b)[number], { t: 'table' }>
    expect(tb.align).toEqual(['left', 'right'])
    expect(tb.rows).toHaveLength(2)
    expect(inlineText(tb.rows[0][1])).toBe('54 km/h')
  })

  it('renders an unclosed code fence (streaming) as code', () => {
    expect(parseMarkdown('```\npartial')).toEqual([{ t: 'pre', lang: '', v: 'partial' }])
  })
})

describe('MarkdownView sanitising', () => {
  it('never renders raw HTML from the model', () => {
    const w = mount(MarkdownView, {
      props: { source: 'Hello <script>alert(1)</script> <img src=x onerror=alert(1)> **bold** <a href="javascript:x">x</a>' },
    })
    expect(w.find('script').exists()).toBe(false)
    expect(w.find('img').exists()).toBe(false)
    expect(w.findAll('a')).toHaveLength(0)
    expect(w.text()).toContain('<script>alert(1)</script>')
    expect(w.html()).toContain('&lt;script&gt;')
    expect(w.find('strong').text()).toBe('bold')
  })

  it('opens external links in a new tab with noopener and renders tables', () => {
    const w = mount(MarkdownView, { props: { source: 'Visit [site](https://studiolab.id)\n\n| a | b |\n|---|---|\n| 1 | 2 |' } })
    const a = w.find('a')
    expect(a.attributes('href')).toBe('https://studiolab.id')
    expect(a.attributes('target')).toBe('_blank')
    expect(a.attributes('rel')).toContain('noopener')
    expect(w.findAll('td').map((c) => c.text())).toEqual(['1', '2'])
  })
})
