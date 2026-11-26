import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import StatusText from './StatusText.vue'

describe('StatusText', () => {
  it('renders translated text with a tone', () => {
    const w = mount(StatusText, { props: { status: 'running' } })
    expect(w.text()).toBe('Running')
    expect(w.attributes('data-tone')).toBe('ok')
    expect(w.find('svg').attributes('aria-hidden')).toBe('true')
  })
  it('maps snake_case statuses and humanizes unknown ones', () => {
    expect(mount(StatusText, { props: { status: 'not_ready' } }).text()).toBe('Not ready')
    expect(mount(StatusText, { props: { status: 'warmingUp' } }).text()).toBe('Warming up')
  })
  it('respects an explicit tone', () => {
    expect(mount(StatusText, { props: { status: 'x', tone: 'bad' } }).attributes('data-tone')).toBe('bad')
  })
})
