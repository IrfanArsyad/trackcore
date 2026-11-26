<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Pencil, RotateCcw } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { useQuery } from '@/shared/composables/useQuery'
import { useFormat } from '@/shared/composables/useFormat'
import { toast } from '@/shared/composables/toast'
import { confirm } from '@/shared/composables/confirm'
import { SUPPORTED_LOCALES } from '@/shared/i18n'
import States from '@/shared/ui/States.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import TextField from '@/shared/ui/TextField.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import Button from '@/shared/ui/Button.vue'
import Badge from '@/shared/ui/Badge.vue'
import { alarmLabel, eventTypeLabel } from '../labels'

/**
 * Notification templates per type and language (internal/modules/notifications):
 *  - `GET /notifications/templates` → `{types[], languages[], alarms[], overrides:[{type, language, updatedAt}]}`
 *  - `GET /notifications/templates/{type}/{lang}` → `{type, language, source: default|tenant, subject, digest, body}`
 *  - `PUT` `{subject, digest, body}` (tenant admin), `DELETE` resets to the default.
 * Types are event types, `test`, or `alarm.<subtype>`.
 */
interface TemplateList {
  types: string[]
  languages: string[]
  alarms: string[]
  overrides: { type: string; language: string; updatedAt?: string }[]
}
interface Template {
  type: string
  language: string
  source?: string
  subject?: string
  digest?: string
  body?: string
}

const props = defineProps<{ canWrite: boolean }>()
const { t } = useI18n()
const fmt = useFormat()
const PLACEHOLDERS = ['{{.Device.Name}}', '{{.Device.UniqueID}}', '{{.Time}}', '{{.Speed}}', '{{.Alarm}}', '{{.GeofenceName}}', '{{.DriverName}}', '{{.Point}}', '{{.Link}}', '{{.Digest}}']

function normalizeList(raw: unknown): TemplateList {
  const r = (raw ?? {}) as Partial<TemplateList>
  const arr = (v: unknown) => (Array.isArray(v) ? v.map(String) : [])
  return {
    types: arr(r.types),
    languages: arr(r.languages).length ? arr(r.languages) : [...SUPPORTED_LOCALES],
    alarms: arr(r.alarms),
    overrides: Array.isArray(r.overrides) ? r.overrides.filter((o) => o && typeof o.type === 'string') : [],
  }
}

const list = useQuery(async () => normalizeList(await api.get<unknown>('/notifications/templates')))
const type = ref<string | null>(null)
const lang = ref<string>('en')
const subject = ref('')
const digest = ref('')
const body = ref('')
const source = ref<string>('default')
const loaded = ref(false)
const loading = ref(false)
const saving = ref(false)
const loadError = ref<unknown>(null)
const isAdmin = computed(() => props.canWrite)

function typeLabel(tp: string): string {
  if (tp.startsWith('alarm.')) return t('notifications.alarmTemplate', { name: alarmLabel(tp.slice(6)) })
  if (tp === 'test') return t('notifications.test')
  return eventTypeLabel(tp)
}

const typeOptions = computed(() => {
  const l = list.data.value
  if (!l) return []
  return [...l.types.map((x) => ({ value: x, label: typeLabel(x) })), ...l.alarms.map((a) => ({ value: `alarm.${a}`, label: typeLabel(`alarm.${a}`) }))]
})
const langOptions = computed(() => (list.data.value?.languages ?? [...SUPPORTED_LOCALES]).map((l) => ({ value: l, label: t(`languages.${l}`) })))

async function load() {
  if (!type.value) return
  loading.value = true
  loadError.value = null
  try {
    const res = await api.get<Template>(`/notifications/templates/${encodeURIComponent(type.value)}/${lang.value}`)
    subject.value = res?.subject ?? ''
    digest.value = res?.digest ?? ''
    body.value = res?.body ?? ''
    source.value = res?.source ?? 'default'
  } catch (e) {
    loadError.value = e
  } finally {
    loaded.value = !loadError.value
    loading.value = false
  }
}

function edit(tp: { type: string; language: string }) {
  type.value = tp.type
  lang.value = tp.language
  void load()
}

async function save() {
  if (!type.value) return
  saving.value = true
  try {
    await api.put(`/notifications/templates/${encodeURIComponent(type.value)}/${lang.value}`, { subject: subject.value, digest: digest.value, body: body.value })
    source.value = 'tenant'
    toast.success(t('notifications.templateSaved'))
    await list.reload()
  } catch (e) {
    toast.fromError(e)
  } finally {
    saving.value = false
  }
}

