<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { usePreferences } from '@/shared/session/preferences'
import { supportedTimeZones } from '@/shared/format/time'
import { useFormat } from '@/shared/composables/useFormat'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column } from '@/shared/ui/types'
import { EVENT_TYPES, eventTypeLabel } from '@/modules/events/eventTypes'
import { REPORT_KINDS, SCHEDULE_EVERY, scheduleFilters, type ReportKind } from '../reportDefs'
import { invalidRecipients, parseRecipients } from '../jobs'
import { loadSensorRegistry } from '../sensors'
import { storedErrorText } from '../errors'
import type { ReportSchedule } from '../types'

/**
 * Scheduled e-mail reports (`/reports/schedules`, TC-21-009). Like upstream
 * scheduled reports (devices and groups linked to the report), a schedule
 * targets any number of devices and groups; every report kind is available
 * (chart with its keys, events with types, summary per day) and the
 * attachment format is XLSX or CSV.
 */
const { t, te } = useI18n()
const session = useSession()
const lookups = useLookups()
const prefs = usePreferences()
const fmt = useFormat()
const sensorKeys = ref<string[]>([])
onMounted(async () => {
  for (const k of ['devices', 'groups', 'calendars', 'geofences'] as const) void lookups.ensure(k).catch(() => undefined)
  sensorKeys.value = (await loadSensorRegistry((p) => api.get<unknown>(p))).keys
})

const kindLabel = (k: string) => (te(`reports.kinds.${k}`) ? t(`reports.kinds.${k}`) : k)
const keyLabel = (k: string) => (te(`reports.chartKeys.${k}`) ? `${t(`reports.chartKeys.${k}`)} (${k})` : k)
const itemName = (s: ReportSchedule) => s.name || kindLabel(s.kind)
const tzOptions = supportedTimeZones().map((z) => ({ value: z, label: z }))
const named = (kind: 'devices' | 'groups' | 'geofences') => () =>
  lookups
    .list<{ id: string; name?: string; uniqueId?: string }>(kind)
    .map((x) => ({ value: x.id, label: x.name || x.uniqueId || x.id }))
    .sort((a, b) => a.label.localeCompare(b.label))

const fields = computed<FieldDef[]>(() => [
  { key: 'name', label: t('common.name'), type: 'text', required: true },
  { key: 'kind', label: t('reports.kind'), type: 'select', required: true, options: REPORT_KINDS.map((k) => ({ value: k, label: kindLabel(k) })) },
  { key: 'every', label: t('reports.every'), type: 'select', required: true, options: SCHEDULE_EVERY.map((e) => ({ value: e, label: t(`reports.everyOptions.${e}`) })) },
  { key: 'format', label: t('common.format'), type: 'select', required: true, options: [{ value: 'xlsx', label: 'XLSX' }, { value: 'csv', label: 'CSV' }] },
  { key: 'timezone', label: t('common.timezone'), type: 'select', required: true, options: tzOptions },
  {
    key: 'deviceIds',
    label: t('common.devices'),
    type: 'multiselect',
    compact: true,
    placeholder: t('reports.noDevices'),
    hint: t('reports.targetHint'),
    options: named('devices'),
    validateEmpty: true,
    validate: (_v, form) => (validateTarget(form) ? undefined : t('reports.targetRequired')),
  },
  { key: 'groupIds', label: t('reports.groups'), type: 'multiselect', compact: true, placeholder: t('reports.noGroups'), options: named('groups') },
  {
    key: 'geofenceIds',
    label: t('reports.geofencesFilter'),
    type: 'multiselect',
    compact: true,
    required: true,
    placeholder: t('reports.noGeofences'),
    options: named('geofences'),
    visible: (f) => f.kind === 'geofences',
  },
  {
    key: 'types',
    label: t('reports.eventTypes'),
    type: 'multiselect',
    compact: true,
    placeholder: t('eventTypes.allEvents'),
    options: () => EVENT_TYPES.map((v) => ({ value: v, label: eventTypeLabel(v, { t, te }) })),
    visible: (f) => f.kind === 'events',
  },
  {
    key: 'keys',
    label: t('reports.keys'),
    type: 'multiselect',
    compact: true,
    required: true,
    placeholder: t('common.select'),
    options: () => sensorKeys.value.map((k) => ({ value: k, label: keyLabel(k) })),
    visible: (f) => f.kind === 'chart',
  },
  { key: 'daily', label: t('reports.daily'), type: 'switch', hint: t('reports.dailyHint'), visible: (f) => f.kind === 'summary' },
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
  return {
    name: '',
    kind: 'summary',
    every: 'daily',
    format: 'xlsx',
    timezone: prefs.timeZone,
    deviceIds: [],
    groupIds: [],
    geofenceIds: [],
    types: [],
    keys: [],
    daily: false,
    calendarId: null,
    recipients: session.principal?.email ?? '',
    enabled: true,
  }
}

function fromItem(s: ReportSchedule): FormModel {
  const f = s.filters ?? {}
  return {
    name: s.name ?? '',
    kind: s.kind,
    every: s.every,
    format: s.format,
    timezone: f.timezone || s.timezone || prefs.timeZone,
    deviceIds: [...(f.deviceIds ?? [])],
    groupIds: [...(f.groupIds ?? [])],
    geofenceIds: [...(f.geofenceIds ?? [])],
    types: [...(f.types ?? [])],
    keys: [...(f.keys ?? [])],
    daily: f.daily === true,
    calendarId: s.calendarId ?? null,
    recipients: (s.recipients ?? []).join(', '),
    enabled: s.enabled !== false,
  }
}

const list = (v: unknown): string[] => (Array.isArray(v) ? v.map(String) : [])

function toPayload(f: FormModel) {
  const filters = scheduleFilters({
    kind: f.kind as ReportKind,
    deviceIds: list(f.deviceIds),
    groupIds: list(f.groupIds),
    types: list(f.types),
    keys: list(f.keys),
    daily: f.daily === true,
    timezone: String(f.timezone || prefs.timeZone),
    geofenceIds: list(f.geofenceIds),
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
  return list(form.deviceIds).length > 0 || list(form.groupIds).length > 0
}

const statusLabel = (s: string) => (te(`reports.runStatus.${s}`) ? t(`reports.runStatus.${s}`) : s)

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
  {
    key: 'lastStatus',
    label: t('reports.lastRun'),
    hideOnMobile: true,
    format: (s) => (s.lastStatus ? `${statusLabel(s.lastStatus)}${s.lastError ? `: ${storedErrorText(s.lastError)}` : ''}` : '–'),
  },
])
</script>

<template>
  <ResourcePage
    path="/reports/schedules"
    :title="t('reports.tabSchedules')"
    :columns="columns"
    :fields="fields"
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
