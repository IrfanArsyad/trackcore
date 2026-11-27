<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import States from '@/shared/ui/States.vue'
import Button from '@/shared/ui/Button.vue'
import SwitchField from '@/shared/ui/SwitchField.vue'
import StatusText from '../components/StatusText.vue'
import { normalizeAdminHealth, normalizeHealth, type HealthComponent } from '../helpers'
import { humanize } from '../settingsSchema'
import { useAutoRefresh } from '../useAutoRefresh'

/**
 * Statistics & health (TC-26-006 / TC-30):
 *  - `GET /admin/health` → `{status: ok|degraded|down, problems[], database{…}, modules[], disks[], …}`
 *  - `GET /admin/statistics` → `{from,to,tenants,devices,devicesOnline,messagesStored,days[],runtime{…}}`
 *  - `GET /readyz` → `{ready, checks:{database,listeners,migrations}, startedAt}` (outside /api/v1)
 * Auto-refresh 15 s. No charts (design system: no decorative graphs).
 */
interface Statistics {
  from?: string
  to?: string
  tenants?: number
  devices?: number
  devicesOnline?: number
  messagesStored?: number
  days: { day: string; activeDevices: number; messagesStored: number }[]
  runtime: Record<string, unknown>
}

const { t, te } = useI18n()
const fmt = useFormat()

async function readiness(signal: AbortSignal): Promise<{ ok: boolean; detail: string; checks: HealthComponent[] }> {
  try {
    const res = await fetch('/readyz', { credentials: 'same-origin', signal, headers: { Accept: 'application/json, text/plain' } })
    const text = (await res.text()).trim()
    let checks: HealthComponent[] = []
    try {
      checks = normalizeHealth(JSON.parse(text)).components
    } catch {
      checks = []
    }
    return { ok: res.ok, detail: text.length > 200 ? `${text.slice(0, 200)}…` : text, checks }
  } catch (e) {
    if (e instanceof DOMException && e.name === 'AbortError') throw e
    return { ok: false, detail: '', checks: [] }
  }
}

function normalizeStats(raw: unknown): Statistics {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const num = (v: unknown) => (typeof v === 'number' ? v : undefined)
  return {
    from: r.from as string | undefined,
    to: r.to as string | undefined,
    tenants: num(r.tenants),
    devices: num(r.devices),
    devicesOnline: num(r.devicesOnline),
    messagesStored: num(r.messagesStored),
    days: Array.isArray(r.days)
      ? (r.days as Record<string, unknown>[]).map((d) => ({ day: String(d.day ?? ''), activeDevices: Number(d.activeDevices ?? 0), messagesStored: Number(d.messagesStored ?? 0) }))
      : [],
    runtime: (r.runtime && typeof r.runtime === 'object' ? r.runtime : {}) as Record<string, unknown>,
  }
}

const q = useQuery(async (signal) => {
  const [health, stats, ready] = await Promise.all([
    api.get<unknown>('/admin/health', undefined, { signal }),
    api.get<unknown>('/admin/statistics', undefined, { signal }),
    readiness(signal),
  ])
  return { health: normalizeAdminHealth(health), stats: normalizeStats(stats), ready }
})
const updatedAt = ref(Date.now())
async function refresh() {
  await q.reload()
  updatedAt.value = Date.now()
}
const auto = ref(true)
useAutoRefresh(refresh, 15_000, auto)

const data = computed(() => q.data.value)

function moduleName(id: unknown): string {
  const k = `admin.moduleInfo.${String(id)}.name`
  return te(k) ? t(k) : String(id)
}

function componentLabel(c: HealthComponent): string {
  if (c.label?.key === 'admin.health.module') return t(c.label.key, { ...(c.label.params ?? {}), id: moduleName(c.label.params?.id) })
  return c.label ? t(c.label.key, c.label.params ?? {}) : humanize(c.name)
}

/** Readiness check names of `/readyz` (database, migrations, listeners, startup). */
function checkLabel(name: string): string {
  const k = `admin.readinessChecks.${name}`
  return te(k) ? t(k) : humanize(name)
}

const totals = computed(() => {
  const s = data.value?.stats
  if (!s) return []
  return [
    { key: 'tenants', label: t('admin.health.tenants'), value: s.tenants },
    { key: 'devices', label: t('admin.health.devices'), value: s.devices },
    { key: 'devicesOnline', label: t('admin.health.devicesOnline'), value: s.devicesOnline },
    { key: 'messagesStored', label: t('admin.health.messagesStored'), value: s.messagesStored },
  ].filter((x) => x.value !== undefined)
})

