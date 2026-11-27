import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import MotionBadge from './MotionBadge.vue'
import ConnectionBadge from './ConnectionBadge.vue'
import DataTable from './DataTable.vue'
import States from './States.vue'
import BottomSheet from './BottomSheet.vue'
import AttributesEditor from './AttributesEditor.vue'
import TextField from './TextField.vue'
import SplitPane from './SplitPane.vue'
import ConfirmHost from './ConfirmHost.vue'
import FormDialog from '@/shared/crud/FormDialog.vue'
import { ApiError } from '@/shared/api/client'
import { confirm } from '@/shared/composables/confirm'
import { resolveSnap, snapHeights, stepSnap, type SheetSnap } from './sheet'
import { validateForm, type FieldDef } from '@/shared/crud/types'

afterEach(() => {
  document.body.innerHTML = ''
})

describe('status indicators', () => {
  it('render motion with icon and text, never colour alone', () => {
    const w = mount(MotionBadge, { props: { motion: 'idle' } })
    expect(w.text()).toContain('Idle')
    expect(w.find('svg').exists()).toBe(true)
    expect(mount(MotionBadge, { props: { motion: null } }).text()).toContain('No position')
    expect(mount(MotionBadge, { props: { motion: 'moving', alarm: 'sos' } }).text()).toContain('Alarm: SOS')
    const stale = mount(MotionBadge, { props: { motion: null, stale: true } })
    expect(stale.text()).toContain('Outdated')
    expect(stale.attributes('data-stale')).toBe('true')
    expect(stale.attributes('title')).toContain('last known')
    expect(stale.find('svg').exists()).toBe(true)
  })
  it('render connection status separately with accessible text when icon-only', () => {
    const w = mount(ConnectionBadge, { props: { status: 'offline', iconOnly: true } })
    expect(w.find('.sr-only').text()).toBe('Connection: Offline')
    expect(w.attributes('data-status')).toBe('offline')
    expect(mount(ConnectionBadge, { props: { status: 'online' } }).text()).toBe('Online')
  })
})

describe('DataTable', () => {
  const columns = [
    { key: 'name', label: 'Name', sortable: true },
    { key: 'speed', label: 'Speed', sortable: true, align: 'right' as const },
  ]
  const rows = [
    { id: 'a', name: 'Bravo', speed: 3 },
    { id: 'b', name: 'alpha', speed: 10 },
    { id: 'c', name: 'Charlie', speed: 1 },
  ]

  it('sorts by column with aria-sort and cycles back to unsorted', async () => {
    const w = mount(DataTable, { props: { columns, rows, caption: 'Devices' } })
    const names = () => w.findAll('tbody tr').map((r) => r.findAll('td')[0].text())
    expect(names()).toEqual(['Bravo', 'alpha', 'Charlie'])
    const sortBtn = w.findAll('th button')[0]
    await sortBtn.trigger('click')
    expect(names()).toEqual(['alpha', 'Bravo', 'Charlie'])
    expect(w.findAll('th')[0].attributes('aria-sort')).toBe('ascending')
    await sortBtn.trigger('click')
    expect(names()).toEqual(['Charlie', 'Bravo', 'alpha'])
    expect(w.findAll('th')[0].attributes('aria-sort')).toBe('descending')
    await sortBtn.trigger('click')
    expect(w.findAll('th')[0].attributes('aria-sort')).toBe('none')
    expect(w.find('caption').text()).toBe('Devices')
  })

  it('activates rows with Enter when clickable', async () => {
    const w = mount(DataTable, { props: { columns, rows, caption: 'x', clickable: true } })
    const tr = w.findAll('tbody tr')[1]
    expect(tr.attributes('tabindex')).toBe('0')
    await tr.trigger('keydown', { key: 'Enter' })
    expect(w.emitted('rowClick')?.[0]).toEqual([rows[1]])
  })

  it('shows loading, empty and error states with retry and request id', async () => {
    expect(mount(DataTable, { props: { columns, rows: [], caption: 'x', loading: true } }).find('[role="status"]').exists()).toBe(true)
    expect(mount(DataTable, { props: { columns, rows: [], caption: 'x' } }).find('[data-testid="state-empty"]').exists()).toBe(true)
    const w = mount(DataTable, { props: { columns, rows: [], caption: 'x', error: new ApiError(500, 'internal', 'boom', 'req-9') } })
    expect(w.find('[data-testid="state-error"]').text()).toContain('req-9')
    await w.find('[data-testid="state-error"] button').trigger('click')
    expect(w.emitted('retry')).toHaveLength(1)
  })

  it('shows a permission-denied state for 403 errors without retry', () => {
    const w = mount(States, { props: { error: new ApiError(403, 'forbidden', 'no') } })
    expect(w.text()).toContain('Access denied')
    expect(w.find('button').exists()).toBe(false)
  })

  it('formats booleans and missing values', () => {
    const w = mount(DataTable, { props: { columns: [{ key: 'flag', label: 'F' }, { key: 'none', label: 'N' }], rows: [{ id: 1, flag: true, none: null }], caption: 'x' } })
    expect(w.findAll('td').map((c) => c.text())).toEqual(['Yes', '–'])
  })
})

