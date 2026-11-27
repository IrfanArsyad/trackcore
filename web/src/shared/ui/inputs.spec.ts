import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { i18n } from '@/shared/i18n'
import DateTimeInput from './DateTimeInput.vue'
import FileInput from './FileInput.vue'
import TextField from './TextField.vue'

afterEach(() => {
  i18n.global.locale.value = 'en'
  document.body.innerHTML = ''
})

describe('DateTimeInput', () => {
  it('shows the value in the app language, not the browser locale', async () => {
    i18n.global.locale.value = 'id'
    const w = mount(DateTimeInput, { props: { modelValue: '2026-11-26T08:05', type: 'datetime-local' } })
    const text = w.get('input[type="text"]')
    expect((text.element as HTMLInputElement).value).toBe('26/11/2026 08.05')
    expect(text.attributes('lang')).toBe('id-ID')
    expect(text.attributes('placeholder')).toBe('hh/bb/tttt jj.mm')
    expect(w.get('[data-testid="date-picker-button"]').attributes('aria-label')).toBe('Buka kalender')
    i18n.global.locale.value = 'en'
    await w.vm.$nextTick()
    expect((text.element as HTMLInputElement).value).toBe('26/11/2026 08:05')
  })

  it('emits the native wire format for localized and ISO input; flags invalid text', async () => {
    const w = mount(DateTimeInput, {
      props: { modelValue: '', type: 'datetime-local' as const, 'onUpdate:modelValue': (v: string | null | undefined) => w.setProps({ modelValue: v }) },
    })
    const text = w.get('input[type="text"]')
    await text.setValue('01/02/2026 13:30')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['2026-02-01T13:30'])
    await text.setValue('2026-11-26T08:00')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['2026-11-26T08:00'])
    const count = w.emitted('update:modelValue')?.length
    await text.setValue('99/99/2026')
    await text.trigger('blur')
    expect(w.emitted('update:modelValue')?.length).toBe(count)
    expect(text.attributes('aria-invalid')).toBe('true')
    await text.setValue('')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([''])
    expect(text.attributes('aria-invalid')).toBeUndefined()
  })

  it('opens the native picker from the button and accepts its value', async () => {
    const w = mount(DateTimeInput, { props: { modelValue: '', type: 'date' }, attachTo: document.body })
    const native = w.get('input[type="date"]')
    const picker = vi.fn()
    ;(native.element as HTMLInputElement & { showPicker: () => void }).showPicker = picker
    await w.get('[data-testid="date-picker-button"]').trigger('click')
    expect(picker).toHaveBeenCalled()
    await native.setValue('2026-05-17')
    await native.trigger('change')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['2026-05-17'])
    expect((w.get('input[type="text"]').element as HTMLInputElement).value).toBe('17/05/2026')
    expect(native.attributes('tabindex')).toBe('-1')
  })

  it('is used by TextField for date/time types with the label association intact', async () => {
    const w = mount(TextField, { props: { modelValue: '07:30', type: 'time', label: 'Start' } })
    const input = w.get('input[type="text"]')
    expect(w.get('label').attributes('for')).toBe(input.attributes('id'))
    expect((input.element as HTMLInputElement).value).toBe('07:30')
    await input.setValue('8:15')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['08:15'])
  })
})

describe('FileInput', () => {
  it('shows a localized button and the chosen file name; listeners reach the native input', async () => {
    i18n.global.locale.value = 'id'
    const onChange = vi.fn()
    const w = mount(FileInput, { props: { accept: '.csv' }, attrs: { id: 'f1', onChange } })
    expect(w.text()).toContain('Pilih berkas')
    expect(w.text()).toContain('Belum ada berkas')
    const native = w.get('input[type="file"]')
    expect(native.attributes('id')).toBe('f1')
    expect(native.attributes('accept')).toBe('.csv')
    const file = new File(['a,b'], 'devices.csv', { type: 'text/csv' })
    Object.defineProperty(native.element, 'files', { value: [file], configurable: true })
    await native.trigger('change')
    expect(onChange).toHaveBeenCalledOnce()
    expect(w.emitted('files')?.[0]).toEqual([[file]])
    expect(w.get('[data-testid="file-input-name"]').text()).toBe('devices.csv')
  })

  it('opens the native dialog from the styled button and respects disabled', async () => {
    const w = mount(FileInput, { attachTo: document.body })
    const native = w.get('input[type="file"]').element as HTMLInputElement
    const click = vi.spyOn(native, 'click')
    await w.get('[data-testid="file-input-button"]').trigger('click')
    expect(click).toHaveBeenCalledOnce()
    expect(w.text()).toContain('Choose file')
    await w.setProps({ disabled: true })
    await w.get('[data-testid="file-input-button"]').trigger('click')
    expect(click).toHaveBeenCalledOnce()
    expect(native.disabled).toBe(true)
  })
})
