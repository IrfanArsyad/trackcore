import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import { api, ApiError } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import SendCommandDialog from './SendCommandDialog.vue'

function principal(over: Record<string, unknown> = {}) {
  return {
    userId: 'u',
    tenantId: 't',
    email: 'a@b.c',
    name: 'A',
    role: 'admin' as const,
    serverAdmin: false,
    readonly: false,
    deviceReadonly: false,
    limitCommands: false,
    deviceLimit: -1,
    userLimit: -1,
    ...over,
  }
}

function q<T extends Element = HTMLElement>(sel: string): T | null {
  return document.body.querySelector<T>(sel)
}

async function mountDialog() {
  const w = mount(SendCommandDialog, { props: { open: false, deviceId: 'dev-1', deviceName: 'Truck 1' }, attachTo: document.body })
  await w.setProps({ open: true })
  await flushPromises()
  await nextTick()
  return w
}

async function chooseType(type: string) {
  const sel = q<HTMLSelectElement>('select[name="commandType"]')!
  sel.value = type
  sel.dispatchEvent(new Event('change'))
  await nextTick()
}

async function click(testid: string) {
  q<HTMLButtonElement>(`[data-testid="${testid}"]`)!.click()
  await flushPromises()
  await nextTick()
}

describe('SendCommandDialog', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    useSession().setSession({ principal: principal(), csrfToken: 'x' })
    vi.spyOn(api, 'get').mockImplementation(async (path: string) => {
      if (path === '/commands/types')
        return {
          items: [
            { type: 'positionSingle', attributes: [], risky: false, retryable: true },
            { type: 'engineStop', attributes: [], risky: true, retryable: false },
          ],
        } as never
      return { items: [] } as never
    })
  })
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('reuses the Idempotency-Key when retrying after a server error', async () => {
    const post = vi
      .spyOn(api, 'post')
      .mockRejectedValueOnce(new ApiError(503, 'unavailable', 'try later', 'rid-1'))
      .mockResolvedValueOnce({ id: 'c1', deviceId: 'dev-1', type: 'positionSingle', state: 'dispatched', risky: false, transitions: [] } as never)
    const w = await mountDialog()
    await chooseType('positionSingle')
    await click('command-submit')
    expect(q('[data-testid="command-error"]')?.textContent).toContain('rid-1')
    await click('command-submit')
    expect(post).toHaveBeenCalledTimes(2)
    const k1 = (post.mock.calls[0][2] as { idempotencyKey: string }).idempotencyKey
    const k2 = (post.mock.calls[1][2] as { idempotencyKey: string }).idempotencyKey
    expect(k1).toBeTruthy()
    expect(k2).toBe(k1)
    expect(post.mock.calls[0][1]).toMatchObject({ deviceId: 'dev-1', type: 'positionSingle', channel: 'auto' })
    expect(q('[data-testid="command-state"]')?.textContent).toContain('Sent to device')
    expect(w.emitted('sent')?.[0]?.[0]).toMatchObject({ id: 'c1' })
  })

  it('requires typed confirmation for risky commands and shows safe-state errors', async () => {
    const post = vi
      .spyOn(api, 'post')
      .mockRejectedValueOnce(
        new ApiError(409, 'unsafe_state', 'command rejected: device is not in a verified safe state', 'rid-2', { commandId: 'c9', reasons: ['vehicle is moving (12.0 m/s)'] }),
      )
    await mountDialog()
    await chooseType('engineStop')
    await click('command-submit')
    expect(post).not.toHaveBeenCalled()
    expect(q('[data-testid="risky-warning"]')).not.toBeNull()
    expect(q<HTMLButtonElement>('[data-testid="command-submit"]')!.disabled).toBe(true)
    const input = q<HTMLInputElement>('[data-testid="risky-confirm-input"]')!
    input.value = 'CONFIRM'
    input.dispatchEvent(new Event('input'))
    await nextTick()
    await click('command-submit')
    expect(post).toHaveBeenCalledTimes(1)
    const err = q('[data-testid="command-error"]')!.textContent!
    expect(err).toContain('Device is not in a safe state')
    expect(err).toContain('vehicle is moving (12.0 m/s)')
  })

  it('limits limitCommands accounts to saved commands and blocks viewers', async () => {
    useSession().setSession({ principal: principal({ role: 'operator', limitCommands: true }), csrfToken: 'x' })
    await mountDialog()
    expect(q('[data-testid="commands-saved-only"]')).not.toBeNull()
    expect(q('select[name="commandType"]')).toBeNull()
    document.body.innerHTML = ''
    useSession().setSession({ principal: principal({ role: 'viewer' }), csrfToken: 'x' })
    await mountDialog()
    expect(q('[data-testid="commands-no-permission"]')).not.toBeNull()
    expect(q<HTMLButtonElement>('[data-testid="command-submit"]')!.disabled).toBe(true)
  })

  it('localises safe-state reasons from their codes (user units)', async () => {
    vi.spyOn(api, 'post').mockRejectedValueOnce(
      new ApiError(409, 'unsafe_state', 'command rejected: device is not in a verified safe state', 'rid-3', {
        commandId: 'c9',
        reasons: ['device is moving at 10.0 m/s (maximum 1.0 m/s)', 'latest position has no valid GNSS fix'],
        reasonCodes: [
          { code: 'device_moving', message: 'device is moving at 10.0 m/s (maximum 1.0 m/s)', params: { speed: 10, maxSpeed: 1 } },
          { code: 'position_invalid', message: 'latest position has no valid GNSS fix' },
        ],
      }),
    )
    await mountDialog()
    await chooseType('engineStop')
    await click('command-submit')
    const input = q<HTMLInputElement>('[data-testid="risky-confirm-input"]')!
    input.value = ' confirm '
    input.dispatchEvent(new Event('input'))
    await nextTick()
    await click('command-submit')
    const reasons = q('[data-testid="unsafe-reasons"]')!.textContent!
    expect(reasons).toContain('The device is moving at 36')
    expect(reasons).toContain('km/h')
    expect(reasons).not.toContain('m/s')
    expect(reasons).toContain('The latest position has no valid GNSS fix.')
  })

  it('explains that saved commands must be linked when none is offered for the device', async () => {
    useLookups().seed('savedCommands', [{ id: 's1', name: 'Locate' }])
    await mountDialog()
    const hint = q('[data-testid="commands-saved-link-hint"]')
    expect(hint).not.toBeNull()
    expect(hint!.textContent).toContain('linked')
  })

  it('shows localised parameter labels and the missing command type labels', async () => {
    vi.mocked(api.get).mockImplementation(async (path: string) => {
      if (path === '/commands/types')
        return {
          items: [
            { type: 'positionPeriodic', attributes: [{ key: 'frequency', type: 'number', required: true, min: 1, max: 604800, integer: true }], risky: false, retryable: true },
            { type: 'deviceIdentification', attributes: [], risky: false, retryable: true },
            { type: 'factoryReset', attributes: [], risky: true, retryable: false },
            { type: 'videoStart', attributes: [], risky: false, retryable: false },
            { type: 'videoStop', attributes: [], risky: false, retryable: false },
          ],
        } as never
      return { items: [] } as never
    })
    await mountDialog()
    const opts = [...q<HTMLSelectElement>('select[name="commandType"]')!.options].map((o) => o.textContent?.trim())
    expect(opts).toEqual(expect.arrayContaining(['Device identification', 'Factory reset', 'Start video', 'Stop video']))
    expect(opts).not.toContain('factoryReset')
    await chooseType('positionPeriodic')
    expect(document.body.textContent).toContain('Interval (seconds)')
  })
})
