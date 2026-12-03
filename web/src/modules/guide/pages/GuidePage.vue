<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import SearchInput from '@/shared/ui/SearchInput.vue'
import { INDEX_SLUG, chapters, guidePath, neighbours, renderChapter, search, tableOfContents } from '../manual'

/** In-app reader for the user manual (docs/manual), with full-text search. */
const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()

const toc = tableOfContents()
const slug = computed(() => (typeof route.params.slug === 'string' && route.params.slug) || INDEX_SLUG)
const chapter = computed(() => chapters.get(slug.value))
const rendered = computed(() => renderChapter(slug.value))
const nb = computed(() => neighbours(slug.value))
const pageHeadings = computed(() => (rendered.value?.headings ?? []).filter((h) => h.depth === 2))

const query = ref(typeof route.query.q === 'string' ? route.query.q : '')
const hits = computed(() => search(query.value))
const article = ref<HTMLElement | null>(null)

function to(s: string) {
  return guidePath(s)
}

function open(s: string, withQuery = false) {
  void router.push({ path: guidePath(s), query: withQuery && query.value.trim() ? { q: query.value.trim() } : {} })
}

/** Chapter links inside the rendered Markdown navigate in the SPA. */
function onArticleClick(e: MouseEvent) {
  const a = (e.target as HTMLElement | null)?.closest('a')
  if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || a.target === '_blank') return
  const href = a.getAttribute('href') ?? ''
  if (!href.startsWith('/guide')) return
  e.preventDefault()
  void router.push(href)
}

/** Wraps every occurrence of `q` in the article in <mark> and returns the first one. */
function highlight(root: HTMLElement, q: string): HTMLElement | null {
  // same chapter, new query: v-html is not re-rendered, so drop earlier marks first
  for (const m of root.querySelectorAll('mark.tc-manual-mark')) m.replaceWith(document.createTextNode(m.textContent ?? ''))
  root.normalize()
  const needle = q.trim().toLowerCase()
  if (needle.length < 2) return null
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  const nodes: Text[] = []
  for (let n = walker.nextNode(); n; n = walker.nextNode()) if ((n.nodeValue ?? '').toLowerCase().includes(needle)) nodes.push(n as Text)
  let first: HTMLElement | null = null
  for (const node of nodes) {
    const text = node.nodeValue ?? ''
    const lower = text.toLowerCase()
    const frag = document.createDocumentFragment()
    let pos = 0
    for (let i = lower.indexOf(needle); i >= 0; i = lower.indexOf(needle, pos)) {
      frag.append(text.slice(pos, i))
      const mark = document.createElement('mark')
      mark.className = 'tc-manual-mark'
      mark.textContent = text.slice(i, i + needle.length)
      frag.append(mark)
      first ??= mark
      pos = i + needle.length
    }
    frag.append(text.slice(pos))
    node.replaceWith(frag)
  }
  return first
}

async function afterRender() {
  await nextTick()
  const root = article.value
  if (!root) return
  const q = typeof route.query.q === 'string' ? route.query.q : ''
  const mark = highlight(root, q)
  const id = route.hash ? decodeURIComponent(route.hash.slice(1)) : ''
  const target = (id && document.getElementById(id)) || mark
  if (target) target.scrollIntoView({ block: id ? 'start' : 'center' })
  else root.closest('.tc-scroll')?.scrollTo({ top: 0 })
}

watch(() => route.fullPath, afterRender)
onMounted(afterRender)

const selectValue = computed({
  get: () => slug.value,
  set: (v: string) => open(v),
})
</script>