const runtime = computed(() => {
  const r = data.value?.stats.runtime ?? {}
  const n = (k: string) => (typeof r[k] === 'number' ? (r[k] as number) : undefined)
  const rows: { label: string; value: string }[] = []
  const push = (label: string, value: string | undefined) => {
    if (value !== undefined) rows.push({ label, value })
  }
  push(t('admin.health.version'), r.version as string | undefined)
  push(t('admin.health.goVersion'), r.goVersion as string | undefined)
  push(t('admin.health.uptime'), n('uptimeSeconds') !== undefined ? fmt.duration(n('uptimeSeconds')) : undefined)
  push(t('admin.health.goroutines'), n('goroutines') !== undefined ? fmt.number(n('goroutines'), 0) : undefined)
  push(t('admin.health.cpus'), n('numCpu') !== undefined ? fmt.number(n('numCpu'), 0) : undefined)
  push(t('admin.health.heap'), n('heapAllocBytes') !== undefined ? fmt.bytes(n('heapAllocBytes')!) : undefined)
  push(t('admin.health.memory'), n('sysBytes') !== undefined ? fmt.bytes(n('sysBytes')!) : undefined)
  push(t('admin.health.outboxProcessed'), n('outboxProcessed') !== undefined ? fmt.number(n('outboxProcessed'), 0) : undefined)
  push(t('admin.health.outboxFailed'), n('outboxFailed') !== undefined ? fmt.number(n('outboxFailed'), 0) : undefined)
  return rows
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="RefreshCw" :loading="q.loading.value" @click="refresh">{{ t('common.refresh') }}</Button>
    </Teleport>
    <p class="text-[13px] text-muted">{{ t('admin.health.intro') }}</p>
    <div class="flex flex-wrap items-center justify-between gap-3">
      <p class="text-xs text-muted" role="status" aria-live="polite">{{ t('admin.lastUpdated', { time: fmt.time(updatedAt) }) }}</p>
      <SwitchField v-model="auto" :label="t('admin.autoRefresh', { seconds: 15 })" />
    </div>
    <States :loading="q.loading.value && !data" :error="!data ? q.error.value : null" @retry="refresh">
      <template v-if="data">
        <div v-if="q.error.value" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert">{{ t('states.error') }}</div>
        <section class="tc-card grid gap-4 p-4 sm:grid-cols-2 md:p-5" aria-labelledby="health-overall" data-testid="health-summary">
          <h2 id="health-overall" class="sr-only">{{ t('admin.health.overall') }}</h2>
          <div>
            <p class="text-xs text-muted">{{ t('admin.health.overall') }}</p>
            <p class="mt-1 text-base"><StatusText :status="data.health.status" /></p>
            <ul v-if="data.health.problems.length" class="mt-2 list-disc pl-5 text-[13px] text-danger" :aria-label="t('admin.health.problems')">
              <li v-for="(p, i) in data.health.problems" :key="i">{{ p }}</li>
            </ul>
            <p v-else class="mt-1 text-xs text-muted">{{ t('admin.health.noProblems') }}</p>
          </div>
          <div>
            <p class="text-xs text-muted">{{ t('admin.health.readiness') }}</p>
            <p class="mt-1 text-base"><StatusText :status="data.ready.ok ? 'ready' : 'notReady'" :tone="data.ready.ok ? 'ok' : 'bad'" /></p>
            <ul v-if="data.ready.checks.length" class="mt-2 flex flex-wrap gap-x-4 gap-y-1" :aria-label="t('admin.health.checks')">
              <li v-for="c in data.ready.checks" :key="c.name" class="text-xs">
                <span class="text-muted">{{ checkLabel(c.name) }}:</span> <StatusText :status="c.status" />
              </li>
            </ul>
            <p v-else-if="data.ready.detail && !data.ready.ok" class="mt-1 font-mono text-xs break-all text-muted">{{ data.ready.detail }}</p>
          </div>
        </section>

        <section class="flex flex-col gap-2" aria-labelledby="health-components">
          <h2 id="health-components">{{ t('admin.health.components') }}</h2>
          <p v-if="!data.health.components.length" class="text-[13px] text-muted">{{ t('admin.health.noComponents') }}</p>
          <div v-else class="tc-scroll overflow-x-auto rounded-lg border border-border">
            <table class="w-full text-[13px]">
              <caption class="sr-only">{{ t('admin.health.components') }}</caption>
              <thead class="bg-surface-muted text-left text-xs text-muted">
                <tr>
                  <th scope="col" class="px-3 py-2 font-medium">{{ t('admin.health.component') }}</th>
                  <th scope="col" class="px-3 py-2 font-medium">{{ t('common.status') }}</th>
                  <th scope="col" class="px-3 py-2 font-medium max-md:hidden">{{ t('admin.health.message') }}</th>
                  <th scope="col" class="px-3 py-2 text-right font-medium">{{ t('admin.health.latency') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in data.health.components" :key="c.name" class="border-t border-border">
                  <th scope="row" class="px-3 py-2 text-left font-medium">{{ componentLabel(c) }}</th>
                  <td class="px-3 py-2"><StatusText :status="c.status" /></td>
                  <td class="px-3 py-2 break-all text-muted max-md:hidden">
                    <template v-if="c.name === 'database' && data.health.database?.maxConns">
                      {{ t('admin.health.dbPool', { acquired: data.health.database.acquiredConns ?? 0, max: data.health.database.maxConns }) }}
                    </template>
                    <template v-else>{{ c.message ?? '–' }}</template>
                  </td>
                  <td class="px-3 py-2 text-right tabular-nums">{{ c.latencyMs !== undefined ? t('admin.health.ms', { value: fmt.number(c.latencyMs, 1) }) : '–' }}</td>
                </tr>
                <tr v-for="d in data.health.disks" :key="`disk-${d.purpose}`" class="border-t border-border">
                  <th scope="row" class="px-3 py-2 text-left font-medium">{{ t('admin.health.disk', { purpose: d.purpose }) }}</th>
                  <td class="px-3 py-2"><StatusText :status="d.error ? 'error' : d.freePercent < 10 ? 'warning' : 'ok'" /></td>
                  <td class="px-3 py-2 break-all text-muted max-md:hidden">
                    {{ d.error ?? t('admin.health.diskFree', { free: fmt.bytes(d.freeBytes), total: fmt.bytes(d.totalBytes), percent: fmt.number(d.freePercent, 1) }) }}
                    <span class="block font-mono text-[11px]">{{ d.path }}</span>
                  </td>
                  <td class="px-3 py-2 text-right">–</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <section class="flex flex-col gap-2" aria-labelledby="health-stats">
          <h2 id="health-stats">{{ t('admin.health.statistics') }}</h2>
          <p v-if="data.stats.from && data.stats.to" class="text-xs text-muted">{{ t('admin.health.period', { from: data.stats.from, to: data.stats.to }) }}</p>
          <p v-if="!totals.length && !runtime.length" class="text-[13px] text-muted">{{ t('admin.health.noStatistics') }}</p>
          <dl v-else class="grid grid-cols-1 gap-px overflow-hidden rounded-lg border border-border bg-border sm:grid-cols-2 xl:grid-cols-3" data-testid="health-stats">
            <div v-for="x in totals" :key="x.key" class="flex items-baseline justify-between gap-3 bg-surface px-3 py-2">
              <dt class="min-w-0 truncate text-[13px] text-muted">{{ x.label }}</dt>
              <dd class="font-medium tabular-nums">{{ fmt.number(x.value, 0) }}</dd>
            </div>
            <div v-for="x in runtime" :key="x.label" class="flex items-baseline justify-between gap-3 bg-surface px-3 py-2">
              <dt class="min-w-0 truncate text-[13px] text-muted">{{ x.label }}</dt>
              <dd class="font-medium tabular-nums">{{ x.value }}</dd>
            </div>
          </dl>
        </section>

        <section v-if="data.stats.days.length" class="flex flex-col gap-2" aria-labelledby="health-daily">
          <h2 id="health-daily">{{ t('admin.health.daily') }}</h2>
          <div class="tc-scroll max-h-80 overflow-auto rounded-lg border border-border">
            <table class="w-full text-[13px]">
              <caption class="sr-only">{{ t('admin.health.daily') }}</caption>
              <thead class="sticky top-0 bg-surface-muted text-left text-xs text-muted">
                <tr>
                  <th scope="col" class="px-3 py-2 font-medium">{{ t('admin.health.day') }}</th>
                  <th scope="col" class="px-3 py-2 text-right font-medium">{{ t('admin.health.activeDevices') }}</th>
                  <th scope="col" class="px-3 py-2 text-right font-medium">{{ t('admin.health.messagesStored') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="d in [...data.stats.days].reverse()" :key="d.day" class="border-t border-border">
                  <th scope="row" class="px-3 py-1.5 text-left font-normal tabular-nums">{{ d.day }}</th>
                  <td class="px-3 py-1.5 text-right tabular-nums">{{ fmt.number(d.activeDevices, 0) }}</td>
                  <td class="px-3 py-1.5 text-right tabular-nums">{{ fmt.number(d.messagesStored, 0) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>
    </States>
  </div>
</template>