describe('form controls', () => {
  it('wires label, hint and error to the input', () => {
    const w = mount(TextField, { props: { label: 'Name', hint: 'Shown on the map', error: 'Required', modelValue: '' } })
    const input = w.find('input')
    const id = input.attributes('id')
    expect(w.find('label').attributes('for')).toBe(id)
    expect(input.attributes('aria-invalid')).toBe('true')
    expect(input.attributes('aria-describedby')).toContain(`${id}-error`)
    expect(w.find('[role="alert"]').text()).toBe('Required')
  })

  it('emits numbers for number inputs', async () => {
    const w = mount(TextField, { props: { label: 'N', type: 'number', modelValue: null } })
    await w.find('input').setValue('42')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([42])
  })

  it('edits typed attributes and rejects duplicates', async () => {
    const w = mount(AttributesEditor, { props: { modelValue: { speedLimit: 20, note: 'x' } } })
    const inputs = w.findAll('input')
    expect(inputs).toHaveLength(4)
    await w.findAll('button').find((b) => b.text().includes('Add attribute'))!.trigger('click')
    const keyInputs = w.findAll('input[placeholder="attribute"]')
    await keyInputs[keyInputs.length - 1].setValue('note')
    expect(w.text()).toContain('Duplicate key')
    expect(w.emitted('valid')?.at(-1)).toEqual([false])
    await keyInputs[keyInputs.length - 1].setValue('enabled')
    const selects = w.findAll('select')
    await selects[selects.length - 1].setValue('number')
    const values = w.findAll('input[placeholder="value"]')
    await values[values.length - 1].setValue('7')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([{ speedLimit: 20, note: 'x', enabled: 7 }])
  })

  it('validates required, email, number bounds and JSON', () => {
    const fields: FieldDef[] = [
      { key: 'name', label: 'Name', type: 'text', required: true },
      { key: 'email', label: 'E', type: 'email' },
      { key: 'n', label: 'N', type: 'number', min: 1, max: 5 },
      { key: 'j', label: 'J', type: 'json' },
      { key: 'hidden', label: 'H', type: 'text', required: true, visible: () => false },
    ]
    const t = (k: string) => k
    expect(validateForm(fields, { name: '', email: 'bad', n: 9, j: '{' }, t)).toEqual({
      name: 'validation.required',
      email: 'validation.email',
      n: 'validation.max',
      j: 'common.invalidJson',
    })
    expect(validateForm(fields, { name: 'ok', n: 3, j: '{}' }, t)).toEqual({})
  })
})

