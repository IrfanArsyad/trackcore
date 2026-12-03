import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { i18n } from '@/shared/i18n'
import { flushPromises } from '@vue/test-utils'
import FormRenderer from './FormRenderer.vue'
import FormDialog from './FormDialog.vue'
import type { FieldDef } from './types'

const fields: FieldDef[] = [
  {
    key: 'uniqueId',
    label: 'Identifier',
    type: 'text',
    status: (v) => (v === 'ok' ? { tone: 'success', text: 'looks good' } : v ? { tone: 'warning', text: 'check it' } : undefined),
  },
]

describe('FormRenderer field status', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('shows live status with its tone and hides it behind an error', async () => {
    const w = mount(FormRenderer, { props: { modelValue: { uniqueId: '' }, fields }, global: { plugins: [i18n] } })
    const status = () => w.get('[data-testid="field-status-uniqueId"]')
    expect(status().text()).toBe('')

    await w.setProps({ modelValue: { uniqueId: 'ok' } })
    expect(status().text()).toBe('looks good')
    expect(status().classes()).toContain('text-success')

    await w.setProps({ modelValue: { uniqueId: 'x' } })
    expect(status().text()).toBe('check it')
    expect(status().classes()).toContain('text-warning')

    await w.setProps({ errors: { uniqueId: 'required' } })
    expect(status().text()).toBe('')
  })

  it('forwards field slots from FormDialog to the field', async () => {
    const w = mount(FormDialog, {
      props: { open: false, title: 'T', fields, initial: { uniqueId: 'abc' }, submit: async () => undefined },
      slots: { 'field-uniqueId': '<template #field-uniqueId="{ value }"><p data-testid="below">below:{{ value }}</p></template>' },
      attachTo: document.body,
      global: { plugins: [i18n] },
    })
    await w.setProps({ open: true })
    await flushPromises()
    const el = document.body.querySelector('[data-testid="below"]')
    expect(el?.textContent).toBe('below:abc')
    // rendered inside the field's cell, right after its status line
    expect(el?.previousElementSibling?.getAttribute('data-testid')).toBe('field-status-uniqueId')
    w.unmount()
  })
})
