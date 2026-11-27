<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { SwitchRoot, SwitchThumb } from 'reka-ui'
import { CircleAlert, RefreshCw, RotateCw } from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { toast } from '@/shared/composables/toast'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import Badge from '@/shared/ui/Badge.vue'
import { applyModuleChange, dependencyProblem, normalizeModule, type DependencyProblem, type ModuleInfo } from '../helpers'

/**
 * Module enable/disable with dependency validation (TC-26-005):
 * `GET /admin/modules` (effective `enabled`/`running` + persisted `desiredEnabled`,
 * `pinnedByConfig`, `restartRequired`), `PUT /admin/modules/{id} {enabled}` →
 * `{id,enabled,restartRequired}`; 409 with `{enabledDependents}` / `{disabledDependencies}`
 * or a pinned/required message. Changes apply after a restart.
 */
const { t, te } = useI18n()

/** Localised module name/description (`admin.moduleInfo.<id>`); the server manifest text is the fallback. */
function localizeModule(m: ModuleInfo): ModuleInfo {
  const base = `admin.moduleInfo.${m.id}`
  return {
    ...m,
    name: te(`${base}.name`) ? t(`${base}.name`) : m.name,
    description: te(`${base}.description`) ? t(`${base}.description`) : m.description,
  }
}

const q = useQuery(
  (signal) =>
    api
      .get<unknown>('/admin/modules', undefined, { signal })
      .then((r) => itemsOf(r as { items: Record<string, unknown>[] }).map((x) => localizeModule(normalizeModule(x)))),
  { initial: [] as ModuleInfo[] },
)
const busy = ref<Set<string>>(new Set())
const problems = ref<Record<string, DependencyProblem>>({})
const changedHere = ref<Set<string>>(new Set())

const modules = computed(() => [...(q.data.value ?? [])].sort((a, b) => Number(b.required) - Number(a.required) || a.name.localeCompare(b.name)))
const restartPending = computed(() => changedHere.value.size > 0 || modules.value.some((m) => m.restartRequired))
const nameOf = (id: string) => modules.value.find((m) => m.id === id)?.name ?? id
const listOf = (ids: string[]) => ids.map(nameOf).join(', ')

function locked(m: ModuleInfo): boolean {
  return m.pinned || (m.required && m.desiredEnabled)
}

