import { computed, ref } from 'vue'
import { Link2 } from '@lucide/vue'
import { t } from '@/shared/i18n'
import { useSession } from '@/shared/session/session'
import type { MenuAction } from '@/shared/ui/types'

/** State + row action for <AssignOwnersDialog> on a resource page. */
export function useAssign() {
  const session = useSession()
  const assignTarget = ref<{ id: string; name: string } | null>(null)
  const assignOpen = ref(false)
  const assignReadonly = computed(() => !session.can('write'))
  function assignAction(id: string, name: string): MenuAction {
    return {
      label: t('assign.action'),
      icon: Link2,
      onSelect: () => {
        assignTarget.value = { id, name }
        assignOpen.value = true
      },
    }
  }
  return { assignTarget, assignOpen, assignReadonly, assignAction }
}