async function reset() {
  if (!type.value) return
  const ok = await confirm({ title: t('notifications.resetTemplate'), message: `${typeLabel(type.value)} · ${lang.value.toUpperCase()}`, confirmLabel: t('notifications.resetTemplate'), danger: true })
  if (!ok) return
  try {
    await api.delete(`/notifications/templates/${encodeURIComponent(type.value)}/${lang.value}`)
    toast.success(t('notifications.templateReset'))
    await Promise.all([list.reload(), load()])
  } catch (e) {
    toast.fromError(e)
  }
}
</script>

<template>
  <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
    <section aria-labelledby="tpl-list">
      <h2 id="tpl-list" class="mb-2 text-sm font-semibold">{{ t('notifications.customized') }}</h2>
      <States :loading="list.loading.value" :error="list.error.value" :empty="!list.data.value?.overrides.length" :empty-title="t('notifications.noCustom')" :empty-hint="' '" compact @retry="list.reload()">
        <ul class="divide-y divide-border rounded-lg border border-border">
          <li v-for="tp in list.data.value?.overrides ?? []" :key="`${tp.type}-${tp.language}`" class="flex items-center gap-2 px-3 py-2 text-[13px]">
            <span class="min-w-0 flex-1 truncate">
              {{ typeLabel(tp.type) }} · {{ tp.language.toUpperCase() }}
              <span v-if="tp.updatedAt" class="ml-1 text-xs text-muted">{{ fmt.relative(tp.updatedAt) }}</span>
            </span>
            <button
              type="button"
              class="inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
              :aria-label="`${t('common.edit')}: ${typeLabel(tp.type)} ${tp.language}`"
              @click="edit(tp)"
            >
              <Pencil class="size-4" aria-hidden="true" />
            </button>
          </li>
        </ul>
      </States>
    </section>
    <section aria-labelledby="tpl-editor" class="tc-card p-4">
      <h2 id="tpl-editor" class="mb-3 text-sm font-semibold">{{ t('notifications.templateEditor') }}</h2>
      <div class="flex flex-wrap items-end gap-2">
        <SelectField v-model="type" class="min-w-44 flex-1" :label="t('notifications.type')" :options="typeOptions" :placeholder="t('common.select')" />
        <SelectField v-model="lang" class="w-40" :label="t('notifications.language')" :options="langOptions" />
        <Button :loading="loading" :disabled="!type" data-testid="template-load" @click="load">{{ t('notifications.load') }}</Button>
      </div>
      <p v-if="loadError" class="mt-2 text-[13px] text-danger" role="alert">{{ t('states.error') }}</p>
      <form v-if="loaded" class="mt-4 space-y-3" novalidate data-testid="template-form" @submit.prevent="save">
        <p class="flex items-center gap-2 text-[13px]">
          <Badge :tone="source === 'tenant' ? 'primary' : 'neutral'">{{ t(`notifications.source.${source === 'tenant' ? 'tenant' : 'default'}`) }}</Badge>
        </p>
        <p v-if="source !== 'tenant'" class="rounded-md bg-info-soft px-3 py-2 text-[13px] text-info" role="status">{{ t('notifications.usingDefault') }}</p>
        <TextField v-model="subject" :label="t('notifications.subject')" :disabled="!isAdmin" />
        <TextareaField v-model="digest" :label="t('notifications.digest')" :rows="2" mono :disabled="!isAdmin" />
        <TextareaField v-model="body" :label="t('notifications.body')" :rows="8" mono :disabled="!isAdmin" />
        <div class="text-xs text-muted">
          <p>{{ t('notifications.templateHint') }}</p>
          <p class="mt-1 flex flex-wrap gap-1">
            <code v-for="p in PLACEHOLDERS" :key="p" class="rounded bg-bg-active px-1 font-mono">{{ p }}</code>
          </p>
        </div>
        <div v-if="isAdmin" class="flex flex-wrap gap-2">
          <Button type="submit" variant="primary" :loading="saving">{{ t('common.save') }}</Button>
          <Button v-if="source === 'tenant'" :icon="RotateCcw" @click="reset">{{ t('notifications.resetTemplate') }}</Button>
        </div>
      </form>
    </section>
  </div>
</template>
