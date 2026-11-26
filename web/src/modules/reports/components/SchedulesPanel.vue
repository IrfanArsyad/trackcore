<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { usePreferences } from '@/shared/session/preferences'
import { supportedTimeZones } from '@/shared/format/time'
import { useFormat } from '@/shared/composables/useFormat'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column } from '@/shared/ui/types'
import { REPORT_KINDS, SCHEDULE_EVERY, scheduleFilters, type ReportKind } from '../reportDefs'
import { invalidRecipients, parseRecipients } from '../jobs'
import type { ReportSchedule } from '../types'

/** Scheduled e-mail reports (`/reports/schedules`, TC-21-009). */
const { t, te } = useI18n()
const session = useSession()
const lookups = useLookups()
const prefs = usePreferences()
const fmt = useFormat()
onMounted(() => {
  for (const k of ['devices', 'groups', 'calendars', 'geofences'] as const) void lookups.ensure(k).catch(() => undefined)
})

const kindLabel = (k: string) => (te(`reports.kinds.${k}`) ? t(`reports.kinds.${k}`) : k)
const itemName = (s: ReportSchedule) => s.name || kindLabel(s.kind)
const tzOptions = supportedTimeZones().map((z) => ({ value: z, label: z }))

const fields = computed<FieldDef[]>(() => [
  { key: 'name', label: t('common.name'), type: 'text', required: true },
  { key: 'kind', label: t('reports.kind'), type: 'select', required: true, options: REPORT_KINDS.filter((k) => k !== 'chart').map((k) => ({ value: k, label: kindLabel(k) })) },
  { key: 'every', label: t('reports.every'), type: 'select', required: true, options: SCHEDULE_EVERY.map((e) => ({ value: e, label: t(`reports.everyOptions.${e}`) })) },
  { key: 'format', label: t('common.format'), type: 'select', required: true, options: [{ value: 'xlsx', label: 'XLSX' }, { value: 'csv', label: 'CSV' }] },
  { key: 'timezone', label: t('common.timezone'), type: 'select', required: true, options: tzOptions },
  { key: 'deviceId', label: t('common.device'), type: 'entity', entity: 'devices', hint: t('reports.targetHint') },
  { key: 'groupId', label: t('common.group'), type: 'entity', entity: 'groups' },
  {
    key: 'geofenceIds',
    label: t('reports.geofencesFilter'),
    type: 'multiselect',
    required: true,
    options: () => lookups.list<{ id: string; name: string }>('geofences').map((g) => ({ value: g.id, label: g.name || g.id })),
    visible: (f) => f.kind === 'geofences',
  },
  { key: 'calendarId', label: t('common.calendar'), type: 'entity', entity: 'calendars', hint: t('reports.calendarHint') },
  {
    key: 'recipients',
    label: t('reports.recipients'),
    type: 'textarea',
    rows: 2,
    required: true,
    hint: t('reports.recipientsHint'),
    validate: (v) => {
      const bad = invalidRecipients(parseRecipients(v))
      return bad.length ? t('reports.invalidRecipients', { list: bad.join(', ') }) : undefined
    },
  },
  { key: 'enabled', label: t('reports.enabled'), type: 'switch' },
])

function defaults(): FormModel {
  return { name: '', kind: 'summary', every: 'daily', format: 'xlsx', timezone: prefs.timeZone, deviceId: null, groupId: null, geofenceIds: [], calendarId: null, recipients: session.principal?.email ?? '', enabled: true }
}

function fromItem(s: ReportSchedule): FormModel {
  const f = s.filters ?? {}
  return {
    name: s.name ?? '',
    kind: s.kind,
    every: s.every,
    format: s.format,
    timezone: f.timezone || s.timezone || prefs.timeZone,
    deviceId: f.deviceIds?.[0] ?? null,
    groupId: f.groupIds?.[0] ?? null,
    geofenceIds: f.geofenceIds ?? [],
    calendarId: s.calendarId ?? null,
    recipients: (s.recipients ?? []).join(', '),
    enabled: s.enabled !== false,
  }
}

function toPayload(f: FormModel) {
  const filters = scheduleFilters({
    kind: f.kind as ReportKind,
    deviceIds: f.deviceId ? [String(f.deviceId)] : [],
    groupId: (f.groupId as string) || null,
    types: [],
    keys: [],
    timezone: String(f.timezone || prefs.timeZone),
    geofenceIds: Array.isArray(f.geofenceIds) ? (f.geofenceIds as string[]) : [],
  })
  return {
    name: String(f.name ?? '').trim(),
    kind: f.kind,
    every: f.every,
    format: f.format,
    calendarId: f.calendarId || null,
    recipients: parseRecipients(f.recipients),
    enabled: f.enabled !== false,
    filters,
  }
}

function validateTarget(form: FormModel): boolean {
  return !!form.deviceId || !!form.groupId
}

const fieldsWithTarget = computed<FieldDef[]>(() =>
  fields.value.map((fd) => (fd.key === 'deviceId' ? { ...fd, validate: (_v: unknown, form: FormModel) => (validateTarget(form) ? undefined : t('reports.targetRequired')) } : fd)),
)

const columns = computed<Column<ReportSchedule>[]>(() => [
  { key: 'name', label: t('common.name'), sortable: true, format: (s) => s.name || '–' },
  { key: 'kind', label: t('reports.kind'), sortable: true, format: (s) => kindLabel(s.kind) },
  { key: 'every', label: t('reports.every'), sortable: true, format: (s) => (te(`reports.everyOptions.${s.every}`) ? t(`reports.everyOptions.${s.every}`) : s.every) },
  { key: 'format', label: t('common.format'), format: (s) => (s.format ?? '').toUpperCase() },
  {
    key: 'target',
    label: t('reports.target'),
    hideOnMobile: true,
    format: (s) => {
      const f = s.filters ?? {}
      const names = (f.deviceIds ?? []).map((d) => lookups.name('devices', d) || d)
      for (const g of f.groupIds ?? []) names.push(lookups.name('groups', g) || g)
      return names.join(', ') || '–'
    },
  },
  { key: 'recipients', label: t('reports.recipients'), hideOnMobile: true, format: (s) => (s.recipients ?? []).join(', ') || '–' },
  {
    key: 'nextRunAt',
    label: t('reports.nextRun'),
    hideOnMobile: true,
    format: (s) => (s.enabled === false ? t('common.disabled') : s.nextRunAt ? fmt.dateTime(s.nextRunAt) : '–'),
  },
  { key: 'lastStatus', label: t('reports.lastRun'), hideOnMobile: true, format: (s) => (s.lastStatus ? `${s.lastStatus}${s.lastError ? `: ${s.lastError}` : ''}` : '–') },
])
</script>

<template>
  <ResourcePage
    path="/reports/schedules"
    :title="t('reports.tabSchedules')"
    :columns="columns"
    :fields="fieldsWithTarget"
    :item-name="itemName"
    :create-label="t('reports.newSchedule')"
    :can-write="session.can('write')"
    :defaults="defaults"
    :from-item="fromItem"
    :to-payload="toPayload"
    :search-keys="['name', 'kind', 'every']"
    :empty-title="t('reports.noSchedules')"
    :empty-hint="t('reports.noSchedulesHint')"
  />
</template>
