<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { KeyRound, Plus, Trash2, TriangleAlert } from '@lucide/vue'
import { api, isApiError, itemsOf } from '@/shared/api/client'
import type { ApiToken } from '@/shared/api/types'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { usePreferences } from '@/shared/session/preferences'
import { localInputToIso } from '@/shared/format/time'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import Dialog from '@/shared/ui/Dialog.vue'
import TextField from '@/shared/ui/TextField.vue'
import SettingsSection from './SettingsSection.vue'
import CopyField from './CopyField.vue'

/**
 * API tokens: `GET/POST /tokens` (`{name, expiresAt?}`; omitted expiry = server
 * maximum lifetime) → `{id, name, prefix, createdAt, expiresAt, lastUsedAt, token}`;
 * `token` is returned once on create. `DELETE /tokens/{id}`.
 */
function tokenPrefix(tok: ApiToken): string {
  const p = (tok as ApiToken & { prefix?: string }).prefix
  return typeof p === 'string' ? p : ''
}
const { t } = useI18n()
const fmt = useFormat()
const prefs = usePreferences()
const q = useQuery(async () => itemsOf(await api.get<{ items: ApiToken[] } | ApiToken[]>('/tokens')))

const open = ref(false)
const name = ref('')
const expires = ref('')
const errors = ref<Record<string, string>>({})
const saving = ref(false)
const created = ref<ApiToken | null>(null)

function openCreate() {
  name.value = ''
  expires.value = ''
  errors.value = {}
  created.value = null
  open.value = true
}

async function create() {
  errors.value = {}
  if (!name.value.trim()) {
    errors.value.name = t('validation.required')
    return
  }
  saving.value = true
  try {
    const body: { name: string; expiresAt?: string } = { name: name.value.trim() }
    if (expires.value) body.expiresAt = localInputToIso(expires.value, prefs.timeZone)
    const tok = await api.post<ApiToken>('/tokens', body)
    created.value = tok
    toast.success(t('account.tokenCreated'))
    await q.reload()
  } catch (e) {
    if (isApiError(e)) errors.value = { name: e.fieldErrors.name ?? '', expiresAt: e.fieldErrors.expiresAt ?? '' }
    toast.fromError(e)
  } finally {
    saving.value = false
  }
}

async function revoke(tok: ApiToken) {
  const ok = await confirm({ title: t('account.tokenRevokeTitle'), message: t('account.tokenRevokeMessage', { name: tok.name }), danger: true, confirmLabel: t('common.revoke') })
  if (!ok) return
  try {
    await api.delete(`/tokens/${tok.id}`)
    await q.reload()
    toast.success(t('common.deleted'))
  } catch (e) {
    toast.fromError(e)
  }
}
</script>

<template>
  <SettingsSection :title="t('account.tokens')" :description="t('account.tokensHint')" heading-id="acc-tokens">
    <template #actions>
      <Button size="sm" :icon="Plus" data-testid="token-create" @click="openCreate">{{ t('account.tokenCreate') }}</Button>
    </template>
    <States :loading="q.loading.value" :error="q.error.value" :empty="!q.data.value?.length" :empty-title="t('account.tokensEmpty')" :empty-hint="' '" compact @retry="q.reload()">
      <ul class="divide-y divide-border rounded-lg border border-border" data-testid="token-list">
        <li v-for="tok in q.data.value" :key="tok.id" class="flex flex-wrap items-center gap-3 px-3 py-2.5 text-[13px]">
          <KeyRound class="size-4 text-muted" aria-hidden="true" />
          <div class="min-w-0 flex-1">
            <p class="truncate font-medium">
              {{ tok.name }}<span v-if="tokenPrefix(tok)" class="ml-2 font-mono text-xs text-muted">{{ tokenPrefix(tok) }}…</span>
            </p>
            <p class="text-xs text-muted">
              {{ t('common.expires') }}: {{ tok.expiresAt ? fmt.dateTime(tok.expiresAt) : t('common.never') }} · {{ t('account.lastUsed') }}:
              {{ tok.lastUsedAt ? fmt.relative(tok.lastUsedAt) : t('common.never') }}
            </p>
          </div>
          <button
            type="button"
            class="inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-danger"
            :aria-label="`${t('common.revoke')}: ${tok.name}`"
            @click="revoke(tok)"
          >
            <Trash2 class="size-4" aria-hidden="true" />
          </button>
        </li>
      </ul>
    </States>

    <Dialog v-model:open="open" :title="t('account.tokenCreate')" size="md">
      <div v-if="created?.token" class="space-y-3" data-testid="token-created">
        <p class="flex items-start gap-2 rounded-lg bg-warning-soft px-3 py-2 text-[13px] text-warning" role="alert">
          <TriangleAlert class="mt-0.5 size-4 shrink-0" aria-hidden="true" />{{ t('account.tokenShownOnce') }}
        </p>
        <CopyField :label="created.name" :value="created.token" testid="token-value" />
      </div>
      <form v-else id="token-form" class="space-y-4" novalidate @submit.prevent="create">
        <TextField v-model="name" :label="t('account.tokenName')" required autocomplete="off" :error="errors.name || undefined" />
        <TextField v-model="expires" :label="t('account.tokenExpires')" type="datetime-local" :hint="t('account.tokenExpiresHint')" :error="errors.expiresAt || undefined" />
      </form>
      <template #footer>
        <Button @click="open = false">{{ t('common.close') }}</Button>
        <Button v-if="!created?.token" variant="primary" :loading="saving" data-testid="token-submit" @click="create">{{ t('common.create') }}</Button>
      </template>
    </Dialog>
  </SettingsSection>
</template>
