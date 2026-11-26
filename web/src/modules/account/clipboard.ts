import { toast } from '@/shared/composables/toast'
import { t } from '@/shared/i18n'

/** Copies text to the clipboard with user feedback; falls back to a hidden textarea. */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      ta.remove()
    }
    toast.success(t('common.copied'))
    return true
  } catch (e) {
    toast.fromError(e)
    return false
  }
}