describe('FormDialog', () => {
  const fields: FieldDef[] = [
    { key: 'name', label: 'Name', type: 'text', required: true },
    { key: 'attributes', label: 'Attributes', type: 'attributes' },
  ]

  it('clones reactive initial values, validates, and maps API field errors', async () => {
    setActivePinia(createPinia())
    const submit = vi.fn().mockRejectedValueOnce(new ApiError(422, 'validation_failed', 'invalid', 'r1', [{ field: 'name', message: 'already used' }]))
    submit.mockResolvedValueOnce({ id: '1' })
    const w = mount(FormDialog, {
      props: { open: false, title: 'Edit', fields, initial: { name: '', attributes: { a: 1 } }, submit },
      attachTo: document.body,
    })
    await w.setProps({ open: true })
    await flushPromises()
    const submitBtn = () => document.querySelector('[data-testid="form-submit"]') as HTMLButtonElement
    submitBtn().click()
    await flushPromises()
    expect(submit).not.toHaveBeenCalled()
    expect(document.body.textContent).toContain('This field is required.')
    const input = document.querySelector('input[name="name"]') as HTMLInputElement
    input.value = 'Truck 1'
    input.dispatchEvent(new Event('input'))
    await flushPromises()
    submitBtn().click()
    await flushPromises()
    expect(submit).toHaveBeenCalledWith({ name: 'Truck 1', attributes: { a: 1 } })
    expect(document.body.textContent).toContain('already used')
    submitBtn().click()
    await flushPromises()
    expect(w.emitted('saved')?.[0]).toEqual([{ id: '1' }])
    expect(w.emitted('update:open')?.at(-1)).toEqual([false])
    w.unmount()
  })
})

describe('confirm dialog', () => {
  it('resolves true/false and supports type-to-confirm', async () => {
    const w = mount(ConfirmHost, { attachTo: document.body })
    const p = confirm({ title: 'Restore?', message: 'Danger', typeToConfirm: 'backup-1', danger: true })
    await flushPromises()
    const ok = () => document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement
    expect(ok().disabled).toBe(true)
    const input = document.querySelector('[role="dialog"] input') as HTMLInputElement
    input.value = 'backup-1'
    input.dispatchEvent(new Event('input'))
    await nextTick()
    expect(ok().disabled).toBe(false)
    ok().click()
    expect(await p).toBe(true)
    w.unmount()
  })
})

describe('bottom sheet', () => {
  it('snaps by drag velocity or nearest point', () => {
    const h = snapHeights(800)
    expect(h).toEqual({ peek: 132, half: 400, full: 736 })
    expect(resolveSnap(300, 0, h, 'peek')).toBe('half')
    expect(resolveSnap(600, 0, h, 'half')).toBe('full')
    expect(resolveSnap(150, 1.2, h, 'peek')).toBe('half')
    expect(resolveSnap(700, -1.2, h, 'full')).toBe('half')
    expect(stepSnap('full', 1)).toBe('full')
    expect(stepSnap('peek', -1)).toBe('peek')
  })

  it('is operable from the keyboard via its handle', async () => {
    const w = mount(BottomSheet, { props: { label: 'Vehicles', snap: 'peek' as SheetSnap, 'onUpdate:snap': (v: SheetSnap) => w.setProps({ snap: v }) } })
    const handle = w.find('[data-testid="sheet-handle"]')
    expect(handle.attributes('aria-expanded')).toBe('false')
    await handle.trigger('keydown', { key: 'ArrowUp' })
    expect(w.find('[data-testid="bottom-sheet"]').attributes('data-snap')).toBe('half')
    await handle.trigger('keydown', { key: 'Home' })
    expect(w.find('[data-testid="bottom-sheet"]').attributes('data-snap')).toBe('full')
    await handle.trigger('keydown', { key: 'End' })
    expect(w.find('[data-testid="bottom-sheet"]').attributes('data-snap')).toBe('peek')
    await handle.trigger('click')
    expect(w.find('[data-testid="bottom-sheet"]').attributes('data-snap')).toBe('half')
  })
})

describe('split pane', () => {
  it('resizes with the keyboard within bounds', async () => {
    const w = mount(SplitPane, { props: { label: 'Resize list', min: 340, max: 380, initial: 360 } })
    const sep = w.find('[role="separator"]')
    await sep.trigger('keydown', { key: 'ArrowRight' })
    expect(sep.attributes('aria-valuenow')).toBe('370')
    await sep.trigger('keydown', { key: 'End' })
    expect(sep.attributes('aria-valuenow')).toBe('380')
    await sep.trigger('keydown', { key: 'ArrowRight' })
    expect(sep.attributes('aria-valuenow')).toBe('380')
    await sep.trigger('keydown', { key: 'Home' })
    expect(sep.attributes('aria-valuenow')).toBe('340')
  })
})
