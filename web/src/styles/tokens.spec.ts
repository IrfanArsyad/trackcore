import { describe, expect, it } from 'vitest'
import css from './tokens.css?raw'

/**
 * Guards the WCAG 2.1 AA promises documented in tokens.css: every text token
 * against the surfaces and tints it is used on, in light and dark themes.
 */

type Vars = Record<string, string>

function blocks(src: string): { selector: string; vars: Vars }[] {
  const out: { selector: string; vars: Vars }[] = []
  const clean = src.replace(/\/\*[\s\S]*?\*\//g, '')
  const re = /([^{}]+)\{([^{}]*)\}/g
  let m: RegExpExecArray | null
  while ((m = re.exec(clean))) {
    const vars: Vars = {}
    for (const d of m[2].split(';')) {
      const i = d.indexOf(':')
      if (i < 0) continue
      const k = d.slice(0, i).trim()
      if (k.startsWith('--')) vars[k] = d.slice(i + 1).trim()
    }
    out.push({ selector: m[1].trim(), vars })
  }
  return out
}

function theme(name: 'light' | 'dark'): Vars {
  const vars: Vars = {}
  for (const b of blocks(css)) {
    const sels = b.selector.split(',').map((s) => s.trim())
    const applies = sels.some((s) => s === ':root' || s === `:root[data-theme='${name}']`)
    if (applies) Object.assign(vars, b.vars)
  }
  return vars
}

function resolve(vars: Vars, name: string, depth = 0): string {
  const v = vars[name]
  if (v === undefined) throw new Error(`undefined token ${name}`)
  const m = v.match(/^var\((--[\w-]+)\)$/)
  if (m) {
    if (depth > 10) throw new Error(`cycle at ${name}`)
    return resolve(vars, m[1], depth + 1)
  }
  return v
}

function luminance(hex: string): number {
  const h = hex.replace('#', '')
  const c = [0, 2, 4]
    .map((i) => parseInt(h.slice(i, i + 2), 16) / 255)
    .map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]
}

function contrast(a: string, b: string): number {
  const x = luminance(a)
  const y = luminance(b)
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

const TONES = ['moving', 'idle', 'stationary', 'alarm', 'info', 'success', 'danger', 'warning', 'violet', 'neutral'] as const
const textOf = (t: string) => (t === 'info' || t === 'success' || t === 'danger' ? `--tc-${t}` : t === 'warning' ? '--tc-warning-text' : `--tc-${t}-text`)

describe.each(['light', 'dark'] as const)('%s theme tokens', (name) => {
  const vars = theme(name)
  const c = (fg: string, bg: string) => contrast(resolve(vars, fg), bg.startsWith('#') ? bg : resolve(vars, bg))

  it('body and muted text pass AA on every neutral surface', () => {
    for (const bg of ['--tc-bg', '--tc-surface', '--tc-surface-muted', '--tc-surface-raised', '--tc-bg-hover']) {
      expect(c('--tc-text', bg), `text on ${bg}`).toBeGreaterThanOrEqual(7)
      expect(c('--tc-text-muted', bg), `muted on ${bg}`).toBeGreaterThanOrEqual(4.5)
    }
  })

  it.each(TONES)('%s text passes AA on its tint and on the surface', (tone) => {
    const soft = tone === 'warning' ? '--tc-warning-soft' : `--tc-${tone}-soft`
    expect(c(textOf(tone), soft), `${tone} text on soft`).toBeGreaterThanOrEqual(4.5)
    expect(c(textOf(tone), '--tc-surface'), `${tone} text on surface`).toBeGreaterThanOrEqual(4.5)
    expect(c(textOf(tone), '--tc-bg'), `${tone} text on app background`).toBeGreaterThanOrEqual(4.5)
  })

  it('brand fill carries dark text; brand text passes on surface and tint', () => {
    expect(c('--tc-on-primary', '--tc-primary')).toBeGreaterThanOrEqual(4.5)
    expect(c('--tc-on-primary', '--tc-primary-hover')).toBeGreaterThanOrEqual(4.5)
    expect(c('--tc-on-primary', '--tc-primary-active')).toBeGreaterThanOrEqual(4.5)
    expect(c('--tc-primary-text', '--tc-surface')).toBeGreaterThanOrEqual(4.5)
    expect(c('--tc-primary-text', '--tc-primary-soft')).toBeGreaterThanOrEqual(4.5)
    expect(c('--tc-text', '--tc-primary-soft')).toBeGreaterThanOrEqual(7)
  })

  it('white text passes AA on solid danger / info / violet fills', () => {
    for (const solid of ['--tc-danger-solid', '--tc-danger-solid-hover', '--tc-info-solid', '--tc-violet']) {
      expect(c(solid, '#ffffff'), solid).toBeGreaterThanOrEqual(4.5)
    }
  })

  it('status markers and the switch track reach 3:1 non-text contrast', () => {
    expect(c('--tc-moving', '--tc-surface')).toBeGreaterThanOrEqual(3)
    expect(c('--tc-alarm', '--tc-surface')).toBeGreaterThanOrEqual(3)
    expect(c('--tc-primary-strong', '--tc-surface')).toBeGreaterThanOrEqual(3)
    expect(c('--tc-focus', '--tc-surface')).toBeGreaterThanOrEqual(3)
  })
})
