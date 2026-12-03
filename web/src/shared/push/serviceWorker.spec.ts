import { describe, expect, it, vi } from 'vitest'
import { pushRegistration, registerServiceWorker } from './serviceWorker'

const reg = { scope: '/' } as unknown as ServiceWorkerRegistration

function nav(sw: Partial<ServiceWorkerContainer> | null): Navigator {
  return (sw ? { serviceWorker: sw } : {}) as unknown as Navigator
}

describe('registerServiceWorker', () => {
  it('registers /sw.js at the root in secure contexts', async () => {
    const register = vi.fn().mockResolvedValue(reg)
    expect(await registerServiceWorker(nav({ register }), true)).toBe(reg)
    expect(register).toHaveBeenCalledWith('/sw.js', { scope: '/' })
  })
  it('does nothing without a secure context or support', async () => {
    const register = vi.fn()
    expect(await registerServiceWorker(nav({ register }), false)).toBeNull()
    expect(await registerServiceWorker(nav(null), true)).toBeNull()
    expect(register).not.toHaveBeenCalled()
  })
  it('swallows registration failures', async () => {
    expect(await registerServiceWorker(nav({ register: vi.fn().mockRejectedValue(new Error('denied')) }), true)).toBeNull()
  })
})

describe('pushRegistration', () => {
  it('returns an existing registration', async () => {
    expect(await pushRegistration(nav({ getRegistration: vi.fn().mockResolvedValue(reg) }))).toBe(reg)
  })
  it('waits for the first install', async () => {
    const sw = { getRegistration: vi.fn().mockResolvedValue(undefined), ready: Promise.resolve(reg) }
    expect(await pushRegistration(nav(sw as Partial<ServiceWorkerContainer>))).toBe(reg)
  })
  it('gives up after the timeout', async () => {
    const sw = { getRegistration: vi.fn().mockResolvedValue(undefined), ready: new Promise<ServiceWorkerRegistration>(() => undefined) }
    expect(await pushRegistration(nav(sw as Partial<ServiceWorkerContainer>), 10)).toBeNull()
  })
})
