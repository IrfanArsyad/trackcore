import { computed, defineComponent, h, type VNode, type VNodeChild } from 'vue'
import { useRouter } from 'vue-router'
import { parseMarkdown, type Block, type Inline } from './markdown'

/**
 * Renders the safe Markdown AST with render functions. Text nodes are always
 * created as text (Vue escapes them), so model output can never inject HTML.
 */
export default defineComponent({
  name: 'MarkdownView',
  props: { source: { type: String, required: true } },
  setup(props) {
    const router = (() => {
      try {
        return useRouter()
      } catch {
        return null
      }
    })()
    const blocks = computed(() => parseMarkdown(props.source))

    /** Visible character count of an inline run (short cells stay on one line). */
    function textLen(nodes: Inline[]): number {
      return nodes.reduce((n, x) => n + ('v' in x ? x.v.length : 'c' in x ? textLen(x.c) : 0), 0)
    }

    function inline(nodes: Inline[]): VNodeChild[] {
      return nodes.map((n): VNodeChild => {
        switch (n.t) {
          case 'text':
            return n.v
          case 'br':
            return h('br')
          case 'code':
            return h(
              'code',
              {
                class: 'rounded border border-border bg-surface-muted px-1 py-px font-mono text-[12px]',
              },
              n.v,
            )
          case 'strong':
            return h('strong', { class: 'font-semibold' }, inline(n.c))
          case 'em':
            return h('em', inline(n.c))
          case 'del':
            return h('del', inline(n.c))
          case 'link':
            if (n.internal)
              return h(
                'a',
                {
                  href: n.href,
                  class: 'tc-link',
                  onClick: (e: MouseEvent) => {
                    if (!router || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
                    e.preventDefault()
                    void router.push(n.href)
                  },
                },
                inline(n.c),
              )
            return h(
              'a',
              {
                href: n.href,
                class: 'tc-link',
                target: '_blank',
                rel: 'noopener noreferrer nofollow',
              },
              inline(n.c),
            )
        }
      })
    }

    function block(b: Block, key: number): VNode {
      switch (b.t) {
        case 'p':
          return h('p', { key }, inline(b.c))
        case 'h': {
          const size = b.level <= 2 ? 'text-[15px]' : 'text-[14px]'
          // headings inside an answer are visual only; the panel owns the document outline
          return h(
            'p',
            {
              key,
              class: `${size} font-semibold`,
              role: 'heading',
              'aria-level': Math.min(6, b.level + 2),
            },
            inline(b.c),
          )
        }
        case 'pre':
          return h(
            'pre',
            {
              key,
              class: 'tc-scroll overflow-x-auto rounded-md border border-border bg-surface-muted p-3 font-mono text-[12px] leading-relaxed',
              'data-lang': b.lang || undefined,
            },
            h('code', b.v),
          )
        case 'ul':
          return h(
            'ul',
            { key, class: 'list-disc space-y-1 pl-5 marker:text-subtle' },
            b.items.map((it, i) => h('li', { key: i }, listItem(it))),
          )
        case 'ol':
          return h(
            'ol',
            {
              key,
              class: 'list-decimal space-y-1 pl-5 marker:text-muted',
              start: b.start !== 1 ? b.start : undefined,
            },
            b.items.map((it, i) => h('li', { key: i }, listItem(it))),
          )
        case 'quote':
          return h(
            'blockquote',
            {
              key,
              class: 'space-y-2 border-l-2 border-border-strong pl-3 text-muted',
            },
            b.c.map(block),
          )
        case 'hr':
          return h('hr', { key, class: 'border-border' })
        case 'table':
          return h(
            'div',
            {
              key,
              class: 'tc-scroll overflow-x-auto rounded-md border border-border',
            },
            [
              h(
                'table',
                {
                  class: 'w-full border-separate border-spacing-0 text-[12px]',
                },
                [
                  h(
                    'thead',
                    h(
                      'tr',
                      b.head.map((c, i) =>
                        h(
                          'th',
                          {
                            key: i,
                            scope: 'col',
                            class: ['border-b border-border bg-surface-muted px-2.5 py-1.5 font-medium whitespace-nowrap text-muted', alignCls(b.align[i])],
                          },
                          inline(c),
                        ),
                      ),
                    ),
                  ),
                  h(
                    'tbody',
                    b.rows.map((r, ri) =>
                      h(
                        'tr',
                        { key: ri },
                        r.map((c, ci) =>
                          h(
                            'td',
                            {
                              key: ci,
                              class: ['border-b border-border px-2.5 py-1.5 align-top [tr:last-child>&]:border-b-0', textLen(c) <= 28 ? 'whitespace-nowrap' : 'min-w-48', alignCls(b.align[ci])],
                            },
                            inline(c),
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ],
          )
      }
    }

    function alignCls(a: string | null) {
      return a === 'right' ? 'text-right tabular-nums' : a === 'center' ? 'text-center' : 'text-left'
    }

    function listItem(it: Block[]): VNodeChild[] {
      // tight items render their paragraph inline
      if (it.length === 1 && it[0].t === 'p') return inline(it[0].c)
      return it.map(block)
    }

    return () =>
      h(
        'div',
        {
          class: 'tc-md space-y-2.5 text-[13.5px] leading-relaxed break-words',
        },
        blocks.value.map(block),
      )
  },
})
