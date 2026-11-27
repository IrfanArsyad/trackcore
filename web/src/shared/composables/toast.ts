import { reactive } from 'vue'
import { errorDetail, errorMessage, errorRequestId } from './errors'

export type ToastTone = 'info' | 'success' | 'error' | 'warning'

export interface Toast {
  id: number
  tone: ToastTone
  message: string
  detail?: string
  timeout: number
}

let seq = 0
export const toasts = reactive<Toast[]>([])

export function dismissToast(id: number): void {
  const i = toasts.findIndex((t) => t.id === id)
  if (i >= 0) toasts.splice(i, 1)
}

export function pushToast(message: string, tone: ToastTone = 'info', detail?: string, timeout?: number): number {
  const id = ++seq
  const ms = timeout ?? (tone === 'error' ? 8000 : 4000)
  toasts.push({ id, tone, message, detail, timeout: ms })
  if (toasts.length > 5) toasts.shift()
  if (ms > 0) setTimeout(() => dismissToast(id), ms)
  return id
}

export const toast = {
  info: (m: string, d?: string) => pushToast(m, 'info', d),
  success: (m: string, d?: string) => pushToast(m, 'success', d),
  warning: (m: string, d?: string) => pushToast(m, 'warning', d),
  error: (m: string, d?: string) => pushToast(m, 'error', d),
  /** Shows an API error with its request id for support correlation. */
  fromError: (e: unknown) => {
    const rid = errorRequestId(e)
    const detail = [errorDetail(e), rid ? `Request ID: ${rid}` : ''].filter(Boolean).join(' · ')
    return pushToast(errorMessage(e), 'error', detail || undefined)
  },
}