async function toggle(m: ModuleInfo, enabled: boolean) {
  if (locked(m)) return
  busy.value = new Set(busy.value).add(m.id)
  const next = { ...problems.value }
  delete next[m.id]
  problems.value = next
  try {
    const res = await api.put<unknown>(`/admin/modules/${encodeURIComponent(m.id)}`, { enabled })
    const updated = applyModuleChange(m, res, enabled)
    q.data.value = (q.data.value ?? []).map((x) => (x.id === m.id ? updated : x))
    changedHere.value = new Set(changedHere.value).add(m.id)
    toast.success(t(enabled ? 'admin.modules.enabledMsg' : 'admin.modules.disabledMsg', { name: m.name }))
  } catch (e) {
    const p = dependencyProblem(e, enabled)
    if (p) problems.value = { ...problems.value, [m.id]: p }
    else toast.fromError(e)
  } finally {
    const s = new Set(busy.value)
    s.delete(m.id)
    busy.value = s
  }
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" :loading="q.loading.value" @click="q.reload()">{{ t('common.refresh') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.modules.intro') }}</p>
    <div v-if="restartPending" class="flex items-center gap-2 rounded-lg border border-border bg-warning-soft px-3 py-2 text-[13px] font-medium text-warning" role="status" data-testid="restart-banner">
      <RotateCw class="size-4 shrink-0" aria-hidden="true" />{{ t('admin.modules.restartBanner') }}
    </div>
    <States
      :loading="q.loading.value && !modules.length"
      :error="q.error.value"
      :empty="!q.loading.value && !modules.length"
      :empty-title="t('admin.modules.empty')"
      :empty-hint="t('admin.modules.emptyHint')"
      @retry="q.reload()"
    >
      <ul class="divide-y divide-border rounded-lg border border-border" :aria-label="t('adminNav.modules')">
        <li v-for="m in modules" :key="m.id" class="flex flex-col gap-2 px-4 py-3" :data-module="m.id">
          <div class="flex items-start gap-3">
            <div class="min-w-0 flex-1">
              <p class="flex flex-wrap items-center gap-2">
                <span :id="`mod-${m.id}-name`" class="font-semibold">{{ m.name }}</span>
                <span v-if="m.name !== m.id" class="font-mono text-xs text-muted">{{ m.id }}</span>
                <Badge v-if="m.required" tone="info">{{ t('admin.modules.required') }}</Badge>
                <Badge v-if="m.pinned" tone="neutral">{{ t('admin.modules.pinned') }}</Badge>
                <Badge v-if="m.restartRequired" tone="warning">{{ t('admin.modules.restartPending') }}</Badge>
                <Badge v-if="m.enabled && !m.running" tone="danger">{{ t('admin.modules.notRunning') }}</Badge>
              </p>
              <p v-if="m.description" class="mt-0.5 text-[13px] text-muted">{{ m.description }}</p>
              <p class="mt-0.5 text-xs text-muted">
                <span v-if="m.version">{{ t('admin.modules.version', { version: m.version }) }}</span>
                <span v-if="m.dependencies.length"><template v-if="m.version"> · </template>{{ t('admin.modules.dependsOn', { list: listOf(m.dependencies) }) }}</span>
                <span v-if="m.dependents.length"> · {{ t('admin.modules.usedBy', { list: listOf(m.dependents) }) }}</span>
              </p>
              <p v-if="m.restartRequired" class="mt-0.5 text-xs text-warning">
                {{ t('admin.modules.afterRestart', { state: m.desiredEnabled ? t('common.enabled') : t('common.disabled') }) }}
              </p>
              <p v-if="m.error" class="mt-0.5 text-xs break-all text-danger">{{ t('admin.modules.moduleError', { error: m.error }) }}</p>
              <p v-if="m.pinned" :id="`mod-${m.id}-reason`" class="mt-0.5 text-xs text-muted">{{ t('admin.modules.pinnedReason', { id: m.id }) }}</p>
              <p v-else-if="m.required" :id="`mod-${m.id}-reason`" class="mt-0.5 text-xs text-muted">{{ t('admin.modules.requiredReason') }}</p>
            </div>
            <span class="mt-0.5 flex items-center gap-2">
              <span class="text-xs text-muted" aria-hidden="true">{{ m.desiredEnabled ? t('common.on') : t('common.off') }}</span>
              <SwitchRoot
                :model-value="m.desiredEnabled"
                :disabled="locked(m) || busy.has(m.id)"
                :aria-label="t('admin.modules.enable', { name: m.name })"
                :aria-describedby="m.required || m.pinned ? `mod-${m.id}-reason` : undefined"
                class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border border-border-strong bg-bg-active transition-colors data-[state=checked]:border-transparent data-[state=checked]:bg-moving disabled:opacity-50"
                :data-testid="`module-switch-${m.id}`"
                @update:model-value="toggle(m, $event)"
              >
                <SwitchThumb class="block size-4 translate-x-0.5 rounded-full bg-white shadow transition-transform data-[state=checked]:translate-x-4" />
              </SwitchRoot>
            </span>
          </div>
          <div v-if="problems[m.id]" class="flex items-start gap-2 rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert" data-testid="dependency-error">
            <CircleAlert class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
            <div>
              <p class="font-semibold">{{ t('admin.modules.dependencyError', { name: m.name }) }}</p>
              <p>{{ problems[m.id].message }}</p>
              <p v-if="problems[m.id].dependents.length">{{ t('admin.modules.dependentsBlock', { list: listOf(problems[m.id].dependents) }) }}</p>
              <p v-if="problems[m.id].dependencies.length">{{ t('admin.modules.dependenciesBlock', { list: listOf(problems[m.id].dependencies) }) }}</p>
              <p v-if="problems[m.id].requestId" class="font-mono text-[11px] opacity-80">{{ t('states.requestId', { id: problems[m.id].requestId }) }}</p>
            </div>
          </div>
        </li>
      </ul>
    </States>
  </div>
</template>