<template>
  <div class="flex flex-col gap-5 lg:flex-row lg:gap-8" data-testid="guide">
    <aside class="shrink-0 lg:sticky lg:top-0 lg:w-64 lg:self-start" :aria-label="t('guide.chapters')">
      <SearchInput v-model="query" :label="t('guide.search')" :placeholder="`${t('guide.search')}…`" data-testid="guide-search" />

      <div v-if="query.trim().length >= 2" class="mt-3 lg:max-h-[calc(100vh-11rem)] lg:overflow-y-auto" data-testid="guide-results">
        <p class="px-1 pb-2 text-[12px] text-muted" role="status">
          {{ hits.length ? t('guide.results', hits.length) : t('guide.noResults', { q: query.trim() }) }}
        </p>
        <ul class="space-y-1">
          <li v-for="h in hits" :key="h.slug">
            <button
              type="button"
              class="w-full rounded-md px-2.5 py-2 text-left transition-colors hover:bg-bg-hover"
              :class="h.slug === slug ? 'bg-primary-soft' : ''"
              @click="open(h.slug, true)"
            >
              <span class="block text-[13px] font-medium text-fg">{{ h.title }}</span>
              <span v-if="h.count" class="block text-[11px] text-muted">{{ t('guide.matches', h.count) }}</span>
              <span v-if="h.snippet" class="mt-0.5 line-clamp-2 block text-[12px] text-muted">{{ h.snippet }}</span>
            </button>
          </li>
        </ul>
      </div>

      <template v-else>
        <label class="sr-only" for="guide-select">{{ t('guide.chapters') }}</label>
        <select id="guide-select" v-model="selectValue" class="tc-input mt-3 lg:hidden">
          <option :value="INDEX_SLUG">{{ t('guide.contents') }}</option>
          <optgroup v-for="g in toc" :key="g.title" :label="g.title">
            <option v-for="s in g.slugs" :key="s" :value="s">{{ chapters.get(s)?.title }}</option>
          </optgroup>
        </select>
        <nav class="mt-3 hidden lg:block lg:max-h-[calc(100vh-11rem)] lg:overflow-y-auto" :aria-label="t('guide.chapters')" data-testid="guide-toc">
          <RouterLink
            :to="to(INDEX_SLUG)"
            class="block rounded-md px-2.5 py-1.5 text-[13px] font-medium transition-colors"
            :class="slug === INDEX_SLUG ? 'bg-primary-soft font-semibold text-primary-text' : 'text-muted hover:bg-bg-hover hover:text-fg'"
            :aria-current="slug === INDEX_SLUG ? 'page' : undefined"
            >{{ t('guide.contents') }}</RouterLink
          >
          <div v-for="g in toc" :key="g.title" class="mt-4">
            <p class="px-2.5 pb-1 text-[11px] font-medium tracking-wide text-muted uppercase">{{ g.title }}</p>
            <ul class="space-y-0.5">
              <li v-for="s in g.slugs" :key="s">
                <RouterLink
                  :to="to(s)"
                  class="block rounded-md px-2.5 py-1.5 text-[13px] leading-snug transition-colors"
                  :class="slug === s ? 'bg-primary-soft font-semibold text-primary-text' : 'text-muted hover:bg-bg-hover hover:text-fg'"
                  :aria-current="slug === s ? 'page' : undefined"
                  >{{ chapters.get(s)?.title }}</RouterLink
                >
              </li>
            </ul>
          </div>
        </nav>
      </template>
    </aside>

    <div class="min-w-0 flex-1">
      <p v-if="locale !== 'id'" class="mb-4 rounded-md border border-border bg-surface-muted px-3 py-2 text-[13px] text-muted">{{ t('guide.languageNote') }}</p>

      <template v-if="rendered && chapter">
        <!-- eslint-disable-next-line vue/no-v-html -- Markdown from docs/manual bundled at build time; raw HTML is escaped (manual.ts) -->
        <article ref="article" :key="slug" class="tc-manual" data-testid="guide-article" @click="onArticleClick" v-html="rendered.html" />

        <nav class="mt-10 grid gap-3 border-t border-border pt-5 sm:grid-cols-2" :aria-label="t('guide.chapters')">
          <RouterLink v-if="nb.prev" :to="to(nb.prev.slug)" class="group rounded-lg border border-border px-4 py-3 transition-colors hover:border-border-hover hover:bg-surface-muted">
            <span class="flex items-center gap-1 text-[12px] text-muted"><ChevronLeft class="size-3.5" aria-hidden="true" />{{ t('guide.prev') }}</span>
            <span class="mt-0.5 block text-[13px] font-medium text-fg">{{ nb.prev.slug === INDEX_SLUG ? t('guide.contents') : nb.prev.title }}</span>
          </RouterLink>
          <span v-else />
          <RouterLink v-if="nb.next" :to="to(nb.next.slug)" class="group rounded-lg border border-border px-4 py-3 text-right transition-colors hover:border-border-hover hover:bg-surface-muted">
            <span class="flex items-center justify-end gap-1 text-[12px] text-muted">{{ t('guide.next') }}<ChevronRight class="size-3.5" aria-hidden="true" /></span>
            <span class="mt-0.5 block text-[13px] font-medium text-fg">{{ nb.next.title }}</span>
          </RouterLink>
        </nav>
      </template>

      <div v-else class="py-16 text-center" data-testid="guide-not-found">
        <p class="text-[14px] text-fg">{{ t('guide.notFound') }}</p>
        <RouterLink :to="to(INDEX_SLUG)" class="mt-3 inline-block text-[13px] font-medium text-primary-text hover:underline">{{ t('guide.backToContents') }}</RouterLink>
      </div>
    </div>

    <aside v-if="pageHeadings.length > 2" class="hidden shrink-0 xl:sticky xl:top-0 xl:block xl:w-52 xl:self-start" :aria-label="t('guide.onThisPage')">
      <p class="pb-2 text-[11px] font-medium tracking-wide text-muted uppercase">{{ t('guide.onThisPage') }}</p>
      <ul class="max-h-[calc(100vh-9rem)] space-y-1 overflow-y-auto border-l border-border">
        <li v-for="h in pageHeadings" :key="h.id">
          <RouterLink :to="{ path: to(slug), hash: `#${h.id}` }" class="-ml-px block border-l border-transparent py-0.5 pl-3 text-[12px] leading-snug text-muted hover:border-border-hover hover:text-fg">{{ h.text }}</RouterLink>
        </li>
      </ul>
    </aside>
  </div>
