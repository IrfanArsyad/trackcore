<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Monitor } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import type { UserSession } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import States from '@/shared/ui/States.vue'
import Badge from '@/shared/ui/Badge.vue'
import Button from '@/shared/ui/Button.vue'
import SettingsSection from './SettingsSection.vue'

/**
 * `GET /sessions` → `{items:[{id, method, ip, userAgent, createdAt, lastSeenAt, expiresAt, current}]}`,
 * `DELETE /sessions/{id}` (the current session is ended via sign out).
 */
function sessionIp(s: UserSession): string {
  const x = s as UserSession & { ip?: string }
  return x.ip || x.remoteAddr || '–'
}
const { t } = useI18n()
const fmt = useFormat()
const q = useQuery(async () => itemsOf(await api.get<{ items: UserSession[] } | UserSession[]>('/sessions')))

async function revoke(s: UserSession) {
  const ok = await confirm({ title: t('account.revokeSession'), message: t('account.sessionRevokeMessage'), danger: true, confirmLabel: t('common.revoke') })
  if (!ok) return
  try {
    await api.delete(`/sessions/${encodeURIComponent(s.id)}`)
    await q.reload()
  } catch (e) {
    toast.fromError(e)
  }
}
</script>

<template>
  <SettingsSection :title="t('account.sessions')" :description="t('account.sessionsHint')" heading-id="acc-sessions">
    <States :loading="q.loading.value" :error="q.error.value" :empty="!q.data.value?.length" :empty-title="t('account.sessionsEmpty')" :empty-hint="' '" compact @retry="q.reload()">
      <ul class="divide-y divide-border rounded-lg border border-border">
        <li v-for="s in q.data.value" :key="s.id" class="flex flex-wrap items-center gap-3 px-3 py-2.5 text-[13px]">
          <Monitor class="size-4 text-muted" aria-hidden="true" />
          <div class="min-w-0 flex-1">
            <p class="truncate font-medium">
              {{ s.userAgent || t('common.unknown') }}
              <Badge v-if="s.current" tone="success" class="ml-1">{{ t('account.currentSession') }}</Badge>
            </p>
            <p class="text-xs text-muted">
              {{ t('account.address') }}: {{ sessionIp(s) }} · {{ t('account.lastSeen') }}: {{ s.lastSeenAt ? fmt.relative(s.lastSeenAt) : '–' }}
            </p>
          </div>
          <Button v-if="!s.current" size="sm" variant="ghost" @click="revoke(s)">{{ t('account.revokeSession') }}</Button>
        </li>
      </ul>
    </States>
  </SettingsSection>
</template>