</template>

<style>
/* Typography for the rendered manual (design tokens only). */
.tc-manual {
  max-width: 52rem;
  font-size: 14px;
  line-height: 1.7;
  color: var(--color-fg);
}
.tc-manual > :first-child {
  margin-top: 0;
}
.tc-manual h1 {
  font-size: 1.6rem;
  line-height: 1.25;
  font-weight: 650;
  margin: 0 0 1rem;
  letter-spacing: -0.01em;
}
.tc-manual h2 {
  font-size: 1.2rem;
  line-height: 1.35;
  font-weight: 650;
  margin: 2.25rem 0 0.75rem;
  padding-top: 1rem;
  border-top: 1px solid var(--color-border);
  scroll-margin-top: 1rem;
}
.tc-manual h3 {
  font-size: 1.02rem;
  font-weight: 600;
  margin: 1.75rem 0 0.5rem;
  scroll-margin-top: 1rem;
}
.tc-manual h4 {
  font-size: 0.93rem;
  font-weight: 600;
  margin: 1.25rem 0 0.4rem;
  scroll-margin-top: 1rem;
}
.tc-manual p,
.tc-manual ul,
.tc-manual ol,
.tc-manual pre,
.tc-manual blockquote,
.tc-manual .tc-manual-table {
  margin: 0.75rem 0;
}
.tc-manual ul {
  list-style: disc;
  padding-left: 1.4rem;
}
.tc-manual ol {
  list-style: decimal;
  padding-left: 1.5rem;
}
.tc-manual li + li {
  margin-top: 0.25rem;
}
.tc-manual li > ul,
.tc-manual li > ol {
  margin: 0.25rem 0;
}
.tc-manual a {
  color: var(--color-primary-text);
  text-decoration: underline;
  text-underline-offset: 2px;
}
.tc-manual strong {
  font-weight: 600;
}
.tc-manual em {
  color: var(--color-muted);
}
.tc-manual code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 0.86em;
  background: var(--color-surface-muted);
  border: 1px solid var(--color-border);
  border-radius: 4px;
  padding: 0.05em 0.35em;
  overflow-wrap: anywhere;
}
.tc-manual pre {
  background: var(--color-surface-muted);
  border: 1px solid var(--color-border);
  border-radius: 8px;
  padding: 0.75rem 1rem;
  overflow-x: auto;
  line-height: 1.55;
}
.tc-manual pre code {
  background: none;
  border: 0;
  padding: 0;
  font-size: 12.5px;
  overflow-wrap: normal;
}
.tc-manual blockquote {
  border-left: 3px solid var(--color-primary-border);
  background: var(--color-surface-muted);
  border-radius: 0 6px 6px 0;
  padding: 0.6rem 0.9rem;
}
.tc-manual blockquote > :first-child {
  margin-top: 0;
}
.tc-manual blockquote > :last-child {
  margin-bottom: 0;
}
.tc-manual hr {
  border: 0;
  border-top: 1px solid var(--color-border);
  margin: 2rem 0;
}
.tc-manual .tc-manual-table {
  overflow-x: auto;
  border: 1px solid var(--color-border);
  border-radius: 8px;
}
.tc-manual table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
  line-height: 1.5;
}
.tc-manual th {
  text-align: left;
  font-weight: 600;
  background: var(--color-surface-muted);
}
.tc-manual th,
.tc-manual td {
  padding: 0.45rem 0.75rem;
  border-bottom: 1px solid var(--color-border);
  vertical-align: top;
}
.tc-manual tr:last-child td {
  border-bottom: 0;
}
.tc-manual .tc-manual-figure {
  display: block;
  text-decoration: none;
}
.tc-manual img {
  display: block;
  max-width: 100%;
  height: auto;
  border: 1px solid var(--color-border);
  border-radius: 8px;
  box-shadow: var(--tc-shadow-xs);
}
.tc-manual p:has(> .tc-manual-figure) + p > em:only-child {
  display: block;
  margin-top: -0.25rem;
  font-size: 12.5px;
}
.tc-manual .tc-manual-missing {
  color: var(--color-muted);
  font-style: italic;
}
.tc-manual .tc-manual-mark {
  background: var(--color-primary-soft);
  color: inherit;
  border-radius: 2px;
  outline: 1px solid var(--color-primary-border);
}
</style>
